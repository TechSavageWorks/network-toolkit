package terminal

import (
	"encoding/json"
	"errors"
	"math"
	"math/rand"
	"strconv"
	"strings"
	"time"

	ui "networktoolkit/internal/nativeui"
)

// profile is one entry of terminalProfiles or terminalRecent. raw keeps
// every member the page saved, so a native save never drops one.
type profile struct {
	ID, Name, Folder string
	Explicit         bool
	LastUsed         float64
	Config           Config
	raw              map[string]json.RawMessage
}

func (p profile) title() string {
	if p.Name != "" {
		return p.Name
	}
	return describe(p.Config)
}

// describe is the session sidebar's description(): the address.
func describe(c Config) string {
	switch {
	case c.Local():
		return ProtocolLabel(c.Type) + " · This computer"
	case c.Type == "serial":
		return c.SerialPort + " · " + strconv.Itoa(c.BaudRate) + " baud"
	}
	h := c.Host
	if strings.Contains(h, ":") {
		h = "[" + h + "]"
	}
	if c.Username != "" && c.Type == "ssh" {
		return c.Username + "@" + h + ":" + strconv.Itoa(c.Port)
	}
	return h + ":" + strconv.Itoa(c.Port)
}

func (w *Workspace) list(key string) []profile {
	var raws []map[string]json.RawMessage
	w.store().Get(key, &raws)
	out := make([]profile, 0, len(raws))
	for _, r := range raws {
		var p profile
		_ = json.Unmarshal(r["id"], &p.ID)
		_ = json.Unmarshal(r["name"], &p.Name)
		_ = json.Unmarshal(r["folder"], &p.Folder)
		_ = json.Unmarshal(r["nameExplicit"], &p.Explicit)
		_ = json.Unmarshal(r["lastUsed"], &p.LastUsed)
		b, _ := json.Marshal(r)
		p.Config = SafeConfig(b)
		p.raw = r
		if p.ID != "" {
			out = append(out, p)
		}
	}
	return out
}

func (w *Workspace) profiles() []profile { return w.list("terminalProfiles") }

func (w *Workspace) recent() []profile { return w.list("terminalRecent") }

func randID(prefix string) string {
	const a = "abcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, 5)
	for i := range b {
		b[i] = a[rand.Intn(len(a))]
	}
	return prefix + strconv.FormatInt(time.Now().UnixMilli(), 36) + "-" + string(b)
}

// merge writes cfg's safe fields and extra members over raw.
func merge(raw map[string]json.RawMessage, cfg Config, extra map[string]any) map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	for k, v := range raw {
		out[k] = v
	}
	b, _ := json.Marshal(cfg)
	var m map[string]json.RawMessage
	_ = json.Unmarshal(b, &m)
	for _, k := range safeFields {
		if v, ok := m[k]; ok {
			out[k] = v
		} else {
			delete(out, k)
		}
	}
	for k, v := range extra {
		b, _ := json.Marshal(v)
		out[k] = b
	}
	return out
}

func raws(ps []profile) []map[string]json.RawMessage {
	out := make([]map[string]json.RawMessage, 0, len(ps))
	for _, p := range ps {
		out = append(out, p.raw)
	}
	return out
}

// saveProfile is saveTerminalProfile: the profile goes first in the list.
func (w *Workspace) saveProfile(id, name, folder string, c Config) error {
	list := w.profiles()
	var old *profile
	for i := range list {
		if list[i].ID == id {
			old = &list[i]
		}
	}
	if old == nil {
		if len(list) >= 500 {
			return errors.New("Saved connections is full. Remove a saved connection first.")
		}
		id = randID("terminal-profile-")
	}
	shown := name
	if shown == "" && old != nil {
		shown = old.Name
	}
	if shown == "" {
		shown = describe(c)
	}
	if len([]rune(shown)) > 100 {
		shown = string([]rune(shown)[:100])
	}
	base := map[string]json.RawMessage{}
	if old != nil {
		base = old.raw
	}
	extra := map[string]any{"id": id, "name": shown, "nameExplicit": name != "", "_namePending": true, "folder": folder}
	if old == nil {
		extra["_nameNew"] = true
		extra["nameRevision"] = 0
	}
	p := profile{ID: id, raw: merge(base, c, extra)}
	next := []profile{p}
	for _, q := range list {
		if q.ID != id {
			next = append(next, q)
		}
	}
	return w.store().Set("terminalProfiles", raws(next))
}

