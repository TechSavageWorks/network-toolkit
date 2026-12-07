package terminal

import (
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/appstate"
	"networktoolkit/internal/nativeui/nativeuitest"
)

func TestClassicMenuTableMatchesBrowserSource(t *testing.T) {
	src, err := os.ReadFile("../../../web/assets/terminal-interaction.js")
	if err != nil {
		t.Fatal(err)
	}
	_, body, ok := strings.Cut(string(src), "const MENU_ITEMS = [")
	body, _, found := strings.Cut(body, "const DEFAULT_MENU = [")
	if !ok || !found {
		t.Fatal("Classic menu table was moved")
	}
	rows := regexp.MustCompile(`\{id:'([^']+)',label:'([^']+)',icon:'([^']+)',(?:key:'([^']+)',)?group:'([^']+)'\}`).FindAllStringSubmatch(body, -1)
	if len(rows) != len(terminalMenuEntries) {
		t.Fatalf("Classic has %d rows, Native has %d", len(rows), len(terminalMenuEntries))
	}
	for i, fields := range rows {
		want := terminalMenuEntry{fields[1], fields[2], fields[3], fields[4], fields[5]}
		if terminalMenuEntries[i] != want {
			t.Fatalf("row %d: got %+v, want %+v", i, terminalMenuEntries[i], want)
		}
	}
	if !strings.Contains(string(src), "const DEFAULT_MENU = ['"+strings.Join(defaultTerminalMenu, "','")+"'];") {
		t.Fatal("default Native menu different from Classic")
	}
}

