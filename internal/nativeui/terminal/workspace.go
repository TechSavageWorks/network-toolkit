package terminal

import (
	"context"
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/appstate"
	"networktoolkit/internal/nativeui/term"
)

// session is one terminal tab (the page's terminalSessions entry).
type session struct {
	info      SessionInfo
	cfg       Config
	view      *View
	input     *Input
	answered  map[string]bool
	resize    *time.Timer
	resizeSeq uint64 // invalidates a resize callback already posted to the UI
	lastSize  [2]int
	prompt    *promptForm
	// startup is a pending startup-macro check: 1 connect, 2 reconnect.
	startup int
	out     *outState
	serial  *serialLines
	// Linked windows (detach.go): lastSeq is the last output event shown
	// (entry.lastOutputSeq); busy moves the session; awaiting waits for the
	// engine to accept a returned display; restoring writes a snapshot;
	// viewNote is the notice of a moved session; outRev counts output and
	// snapRev is the outRev of the last checkpoint.
	lastSeq            uint64
	busy, awaiting     bool
	restoring          bool
	reconnectBusy      bool
	showEndedOutput    bool
	liveTabGen         uint64
	liveTabLocal       bool
	liveTabAfter       uint64
	liveTabManual      bool
	liveTabClearing    bool
	liveTabCleanup     *liveTabCleanup
	liveTabPrompt      string
	viewNote           string
	outRev, snapRev    uint64
	promptDisplayName  string
	cancelDisplayProbe func()
}

// Workspace is #terminalWorkspace: the terminal panel, the divider and the
// session sidebar.
type Workspace struct {
	chooserTabs []string // Window-local tabs with no engine session.
	nextChooser int
	ui.Box
	shell                          *app.Shell
	app                            *appstate.App
	api                            API
	feed                           *Feed
	x                              *ui.Ctx
	displayProfiles, displayRecent displayProfileList
	sessions                       map[string]*session
	order                          []string
	active                         string
	// panes holds the session of each pane; paneFocus is the pane the
	// toolbar acts on and paneMax the maximized pane (-1 none).
	panes       [4]string
	paneFocus   int
	paneMax     int
	connectPane int
	feedErr     string

	panel         *ui.Box
	commandLayer  *commandStage
	layoutSel     *ui.Select
	layoutHelp    *ibtn
	detach        *btn
	findB         *ibtn
	copyB         *ibtn
	pasteB        *ibtn
	topB          *ibtn
	bottomB       *ibtn
	batchB        *ibtn
	composerT     *btn
	settingsT     *btn
	composer      *ui.Box
	composerFocus ui.Widget
	actions       *ui.Box
	actionBtns    map[string]*btn
	notices       *ui.Box
	find          *findBar
	settings      *settingsPanel
	custom        *customizer
	syntaxSamples *[2]string
	promptSlot    *ui.Box
	tabs          *ui.TabStrip
	stage         *stage
	console       *ui.Box
	status        *ui.Label
	focusLbl      *ui.Label
	sidebar       *sidebar
	divider       *sideDivider
	connectOpen   bool
	mac           *macroUI
	files         *sftpUI
	cform         *connectForm
	credHooked    bool
	// revisions are the engine's ownership revisions (terminalSessionRevision).
	revisions   map[string]uint64
	revMu       sync.Mutex
	pasteStarts map[string]*pasteStart
	cons        consoleBar
	serialUI    serialBar
	dv          detachState
	// pendingOpen runs at the first layout (a connection form asked for
	// before the page was shown); windowBusy is terminalWindowLaunchBusy.
	pendingOpen func()
	windowBusy  bool
}

func init() {
	// The main window's File Transfer page shows a session's files.
	OpenSFTPTool = app.OpenSFTPSession
	OpenFTPEntry = app.OpenFTPLibraryEntry
	app.Register("terminal", app.Page{
		Title:      "Terminal",
		FullBleed:  true,
		OwnHeading: true,
		Build:      func(s *app.Shell) ui.Widget { return NewWorkspace(s) },
	})
}

// NewWorkspace builds the Terminal page and starts its event feed.
func NewWorkspace(s *app.Shell) *Workspace {
	if s.Standalone() == "terminal" {
		// The standalone Terminal shows nothing from other tools
		// (standalone-apps.js): no File Transfer page, FTP rows or Text
		// Editor in this process.
		OpenSFTPTool, OpenFTPEntry, EditRemoteFile, PreferEditorConnection = nil, nil, nil, nil
		SendToEditor, EditorDocuments = nil, nil
	}
	w := &Workspace{shell: s, sessions: map[string]*session{}, actionBtns: map[string]*btn{}, paneMax: -1, connectPane: -1}
	w.app = appstate.Of(s.Engine, s.Post)
	workspaces[s] = w
	w.api = API{E: s.Engine, Rev: w.revision}
	// Bindings of kind "terminal" (SFTP drags, editor files) carry the
	// session's ownership revision.
	app.TerminalRevision = func(id string) uint64 { return w.revision(id) }
	w.Axis, w.Align, w.Gap = ui.AxisRow, ui.AlignStretch, 6
	w.Grow = 1
	if v := s.View(); v != nil && v.Kind == app.ViewTerminal {
		vi := *v
		w.dv.view = &vi
	}
	w.build()
	w.registerPeer()
	if s.Engine != nil {
		w.feed = NewFeed(s.Engine, s.Post)
		w.feed.OnBatch = w.apply
		w.feed.OnError = func(msg string) {
			w.feedErr = msg
			w.sync()
		}
		if w.detached() {
			// The feed starts once the transferred display is restored.
			s.BeforeClose = append(s.BeforeClose, w.beforeClose)
			w.applyViewMode()
			w.initDetached()
		} else {
			w.feed.Start()
			w.startViews()
		}
	}
	w.sync()
	w.mac.render()
	w.mac.refresh(false)
	if s.Engine != nil {
		w.creds().Refresh(nil)
	}
	return w
}

func (w *Workspace) Layout(x *ui.Ctx, r ui.Rect) {
	w.x = x
	if fn := w.pendingOpen; fn != nil {
		w.pendingOpen = nil
		defer fn()
	}
	w.Bounds = r
	if !w.divider.collapsed() {
		w.sidebar.FixedW = float64(w.divider.width())
	}
	w.Box.Layout(x, r)
}

func (w *Workspace) store() *appstate.Store { return w.app.State }

// localShell is status.localShellAvailable.
func (w *Workspace) localShell() bool {
	var ok bool
	if raw, has := w.app.Status["localShellAvailable"]; has {
		_ = json.Unmarshal(raw, &ok)
	}
	return ok
}

