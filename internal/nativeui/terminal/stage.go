package terminal

import (
	"math"
	"strconv"

	ui "networktoolkit/internal/nativeui"
)

// tabLabels is NetworkToolkitTerminalPromptLabels.labels: the device name
// and the address under it.
func tabLabels(info SessionInfo) (name, sub string) {
	addr := info.Host
	if addr == "" {
		addr = info.SerialPort
	}
	if info.Type == "cmd" || info.Type == "powershell" {
		addr = "This computer"
	}
	name = info.ManualName
	if name == "" {
		name = info.Label
	}
	if name == "" {
		name = addr
	}
	if name == "" {
		name = ProtocolLabel(info.Type)
	}
	if addr != name {
		sub = addr
	}
	return
}

// newTabs is #terminalTabs on the shared strip.
func (w *Workspace) newTabs() *ui.TabStrip {
	t := ui.NewTerminalTabStrip(func() []ui.StripTab {
		out := make([]ui.StripTab, 0, len(w.order))
		for _, id := range w.order {
			s := w.sessions[id]
			name, sub := w.sessionLabels(s)
			it := ui.StripTab{Name: name, Sub: sub, Badges: []string{ProtocolLabel(s.info.Type)}, Alert: s.info.Prompt != nil, Tip: name + "\n" + StatusLabel(s.info.State)}
			if s.info.Elevated {
				it.Badges = append(it.Badges, "Admin")
			}
			if w.x != nil {
				it.Dot = stateColor(w.x.Theme, s.info.State)
			}
			out = append(out, it)
		}
		for range w.chooserTabs {
			out = append(out, ui.StripTab{Name: "Start a terminal", Tip: "Choose a terminal connection"})
		}
		return out
	}, func() int {
		for i, id := range w.order {
			if id == w.active {
				return i
			}
		}
		if i := w.chooserIndex(w.active); i >= 0 {
			return len(w.order) + i
		}
		return -1
	})
	at := func(i int) string {
		if i >= 0 && i < len(w.order) {
			return w.order[i]
		}
		if n := i - len(w.order); n >= 0 && n < len(w.chooserTabs) {
			return w.chooserTabs[n]
		}
		return ""
	}
	t.OnSelect = func(i int) { w.activate(at(i)) }
	t.OnClose = func(i int) {
		id := at(i)
		if w.chooserIndex(id) >= 0 {
			w.closeChooser(id)
		} else {
			w.closeTab(id)
		}
	}
	t.OnNew = w.newChooser
	t.OnMenu = func(x *ui.Ctx, i int, p ui.Point) { w.tabMenu(x, at(i), ui.Rect{X: p.X, Y: p.Y}) }
	t.OnMove = func(from, to int) {
		if from < 0 || to < 0 || from >= len(w.order) || to >= len(w.order) {
			return
		}
		id := w.order[from]
		w.order = append(w.order[:from], w.order[from+1:]...)
		w.order = append(w.order[:to], append([]string{id}, w.order[to:]...)...)
	}
	t.OnClickActive = func(x *ui.Ctx, i int) {
		if s := w.sessions[at(i)]; s != nil {
			x.Focus(s.view)
		}
	}
	return t
}

func (w *Workspace) chooserIndex(id string) int {
	for i, v := range w.chooserTabs {
		if v == id {
			return i
		}
	}
	return -1
}

func (w *Workspace) newChooser() {
	w.nextChooser++
	id := "chooser:" + strconv.Itoa(w.nextChooser)
	w.chooserTabs = append(w.chooserTabs, id)
	w.activate(id)
}

func (w *Workspace) closeChooser(id string) {
	i := w.chooserIndex(id)
	if i < 0 {
		return
	}
	w.chooserTabs = append(w.chooserTabs[:i], w.chooserTabs[i+1:]...)
	for n, v := range w.panes {
		if v == id {
			w.panes[n] = ""
		}
	}
	if w.active == id {
		w.active = ""
		if len(w.chooserTabs) > 0 {
			w.activate(w.chooserTabs[min(i, len(w.chooserTabs)-1)])
			return
		}
		if len(w.order) > 0 {
			w.activate(w.order[len(w.order)-1])
			return
		}
	}
	w.sync()
}

// activate shows a tab and focuses its console.
func (w *Workspace) activate(id string) {
	if w.chooserIndex(id) >= 0 {
		w.showInPane(id)
		w.sync()
		if w.x != nil {
			w.x.Focus(nil)
		}
		return
	}
	if w.sessions[id] == nil {
		return
	}
	w.showInPane(id)
	w.sync()
	if w.x != nil {
		w.x.Focus(w.sessions[id].view)
	}
}