// recordRecent is NetworkToolkitSessionSidebar.record.
func (w *Workspace) recordRecent(info SessionInfo, c Config, name string) {
	key := describe(c) + "|" + c.Type
	list := w.recent()
	var old *profile
	for i := range list {
		if describe(list[i].Config)+"|"+list[i].Config.Type == key {
			old = &list[i]
		}
	}
	id := randID("recent-")
	base := map[string]json.RawMessage{}
	if old != nil {
		id, base = old.ID, old.raw
	}
	if name == "" {
		for _, p := range w.profiles() {
			if p.ID == info.ProfileID {
				name = p.Name
			}
		}
	}
	if name == "" && old != nil {
		name = old.Name
	}
	if name == "" {
		name, _ = tabLabels(info)
	}
	extra := map[string]any{"id": id, "name": name, "lastUsed": time.Now().UnixMilli()}
	if old == nil {
		extra["_nameNew"] = true
		extra["nameExplicit"] = false
		extra["nameRevision"] = 0
	}
	next := []profile{{ID: id, raw: merge(base, c, extra)}}
	for _, q := range list {
		if q.ID != id && len(next) < 50 {
			next = append(next, q)
		}
	}
	_ = w.store().Set("terminalRecent", raws(next))
}

// sidebar is #terminalSessionSidebar.
type sidebar struct {
	ui.Box
	w         *Workspace
	tab       string
	rail      *ui.Box
	railBtn   map[string]*railTab
	heading   *ui.Label
	search    *ui.TextField
	section   *sectionHead
	rows      *ui.Box
	scroll    *ui.Scroll
	content   *ui.Box
	searchBox *ui.Box
	normal    []ui.Widget
	confirm   *check
	sig       string
	// folder is the saved tab's folder filter ("", "unfiled", "folder:<name>").
	folder    string
	folderSel *ui.Select
	folderBox *ui.Box
	drag      *savedDrag
}