func (w *Workspace) build() {
	t := func(x *ui.Ctx) ui.Theme { return x.Theme }
	// Command bar.
	opts := []ui.Option{{Value: "single", Text: "Single pane"}, {Value: "columns", Text: "Two columns"}, {Value: "rows", Text: "Two rows"}, {Value: "three", Text: "Three panes"}, {Value: "grid", Text: "Four panes"}}
	w.layoutSel = ui.NewSelect(opts, w.layout().Kind, func(v string) { l := w.layout(); l.Kind = v; w.setLayout(l) })
	w.layoutSel.Small = true
	w.layoutSel.Label = "Terminal pane layout"
	layoutHelp := newIbtn("info", "Pane shortcuts", func() { w.paneHelp() })
	w.layoutHelp = layoutHelp
	w.detach = newBtn("Detach", "maximize", kindGhost, func() { w.moveWindow() })
	w.detach.Tooltip = "Detached workspaces are available in the Windows application."
	w.detach.Disabled = true
	w.topB = newIbtn("arrowUp", "Scroll to top", func() { w.withView(func(v *View) { v.ScrollToTop() }) })
	w.bottomB = newIbtn("arrowDown", "Scroll to bottom", func() { w.withView(func(v *View) { v.ScrollToBottom() }) })
	w.batchB = newIbtn("arrowUp", "Jump to latest command batch", func() { w.latestBatch() })
	w.findB = newIbtn("search", "Find in terminal (Ctrl+Shift+F). Press again to close.", func() { w.toggleFind(w.find.Hidden) })
	w.copyB = newIbtn("copy", "Copy selection", func() { w.copySelection() })
	w.pasteB = newIbtn("upload", "Paste into terminal", func() { w.pasteClipboard() })
	w.composerT = newBtn("Command bar", "terminal", kindGhost, w.toggleCommandBar)
	w.composerT.ID = "terminal-command-bar-toggle"
	w.composerT.Font, w.composerT.H = 11, 28
	w.composerT.Tooltip = "Show or hide the command bar (Ctrl+Shift+Space). Esc keeps your draft."
	w.settingsT = newBtn("Settings", "settings", kindGhost, func() {
		if w.single() {
			w.displaySettings()
			return
		}
		w.toggleSettings()
	})
	w.mac = newMacroUI(w)
	w.files = newSFTPUI(w)
	w.composer = w.mac.buildComposer()
	w.mac.buildPanel()
	quick := ui.HBox(5, w.findB, w.copyB, w.pasteB, w.mac.activity, w.settingsT)
	cmdbar := boxed(ui.AxisRow, 6, func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: t(x).Panel2, Border: t(x).Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false), Padding: ui.Insets{Top: 6, Right: 8, Bottom: 7, Left: 8}}
	}, ui.HBox(5, w.layoutSel, layoutHelp), w.detach, ui.Spacer(), quick)
	// A narrow window's Show navigation and Search come first
	// (.terminal-command-start>#mobileMenu); hidden in a wide window.
	if nav := w.shell.NavSlot(); nav != nil {
		cmdbar.Children = append([]ui.Widget{nav}, cmdbar.Children...)
	}
	w.layoutSel.FixedW = 145

	// Active session actions.
	w.actions = w.buildActions()

	w.find = newFindBar(w)
	w.notices = &ui.Box{Axis: ui.AxisColumn, Gap: 6, Align: ui.AlignStretch}
	w.notices.Style.Padding = ui.Sym(6, 8)
	w.notices.Hidden = true
	w.promptSlot = &ui.Box{Axis: ui.AxisColumn, Align: ui.AlignStretch}

	w.tabs = w.newTabs()
	w.stage = newStage(w)
	w.console = w.buildConsole()

	w.status = ui.Text("No terminal sessions", 10, ui.WeightNormal, ui.ToneMuted)
	w.focusLbl = ui.Text("Toolbar acts on pane 1", 10, ui.WeightBold, ui.ToneAccent)
	w.status.Shrink, w.focusLbl.Shrink = true, true
	statusbar := boxed(ui.AxisRow, 10, func(x *ui.Ctx) ui.Style {
		return ui.Style{Border: t(x).Line, BorderW: 1, BorderSides: ui.Sides(true, false, false, false), Padding: ui.Sym(4, 8)}
	}, w.status, ui.Spacer(), w.focusLbl, w.composerT)

	w.panel = &ui.Box{Node: ui.Node{Children: []ui.Widget{cmdbar, w.actions, w.find, w.notices, w.promptSlot, w.tabs, w.stage, w.console, statusbar}, Grow: 1, Shrink: true}, Axis: ui.AxisColumn, Align: ui.AlignStretch}
	w.panel.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: t(x).Panel, Border: t(x).Border, BorderW: 1, Radius: 12, Padding: ui.Uniform(1)}
	}
	w.commandLayer = newCommandStage(w.panel, statusbar, w.composer, w.mac)
	w.divider = newSideDivider(w)
	w.sidebar = newSidebar(w)
	w.Children = []ui.Widget{w.commandLayer, w.divider, w.sidebar}
}

// actionGroup uses the full flex line when its action buttons wrap, just
// like the Classic toolbar. Its heading then occupies the preceding line.
type actionGroup struct{ ui.Box }

func (g *actionGroup) Measure(x *ui.Ctx, av ui.Size) ui.Size {
	size := g.Box.Measure(x, av)
	natural := g.Box.Measure(x, ui.Size{W: math.Inf(1), H: av.H})
	if natural.W > av.W {
		size.W = av.W
	}
	return size
}