func (w *Workspace) tabMenu(x *ui.Ctx, id string, at ui.Rect) {
	s := w.sessions[id]
	if s == nil {
		return
	}
	ui.OpenMenu(x, at, []ui.MenuItem{
		{Text: "Rename", Icon: "edit", Action: func() { w.rename(s) }},
		{Text: "Duplicate", Icon: "duplicate", Action: func() { w.duplicate(s) }},
		{Divider: true},
		{Text: "Reconnect", Icon: "refresh", Disabled: !w.canReconnect(s), Action: func() { w.reconnect(s) }},
		{Text: "Disconnect", Icon: "power", Disabled: !live(s.info.State), Action: func() { w.disconnect(s) }},
		{Text: "Close", Icon: "close", Action: func() { w.closeTab(id) }},
	}, 190)
}

func (w *Workspace) welcomeKey() string {
	k := "remote"
	if w.localShell() {
		k = "local"
	}
	if w.windowAvailable() {
		k += "+window"
	}
	return k
}

// welcomeCard is terminalWelcomeHTML.
func (w *Workspace) welcomeCard(pane int, compact, tiny, veryNarrow bool, ended *session) *ui.Box {
	light := func(x *ui.Ctx) bool { return x.Theme.Name == "light" }
	iconBox := &ui.Fixed{PaintFn: func(x *ui.Ctx, c ui.Canvas, r ui.Rect) {
		bg, bd, fg := ui.Hex("#141f30"), ui.Hex("#27364d"), ui.Hex("#7aafff")
		if light(x) {
			bg, bd, fg = ui.Hex("#eaf1fa"), ui.Hex("#cbd8e7"), ui.Hex("#2867b9")
		}
		c.FillRoundRect(r, 12, bg)
		c.StrokeRoundRect(r, 12, 1, bd)
		ui.Icon(c, "terminal", ui.Rect{X: r.X + 10.5, Y: r.Y + 10.5, W: 23, H: 23}, fg)
	}}
	iconBox.FixedW, iconBox.FixedH = 44, 44
	tsize, psize := 16.0, 11.0
	if compact {
		tsize, psize = 13, 10
	}
	title := &welcomeText{text: "Start a terminal", size: tsize, weight: ui.WeightBold, dark: "#dce6f6", light: "#19314d"}
	line := "Connect using SSH, Telnet or Serial in this pane."
	if w.localShell() {
		line = "Connect using SSH, Telnet or Serial, or start a local Windows shell in this pane."
	}
	sub := &welcomeText{text: line, size: psize, muted: true}
	types := [][3]string{{"ssh", "SSH", "lock"}, {"telnet", "Telnet", "terminal"}, {"serial", "Serial", "cable"}}
	if w.localShell() {
		types = append(types, [3]string{"cmd", "Command Prompt", "terminal"}, [3]string{"powershell", "PowerShell", "terminal"})
	}
	var btns []ui.Widget
	for i, tp := range types {
		kind := tp[0]
		b := &welcomeBtn{btn: newBtn(tp[1], tp[2], kindDefault, func() { w.connectPane = pane; w.openConnect(kind, nil) }), primary: i == 0 && ended == nil}
		b.PadV, b.PadH, b.H = 7, 10, 36
		if compact {
			b.PadV, b.PadH, b.H, b.Font = 5, 7, 29, 10
		}
		b.Label = "Start " + tp[1] + " connection in pane " + strconv.Itoa(pane+1)
		btns = append(btns, b)
	}
	sep := &welcomeBtn{btn: newBtn("Separate terminal window", "terminal", kindGhost, func() { w.openSeparate(nil) })}
	sep.IconSize = 18
	sep.Disabled = !w.windowAvailable()
	// The standalone Terminal and linked windows have no separate window.
	sep.Hidden = w.shell.Standalone() != "" || w.detached()
	sep.Tooltip = "Open an empty terminal in its own window"
	children := []ui.Widget{iconBox, title, sub, ui.HBox(7, btns...), sep}
	gap, padding := 10.0, ui.Sym(18, 14)
	if compact {
		iconBox.Hidden = true
	}
	if ended != nil {
		primary := "Reconnect"
		if ended.reconnectBusy {
			primary = "Reconnecting..."
		}
		retry := &welcomeBtn{btn: newBtn(primary, "refresh", kindDefault, func() { w.reconnect(ended) }), primary: true}
		retry.Disabled = !w.canReconnect(ended)
		if !retry.Disabled && w.behavior().ReconnectKeys {
			retry.keycap = "R"
			retry.Label = "Reconnect (shortcut R)"
			retry.Tooltip = "Press R to reconnect or S to save this session"
		}
		output := &welcomeBtn{btn: newBtn("View output", "terminal", kindGhost, func() {
			ended.showEndedOutput = true
			w.sync()
			w.shell.Relayout(w.x)
			if w.x != nil {
				w.x.Focus(ended.view)
			}
		})}
		output.Disabled = ended.reconnectBusy
		actions := ui.HBox(7, retry, output)
		if w.single() {
			sub.text = "This session is disconnected."
			if !retry.Disabled && w.behavior().ReconnectKeys {
				sub.text = "Press R to reconnect or S to save this session."
			}
			children = []ui.Widget{iconBox, title, sub, actions}
		} else if compact {
			// Leave room for the primary action even in a short split.
			children = []ui.Widget{title, actions, ui.HBox(7, btns...)}
		} else {
			children = []ui.Widget{iconBox, title, sub, actions, ui.HBox(7, btns...), sep}
		}
		if compact {
			for _, b := range []*welcomeBtn{retry, output} {
				b.PadV, b.PadH, b.H, b.Font = 5, 7, 29, 10
			}
			gap, padding = 5, ui.Sym(6, 6)
		}
		if tiny {
			// Short stacked panes only have a single row below their header.
			// Keep both actions clickable instead of clipping the second row.
			for _, b := range []*welcomeBtn{retry, output} {
				b.PadV, b.PadH, b.H, b.Font = 3, 5, 24, 10
			}
			gap, padding = 0, ui.Sym(0, 3)
			children = []ui.Widget{actions}
			if !veryNarrow {
				children = []ui.Widget{ui.HBox(8, title, actions)}
			}
		}
	}
	card := &ui.Box{Node: ui.Node{Children: children}, Axis: ui.AxisColumn, Gap: gap, Align: ui.AlignCenter, Justify: ui.AlignCenter, Style: ui.Style{Padding: padding}}
	card.Grow = 1
	return card
}

