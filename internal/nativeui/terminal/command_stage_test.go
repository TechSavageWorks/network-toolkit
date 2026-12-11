package terminal

import (
	"testing"

	"networktoolkit/internal/macros"
	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/nativeuitest"
)

func TestBottomCommandBarOverlay(t *testing.T) {
	for _, tt := range []struct {
		name string
		size ui.Size
	}{
		{"main", ui.Size{W: 960, H: 600}},
		{"standalone", ui.Size{W: 640, H: 400}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			nativeuitest.LoadIcons(t)
			var shell *app.Shell
			if tt.name == "standalone" {
				shell = app.NewStandaloneShell(nil, "0", "terminal")
			} else {
				shell = app.NewShell(nil, "0")
			}
			post := &queuedPoster{}
			shell.SetPost(post.post)
			t.Cleanup(post.drain)
			u := ui.NewUI(ui.Dark, nativeuitest.NewHost(), shell)
			u.Shortcut = shell.Shortcut
			u.Resize(tt.size)
			shell.Show("terminal")
			u.Layout()
			var w *Workspace
			ui.Walk(shell, func(v ui.Widget) bool {
				w, _ = v.(*Workspace)
				return w == nil
			})
			if w == nil {
				t.Fatal("missing Terminal workspace")
			}
			w.apply(&Batch{Sessions: []SessionInfo{{ID: "fixture", Type: "ssh", State: "connected", Cols: 80, Rows: 24}}})
			w.activate("fixture")
			w.mac.targets = []macros.Target{{ID: "fixture", Label: "Lab switch", Type: "ssh", Generation: 1}}
			w.mac.renderTargets()
			s := w.current()
			s.view.Emu.WriteString("edge-a#")
			u.SetFocus(s.view)
			u.Layout()
			body, terminal := w.stage.Bounds, s.view.Bounds
			toggle := ui.Find(shell, "terminal-command-bar-toggle")
			if toggle == nil || !w.composer.Hidden || toggle.Base().Bounds.Y < body.Bottom() {
				t.Fatal("expected a visible footer toggle and hidden command bar")
			}
			click := func(v ui.Widget) {
				t.Helper()
				b := v.Base().Bounds
				p := ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2}
				u.Dispatch(&ui.Event{Kind: ui.MouseDown, Button: ui.ButtonLeft, Pos: p})
				u.Dispatch(&ui.Event{Kind: ui.MouseUp, Button: ui.ButtonLeft, Pos: p})
			}
			key := func(k ui.Key, mods ui.Mods) { u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: k, Mods: mods}) }
			checkOpen := func() {
				t.Helper()
				if w.composer.Hidden || !w.composerT.Selected || !u.Ctx.Focused(w.mac.input) {
					t.Fatal("command bar didn't open with input focus")
				}
				if r, limit := w.composer.Bounds, w.panel.Bounds; r.Empty() || r.Y < limit.Y || r.Bottom() >= toggle.Base().Bounds.Y {
					t.Fatalf("overlay is not within the bottom of the terminal: %#v in %#v", r, limit)
				}
				for _, control := range []ui.Widget{w.mac.modeSel, w.mac.chooseB, w.mac.input, w.mac.expandB, w.mac.sendB, w.mac.insertB} {
					b := control.Base().Bounds
					if r := w.composer.Bounds; b.Empty() || b.X < r.X-0.1 || b.Y < r.Y-0.1 || b.Right() > r.Right()+0.1 || b.Bottom() > r.Bottom()+0.1 {
						t.Fatalf("%q not reachable at minimum size: %#v in %#v; stage %#v", control.Base().Label, b, w.composer.Bounds, body)
					}
				}
				if w.stage.Bounds != body || s.view.Bounds != terminal {
					t.Fatal("composer resized the underlying terminal")
				}
			}

			key(ui.KeySpace, ui.ModCtrl|ui.ModShift)
			checkOpen()
			w.mac.input.SetValue("show ip rou\nshow version")
			w.mac.input.Select(11, 11)
			key(ui.KeyTab, 0)
			draft := "show ip route\nshow version"
			if w.mac.input.Value != draft {
				t.Fatalf("Tab on overlay draft produced %q", w.mac.input.Value)
			}
			for _, theme := range []ui.Theme{ui.Dark, ui.Light} {
				u.SetTheme(theme)
				nativeuitest.Render(t, u, tt.size, "bottom-command-bar-"+tt.name+"-"+theme.Name)
			}
			u.SetTheme(ui.Dark)
			key(ui.KeyEscape, 0)
			if !w.composer.Hidden || !u.Ctx.Focused(s.view) || w.mac.input.Value != draft {
				t.Fatal("Escape did not hide, retain draft, and restore terminal focus")
			}
			click(toggle)
			checkOpen()
			click(w.mac.expandB)
			u.Layout()
			if w.stage.Bounds != body || s.view.Bounds != terminal {
				t.Fatal("expanding resized the underlying terminal")
			}
			click(w.mac.chooseB)
			if !w.mac.pickerOpen || w.mac.pickerOv == nil {
				t.Fatal("recipients didn't open from the bottom overlay")
			}
			key(ui.KeyEscape, 0)
			if w.mac.pickerOpen || w.composer.Hidden {
				t.Fatal("Escape should close target picker before the command bar")
			}
			u.SetFocus(w.mac.sendB)
			key(ui.KeySpace, ui.ModCtrl|ui.ModShift)
			if !w.composer.Hidden || w.mac.review != nil || s.input.Queued() != 0 {
				t.Fatal("reserved shortcut on Run commands opened a review or sent a command")
			}
			click(toggle)
			checkOpen()
			click(w.mac.sendB)
			if w.mac.review == nil || w.mac.review.original != draft {
				t.Fatal("the explicit Run commands action did not open the existing review")
			}
			review := w.mac.review
			confirmed := false
			review.submit.OnClick = func() { confirmed = true }
			u.SetFocus(review.submit)
			key(ui.KeySpace, ui.ModCtrl|ui.ModShift)
			if confirmed || w.mac.review != review {
				t.Fatal("command bar shortcut activated the focused review button")
			}
			key(ui.KeySpace, 0)
			if !confirmed {
				t.Fatal("ordinary Space should still activate a focused review button")
			}
			key(ui.KeyEscape, 0)
			if w.mac.review != nil || w.composer.Hidden || w.mac.input.Value != draft {
				t.Fatal("cancelling review changed or closed the draft")
			}
			click(toggle)
			if !w.composer.Hidden || w.mac.input.Value != draft || s.input.Queued() != 0 {
				t.Fatal("closing the overlay changed the draft or sent terminal input")
			}
		})
	}
}