func newSidebar(w *Workspace) *sidebar {
	s := &sidebar{w: w, railBtn: map[string]*railTab{}}
	s.Axis, s.Align = ui.AxisRow, ui.AlignStretch
	s.FixedW = float64(safeSidebarWidth(w.store().Int("terminalSidebarWidth", 300)))
	s.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.Panel, Border: x.Theme.Line, BorderW: 1, Radius: 8, Padding: ui.Uniform(1)}
	}
	s.tab = w.store().String("terminalSidebarTab", "saved")
	if s.tab != "saved" && s.tab != "recent" && s.tab != "macros" && s.tab != "files" {
		s.tab = "saved"
	}
	tabs := &ui.Box{Axis: ui.AxisColumn, Gap: 3, Align: ui.AlignStretch}
	for _, t := range [][3]string{{"saved", "Saved", "bookmark"}, {"recent", "Recent", "clock"}, {"macros", "Macros", "play"}, {"files", "SFTP", "folder"}} {
		id := t[0]
		b := &railTab{id: id, text: t[1], icon: t[2], s: s}
		b.Focusable, b.Cursor, b.Label = true, ui.CursorHand, t[1]
		s.railBtn[id] = b
		tabs.Children = append(tabs.Children, b)
	}
	swap := newIbtn("arrowSwap", "Move terminal sidebar to left", func() {
		side := "left"
		if w.store().String("terminalSidebarSide", "right") == "left" {
			side = "right"
		}
		_ = w.store().Set("terminalSidebarSide", side)
		w.placeSidebar()
	})
	swap.Side, swap.Glyph = 27, 14
	railKids := []ui.Widget{tabs, ui.Spacer()}
	if w.shell.Standalone() == "terminal" {
		// The standalone Terminal keeps the theme at the bottom of the rail
		// (terminalAppToolsHTML), not in the toolbar.
		theme := newIbtn("moon", "Switch color theme", func() {
			if w.shell.OnTheme != nil {
				w.shell.OnTheme()
			}
		})
		theme.Side, theme.Glyph = 27, 14
		railKids = append(railKids, theme, ui.VBox(0))
		railKids[len(railKids)-1].(*ui.Box).FixedH = 4
	}
	railKids = append(railKids, swap)
	s.rail = &ui.Box{Node: ui.Node{Children: railKids}, Axis: ui.AxisColumn, Align: ui.AlignCenter}
	s.rail.FixedW = 43
	s.rail.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.Panel2, Padding: ui.Insets{Top: 4, Bottom: 6}}
	}
	s.heading = ui.Text("Saved", 12, ui.WeightHeavy, ui.ToneText)
	s.search = ui.NewTextField("Search sessions", func(string) { s.sig = ""; s.sync() })
	s.search.FontSize = 11
	s.search.Clear = true
	s.section = &sectionHead{s: s}
	s.rows = &ui.Box{Axis: ui.AxisColumn, Gap: 2, Align: ui.AlignStretch, Style: ui.Style{Padding: ui.Sym(4, 5)}}
	s.scroll = ui.NewScroll(s.rows)
	s.scroll.Grow = 1
	s.scroll.Shrink = true
	s.confirm = newCheck("", w.store().Bool("terminalSessionConfirmDelete", true), func(v bool) {
		_ = w.store().Set("terminalSessionConfirmDelete", v)
	})
	pm := newBtn("Password manager", "lock", kindGhost, w.openPasswordManager)
	pm.Font, pm.PadV, pm.PadH, pm.H = 11, 5, 9, 30
	pm.Tooltip = "Saved passwords and keys for SSH, SFTP and FTP"
	hk := newBtn("SSH host keys", "shield", kindGhost, w.showKnownHosts)
	hk.Font, hk.PadV, hk.PadH, hk.H = 11, 5, 9, 30
	hk.Tooltip = "Manage saved SSH host keys"
	pmRow, hkRow := ui.HBox(0, pm), ui.HBox(0, hk)
	confirmText := ui.Text("Confirm before removing Saved or Recent entries", 10, ui.WeightNormal, ui.ToneMuted)
	confirmText.Wrap = true
	confirmText.Grow, confirmText.Shrink = 1, true
	confirmRow := ui.HBox(2, s.confirm, confirmText)
	confirmRow.Align = ui.AlignStart
	foot := ui.VBox(8, pmRow, hkRow, confirmRow, hint("Double-click or press Enter to open. Right-click for more actions."))
	foot.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(true, false, false, false), Padding: ui.Uniform(10)}
	}
	head := &ui.Box{Node: ui.Node{Children: []ui.Widget{s.heading}}, Style: ui.Style{Padding: ui.Sym(8, 10)}}
	s.folderSel = ui.NewSelect([]ui.Option{{Value: "", Text: "All folders"}}, "", func(v string) { s.folder = v; s.changed() })
	s.folderSel.Small, s.folderSel.Label = true, "Saved session folder"
	s.folderSel.FixedH = 32
	s.folderBox = &ui.Box{Node: ui.Node{Children: []ui.Widget{s.folderSel}}, Axis: ui.AxisColumn, Align: ui.AlignStretch, Style: ui.Style{Padding: ui.Insets{Top: 9}}}
	searchBox := &ui.Box{Node: ui.Node{Children: []ui.Widget{s.search, s.folderBox}}, Axis: ui.AxisColumn, Align: ui.AlignStretch, Style: ui.Style{Padding: ui.Insets{Left: 10, Right: 10, Bottom: 8}}}
	s.searchBox = searchBox
	s.normal = []ui.Widget{head, searchBox, s.section, s.scroll, foot}
	s.content = &ui.Box{Node: ui.Node{Children: s.normal, Grow: 1, Shrink: true}, Axis: ui.AxisColumn, Align: ui.AlignStretch}
	s.Children = []ui.Widget{s.rail, s.content}
	return s
}

// placeSidebar puts the sidebar left or right of the panel.
func (w *Workspace) placeSidebar() {
	if w.store().String("terminalSidebarSide", "right") == "left" {
		w.Children = []ui.Widget{w.sidebar, w.divider, w.panel}
	} else {
		w.Children = []ui.Widget{w.panel, w.divider, w.sidebar}
	}
}

