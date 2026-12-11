package terminal

import (
	"encoding/json"
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/nativeuitest"
)

func TestPlusOpensInlineTerminalChooser(t *testing.T) {
	for _, host := range []string{"main", "standalone"} {
		t.Run(host, func(t *testing.T) {
			nativeuitest.LoadIcons(t)
			var shell *app.Shell
			if host == "standalone" {
				shell = app.NewStandaloneShell(nil, "0", "terminal")
			} else {
				shell = app.NewShell(nil, "0")

			}
			p := &queuedPoster{}
			shell.SetPost(p.post)
			t.Cleanup(p.drain)
			u := ui.NewUI(ui.Dark, nativeuitest.NewHost(), shell)
			u.Resize(ui.Size{W: 1680, H: 1000})
			shell.Show("terminal")
			u.Layout()
			var w *Workspace
			ui.Walk(shell, func(widget ui.Widget) bool {
				if ws, ok := widget.(*Workspace); ok {
					w = ws
				}
				return w == nil
			})
			if w == nil {
				t.Fatal("terminal workspace missing")
			}
			if w.app.Status == nil {
				w.app.Status = make(map[string]json.RawMessage)
			}
			w.app.Status["localShellAvailable"] = json.RawMessage("true")
			w.apply(&Batch{Sessions: []SessionInfo{{ID: "fixture", Type: "ssh", State: "connected", Cols: 80, Rows: 24}}})
			original := w.current()
			click := func(x, y float64) {
				t.Helper()
				p := ui.Point{X: x, Y: y}
				u.Dispatch(&ui.Event{Kind: ui.MouseDown, Button: ui.ButtonLeft, Pos: p})
				u.Dispatch(&ui.Event{Kind: ui.MouseUp, Button: ui.ButtonLeft, Pos: p})
				u.Layout()
			}
			plus := func() { u.Layout(); r := w.tabs.TabRect(w.x, len(w.tabs.Items())-1); click(r.Right()+15, r.Y+r.H/2) }
			plus()
			first := w.active
			plus()
			if first == w.active || len(w.chooserTabs) != 2 || w.current() != nil || w.cform != nil || len(w.sessions) != 1 || len(u.Overlays()) != 0 {
				t.Fatalf("unexpected result after two + clicks: %q, %q, %d chooser tabs", first, w.active, len(w.chooserTabs))
			}
			r := w.tabs.TabRect(w.x, 0)
			click(r.X+20, r.Y+r.H/2)
			if w.current() != original || original.info.State != "connected" {
				t.Fatal("original session lost")
			}
			r = w.tabs.TabRect(w.x, 1)
			click(r.X+20, r.Y+r.H/2)
			if w.active != first {
				t.Fatal("could not reselect first chooser")
			}
			choices := map[string]*welcomeBtn{}
			ui.Walk(w.stage.panes[w.paneFocus].welcome, func(widget ui.Widget) bool {
				if b, ok := widget.(*welcomeBtn); ok {
					choices[b.Text] = b
				}
				return true
			})
			for _, name := range []string{"SSH", "Telnet", "Serial", "Command Prompt", "PowerShell"} {
				if b := choices[name]; b == nil || b.Hidden {
					t.Fatalf("missing inline %s choice", name)
				}
			}
			if host == "main" && (choices["Separate terminal window"] == nil || choices["Separate terminal window"].Hidden) {
				t.Fatal("missing separate window option")
			}
			ssh := choices["SSH"]
			r = ssh.Bounds
			click(r.X+r.W/2, r.Y+r.H/2)
			if w.cform == nil || w.cform.draft.Type != "ssh" || len(w.sessions) != 1 {
				t.Fatal("explicit SSH choice did not open connection form")
			}
			w.cform.d.Close()
			u.Layout()
			r = w.tabs.TabRect(w.x, 1)
			click(r.Right()-14, r.Y+r.H/2)
			r = w.tabs.TabRect(w.x, 1)
			click(r.Right()-14, r.Y+r.H/2)
			if len(w.chooserTabs) != 0 || w.current() != original {
				t.Fatal("closing choosers lost original tab")
			}
		})
	}
}
