package terminal

import (
	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/nativeuitest"
	"testing"
)

func TestCommandBarTabCompletion(t *testing.T) {
	for _, host := range []string{"main", "standalone"} {
		t.Run(host, func(t *testing.T) {
			nativeuitest.LoadIcons(t)
			var shell *app.Shell
			if host == "main" {
				shell = app.NewShell(nil, "0")
			} else {
				shell = app.NewStandaloneShell(nil, "0", "terminal")
			}
			post := &queuedPoster{}
			shell.SetPost(post.post)
			t.Cleanup(post.drain)
			u := ui.NewUI(ui.Dark, nativeuitest.NewHost(), shell)
			u.Resize(ui.Size{W: 1680, H: 1000})
			shell.Show("terminal")
			u.Layout()
			var w *Workspace
			ui.Walk(shell, func(v ui.Widget) bool {
				if ws, ok := v.(*Workspace); ok {
					w = ws
				}
				return w == nil
			})
			if w == nil {
				t.Fatal("missing terminal workspace")
			}
			w.apply(&Batch{Sessions: []SessionInfo{{ID: "switch", Type: "ssh", State: "connected", Cols: 80, Rows: 24}, {ID: "ps", Type: "powershell", State: "connected", Cols: 80, Rows: 24}}})
			dev, ps := w.sessions["switch"], w.sessions["ps"]
			dev.view.Emu.WriteString("edge-a#")
			ps.view.Emu.WriteString("PS C:\\Lab> ")
			w.activate("switch")
			m := w.mac
			focus := func() {
				u.Layout()
				r := m.input.Bounds
				pos := ui.Point{X: r.X + 10, Y: r.Y + 7}
				u.Dispatch(&ui.Event{Kind: ui.MouseDown, Button: ui.ButtonLeft, Pos: pos})
				u.Dispatch(&ui.Event{Kind: ui.MouseUp, Button: ui.ButtonLeft, Pos: pos})
				if !u.Ctx.Focused(m.input) {
					t.Fatal("command bar did not receive focus")
				}
			}
			w.toggleCommandBar()
			m.expanded = true
			m.renderComposer()
			focus()
			tab := func() { u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyTab}) }
			draft := "first λ\nshow ip rou\nlast line"
			m.input.SetValue(draft)
			caret := len([]rune("first λ\nshow ip rou"))
			m.input.Select(caret, caret)
			tab()
			lo, hi := m.input.SelectionRange()
			if m.input.Value != "first λ\nshow ip route\nlast line" || lo != caret+2 || hi != lo {
				t.Fatalf("completion %q caret %d,%d", m.input.Value, lo, hi)
			}
			unchanged := func(value string) {
				t.Helper()
				m.input.SetValue(value)
				tab()
				if m.input.Value != value {
					t.Fatalf("unexpected edit %q", m.input.Value)
				}
			}
			m.input.SetValue("show ip interface ")
			tab()
			if m.input.Value != "show ip interface brief" {
				t.Fatal("next syntax word not completed")
			}
			m.input.SetValue("show vion")
			m.input.Select(6, 6)
			tab()
			if m.input.Value != "show version" {
				t.Fatalf("middle of token: %q", m.input.Value)
			}
			unchanged("show i")
			m.input.Select(1, 4)
			tab()
			if a, b := m.input.SelectionRange(); a != 1 || b != 4 {
				t.Fatal("selection lost")
			}
			m.mode = "all"
			unchanged("show ver")
			m.mode = "current"
			dev.info.Prompt = &Prompt{}
			unchanged("show ver")
			dev.info.Prompt = nil
			dev.view.Emu.WriteString("pending")
			unchanged("show ver")
			w.activate("ps")
			focus()
			m.input.SetValue("Get-NetAd")
			tab()
			if m.input.Value != "Get-NetAdapter" {
				t.Fatal("wrong active session's suggestions")
			}
			unchanged("show ver")
			ps.view.Emu.WriteString("\r\nPassword: ")
			unchanged("Get-NetAd")
			ps.view.Emu.WriteString("\r\nPS C:\\Lab> ")
			ps.info.State = "closed"
			unchanged("Get-NetAd")
			u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyTab, Mods: ui.ModShift})
			if u.Ctx.Focused(m.input) {
				t.Fatal("Shift+Tab did not leave command input")
			}
			if dev.input.Queued() != 0 || ps.input.Queued() != 0 || m.review != nil || len(m.runs) != 0 || len(m.last) != 0 {
				t.Fatal("completion touched transport, run, review or input history")
			}
			if dev.view.Emu.ScreenLine(0).String() != "edge-a#pending" {
				t.Fatal("pending terminal input modified")
			}
		})
	}
}
