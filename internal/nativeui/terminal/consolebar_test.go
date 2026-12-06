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