func (s *sidebar) open(id string) {
	collapsed := s.w.store().Bool("terminalSidebarCollapsed", false)
	if id == s.tab && !collapsed {
		_ = s.w.store().Set("terminalSidebarCollapsed", true)
	} else {
		s.tab = id
		_ = s.w.store().Set("terminalSidebarTab", id)
		_ = s.w.store().Set("terminalSidebarCollapsed", false)
	}
	s.sig = ""
	s.sync()
}

// show opens a tab (activateTab: never closes it).
func (s *sidebar) show(id string) {
	if id == "files" && !s.w.files.offered() {
		return
	}
	s.tab = id
	_ = s.w.store().Set("terminalSidebarTab", id)
	_ = s.w.store().Set("terminalSidebarCollapsed", false)
	s.sig = ""
	s.sync()
}

func (s *sidebar) sync() {
	collapsed := s.w.store().Bool("terminalSidebarCollapsed", false)
	// SFTP is offered only for a connected SSH terminal; without one the
	// sidebar shows Saved (activeTab).
	files := s.w.files != nil && s.w.files.available() && !s.w.single()
	// A device that offers no SFTP has no SFTP tab; the open tab keeps its
	// note until another tab is chosen, then the button goes away.
	s.railBtn["files"].Hidden = !files || s.tab != "files" && !s.w.files.offered()
	// A one-session window keeps only Macros (DETACHED_TERMINAL).
	s.railBtn["saved"].Hidden, s.railBtn["recent"].Hidden = s.w.single(), s.w.single()
	if s.w.single() {
		s.tab = "macros"
	}
	if s.tab == "files" && !files {
		s.tab = "saved"
		_ = s.w.store().Set("terminalSidebarTab", "saved")
	}
	s.content.Hidden = collapsed
	if collapsed {
		s.FixedW = 45
	} else {
		s.FixedW = float64(s.w.divider.width())
	}
	titles := map[string]string{"saved": "Saved", "recent": "Recent", "macros": "Macros", "files": "SFTP"}
	s.heading.Text = titles[s.tab]
	if m := s.w.mac; s.tab == "macros" && m != nil && m.panel != nil {
		s.content.Children = []ui.Widget{s.normal[0], m.panel}
		if !collapsed {
			if !m.loaded {
				m.refresh(true)
			}
			m.render()
		}
	} else if s.tab == "files" {
		s.content.Children = []ui.Widget{s.normal[0], s.w.files.panel}
		if !collapsed {
			s.w.files.render()
		}
	} else {
		s.content.Children = s.normal
	}
	var items []profile
	switch s.tab {
	case "saved":
		items = s.w.savedOrder()
	case "recent":
		items = s.w.recent()
	}
	q := strings.ToLower(strings.TrimSpace(s.search.Value))
	sig := s.tab + "|" + q + "|" + s.folder + "|" + string(s.w.store().Raw("terminalProfiles")) + string(s.w.store().Raw("terminalRecent")) + string(s.w.store().Raw("ftpProfiles")) + string(s.w.store().Raw("ftpRecent"))
	if sig == s.sig {
		return
	}
	s.sig = sig
	s.syncFolderFilter()
	s.searchBox.Hidden = s.tab == "macros" || s.tab == "files"
	s.section.Hidden = s.tab == "macros" || s.tab == "files"
	var rows []ui.Widget
	count := 0
	for _, p := range items {
		hay := strings.ToLower(strings.Join([]string{p.Name, p.Folder, p.Config.Type, p.Config.Host, strconv.Itoa(p.Config.Port), p.Config.Username, p.Config.SerialPort}, " "))
		if q != "" && !strings.Contains(hay, q) || s.tab == "saved" && !sessionInFolder(p, s.folder) {
			continue
		}
		count++
		rows = append(rows, &libRow{s: s, kind: s.tab, p: p})
	}
	ftp := s.ftpSection(s.tab, q, s.folder)
	if s.tab == "saved" && OpenFTPEntry != nil {
		count += len(s.w.ftpItems("saved"))
	}
	s.section.title, s.section.count = titles[s.tab], count
	if len(rows) == 0 && len(ftp) == 0 && s.tab != "macros" {
		msg := "Save a connection to open it here."
		if s.tab == "recent" {
			msg = "Connections you open appear here."
		}
		if q != "" || s.tab == "saved" && s.folder != "" {
			msg = "No matching connections."
		}
		l := hint(msg)
		rows = append(rows, &ui.Box{Node: ui.Node{Children: []ui.Widget{l}}, Style: ui.Style{Padding: ui.Sym(10, 6)}})
	}
	if s.section.collapsed() {
		// The section's body is hidden while it is collapsed.
		rows, ftp = nil, nil
	}
	s.rows.Children = append(rows, ftp...)
}