func (w *Workspace) buildActions() *ui.Box {
	t := func(x *ui.Ctx) ui.Theme { return x.Theme }
	add := func(id string, b *btn) *btn { w.actionBtns[id] = b; return b }
	disc := add("disconnect", actionBtn("Disconnect", "stop", kindDanger, func() { w.disconnect(w.current()) }))
	discMore := add("disconnect-more", actionBtn("", "chevron", kindDanger, func() { w.disconnectMenu() }))
	discMore.PadH, discMore.IconSize, discMore.Joined = 4, 13, true
	discMore.Label = "More disconnect actions"
	rec := add("reconnect", actionBtn("Reconnect", "refresh", kindGhost, func() { w.reconnect(w.current()) }))
	recMore := add("reconnect-more", actionBtn("", "chevron", kindGhost, func() { w.reconnectMenu() }))
	recMore.PadH, recMore.IconSize, recMore.Joined = 4, 13, true
	recMore.Label = "More reconnect actions"
	// Open SFTP shows the File Transfer page on this terminal; until that
	// page can, the button is the standalone Terminal's Browse SFTP.
	sftp := add("sftp", actionBtn("Browse SFTP", "folder", kindGhost, func() { w.openSFTP() }))
	sftp.Tooltip = "Browse SFTP files using this SSH connection"
	if OpenSFTPTool != nil {
		sftp.Text, sftp.Label, sftp.Tooltip = "Open SFTP", "Open SFTP", "Open the SFTP tool using this SSH connection"
	}
	ctrlc := add("ctrlc", actionBtn("Ctrl+C", "", kindGhost, func() { w.sendKey("\x03") }))
	ctrld := add("ctrld", actionBtn("Ctrl+D", "", kindGhost, func() { w.sendKey("\x04") }))
	ctrlz := add("ctrlz", actionBtn("Ctrl+Z", "", kindGhost, func() { w.sendKey("\x1a") }))
	clear := add("clear", actionBtn("Clear scrollback", "trash", kindGhost, func() { w.clearScrollback() }))
	export := add("export", actionBtn("Export transcript", "download", kindGhost, func() { w.exportTranscript() }))
	group := &actionGroup{Box: ui.Box{Node: ui.Node{Children: []ui.Widget{&split{a: disc, b: discMore}, &split{a: rec, b: recMore}, sftp, ctrlc, ctrld, ctrlz, clear, export}}, Axis: ui.AxisRow, Gap: 4, Wrap: true, Align: ui.AlignCenter}}
	pos := ui.NewSelect([]ui.Option{{Value: "top", Text: "Top"}, {Value: "bottom", Text: "Bottom"}}, w.store().String("terminalActiveActionsPosition", "top"), func(v string) {
		_ = w.store().Set("terminalActiveActionsPosition", v)
		w.placeActions()
	})
	pos.Small = true
	pos.Label = "Active session button position"
	pos.FixedW, pos.FixedH = 86, 27
	position := ui.HBox(6, ui.Text("Position", 10, ui.WeightNormal, ui.ToneMuted), pos)
	head := ui.Text("Active session", 10, ui.WeightSemibold, ui.ToneMuted)
	// .terminal-active-actions: one wrapping row (gap 4px 8px), Position
	// pushed to the end of its line (margin-left:auto).
	kids := append([]ui.Widget{head, group}, w.buildSerial()...)
	kids = append(kids, ui.Spacer(), position)
	body := &ui.Box{Node: ui.Node{Children: kids}, Axis: ui.AxisRow, Gap: 8, RowGap: 4, Wrap: true, Align: ui.AlignCenter}
	body.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: t(x).Panel2, Border: t(x).Line, BorderW: 1, BorderSides: ui.Sides(false, false, true, false), Padding: ui.Insets{Top: 4, Right: 8, Bottom: 5, Left: 8}}
	}
	return body
}

// placeActions moves the Active session bar above the tabs or below the stage.
func (w *Workspace) placeActions() {
	kids := w.panel.Children[:0:0]
	for _, c := range w.panel.Children {
		if c != ui.Widget(w.actions) {
			kids = append(kids, c)
		}
	}
	at := 1
	if w.store().String("terminalActiveActionsPosition", "top") == "bottom" {
		for i, c := range kids {
			if c == ui.Widget(w.console) {
				at = i
			}
		}
	}
	kids = append(kids[:at], append([]ui.Widget{w.actions}, kids[at:]...)...)
	w.panel.Children = kids
}

func (w *Workspace) buildConsole() *ui.Box {
	t := func(x *ui.Ctx) ui.Theme { return x.Theme }
	small := func(icon, label string, fn func()) *ibtn {
		b := newIbtn(icon, label, fn)
		b.Side, b.Glyph = 27, 18
		return b
	}
	c := &w.cons
	c.lastCmd = actionBtn("Last command", "", kindGhost, func() { w.chooseOutput("last-command") })
	c.lastCmd.Tooltip = "Use the latest typed command output"
	c.lastBatch = actionBtn("Last batch", "", kindGhost, func() { w.chooseOutput("last-paste") })
	c.lastBatch.Tooltip = "Use the output of the latest command batch: a paste, a macro or a Run commands list"
	c.start = small("outputStart", "Jump to selected output start", func() { w.jumpOutput("start") })
	c.end = small("outputEnd", "Jump to selected output end", func() { w.jumpOutput("end") })
	c.sel = actionBtn("Select output", "", kindGhost, func() { w.selectOutput() })
	c.sel.Tooltip = "Select the chosen command or batch output"
	c.copy = actionBtn("Copy output", "copy", kindGhost, func() { w.copyOutput() })
	c.copy.Tooltip = "Copy the chosen command or batch output"
	c.send = small("sendEditor", "Send to Text Editor: the chosen command or batch output, or the selected terminal text", func() { w.sendToEditor() })
	c.include = newCheck("Include commands", false, func(v bool) { w.setSessionPref(func(p *sessionPrefs) { p.include = boolp(v) }) })
	c.include.Tooltip = "Include recognized command echoes when selecting or copying"
	c.pager = newCheck("Auto pager", false, func(v bool) {
		w.setSessionPref(func(p *sessionPrefs) { p.autoPager = boolp(v) })
		w.schedulePager(w.current())
	})
	c.pager.Tooltip = "Automatically continue --More-- prompts for manually entered commands. Macros use their own automatic paging setting."
	c.pagerKey = ui.NewSelect([]ui.Option{{Value: "auto", Text: "Auto key"}, {Value: "space", Text: "Space"}, {Value: "enter", Text: "Enter"}}, "auto", func(v string) {
		w.setSessionPref(func(p *sessionPrefs) { p.pagerKey = v })
		w.schedulePager(w.current())
	})
	c.pagerKey.Small = true
	c.pagerKey.Label = "Pager key"
	c.pagerKey.Tooltip = "Pager advance key for this session"
	c.pagerKey.FixedW, c.pagerKey.FixedH = 96, 27
	c.follow = newCheck("Auto scroll", true, func(v bool) {
		if s := w.current(); s != nil {
			w.setFollow(s, v)
			w.sync()
		}
	})
	c.follow.Tooltip = "Follow new output in this session. Jumping to earlier output pauses this."
	c.review = newCheck("Review paste", true, func(v bool) { w.setSessionPref(func(p *sessionPrefs) { p.pasteReview = boolp(v) }) })
	c.review.Tooltip = "Review and edit multiline pastes before sending in this session"
	c.up = small("arrowUp", "Scroll to top", func() { w.scrollConsole(false) })
	c.down = small("arrowDown", "Scroll to bottom", func() { w.scrollConsole(true) })
	lastCmd, lastBatch, outStart, outEnd, selOut, copyOut, sendEd := c.lastCmd, c.lastBatch, c.start, c.end, c.sel, c.copy, c.send
	include, pager, pagerKey, follow, review, up, down := c.include, c.pager, c.pagerKey, c.follow, c.review, c.up, c.down
	sw := &ui.Box{Node: ui.Node{Children: []ui.Widget{lastCmd, lastBatch}}, Axis: ui.AxisRow}
	row1 := ui.HBox(4, sw, outStart, outEnd, selOut, copyOut, sendEd, include)
	// .terminal-scroll-actions: gap 2px, a line on its left, 4px padding, 2px margin.
	scroll := &ui.Box{Node: ui.Node{Children: []ui.Widget{up, down}}, Axis: ui.AxisRow, Gap: 2, Align: ui.AlignCenter}
	scroll.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Border: t(x).Line, BorderW: 1, BorderSides: ui.Sides(false, false, false, true), Padding: ui.Insets{Left: 4}}
	}
	bar := &consoleRow{out: row1, live: []ui.Widget{pager, pagerKey, follow, review}, scroll: scroll}
	b := &ui.Box{Node: ui.Node{Children: []ui.Widget{bar}}, Axis: ui.AxisColumn}
	b.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: t(x).Panel2, Border: t(x).Line, BorderW: 1, BorderSides: ui.Sides(true, false, false, false), Padding: ui.Sym(4, 8)}
	}
	return b
}

