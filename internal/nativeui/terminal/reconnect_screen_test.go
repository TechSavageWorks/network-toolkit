package terminal

import (
	"strings"
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/nativeuitest"
)

func TestDisconnectShowsStartScreenAndReconnectsOriginalSession(t *testing.T) {
	for _, via := range []string{"R", "button", "toolbar then R", "compact split"} {
		t.Run(via, func(t *testing.T) {
			w, u := testWorkspace(t)
			u.Shortcut = w.shell.Shortcut
			oldLayout := w.layout()
			var oldBehavior map[string]any
			w.store().Get("terminalBehavior", &oldBehavior)
			t.Cleanup(func() {
				_ = w.store().Set("terminalBehavior", oldBehavior)
				w.setLayout(oldLayout)
			})
			if via == "compact split" {
				w.setLayout(Layout{Kind: "rows", ColumnRatio: .5, RowRatio: .3})
			} else {
				w.setLayout(Layout{Kind: "single", ColumnRatio: .5, RowRatio: .5})
			}
			u.Resize(ui.Size{W: 960, H: 600})
			info := SessionInfo{ID: "fixture", Type: "ssh", Host: "192.0.2.5", State: "connected", Cols: 80, Rows: 24}
			w.apply(&Batch{Sessions: []SessionInfo{info}})
			s := w.current()
			screen := s.view
			screen.Write(w.x, []byte("prior output"))
			u.SetFocus(screen)
			rKey := func(mods ui.Mods) { u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.Key('R'), Mods: mods}) }
			rKey(0)
			if s.reconnectBusy {
				t.Fatal("R reconnected an active session")
			}
			if via == "toolbar then R" {
				u.SetFocus(w.actionBtns["disconnect"])
			}
			info.State = "closed"
			w.apply(&Batch{Sessions: []SessionInfo{info}})
			u.Layout()
			p := w.stage.panes[0]
			if ui.Parent(p, screen) != nil || u.Focus() == screen || p.welcome == nil {
				t.Fatal("closed transport kept showing or focusing the live console")
			}
			if b, ok := u.Focus().(*welcomeBtn); !ok || b.Text != "Reconnect" || b.keycap != "R" || !strings.Contains(b.Label, "R") {
				t.Fatalf("focus did not move to the reconnect action: %T", u.Focus())
			}
			if via == "toolbar then R" {
				wire, pump := promptSizeAPI(t, w, u)
				rKey(0)
				pump(func() bool { return s.info.State == "connected" })
				if wire.last().path != "/api/terminals/fixture/reconnect" {
					t.Fatal("R did not reconnect after the toolbar disconnect")
				}
				return
			}
			c := &nullCanvas{}
			p.Paint(w.x, c)
			if !strings.Contains(strings.Join(c.texts, "|"), "Start a terminal") {
				t.Fatalf("missing welcome card: %v", c.texts)
			}
			click := func(label string) {
				t.Helper()
				var b *welcomeBtn
				ui.Walk(p.welcome, func(item ui.Widget) bool {
					if button, ok := item.(*welcomeBtn); ok && button.Text == label {
						b = button
					}
					return b == nil
				})
				if b == nil || b.Bounds.H <= 0 || b.Disabled {
					t.Fatalf("button %q is unavailable: %v", label, b)
				}
				at := ui.Point{X: b.Bounds.X + 6, Y: b.Bounds.Y + 6}
				u.Dispatch(&ui.Event{Kind: ui.MouseDown, Button: ui.ButtonLeft, Pos: at})
				u.Dispatch(&ui.Event{Kind: ui.MouseUp, Button: ui.ButtonLeft, Pos: at})
			}
			if via == "compact split" {
				wire, pump := promptSizeAPI(t, w, u)
				click("Reconnect")
				pump(func() bool { return s.info.State == "connected" })
				if wire.last().path != "/api/terminals/fixture/reconnect" {
					t.Fatal("the compact reconnect action was not reachable")
				}
				return
			}
			if via == "R" {
				nativeuitest.Render(t, u, ui.Size{W: 960, H: 600}, "terminal-reconnect-start-native")
			}
			click("View output")
			if ui.Parent(p, screen) == nil || screen.Emu.ScreenLine(0).String() != "prior output" {
				t.Fatalf("history: parent=%T row=%q showing=%t pane=%v mode=%+v", ui.Parent(p, screen), screen.Emu.ScreenLine(0).String(), s.showEndedOutput, p.Bounds, w.layout())
			}
			p.options.OnClick()
			if ui.Parent(p, screen) != nil {
				t.Fatal("Connection options did not return to the start screen")
			}
			wire, pump := promptSizeAPI(t, w, u)
			u.SetFocus(w.layoutSel)
			rKey(0)
			if s.reconnectBusy {
				t.Fatal("R in an unrelated control started reconnecting")
			}
			u.SetFocus(nil)
			rKey(ui.ModCtrl)
			if s.reconnectBusy {
				t.Fatal("Ctrl+R started reconnecting")
			}
			s.restoring = true
			rKey(0)
			if s.reconnectBusy {
				t.Fatal("R ignored a read-only terminal during ownership transfer")
			}
			s.restoring = false
			if err := w.store().Set("terminalBehavior", map[string]bool{"reconnectKeys": false}); err != nil {
				t.Fatal(err)
			}
			rKey(0)
			if s.reconnectBusy {
				t.Fatal("R ignored the owner's disabled shortcut preference")
			}
			if err := w.store().Set("terminalBehavior", map[string]bool{"reconnectKeys": true}); err != nil {
				t.Fatal(err)
			}
			if via == "R" {
				rKey(0)
				rKey(0)
			} else {
				click("Reconnect")
			}
			if !s.reconnectBusy {
				t.Fatalf("%s did not begin reconnection", via)
			}
			pump(func() bool { return s.info.State == "connected" })
			if w.current() != s || s.view != screen || ui.Parent(p, screen) == nil || screen.Emu.ScreenLine(0).String() != "prior output" {
				t.Fatal("reconnect did not restore the same console and retained history")
			}
			wire.mu.Lock()
			defer wire.mu.Unlock()
			count := 0
			for _, request := range wire.requests {
				if request.path == "/api/terminals/fixture/reconnect" {
					count++
				}
			}
			if count != 1 {
				t.Fatalf("%s sent %d reconnect requests, want 1", via, count)
			}
		})
	}
}