// railTab is .terminal-sidebar-tab: 42x65, icon over a 9 px label.
type railTab struct {
	ui.Node
	id, text, icon string
	s              *sidebar
}

func (r *railTab) Measure(*ui.Ctx, ui.Size) ui.Size { return ui.Size{W: 42, H: 65} }
func (r *railTab) Layout(_ *ui.Ctx, b ui.Rect)      { r.Bounds = b }
func (r *railTab) Paint(x *ui.Ctx, c ui.Canvas) {
	t := x.Theme
	b := r.Bounds
	sel := r.s.tab == r.id && !r.s.w.store().Bool("terminalSidebarCollapsed", false)
	fg := t.Muted
	if sel {
		c.FillRoundRect(b, 6, t.AccentBg)
		c.FillRect(ui.Rect{X: b.X, Y: b.Y + 3, W: 2, H: b.H - 6}, t.Accent)
		fg = t.Accent
	} else if x.Hovered(r) {
		c.FillRoundRect(b, 6, t.Hover)
		fg = t.Text
	}
	ui.Icon(c, r.icon, ui.Rect{X: b.X + 13.5, Y: b.Y + 15.6, W: 17, H: 17}, fg)
	f := t.SansFont(9, ui.WeightNormal)
	tw := c.MeasureText(f, r.text).W
	c.Text(f, fg, b.X+(b.W-tw)/2, b.Y+38.6+(10.8-ui.LineHeight(f))/2, r.text)
	if x.FocusVisible(r) {
		ring(c, x, b)
	}
}
func (r *railTab) Event(x *ui.Ctx, e *ui.Event) bool {
	return click(x, e, &r.Node, func() { r.s.open(r.id) })
}

// sectionHead is .session-library-section-heading: the Saved or Recent
// toggle (chevron turned down while open; terminalSavedCollapsed /
// terminalRecentCollapsed) and its action, "+ New" or "Clear" (trash).
type sectionHead struct {
	ui.Node
	s       *sidebar
	title   string
	count   int
	newR    ui.Rect
	toggleR ui.Rect
}

func collapsedKey(tab string) string {
	if tab == "recent" {
		return "terminalRecentCollapsed"
	}
	return "terminalSavedCollapsed"
}

func (h *sectionHead) collapsed() bool {
	return h.s.w.store().Bool(collapsedKey(h.s.tab), false)
}

func (h *sectionHead) action() (icon, text string) {
	if h.s.tab == "recent" {
		return "trash", "Clear"
	}
	return "plus", "New"
}