// split joins a button and its chevron (.terminal-disconnect-split).
type split struct {
	ui.Node
	a, b *btn
}

func (s *split) Measure(x *ui.Ctx, av ui.Size) ui.Size {
	s.Children = []ui.Widget{s.a, s.b}
	a, b := s.a.Measure(x, av), s.b.Measure(x, av)
	return ui.Size{W: a.W + b.W, H: a.H}
}
func (s *split) Layout(x *ui.Ctx, r ui.Rect) {
	s.Bounds = r
	a := s.a.Measure(x, ui.Size{W: r.W, H: r.H})
	s.a.Layout(x, ui.Rect{X: r.X, Y: r.Y, W: a.W, H: r.H})
	s.b.Layout(x, ui.Rect{X: r.X + a.W, Y: r.Y, W: r.W - a.W, H: r.H})
}
func (s *split) Paint(x *ui.Ctx, c ui.Canvas)  { ui.PaintChildren(x, c, &s.Node) }
func (s *split) Event(*ui.Ctx, *ui.Event) bool { return false }

// ---- sessions ----

func (w *Workspace) current() *session { return w.sessions[w.active] }

func (w *Workspace) withView(fn func(v *View)) {
	if s := w.current(); s != nil && s.view != nil {
		fn(s.view)
	}
}

// apply is processTerminalBatch.
func (w *Workspace) apply(b *Batch) {
	w.feedErr = ""
	outputSeen := false
	defer func() {
		if outputSeen {
			w.syncConsole()
		}
	}()
	w.receiveViewState(b.View)
	for _, info := range b.Sessions {
		if w.wanted(info.ID) {
			w.upsert(info)
		}
	}
	for _, ev := range b.Events {
		if ev.Seq <= w.dv.feedAfter && !b.Reset {
			continue
		}
		s := w.sessions[ev.SessionID]
		if ev.Type == "status" && ev.Session != nil && ev.Session.State == "removed" {
			w.drop(ev.SessionID)
			continue
		}
		if s == nil {
			continue
		}
		if ev.Type == "output" && len(ev.Data) > 0 {
			if !w.shown(s) || s.restoring || s.awaiting || ev.Seq <= s.lastSeq {
				continue
			}
			s.lastSeq = ev.Seq
			s.outRev++
			s.view.Write(w.x, ev.Data)
			s.out.observe(ev.Data)
			w.schedulePager(s)
			w.observeDisplayPrompt(s)
			outputSeen = true
		}
	}
	if b.Next > 0 {
		w.dv.feedAfter = b.Next
	}
	if b.Reset {
		live := map[string]bool{}
		for _, info := range b.Sessions {
			live[info.ID] = true
		}
		for id, s := range w.sessions {
			if !live[id] && (s.info.State == "connected" || s.info.State == "connecting" || s.info.State == "awaiting_input") {
				s.info.State, s.info.Prompt, s.info.Error = "closed", nil, "The local terminal engine restarted."
			}
		}
	}
	w.sync()
	if w.mac != nil {
		w.mac.reconcileLiveTab()
	}
}

// upsert is upsertTerminalSession.
func (w *Workspace) upsert(info SessionInfo) *session {
	if info.ID == "" || info.State == "removed" {
		return nil
	}
	s := w.sessions[info.ID]
	if s == nil {
		raw, _ := json.Marshal(info)
		s = &session{info: info, cfg: SafeConfig(raw), answered: map[string]bool{}, out: newOutState()}
		s.promptDisplayName = w.rememberedDisplay(info)
		s.view = NewView(w.look(), w.termOptions())
		// The feed can include output before the first layout. Read absolute
		// cursor addresses using the size the device was actually given.
		if info.Cols >= 2 && info.Rows >= 2 {
			s.view.ResizeEmulator(clamp(info.Cols, 2, 500), clamp(info.Rows, 2, 300))
			s.lastSize = [2]int{info.Cols, info.Rows}
		}
		s.view.SetColoring(w.coloring(info.Type, s.view.Look()))
		s.input = NewInput(w.shell.Engine, w.shell.Post, info.ID)
		s.input.Rev = w.revision
		s.input.OnChange = func() { w.sync() }
		id := info.ID
		s.view.OnInput = func(data, origin string) {
			if cur := w.sessions[id]; cur != nil {
				w.send(cur, data, origin)
			}
		}
		s.view.OnResize = func(cols, rows int) { w.resized(id, cols, rows) }
		s.view.OnKey = func(x *ui.Ctx, e *ui.Event) bool { return w.shortcut(x, e) }
		s.view.OnContext = func(x *ui.Ctx, at ui.Point, shift bool) { w.rightClick(x, at, shift) }
		s.view.CopyOnClick = w.interaction().CopyOnClick
		s.view.OnCopyValue = func(text, label string) { w.copyConsoleValue(s.view, text, label) }
		s.view.OnSelect = func(text string) {
			w.syncConsole()
			if w.interaction().CopyOnSelect {
				w.copyConsoleValue(s.view, text, "Selection")
			}
		}
		s.view.OnZoom = func(step int) { w.zoom(step) }
		s.view.OnFocus = func() {
			for i := 0; i < w.paneCount(); i++ {
				if w.panes[i] == id && (w.paneFocus != i || w.active != id) {
					w.paneFocus, w.active = i, id
					w.sync()
				}
			}
		}
		w.sessions[info.ID] = s
		w.order = append(w.order, info.ID)
		if !w.connectOpen {
			for i := 0; i < w.paneCount(); i++ {
				if w.panes[i] == "" {
					w.panes[i] = info.ID
					if w.active == "" {
						w.paneFocus, w.active = i, info.ID
					}
					break
				}
			}
		}
	} else {
		prev := s.info
		if prev.State == "connected" && info.State != "connected" {
			if w.mac != nil {
				w.mac.stopLiveTabCleanup(s, "")
			}
			s.liveTabGen, s.liveTabAfter, s.liveTabPrompt = 0, 0, ""
			s.liveTabLocal, s.liveTabManual, s.liveTabClearing = false, false, false
		}
		if info.NameRevision < prev.NameRevision {
			info.Label, info.ManualName, info.NameExplicit, info.LabelSource, info.NameRevision = prev.Label, prev.ManualName, prev.NameExplicit, prev.LabelSource, prev.NameRevision
		}
		s.info = info
		if !terminalEnded(info.State) {
			s.showEndedOutput = false
		}
	}
	if info.Type == "ssh" {
		s.cfg.SSHCompatibility = map[bool]string{true: "strict", false: "auto"}[info.SSHCompatibility == "strict"]
		s.cfg.SSHAutoContinueNotices = info.SSHAutoContinueNotices
	}
	if s.info.Prompt != nil && s.answered[s.info.Prompt.ID] {
		s.info.Prompt = nil
		if s.info.State == "awaiting_input" {
			s.info.State = "connecting"
		}
	}
	s.view.InputEnabled = s.info.State == "connected" && s.input.Err == nil && s.input.Queued() < 262144
	w.notifyStartup(s)
	return s
}

