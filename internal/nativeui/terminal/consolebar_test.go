package terminal

import (
	"math"
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/nativeuitest"
)

// TestConsoleBarKeepsSessionControlsOnTheRight is .terminal-consolebar:
// Auto pager, Auto scroll and the rest sit at the right end of the output
// actions' row when it holds both, else wrap to the start of the next line;
// in a window up to 1100 px wide the scroll buttons go to that line's end.
func TestConsoleBarKeepsSessionControlsOnTheRight(t *testing.T) {
	for _, tc := range []struct {
		width       float64
		row, scroll bool // one row; scroll buttons at the bar's end
	}{{1600, true, true}, {1920, true, true}, {1280, false, false}, {1000, false, true}} {
		s := app.NewShell(nil, "0.0.0")
		p := &queuedPoster{}
		s.SetPost(p.post)
		u := ui.NewUI(ui.Dark, nativeuitest.NewHost(), s)
		u.Resize(ui.Size{W: tc.width, H: 800})
		s.Show("terminal")
		u.Layout()
		var w *Workspace
		ui.Walk(s, func(x ui.Widget) bool {
			if ws, ok := x.(*Workspace); ok {
				w = ws
			}
			return w == nil
		})
		w.apply(&Batch{Sessions: []SessionInfo{{ID: "a", Type: "ssh", Label: "switch-core", Host: "192.0.2.5", Port: 22, State: "connected"}}, Next: 1})
		u.Layout()
		c := &w.cons
		inc, pager, down := c.include.Bounds, c.pager.Bounds, c.down.Bounds
		bar := w.console.Bounds
		if pager.Empty() || inc.Empty() {
			t.Fatalf("%v: console bar not laid out", tc.width)
		}
		same := math.Abs((pager.Y+pager.H/2)-(inc.Y+inc.H/2)) < 1
		if same != tc.row {
			t.Errorf("%v: session controls on the output row = %v, want %v (include %v, pager %v)", tc.width, same, tc.row, inc, pager)
		}
		// Padding 8 px on the right.
		if atEnd := math.Abs(down.Right()-(bar.Right()-8)) <= 1; atEnd != tc.scroll {
			t.Errorf("%v: scroll buttons end at %v, bar ends at %v, at the end = %v", tc.width, down.Right(), bar.Right()-8, tc.scroll)
		}
		if tc.row && pager.X < inc.Right()+10 {
			t.Errorf("%v: session controls overlap the output actions", tc.width)
		}
		if !tc.row && math.Abs(pager.X-(bar.X+8)) > 1 {
			t.Errorf("%v: wrapped session controls start at %v, want %v", tc.width, pager.X, bar.X+8)
		}
	}
}

func TestEmptyConsoleSessionControls(t *testing.T) {
	for _, theme := range []ui.Theme{ui.Light, ui.Dark} {
		t.Run(theme.Name, func(t *testing.T) {
			shell := app.NewShell(nil, "0.0.0")
			poster := &queuedPoster{}
			shell.SetPost(poster.post)
			u := ui.NewUI(theme, nativeuitest.NewHost(), shell)
			size := ui.Size{W: 1280, H: 800}
			u.Resize(size)
			shell.Show("terminal")
			u.Layout()
			var w *Workspace
			var position *ui.Select
			ui.Walk(shell, func(widget ui.Widget) bool {
				switch v := widget.(type) {
				case *Workspace:
					w = v
				case *ui.Select:
					if v.Label == "Active session button position" {
						position = v
					}
				}
				return true
			})
			if w == nil || position == nil || w.current() != nil {
				t.Fatal("expected the real empty Terminal workspace and its position selector")
			}
			c := &w.cons
			clickControl := func(widget ui.Widget) {
				r := widget.Base().Bounds
				if r.Empty() {
					t.Fatal("control has no hit target", widget.Base().Label)
				}
				pt := ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
				u.Dispatch(&ui.Event{Kind: ui.MouseDown, Button: ui.ButtonLeft, Pos: pt})
				u.Dispatch(&ui.Event{Kind: ui.MouseUp, Button: ui.ButtonLeft, Pos: pt})
			}
			for _, control := range []ui.Widget{c.include, c.pager, c.follow, c.review, c.pagerKey} {
				if !control.Base().Disabled {
					t.Fatal("enabled without a session", control.Base().Label)
				}
				before := w.prefs(nil)
				oldKey := c.pagerKey.Value
				check, isCheck := control.(*check)
				wasChecked := isCheck && check.Checked
				u.SetFocus(nil)
				clickControl(control)
				if u.Focus() == control || len(u.Overlays()) != 0 {
					t.Fatal("disabled click focused a control or opened a picker", control.Base().Label)
				}
				// A control can still own focus at the instant its session closes.
				u.SetFocus(control)
				for _, key := range []ui.Key{ui.KeySpace, ui.KeyEnter, ui.KeyArrowDown} {
					u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: key})
				}
				u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyTab})
				if u.Focus() == control || len(u.Overlays()) != 0 || before != w.prefs(nil) || c.pagerKey.Value != oldKey || isCheck && check.Checked != wasChecked {
					t.Fatal("disabled keyboard input changed the control", control.Base().Label)
				}
			}
			clickControl(position)
			if len(u.Overlays()) != 1 {
				t.Fatal("global Position picker should still open")
			}
			u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyEscape})
			u.SetFocus(position)
			u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyArrowDown})
			if position.Value != "bottom" {
				t.Fatal("empty Terminal no longer accepts Position changes")
			}
			u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyArrowUp})
			u.SetFocus(nil)
			nativeuitest.Render(t, u, size, "terminal-empty-console-"+theme.Name)
			w.apply(&Batch{Sessions: []SessionInfo{{ID: "fixture", Type: "ssh", State: "connected", Host: "192.0.2.1"}}, Next: 1})
			u.Layout()
			if c.include.Disabled || c.pager.Disabled || c.follow.Disabled || c.review.Disabled || c.pagerKey.Disabled == c.pager.Checked {
				t.Fatal("session controls did not follow the active session")
			}
			previous := c.pager.Checked
			clickControl(c.pager)
			if c.pager.Checked == previous || c.pagerKey.Disabled == c.pager.Checked {
				t.Fatal("active pager did not toggle its key selector")
			}
		})
	}
}