func (h *sectionHead) Measure(*ui.Ctx, ui.Size) ui.Size { return ui.Size{W: 100, H: 39} }
func (h *sectionHead) Layout(_ *ui.Ctx, r ui.Rect)      { h.Bounds = r }
func (h *sectionHead) Paint(x *ui.Ctx, c ui.Canvas) {
	t := x.Theme
	r := h.Bounds
	c.FillRect(r, t.Panel2)
	c.FillRect(ui.Rect{X: r.X, Y: r.Bottom() - 1, W: r.W, H: 1}, t.Line)
	// .session-library-chevron: path m5 3 5 5-5 5 in a 12 px box, turned
	// 90 degrees while the section is open.
	cx, cy := r.X+8+6, r.Y+r.H/2
	k := 12.0 / 16
	pts := []ui.Point{{X: -3 * k, Y: -5 * k}, {X: 2 * k, Y: 0}, {X: -3 * k, Y: 5 * k}}
	if !h.collapsed() {
		for i, p := range pts {
			pts[i] = ui.Point{X: -p.Y, Y: p.X}
		}
	}
	for i := range pts {
		pts[i].X += cx
		pts[i].Y += cy
	}
	c.StrokePath([][]ui.Point{pts}, 1.6, t.Text)
	f := t.SansFont(12, ui.WeightSemibold)
	tw := c.MeasureText(f, h.title).W
	ui.TextCentered(c, f, t.Text, r.X+8+12+5, r, h.title)
	cf := t.SansFont(10, ui.WeightNormal)
	cs := strconv.Itoa(h.count)
	ui.TextCentered(c, cf, t.Muted, r.X+8+12+5+tw+5, r, cs)
	h.toggleR = ui.Rect{X: r.X, Y: r.Y, W: 8 + 12 + 5 + tw + 5 + c.MeasureText(cf, cs).W + 2, H: r.H}
	// .btn.small.ghost.session-library-section-action: 10 px 600, 3px 6px,
	// a 13 px icon and a 4 px gap, 26 px high.
	ic, text := h.action()
	nf := t.SansFont(10, ui.WeightSemibold)
	nw := 6 + 13 + 4 + c.MeasureText(nf, text).W + 6 + 2
	h.newR = ui.Rect{X: r.Right() - 8 - nw, Y: r.Y + (r.H-26)/2, W: nw, H: 26}
	if x.Hovered(h) && h.newR.Contains(x.Pointer()) {
		c.FillRoundRect(h.newR, 6, t.Hover)
	}
	c.StrokeRoundRect(h.newR, 6, 1, t.Border)
	ui.Icon(c, ic, ui.Rect{X: h.newR.X + 7, Y: h.newR.Y + (26-13)/2, W: 13, H: 13}, t.Text)
	ui.TextCentered(c, nf, t.Text, h.newR.X+7+13+4, h.newR, text)
}
func (h *sectionHead) Event(x *ui.Ctx, e *ui.Event) bool {
	if e.Kind == ui.MouseMove {
		x.Invalidate()
		if h.newR.Contains(e.Pos) || h.toggleR.Contains(e.Pos) {
			h.Cursor = ui.CursorHand
		} else {
			h.Cursor = ui.CursorArrow
		}
	}
	if e.Kind == ui.MouseUp && e.Button == ui.ButtonLeft {
		switch {
		case h.newR.Contains(e.Pos):
			if h.s.tab == "recent" {
				h.s.clearRecent(x)
			} else {
				h.s.w.openConnect("ssh", nil)
			}
			return true
		case h.toggleR.Contains(e.Pos):
			_ = h.s.w.store().Set(collapsedKey(h.s.tab), !h.collapsed())
			h.s.sig = ""
			h.s.sync()
			if x.UI != nil {
				x.UI.Layout()
			}
			return true
		}
	}
	return e.Kind == ui.MouseDown
}

// clearRecent is Recent's Clear: every Recent entry after the same
// question as removing one (requestDelete(..., true)).
func (s *sidebar) clearRecent(x *ui.Ctx) {
	n := len(s.w.recent())
	if n == 0 {
		return
	}
	s.confirmRemove(x, true, "", n, func() {
		_ = s.w.store().Set("terminalRecent", raws(nil))
		s.sig = ""
		s.sync()
	})
}

// confirmRemove is requestDelete's dialog: Remove session or Clear recent
// sessions, the note that open terminals stay, and "Do not ask again".
func (s *sidebar) confirmRemove(x *ui.Ctx, all bool, name string, n int, do func()) {
	if !s.w.store().Bool("terminalSessionConfirmDelete", true) {
		do()
		return
	}
	title, text, button := "Remove session", "Remove "+name+"?", "Remove session"
	if all {
		title, text, button = "Clear recent sessions", "Remove all "+strconv.Itoa(n)+" entries from Recent?", "Clear Recent"
	}
	msg := ui.Text(text, 13, ui.WeightNormal, ui.ToneText)
	msg.Wrap = true
	note := ui.Text("Open terminal connections and their output remain available.", 13, ui.WeightNormal, ui.ToneMuted)
	note.Wrap = true
	dontAsk := newCheck("Do not ask again for session list removals", false, nil)
	body := ui.VBox(12, msg, note, dontAsk)
	var d *ui.Dialog
	d = ui.NewDialog(title, body,
		ui.NewButton("Cancel", "", ui.BtnGhost, func() { d.Close() }),
		ui.NewButton(button, "", ui.BtnDanger, func() {
			if dontAsk.Checked {
				_ = s.w.store().Set("terminalSessionConfirmDelete", false)
				if s.confirm != nil {
					s.confirm.Checked = false
				}
			}
			d.Close()
			do()
		}))
	d.Show(x)
}