type welcomeText struct {
	ui.Node
	text        string
	size        float64
	weight      int
	dark, light string
	muted       bool
}

func (t *welcomeText) font(x *ui.Ctx) ui.Font {
	w := t.weight
	if w == 0 {
		w = ui.WeightNormal
	}
	return x.Theme.SansFont(t.size, w)
}
func (t *welcomeText) Measure(x *ui.Ctx, _ ui.Size) ui.Size {
	s := x.Measure(t.font(x), t.text)
	return ui.Size{W: math.Ceil(s.W), H: s.H}
}
func (t *welcomeText) Layout(_ *ui.Ctx, r ui.Rect) { t.Bounds = r }
func (t *welcomeText) Paint(x *ui.Ctx, c ui.Canvas) {
	col := x.Theme.Muted
	if !t.muted {
		col = ui.Hex(t.dark)
		if x.Theme.Name == "light" {
			col = ui.Hex(t.light)
		}
	}
	c.Text(t.font(x), col, t.Bounds.X, t.Bounds.Y, t.text)
}
func (t *welcomeText) Event(*ui.Ctx, *ui.Event) bool { return false }

// welcomeBtn is .terminal-empty .btn: its own colours on the console background.
type welcomeBtn struct {
	*btn
	primary bool
	keycap  string
}

func (b *welcomeBtn) Measure(x *ui.Ctx, avail ui.Size) ui.Size {
	s := b.btn.Measure(x, avail)
	if b.keycap != "" {
		s.W += 22
	}
	return s
}

func (b *welcomeBtn) Paint(x *ui.Ctx, c ui.Canvas) {
	light := x.Theme.Name == "light"
	bg, bd, fg := ui.Hex("#172439"), ui.Hex("#304561"), ui.Hex("#dce6f6")
	if light {
		bg, bd, fg = ui.Hex("#edf3fb"), ui.Hex("#c4d4e8"), ui.Hex("#20456f")
	}
	if b.primary {
		bg, fg = ui.Hex("#7eb0ff"), ui.Hex("#0b1c34")
		if light {
			bg, fg = ui.Hex("#236cc8"), ui.Hex("#ffffff")
		}
	}
	if x.Hovered(b) && !b.Disabled {
		bg = bg.Brightness(1.1)
	}
	if b.Disabled {
		bg, bd, fg = bg.WithAlpha(0.45), bd.WithAlpha(0.45), fg.WithAlpha(0.45)
	}
	r := b.Bounds
	c.FillRoundRect(r, 6, bg)
	c.StrokeRoundRect(r, 6, 1, bd)
	f := b.font(x)
	tw := c.MeasureText(f, b.Text).W
	content := b.IconSize + b.Gap + tw
	if b.keycap != "" {
		content += 22
	}
	px := r.X + (r.W-content)/2
	ui.Icon(c, b.Icon, ui.Rect{X: px, Y: r.Y + (r.H-b.IconSize)/2, W: b.IconSize, H: b.IconSize}, fg)
	ui.TextCentered(c, f, fg, px+b.IconSize+b.Gap, r, b.Text)
	if b.keycap != "" {
		cap := ui.Rect{X: px + content - 17, Y: r.Y + (r.H-16)/2, W: 17, H: 16}
		c.StrokeRoundRect(cap, 3, 1, fg)
		kf := x.Theme.SansFont(10, ui.WeightBold)
		ui.TextCentered(c, kf, fg, cap.X+(cap.W-c.MeasureText(kf, b.keycap).W)/2, cap, b.keycap)
	}
	if x.FocusVisible(b) {
		ring(c, x, r)
	}
}