// notifyStartup runs a saved session's startup macros once it is connected
// (notifyTerminalMacroConnected).
func (w *Workspace) notifyStartup(s *session) {
	if s != nil && s.startup != 0 && s.info.State == "connected" && w.mac != nil {
		re := s.startup == 2
		s.startup = 0
		w.mac.onConnected(s, re)
	}
}

func (w *Workspace) drop(id string) {
	if s := w.sessions[id]; s != nil && s.cancelDisplayProbe != nil {
		s.cancelDisplayProbe()
	}
	delete(w.sessions, id)
	if w.files != nil {
		w.files.forget(id)
	}
	for i, v := range w.order {
		if v == id {
			w.order = append(w.order[:i], w.order[i+1:]...)
			break
		}
	}
	for i := range w.panes {
		if w.panes[i] == id {
			w.panes[i] = ""
		}
	}
	if w.active == id {
		w.active = ""
		if len(w.order) > 0 {
			w.showInPane(w.order[len(w.order)-1])
		} else if len(w.chooserTabs) > 0 {
			w.showInPane(w.chooserTabs[len(w.chooserTabs)-1])
		}
	}
}

// openSFTP is the Active session bar's Open SFTP (the File Transfer page on
// this terminal) or Browse SFTP (the sidebar's SFTP tab).
func (w *Workspace) openSFTP() {
	s := w.current()
	if !sftpEligible(s) {
		return
	}
	if OpenSFTPTool != nil {
		OpenSFTPTool(w.shell, s.info.ID)
		return
	}
	if w.files.offered() {
		w.sidebar.show("files")
		return
	}
	w.files.checkSFTP()
}

// send is enqueueTerminalInput.
func (w *Workspace) send(s *session, data, origin string) {
	if s == nil || s.info.State != "connected" || data == "" || s.busy || !w.canMutate(s) {
		return
	}
	if s.info.Type == "serial" && data == "\r" {
		switch s.cfg.LineEnding {
		case "lf":
			data = "\n"
		case "cr":
		default:
			data = "\r\n"
		}
	}
	if w.mac != nil {
		w.mac.onInput(s, data, origin)
	}
	w.noteInput(s, data, origin)
	if err := s.input.Send([]byte(data), origin); err != nil {
		w.toast(err.Error())
		return
	}
	if w.mac != nil && (origin == "user" || origin == "paste") {
		w.mac.noteLiveTabManual(s)
	}
	if s.info.Type == "serial" && s.cfg.LocalEcho {
		s.view.Write(w.x, []byte(data))
	}
	if origin == "user" || origin == "paste" {
		w.followInput(s, data)
	}
}

func (w *Workspace) sendKey(seq string) {
	if s := w.current(); s != nil {
		w.send(s, seq, "user")
	}
}