// libRow is .session-library-row.
type libRow struct {
	ui.Node
	s     *sidebar
	kind  string
	p     profile
	delR  ui.Rect
	foldR ui.Rect
	lastC time.Time
}

func (r *libRow) Measure(*ui.Ctx, ui.Size) ui.Size {
	r.Focusable, r.Cursor = true, ui.CursorHand
	return ui.Size{W: 100, H: 51.5}
}
func (r *libRow) Layout(_ *ui.Ctx, b ui.Rect) {
	r.Bounds = b
	r.delR = ui.Rect{X: b.Right() - 30, Y: b.Y + (b.H-30)/2, W: 26, H: 30}
	r.foldR = ui.Rect{}
	if r.kind == "saved" {
		r.foldR = ui.Rect{X: r.delR.X - 26, Y: r.delR.Y, W: 26, H: 30}
	}
}
func (r *libRow) Paint(x *ui.Ctx, c ui.Canvas) {
	t := x.Theme
	b := r.Bounds
	hover := x.Hovered(r)
	if hover || x.Focused(r) {
		c.FillRoundRect(b, 6, t.Hover)
	}
	ic := "terminal"
	if r.p.Config.Type == "serial" {
		ic = "plug"
	}
	ui.Icon(c, ic, ui.Rect{X: b.X + 6, Y: b.Y + (b.H-16)/2, W: 16, H: 16}, t.Muted)
	tx := b.X + 30
	badge := ProtocolLabel(r.p.Config.Type)
	bf := t.SansFont(9, ui.WeightSemibold)
	bw := c.MeasureText(bf, badge).W + 10
	edge := r.delR.X
	if r.kind == "saved" {
		edge = r.foldR.X
	}
	avail := edge - 6 - bw - 6 - tx
	nf := t.SansFont(11, ui.WeightSemibold)
	sf := t.SansFont(10, ui.WeightNormal)
	sub := describe(r.p.Config)
	lines := []string{sub}
	if r.kind == "saved" && r.p.Folder != "" {
		lines = append(lines, r.p.Folder)
	}
	y := b.Y + (b.H-(ui.LineHeight(nf)+float64(len(lines))*ui.LineHeight(sf)))/2
	c.Text(nf, t.Text, tx, y, ui.TextFits(c, nf, r.p.title(), avail))
	y += ui.LineHeight(nf)
	for _, l := range lines {
		c.Text(sf, t.Muted, tx, y, ui.TextFits(c, sf, l, avail))
		y += ui.LineHeight(sf)
	}
	paintBadge(x, c, edge-6-bw, b.Y+b.H/2, badge)
	if r.kind == "saved" {
		col := t.Muted
		if r.foldR.Contains(x.Pointer()) && hover {
			c.FillRoundRect(r.foldR, 6, t.AccentBg)
			col = t.Accent
		}
		ui.Icon(c, "folder", ui.Rect{X: r.foldR.X + 6, Y: r.foldR.Y + 8, W: 14, H: 14}, col)
	}
	if hover {
		col := t.Muted
		if r.delR.Contains(x.Pointer()) {
			c.FillRoundRect(r.delR, 6, t.Panel)
			c.StrokeRoundRect(r.delR, 6, 1, t.Border)
			col = t.Text
		}
		ui.Icon(c, "close", ui.Rect{X: r.delR.X + 5, Y: r.delR.Y + 5, W: 16, H: 16}, col)
	}
	if d := r.s.drag; d != nil && d.moved {
		if d.row == r {
			c.FillRoundRect(b, 6, t.Panel.WithAlpha(0.45))
		}
		if d.target == r {
			y := b.Y
			if d.after {
				y = b.Bottom() - 3
			}
			c.FillRect(ui.Rect{X: b.X, Y: y, W: b.W, H: 3}, t.Accent)
		}
	}
	if x.FocusVisible(r) {
		ring(c, x, b)
	}
}