func TestClassicMenuChoicesPreserveExplicitlyHiddenItems(t *testing.T) {
	raw := func(s string) map[string]json.RawMessage {
		var v map[string]json.RawMessage
		if err := json.Unmarshal([]byte(s), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if got := terminalMenuChoices(nil); !slices.Equal(got, defaultTerminalMenu) {
		t.Fatal("missing settings must use Classic's defaults")
	}
	if got := terminalMenuChoices(raw(`{"menuItems":["copy"],"menuRevision":1}`)); !slices.Equal(got, []string{"copy", "send-editor"}) {
		t.Fatalf("one-time migration lost or duplicated a choice: %v", got)
	}
	if got := terminalMenuChoices(raw(`{"menuItems":[],"menuRevision":2}`)); len(got) != 0 {
		t.Fatalf("an explicitly empty menu must not restore defaults: %v", got)
	}
	if got := terminalMenuChoices(raw(`{"menuItems":["copy-token"],"menuRevision":2}`)); !slices.Equal(got, []string{"copy-token"}) {
		t.Fatalf("an already migrated list must not restore Send to Text Editor: %v", got)
	}
}

func newMenuTestWorkspace() *Workspace {
	shell := app.NewShell(nil, "0.0.0")
	w := NewWorkspace(shell)
	// Nil-engine workspaces share appstate. Give each menu fixture a fresh
	// store so choosing a custom menu cannot change another fixture's defaults.
	fixtureApp := *w.app
	fixtureApp.State = appstate.New(nil, shell.Post)
	w.app = &fixtureApp
	return w
}

func TestClassicMenuUsesSavedChoicesAndRejectsStalePane(t *testing.T) {
	w := newMenuTestWorkspace()
	h := nativeuitest.NewHost()
	u := ui.NewUI(ui.Dark, h, w)
	u.Resize(ui.Size{W: 1280, H: 800})
	w.apply(&Batch{Sessions: []SessionInfo{{ID: "a", Type: "ssh", State: "connected"}},
		Events: []Event{{Seq: 1, SessionID: "a", Type: "output", Data: []byte("IP 192.0.2.5/24")}}})
	u.Layout()
	s := w.current()
	if s == nil {
		t.Fatal("fixture has no session")
	}
	_ = w.store().Set("terminalInteraction", map[string]any{"menuItems": []string{"search", "copy-token", "future-item"}, "menuRevision": 2, "rightClick": "paste"})
	line, col, ok := s.view.copyCell(copyPoint(s.view, 0, 5))
	if !ok {
		t.Fatal("fixture lacks terminal coordinates")
	}
	row := s.view.copyLine(line)
	value := s.view.copyToken(line, col, row)
	var texts []string
	var copyAction func()
	for _, item := range w.consoleMenuItems(s, row, value) {
		if !item.Header && !item.Divider {
			texts = append(texts, item.Text)
		}
		if item.Text == "Copy highlighted value" && !item.Disabled {
			copyAction = item.Action
		}
	}
	if !slices.Equal(texts, []string{"Copy highlighted value", "Find in output", "Mouse and keyboard settings"}) || copyAction == nil {
		t.Fatalf("menu order or choices incorrect: %v", texts)
	}
	copyAction()
	if h.Clip != "192.0.2.5/24" {
		t.Fatalf("menu did not copy the expected value: %q", h.Clip)
	}
	w.active = "now-another-session"
	h.Clip = ""
	copyAction()
	if h.Clip != "" {
		t.Fatal("stale menu acted on a different session")
	}
	w.active = s.info.ID
	w.setContextMenuChoice("copy-token", false)
	if got := w.contextMenuChoices(); !slices.Equal(got, []string{"search", "future-item"}) {
		t.Fatalf("changing a Native choice must preserve others, including future Classic choices: %v", got)
	}
	u.SetFocus(s.view)
	u.Dispatch(&ui.Event{Kind: ui.KeyDown, Mods: ui.ModShift, Key: ui.KeyF10})
	opened := false
	for _, overlay := range u.Overlays() {
		if _, ok := overlay.Widget.(*ui.Menu); ok {
			opened = true
		}
	}
	if !opened {
		t.Fatal("Shift+F10 did not open the menu when right-click is set to paste")
	}
}

func TestClassicMenuBatchLookupDoesNotChangeSelectedOutput(t *testing.T) {
	s := &session{out: newOutState()}
	paste1 := &outBlock{id: "paste-1", kind: "paste"}
	paste2 := &outBlock{id: "paste-2", kind: "paste"}
	s.out.hist = []*outBlock{paste1, paste2, {id: "cmd", kind: "command"}}
	if got := menuPasteBlock(s); got != paste2 || s.out.choice != "last-command" {
		t.Fatal("looking up the last paste changed the current output")
	}
	s.out.choice = paste1.id
	if got := menuPasteBlock(s); got != paste1 {
		t.Fatal("explicitly selected pastes are not preserved")
	}
}

func TestContextMenuInSplitAndDetachedWindows(t *testing.T) {
	nativeuitest.LoadIcons(t)
	for _, theme := range []ui.Theme{ui.Dark, ui.Light} {
		for _, mode := range []string{"split", "detached"} {
			t.Run(theme.Name+"/"+mode, func(t *testing.T) {
				w := newMenuTestWorkspace()
				h := nativeuitest.NewHost()
				h.Timers = true
				u := ui.NewUI(theme, h, w)
				size := ui.Size{W: 1280, H: 800}
				if mode == "detached" {
					size = ui.Size{W: 640, H: 400}
				}
				u.Resize(size)
				w.apply(&Batch{Sessions: []SessionInfo{
					{ID: "a", Label: "switch-core", Host: "switch.test", Type: "ssh", State: "connected"},
					{ID: "b", Label: "switch-edge", Host: "edge.test", Type: "ssh", State: "connected"},
				}, Events: []Event{{Seq: 1, SessionID: "a", Type: "output", Data: []byte("IP 192.0.2.5")}}})
				if mode == "split" {
					w.setLayout(Layout{Kind: "columns", ColumnRatio: .5, RowRatio: .5})
				} else {
					w.dv.view = &app.ViewInfo{Kind: app.ViewTerminal, ID: "fixture-window"}
					w.dv.sessionID = "a"
					w.dv.ready = true
					w.dv.views.Owners = map[string]viewOwner{"a": {ViewID: "fixture-window", Revision: 3}}
					w.applyViewMode()
				}
				w.showInPane("a")
				w.sync()
				u.Layout()
				s := w.current()
				if s == nil || s.info.ID != "a" || !w.shown(s) {
					t.Fatal("fixture did not show the intended session")
				}
				// Send the fixture output after the destination has its final grid.
				s.view.Write(&u.Ctx, []byte("\x1b[2J\x1b[HIP 192.0.2.5"))
				nativeuitest.SVG(u, size)
				p := copyPoint(s.view, 0, 4)
				s.view.CopyOnClick = true
				s.view.SetColoring(Coloring{On: true, Colors: map[string]ui.Color{"address": theme.Accent}})
				u.Dispatch(&ui.Event{Kind: ui.MouseMove, Pos: p})
				if svg := nativeuitest.SVG(u, size); !strings.Contains(svg, "Click to copy IP / CIDR") {
					t.Fatalf("copy hint missing: target=%T hovered=%v value=%q pane=%+v point=%+v top=%d", u.Ctx.PointerTarget(p), u.Ctx.Hovered(s.view), s.view.valueAt(p).text, s.view.Bounds, p, s.view.top)
				}
				u.Dispatch(&ui.Event{Kind: ui.MouseDown, Button: ui.ButtonLeft, Pos: p})
				u.Dispatch(&ui.Event{Kind: ui.MouseUp, Button: ui.ButtonLeft, Pos: p})
				if h.Clip != "192.0.2.5" || s.view.copyFeedback != "IP / CIDR copied" {
					t.Fatal("click did not copy the highlighted address")
				}
				nativeuitest.Render(t, u, size, "terminal-copy-"+mode+"-"+theme.Name)
				w.showConsoleMenu(&u.Ctx, s, p, false)
				u.Layout()
				svg := nativeuitest.SVG(u, size)
				for _, label := range []string{"switch-core", "Copy line", "Copy highlighted value", "Mouse and keyboard settings"} {
					if !strings.Contains(svg, ">"+label+"</text>") {
						t.Fatalf("render omitted %s", label)
					}
				}
				nativeuitest.Render(t, u, size, "terminal-context-"+mode+"-"+theme.Name)
				overlays := u.Overlays()
				menu, ok := overlays[len(overlays)-1].Widget.(*ui.Menu)
				if !ok {
					t.Fatal("terminal context overlay is missing")
				}
				for _, item := range menu.Items {
					if item.Text == "Copy line" && !item.Disabled {
						item.Action()
					}
				}
				if !strings.Contains(h.Clip, "192.0.2.5") {
					t.Fatalf("context menu lost its originating session: %q", h.Clip)
				}
				s.info.Label = ""
				s.promptDisplayName = "learned-core"
				items := w.consoleMenuItems(s, copySnapshot{}, copySnapshot{})
				if !items[0].Header || items[0].Text != "learned-core" {
					t.Fatalf("menu did not match the learned tab name: %q", items[0].Text)
				}
			})
		}
	}
}