func TestDisconnectedSaveSessionShortcutOpensReviewOnly(t *testing.T) {
	w, u := testWorkspace(t)
	u.Shortcut = w.shell.Shortcut
	u.Resize(ui.Size{W: 1280, H: 800})
	var oldBehavior map[string]any
	w.store().Get("terminalBehavior", &oldBehavior)
	t.Cleanup(func() { _ = w.store().Set("terminalBehavior", oldBehavior) })
	info := SessionInfo{ID: "fixture-save", Type: "ssh", Host: "192.0.2.15", Port: 22, State: "connected", Cols: 80, Rows: 24,
		Label: "Fixture switch", ManualName: "Fixture switch", NameExplicit: true, LabelSource: "manual"}
	w.apply(&Batch{Sessions: []SessionInfo{info}})
	s := w.current()
	key := func(mods ui.Mods) { u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.Key('S'), Mods: mods}) }
	u.SetFocus(s.view)
	key(0)
	if len(u.Overlays()) != 0 {
		t.Fatal("S cannot open Save session while the console is connected")
	}
	info.State = "closed"
	w.apply(&Batch{Sessions: []SessionInfo{info}})
	u.Layout()
	before := len(w.profiles())
	key(ui.ModCtrl)
	if len(u.Overlays()) != 0 {
		t.Fatal("Ctrl+S opened the disconnected save review")
	}
	u.SetFocus(w.layoutSel)
	key(0)
	if len(u.Overlays()) != 0 {
		t.Fatal("S in an unrelated control opened the disconnected save review")
	}
	u.SetFocus(nil)
	s.restoring = true
	key(0)
	if len(u.Overlays()) != 0 {
		t.Fatal("S opened review while the session was moving windows")
	}
	s.restoring = false
	if err := w.store().Set("terminalBehavior", map[string]bool{"reconnectKeys": false}); err != nil {
		t.Fatal(err)
	}
	key(0)
	if len(u.Overlays()) != 0 {
		t.Fatal("S ignored the disabled shortcut preference")
	}
	if err := w.store().Set("terminalBehavior", map[string]bool{"reconnectKeys": true}); err != nil {
		t.Fatal(err)
	}
	key(0)
	overs := u.Overlays()
	if len(overs) != 1 || !overs[0].Modal || len(w.profiles()) != before || s.reconnectBusy || s.info.State != "closed" {
		t.Fatal("S must open only the Save session review")
	}
	d, ok := overs[0].Widget.(*ui.Dialog)
	if !ok || d.Title != "Save session" {
		t.Fatalf("wrong review: %T", overs[0].Widget)
	}
	field, ok := u.Focus().(*ui.TextField)
	if !ok || field.Value != "Fixture switch" {
		t.Fatalf("session name was not focused/preserved: %T", u.Focus())
	}
	for _, button := range d.Foot {
		b, ok := button.(*ui.Button)
		if ok && b.Text == "Cancel" {
			b.OnClick()
			break
		}
	}
	if len(u.Overlays()) != 0 || len(w.profiles()) != before || s.reconnectBusy || s.info.State != "closed" {
		t.Fatal("Cancel changed the saved profiles or connection")
	}
}