func (r *libRow) Event(x *ui.Ctx, e *ui.Event) bool {
	switch e.Kind {
	case ui.MouseMove:
		if d := r.s.drag; d != nil && d.row == r {
			if !d.moved && math.Hypot(e.Pos.X-d.start.X, e.Pos.Y-d.start.Y) < 6 {
				return true
			}
			d.moved = true
			d.target, d.after = r.s.dropAt(e.Pos)
		}
		x.Invalidate()
	case ui.MouseDown:
		if e.Button == ui.ButtonRight {
			r.menu(x, ui.Rect{X: e.Pos.X, Y: e.Pos.Y})
			return true
		}
		if e.Button == ui.ButtonLeft && r.kind == "saved" && !e.Ctrl() && !e.Alt() && !e.Shift() && !r.delR.Contains(e.Pos) && !r.foldR.Contains(e.Pos) {
			r.s.drag = &savedDrag{row: r, start: e.Pos}
		}
		return e.Button == ui.ButtonLeft
	case ui.MouseUp:
		if e.Button != ui.ButtonLeft {
			return true
		}
		if d := r.s.drag; d != nil {
			r.s.drag = nil
			if d.moved {
				if d.target != nil && r.s.w.moveSaved(r.p.ID, d.target.p.ID, d.after) {
					r.s.changed()
				}
				x.Invalidate()
				return true
			}
		}
		if r.delR.Contains(e.Pos) {
			r.remove(x)
			return true
		}
		if r.kind == "saved" && r.foldR.Contains(e.Pos) {
			r.folderDialog()
			return true
		}
		if e.Clicks >= 2 {
			r.open(false)
		}
		return true
	case ui.KeyDown:
		if d := r.s.drag; d != nil && d.moved && e.Key == ui.KeyEscape {
			r.s.drag = nil
			x.Invalidate()
			return true
		}
		if r.kind == "saved" && e.Alt() && e.Shift() && !e.Ctrl() && (e.Key == ui.KeyArrowUp || e.Key == ui.KeyArrowDown) {
			r.moveFocused(x, e.Key == ui.KeyArrowUp)
			return true
		}
		switch e.Key {
		case ui.KeyEnter:
			r.open(false)
			return true
		case ui.KeyDelete:
			r.remove(x)
			return true
		case ui.KeyF10:
			if e.Shift() {
				r.menu(x, r.Bounds)
				return true
			}
		}
	}
	return false
}

func (r *libRow) openIt() {
	cfg := r.p.Config
	f := &connectForm{w: r.s.w, draft: cfg}
	if r.kind == "saved" {
		f.profileID = r.p.ID
	}
	if r.s.w.x == nil {
		return
	}
	f.build(r.p.Name)
	if r.kind == "saved" {
		f.folder.SetValue(r.p.Folder)
		f.d.Title = "Connection: " + r.p.title()
	}
	r.s.w.connectOpen = true
	f.d.OnClose = func() { r.s.w.connectOpen = false; f.clearSecrets() }
	f.d.Show(r.s.w.x)
}

func (r *libRow) menu(x *ui.Ctx, at ui.Rect) {
	ui.OpenMenu(x, at, r.menuItems(x), 210)
}

func (r *libRow) remove(x *ui.Ctx) {
	w := r.s.w
	key := "terminalProfiles"
	list := w.profiles()
	where := "Saved"
	if r.kind == "recent" {
		key, list, where = "terminalRecent", w.recent(), "Recent"
	}
	do := func() {
		var next []profile
		for _, p := range list {
			if p.ID != r.p.ID {
				next = append(next, p)
			}
		}
		_ = w.store().Set(key, raws(next))
		r.s.sig = ""
		r.s.sync()
	}
	r.s.confirmRemove(x, false, r.p.title()+" from "+where, 1, do)
}