func (w *Workspace) resized(id string, cols, rows int) {
	s := w.sessions[id]
	if s == nil {
		return
	}
	if s.info.Type == "serial" {
		switch s.cfg.SerialWidth {
		case "80":
			cols = 80
		case "132":
			cols = 132
		}
	}
	cols, rows = clamp(cols, 2, 500), clamp(rows, 2, 300)
	s.resizeSeq++
	seq := s.resizeSeq
	if s.resize != nil {
		s.resize.Stop()
		s.resize = nil
	}
	s.view.ResizeEmulator(cols, rows)
	if s.info.State != "connected" || s.lastSize == [2]int{cols, rows} || !w.canMutate(s) {
		return
	}
	s.resize = time.AfterFunc(150*time.Millisecond, func() {
		w.shell.Post(func() {
			if w.sessions[id] != s || s.resizeSeq != seq || s.info.State != "connected" || !w.canMutate(s) || s.busy || s.lastSize == [2]int{cols, rows} || w.api.E == nil {
				return
			}
			s.lastSize = [2]int{cols, rows}
			// Keep the ownership revision from dispatch time. Work already
			// queued before reconnect cannot acquire the new transport's revision.
			api := w.api
			owned := api.owned(context.Background(), id)
			api.Rev = nil
			app.Go(w.shell, func() (struct{}, error) {
				ctx, cancel := context.WithTimeout(owned, 10*time.Second)
				defer cancel()
				return struct{}{}, api.Resize(ctx, id, cols, rows)
			}, func(struct{}, error) {})
		})
	})
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func (w *Workspace) disconnect(s *session) {
	if s == nil || !live(s.info.State) {
		return
	}
	id := s.info.ID
	app.Go(w.shell, func() (struct{}, error) {
		return struct{}{}, w.api.Disconnect(context.Background(), id)
	}, func(_ struct{}, err error) {
		if err != nil {
			w.toast("Disconnect failed: " + err.Error())
		}
	})
}

func terminalEnded(state string) bool { return state == "closed" || state == "error" }

func (w *Workspace) canReconnect(s *session) bool {
	return s != nil && terminalEnded(s.info.State) && !s.reconnectBusy && !s.busy && w.canMutate(s)
}

func (w *Workspace) reconnect(s *session) {
	if !w.canReconnect(s) {
		return
	}
	id := s.info.ID
	s.input.Drop()
	s.resizeSeq++
	if s.resize != nil {
		s.resize.Stop()
		s.resize = nil
	}
	cols, rows := s.view.Emu.Size()
	for i := 0; i < w.paneCount(); i++ {
		if w.panes[i] == id {
			if size, ok := w.prospectivePaneSize(i, s.cfg, s); ok {
				cols, rows = size[0], size[1]
			}
			break
		}
	}
	if s.info.Type == "serial" && s.cfg.SerialWidth != "fit" {
		cols = 80
		if s.cfg.SerialWidth == "132" {
			cols = 132
		}
	}
	s.view.ResizeEmulator(cols, rows)
	s.reconnectBusy, s.showEndedOutput = true, false
	w.sync()
	app.Go(w.shell, func() (SessionInfo, error) {
		return w.api.Reconnect(context.Background(), id, [2]int{cols, rows})
	}, func(info SessionInfo, err error) {
		s.reconnectBusy = false
		if w.sessions[id] != s {
			return
		}
		if err != nil {
			w.sync()
			w.toast("Reconnect failed: " + err.Error())
			return
		}
		if s := w.upsert(info); s != nil {
			s.lastSize = [2]int{info.Cols, info.Rows}
			s.startup = 2
			w.notifyStartup(s)
		}
		w.sync()
	})
}

// closeTab is closeTerminal: disconnect a live session, then remove it.
func (w *Workspace) closeTab(id string) {
	s := w.sessions[id]
	if s == nil {
		return
	}
	w.drop(id)
	w.sync()
	app.Go(w.shell, func() (struct{}, error) {
		ctx := context.Background()
		if live(s.info.State) {
			_ = w.api.Disconnect(ctx, id)
		}
		return struct{}{}, w.api.Remove(ctx, id)
	}, func(_ struct{}, err error) {
		if err != nil {
			w.toast("The terminal could not be closed: " + err.Error())
		}
	})
}

func live(state string) bool {
	return state == "connected" || state == "connecting" || state == "awaiting_input"
}

func (w *Workspace) disconnectMenu() {
	if w.x == nil {
		return
	}
	b := w.actionBtns["disconnect-more"]
	ui.OpenMenu(w.x, b.Bounds, []ui.MenuItem{
		{Text: "Disconnect all", Icon: "power", Action: func() {
			for _, s := range w.sessions {
				w.disconnect(s)
			}
		}},
		{Text: "Close all tabs", Icon: "close", Action: func() {
			for _, id := range append([]string(nil), w.order...) {
				w.closeTab(id)
			}
		}},
	}, 180)
}

func (w *Workspace) reconnectMenu() {
	if w.x == nil {
		return
	}
	b := w.actionBtns["reconnect-more"]
	ui.OpenMenu(w.x, b.Bounds, []ui.MenuItem{
		{Text: "Reconnect all", Icon: "refresh", Action: func() {
			for _, s := range w.sessions {
				w.reconnect(s)
			}
		}},
	}, 180)
}

// ---- clipboard and keys ----

func (w *Workspace) copySelection() {
	s := w.current()
	if s == nil || w.x == nil || w.x.Host == nil {
		return
	}
	w.copyConsoleValue(s.view, s.view.SelectionText(), "Selection")
}

func (w *Workspace) pasteClipboard() {
	s := w.current()
	if s == nil || w.x == nil || w.x.Host == nil {
		return
	}
	text, ok := w.x.Host.ClipboardText()
	if !ok || text == "" {
		return
	}
	w.paste(s, text)
}

// paste is NetworkToolkitTerminalInteraction.paste: line breaks become CR,
// bracketed paste wraps the text when the program asked for it, and a
// multiline paste is reviewed first when Review paste is on.
func (w *Workspace) paste(s *session, text string) {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\r"), "\n", "\r")
	inter := w.interaction()
	if w.prefs(s).pasteReview && strings.Contains(text, "\r") || len(pasteWarnings(text, inter.PasteWarnings)) > 0 {
		w.reviewPaste(s, text)
		return
	}
	w.sendPaste(s, text, true)
}

func (w *Workspace) sendPaste(s *session, text string, own bool) {
	if own && w.interaction().PasteAddEnter && strings.Contains(text, "\r") && !strings.HasSuffix(text, "\r") {
		text += "\r"
	}
	if s.view.Emu.BracketedPaste && w.behavior().BracketedPaste {
		text = "\x1b[200~" + strings.ReplaceAll(text, "\x1b", "") + "\x1b[201~"
	}
	w.send(s, text, "paste")
	s.view.ScrollToBottom()
}

// UnfocusedShortcut handles disconnected-session keys when no control owns keyboard input.
func (w *Workspace) UnfocusedShortcut(_ *ui.Ctx, e *ui.Event) bool {
	return w.endedSessionShortcut(w.current(), e)
}

func (w *Workspace) endedSessionShortcut(s *session, e *ui.Event) bool {
	if e.Kind != ui.KeyDown || e.Mods&^ui.ModShift != 0 ||
		!w.behavior().ReconnectKeys || !w.canReconnect(s) {
		return false
	}
	switch e.Key {
	case ui.Key('R'):
		w.reconnect(s)
		return true
	case ui.Key('S'):
		if w.x == nil || w.sidebar == nil {
			return false
		}
		if w.x.UI != nil {
			for _, overlay := range w.x.UI.Overlays() {
				if overlay.Modal {
					return false
				}
			}
		}
		name := manualDisplayName(s.info.ManualName, &s.info.NameExplicit, s.info.LabelSource, s.info)
		p := profile{Name: name, Explicit: name != "", Config: s.cfg}
		if s.info.ProfileID != "" {
			for _, saved := range w.profiles() {
				if saved.ID == s.info.ProfileID {
					p.Name, p.Explicit = saved.Name, saved.Explicit
					break
				}
			}
		}
		// Use the ordinary review dialog: opening or cancelling it must not
		// save a profile, reconnect, or send input to the closed transport.
		(&libRow{s: w.sidebar, p: p}).nameDialog("save")
		return true
	}
	return false
}

// shortcut handles the page's terminal keys before the console.
func (w *Workspace) shortcut(x *ui.Ctx, e *ui.Event) bool {
	if e.Kind != ui.KeyDown {
		return false
	}
	s := w.current()
	inter := w.interaction()
	if s != nil && x.Focused(s.view) && w.endedSessionShortcut(s, e) {
		return true
	}
	if w.mac != nil && w.mac.shortcut(e) {
		return true
	}
	switch {
	case s != nil && x.Focused(s.view) && !e.Ctrl() && !e.Alt() && (e.Key == ui.Key(0x5D) || e.Shift() && e.Key == ui.KeyF10):
		w.showConsoleMenu(x, s, ui.Point{X: s.view.inner.X + 16, Y: s.view.inner.Y + 16}, true)
		return true
	case e.Ctrl() && e.Shift() && e.Key == 0x46: // F
		w.toggleFind(w.find.Hidden)
		return true
	case e.Ctrl() && e.Shift() && e.Key == ui.KeyC:
		w.copySelection()
		return true
	case e.Ctrl() && e.Shift() && e.Key == ui.KeyV, e.Ctrl() && !e.Shift() && !e.Alt() && e.Key == ui.KeyV, e.Shift() && e.Key == ui.KeyInsert:
		w.pasteClipboard()
		return true
	case e.Ctrl() && !e.Shift() && !e.Alt() && e.Key == ui.KeyC && inter.CtrlC == "copy-selection" && s != nil && s.view.HasSelection():
		w.copySelection()
		s.view.ClearSelection()
		return true
	case e.Ctrl() && (e.Key == 0xBB || e.Key == 0x6B):
		w.zoom(1)
		return true
	case e.Ctrl() && (e.Key == 0xBD || e.Key == 0x6D):
		w.zoom(-1)
		return true
	case e.Ctrl() && (e.Key == 0x30 || e.Key == 0x60):
		w.setFontSize(13)
		return true
	}
	return false
}

func (w *Workspace) rightClick(x *ui.Ctx, at ui.Point, shift bool) {
	mode := w.interaction().RightClick
	if shift {
		if mode == "paste" {
			mode = "menu"
		} else {
			mode = "paste"
		}
	}
	s := w.current()
	if s == nil {
		return
	}
	if mode == "paste" {
		if s.view.HasSelection() && w.interaction().CopyOnClick {
			w.copySelection()
			s.view.ClearSelection()
			return
		}
		w.pasteClipboard()
		return
	}
	w.showConsoleMenu(x, s, at, false)
}

func (w *Workspace) copyConsoleValue(view *View, text, label string) {
	if text == "" || w.x == nil || w.x.Host == nil {
		return
	}
	if w.x.Host.SetClipboardText(text) {
		view.showCopyFeedback(w.x, label)
	} else {
		w.toast("Copy is unavailable. Select the text and use Ctrl+Shift+C.")
	}
}

func (w *Workspace) zoom(step int) {
	w.setFontSize(w.store().Int("terminalFontSize", 13) + step)
}

func (w *Workspace) setFontSize(n int) {
	n = clamp(n, 8, 36)
	_ = w.store().Set("terminalFontSize", n)
	w.restyle()
}

func (w *Workspace) restyle() {
	SetWordSeparators(w.behavior().WordSeparators)
	l := w.look()
	for _, s := range w.sessions {
		s.view.SetLook(l)
		s.view.Emu.SetOptions(w.termOptions())
		s.view.SetColoring(w.coloring(s.info.Type, l))
	}
}

func (w *Workspace) toast(msg string) { w.shell.Toast(msg, "error") }

func (w *Workspace) paneHelp() {
	if w.x == nil {
		return
	}
	body := ui.VBox(8,
		ui.Text("Click a pane to make the toolbar act on it.", 12, ui.WeightNormal, ui.ToneText),
		ui.Text("Ctrl+Shift+F finds text in the active pane. Ctrl+Shift+C copies and Ctrl+V pastes.", 12, ui.WeightNormal, ui.ToneMuted),
		ui.Text("Ctrl+mouse wheel changes the font size.", 12, ui.WeightNormal, ui.ToneMuted),
	)
	var d *ui.Dialog
	d = ui.NewDialog("Pane shortcuts", body, ui.NewButton("Close", "", ui.BtnPrimary, func() { d.Close() }))
	d.Show(w.x)
}

// ---- chrome ----

// sync is renderTerminalChrome.
func (w *Workspace) sync() {
	w.normalizePanes()
	// The console bar's switches follow the active session (disabled
	// without one, as the page's).
	w.syncConsole()
	w.focusLbl.Text = "Toolbar acts on pane " + strconv.Itoa(w.paneFocus+1)
	w.layoutSel.Value = w.layout().Kind
	s := w.current()
	has := s != nil
	for _, b := range []*ibtn{w.topB, w.bottomB, w.batchB, w.findB, w.copyB} {
		b.Disabled = !has
	}
	w.pasteB.Disabled = !has || s.info.State != "connected"
	if !has && !w.find.Hidden {
		w.find.Hidden, w.findB.Selected = true, false
	}
	mut := has && w.canMutate(s) && !s.busy
	liveNow := mut && live(s.info.State) && s.info.State != "disconnecting"
	if has && !mut {
		w.pasteB.Disabled = true
	}
	for id, b := range w.actionBtns {
		switch id {
		case "disconnect", "disconnect-more", "ctrlc", "ctrld", "ctrlz":
			b.Disabled = !liveNow
		case "reconnect", "reconnect-more":
			b.Disabled = !w.canReconnect(s)
		case "sftp":
			b.Disabled = !has || !sftpEligible(s) || w.files != nil && w.files.refused()
		default:
			b.Disabled = !has
		}
	}
	var parts []string
	if has {
		c, r := s.view.Emu.Size()
		ep := ""
		if s.info.Host != "" {
			ep = s.info.Host + ":" + strconv.Itoa(s.info.Port)
		} else {
			ep = s.info.SerialPort
		}
		admin := ""
		if s.info.Elevated {
			admin = "Administrator (verified process token)"
		}
		parts = []string{StatusLabel(s.info.State), admin, s.info.WorkingDirectory, ProtocolLabel(s.info.Type), ep,
			strconv.Itoa(c) + " cols × " + strconv.Itoa(r) + " rows", groupDigits(s.info.BytesReceived) + " bytes received"}
	} else {
		parts = []string{"Pane " + strconv.Itoa(w.paneFocus+1), "Ready to connect"}
	}
	var keep []string
	for _, p := range parts {
		if p != "" {
			keep = append(keep, p)
		}
	}
	w.status.Text = strings.Join(keep, " · ")
	w.status.Tooltip = w.status.Text
	w.notices.Children = w.sessionNotices(s)
	w.notices.Hidden = len(w.notices.Children) == 0
	w.syncPrompt()
	w.syncConsole()
	w.syncSerial()
	w.syncDetach()
	w.sidebar.sync()
	if w.mac != nil {
		w.mac.refreshLiveTabControls()
	}
}

func (w *Workspace) sessionNotices(s *session) []ui.Widget {
	has := s != nil
	var notes []ui.Widget
	if w.feedErr != "" {
		notes = append(notes, ui.Notice("alert", w.feedErr, ui.ToneWarn))
	}
	if msg := w.viewNotice(s); msg != "" {
		notes = append(notes, ui.Notice("info", msg, ui.ToneAccent))
	}
	if has && s.input.Err != nil {
		msg := s.input.Err.Error() + " " + groupDigits(uint64(s.input.Queued())) + " bytes are still queued locally."
		if s.info.State == "connected" {
			msg += " Use Retry queued input."
		} else {
			msg += " Queued input remains in this tab and is not replayed on reconnect."
		}
		notes = append(notes, ui.Notice("alert", msg, ui.ToneWarn))
	}
	if has && s.serial != nil && s.serial.err != "" {
		notes = append(notes, ui.Notice("alert", s.serial.err, ui.ToneWarn))
	}
	if has && s.info.State == "error" && s.info.Error != "" {
		notes = append(notes, ui.Notice("alert", s.info.Error, ui.ToneBad))
	}
	return notes
}

func groupDigits(n uint64) string {
	s := strconv.FormatUint(n, 10)
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// ---- settings read from the shared store ----

// Interaction is terminalInteraction (terminal-interaction.js safePreferences).
type Interaction struct {
	CopyOnSelect         bool   `json:"copyOnSelect"`
	CopyOnClick          bool   `json:"copyOnClick"`
	PasteReview          bool   `json:"pasteReview"`
	PasteIncludeCommands bool   `json:"pasteIncludeCommands"`
	PasteAddEnter        bool   `json:"pasteAddEnter"`
	AutoPager            bool   `json:"autoPager"`
	PagerKey             string `json:"pagerKey"`
	RightClick           string `json:"rightClick"`
	CtrlC                string `json:"ctrlC"`
	// PasteWarnings holds each warning switch (absent = on).
	PasteWarnings map[string]bool `json:"pasteWarnings"`
}

func (w *Workspace) interaction() Interaction {
	p := Interaction{CopyOnSelect: true, CopyOnClick: true, PasteReview: true, AutoPager: true, PagerKey: "auto", RightClick: "paste", CtrlC: "copy-selection"}
	raw := map[string]json.RawMessage{}
	if w.store().Get("terminalInteraction", &raw) {
		b := func(k string, dst *bool) {
			var v bool
			if json.Unmarshal(raw[k], &v) == nil && raw[k] != nil {
				*dst = v
			}
		}
		b("copyOnSelect", &p.CopyOnSelect)
		b("copyOnClick", &p.CopyOnClick)
		b("pasteReview", &p.PasteReview)
		b("pasteIncludeCommands", &p.PasteIncludeCommands)
		b("pasteAddEnter", &p.PasteAddEnter)
		b("autoPager", &p.AutoPager)
		var s string
		if json.Unmarshal(raw["pagerKey"], &s) == nil && oneOf(s, "auto", "space", "enter") {
			p.PagerKey = s
		}
		if json.Unmarshal(raw["rightClick"], &s) == nil && oneOf(s, "paste", "menu") {
			p.RightClick = s
		}
		if json.Unmarshal(raw["ctrlC"], &s) == nil && oneOf(s, "copy-selection", "send") {
			p.CtrlC = s
		}
		var warn map[string]json.RawMessage
		_ = json.Unmarshal(raw["pasteWarnings"], &warn)
		p.PasteWarnings = map[string]bool{}
		for _, k := range warningKinds {
			p.PasteWarnings[k] = string(warn[k]) != "false"
		}
	}
	if p.PasteWarnings == nil {
		p.PasteWarnings = map[string]bool{}
		for _, k := range warningKinds {
			p.PasteWarnings[k] = true
		}
	}
	return p
}

// setInteraction changes one member and keeps the others the page saved.
func (w *Workspace) setInteraction(fn func(p *Interaction)) {
	p := w.interaction()
	fn(&p)
	raw := map[string]any{}
	w.store().Get("terminalInteraction", &raw)
	b, _ := json.Marshal(p)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	for k, v := range m {
		raw[k] = v
	}
	_ = w.store().Set("terminalInteraction", raw)
	for _, s := range w.sessions {
		s.view.CopyOnClick = p.CopyOnClick
	}
	if w.x != nil {
		w.x.Invalidate()
	}
}

// Behavior is terminalBehavior.
type Behavior struct {
	Scrollback     int    `json:"scrollback"`
	Scrollbar      bool   `json:"scrollbar"`
	Bell           string `json:"bell"`
	BracketedPaste bool   `json:"bracketedPaste"`
	WordSeparators string `json:"wordSeparators"`
	LfImpliesCr    bool   `json:"lfImpliesCr"`
	CrImpliesLf    bool   `json:"crImpliesLf"`
	ReconnectKeys  bool   `json:"reconnectKeys"`
}

func (w *Workspace) behavior() Behavior {
	b := Behavior{Scrollback: 10000, Scrollbar: true, Bell: "none", BracketedPaste: true, ReconnectKeys: true}
	raw := map[string]json.RawMessage{}
	if w.store().Get("terminalBehavior", &raw) {
		var n float64
		if json.Unmarshal(raw["scrollback"], &n) == nil && n >= 500 && n <= 10000 {
			b.Scrollback = int(n)
		}
		var v bool
		if json.Unmarshal(raw["scrollbar"], &v) == nil && raw["scrollbar"] != nil {
			b.Scrollbar = v
		}
		if json.Unmarshal(raw["bracketedPaste"], &v) == nil && raw["bracketedPaste"] != nil {
			b.BracketedPaste = v
		}
		if json.Unmarshal(raw["reconnectKeys"], &v) == nil && raw["reconnectKeys"] != nil && string(raw["reconnectKeys"]) != "null" {
			b.ReconnectKeys = v
		}
		_ = json.Unmarshal(raw["lfImpliesCr"], &b.LfImpliesCr)
		_ = json.Unmarshal(raw["crImpliesLf"], &b.CrImpliesLf)
		var s string
		if json.Unmarshal(raw["bell"], &s) == nil && oneOf(s, "none", "visual", "sound") {
			b.Bell = s
		}
		if json.Unmarshal(raw["wordSeparators"], &s) == nil {
			b.WordSeparators = s
		}
	}
	return b
}

func (w *Workspace) termOptions() term.Options {
	b := w.behavior()
	return term.Options{Scrollback: b.Scrollback, ConvertEol: b.LfImpliesCr, CrImpliesLf: b.CrImpliesLf}
}

// look is the console's appearance from terminalAppearance and the app theme.
func (w *Workspace) look() Look {
	theme := "dark"
	if w.x != nil {
		theme = w.x.Theme.Name
	}
	l := DefaultLook(theme)
	l.FontSize = float64(clamp(w.store().Int("terminalFontSize", 13), 8, 36))
	l.Scrollbar = w.behavior().Scrollbar
	raw := map[string]json.RawMessage{}
	if w.store().Get("terminalAppearance", &raw) {
		var s string
		if json.Unmarshal(raw["fontFamily"], &s) == nil && s != "" {
			l.FontFamily = s
		}
		if json.Unmarshal(raw["fontWeight"], &s) == nil {
			l.Bold = s == "bold"
		}
		var f float64
		if json.Unmarshal(raw["lineHeight"], &f) == nil && f >= 1 && f <= 2 {
			l.LineHeight = f
		}
		if json.Unmarshal(raw["cursor"], &s) == nil && s != "" {
			l.Cursor = s
		}
		var v bool
		if json.Unmarshal(raw["boldBright"], &v) == nil && raw["boldBright"] != nil {
			l.BoldBright = v
		}
		if json.Unmarshal(raw["scheme"], &s) == nil && s == "custom" {
			var custom map[string]string
			_ = json.Unmarshal(raw["colors"], &custom)
			set := func(dst *string, key string, alpha bool) {
				v := custom[key]
				if len(v) == 7 || alpha && len(v) == 9 {
					if _, err := ui.ParseHex(v); err == nil && strings.HasPrefix(v, "#") {
						*dst = strings.ToLower(v)
					}
				}
			}
			set(&l.Palette.Background, "background", false)
			set(&l.Palette.Foreground, "foreground", false)
			set(&l.Palette.Cursor, "cursor", false)
			set(&l.Palette.Selection, "selectionBackground", true)
			for i, n := range slotNames {
				set(&l.Palette.ANSI[i], n, false)
			}
		} else if json.Unmarshal(raw["scheme"], &s) == nil && s != "" && s != "app" {
			for _, p := range Presets {
				if p.Key == s {
					l.Palette = p.Colors
				}
			}
		}
	}
	return l
}

// noteOwners keeps each session's ownership revision from the feed's view
// state, as the page's terminalSessionRevision reads it.
func (w *Workspace) noteOwners(raw json.RawMessage) {
	if len(raw) == 0 {
		return
	}
	var v struct {
		Owners map[string]struct {
			Revision uint64 `json:"revision"`
		} `json:"owners"`
	}
	if json.Unmarshal(raw, &v) != nil {
		return
	}
	next := map[string]uint64{}
	for id, o := range v.Owners {
		next[id] = o.Revision
	}
	w.revMu.Lock()
	w.revisions = next
	w.revMu.Unlock()
}

// revision is terminalSessionRevision(id): 0 until a session has moved. It
// is read by requests running off the window thread too.
func (w *Workspace) revision(id string) uint64 {
	w.revMu.Lock()
	defer w.revMu.Unlock()
	return w.revisions[id]
}
