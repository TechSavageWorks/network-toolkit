package tools

import (
	"strings"
	"testing"
	"time"

	ui "networktoolkit/internal/nativeui"
)

// posCanvas records where each text and filled shape is painted.
type posCanvas struct {
	textCanvas
	at    map[string]float64
	fills []ui.Rect
}

func (c *posCanvas) Text(f ui.Font, col ui.Color, x, y float64, s string) {
	if c.at == nil {
		c.at = map[string]float64{}
	}
	if _, ok := c.at[s]; !ok {
		c.at[s] = x
	}
	c.textCanvas.Text(f, col, x, y, s)
}
func (c *posCanvas) FillRoundRect(r ui.Rect, _ float64, _ ui.Color) { c.fills = append(c.fills, r) }

func findBtnIn(w ui.Widget, text string) *xbtn {
	if b, ok := w.(*xbtn); ok && b.Text == text {
		return b
	}
	for _, c := range w.Base().Children {
		if b := findBtnIn(c, text); b != nil {
			return b
		}
	}
	return nil
}

// The notice's buttons sit at its far right, as .notice.row's flex:1
// message puts them in Classic (owner report on 1.21.129).
func TestUpdateNoticeButtonsSitAtTheRight(t *testing.T) {
	h := newHarness(t, fakeEngine(t, settingsRoutes()))
	e := envOf(h.shell)
	defer delete(updaters, e)
	h.shell.Show("overview")
	h.pump(func() bool { h.painted(); return lastCtx != nil && e.app.State.Loaded() && e.app.Jobs.Online() })
	u := e.updater()
	u.load(false)
	h.pump(func() bool { return strings.Contains(h.painted(), "is available.") })
	later := findBtnIn(h.shell, "Remind me tomorrow")
	if later == nil {
		t.Fatal("no Remind me tomorrow button")
	}
	main := findBtnIn(h.shell, "See what's new")
	var box ui.Widget
	var walk func(w ui.Widget) bool
	walk = func(w ui.Widget) bool {
		for _, c := range w.Base().Children {
			if c == ui.Widget(later) {
				return true
			}
			if walk(c) {
				if box == nil {
					box = w
				}
				return true
			}
		}
		return false
	}
	walk(h.shell)
	if box == nil {
		t.Fatal("button not found in the tree")
	}
	// box is the row that holds the message and both buttons.
	row := box.Base()
	right := later.Bounds.X + later.Bounds.W
	if gap := row.Bounds.X + row.Bounds.W - right; gap > 1 {
		t.Fatalf("Remind me tomorrow ends %.0f px before the row's end", gap)
	}
	if main.Bounds.X < row.Bounds.X+row.Bounds.W/2 {
		t.Fatalf("See what's new starts at %.0f, in the left half of a row %.0f..%.0f", main.Bounds.X, row.Bounds.X, row.Bounds.X+row.Bounds.W)
	}
}

// The indeterminate bar keeps one clock while its drawing is rebuilt, and
// its segment stays inside the track.
func TestUpdateProgressSlidesSmoothly(t *testing.T) {
	h := newHarness(t, fakeEngine(t, settingsRoutes()))
	e := envOf(h.shell)
	defer delete(updaters, e)
	u := e.updater()
	u.progress = &updateProgress{Phase: "installing", Version: "1.21.111"}
	paint := func() (ui.Rect, []ui.Rect) {
		w := u.progressWidget()
		x := &ui.Ctx{Theme: ui.Dark, Host: &testHost{}}
		ui.MeasureOf(x, w, ui.Size{W: 500, H: 1e9})
		w.Layout(x, ui.Rect{X: 20, Y: 0, W: 500, H: 60})
		c := &posCanvas{}
		w.Paint(x, c)
		var track ui.Rect
		var bar *ui.Fixed
		var find func(w ui.Widget)
		find = func(w ui.Widget) {
			if f, ok := w.(*ui.Fixed); ok {
				bar = f
			}
			for _, k := range w.Base().Children {
				find(k)
			}
		}
		find(w)
		track = bar.Bounds
		return track, c.fills
	}
	paint()
	start := u.animStart
	time.Sleep(20 * time.Millisecond)
	for i := 0; i < 40; i++ {
		track, fills := paint()
		if u.animStart != start {
			t.Fatal("the bar's clock restarted when its drawing was rebuilt")
		}
		for _, f := range fills {
			if f.X < track.X-0.01 || f.X+f.W > track.X+track.W+0.01 {
				t.Fatalf("segment %+v leaves track %+v", f, track)
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if track, _ := paint(); track.H != 9 {
		t.Fatalf("bar is %.0f px high, Classic's is 9", track.H)
	}
	u.progress = &updateProgress{Phase: "restarting", Version: "1.21.111"}
	paint()
	if u.animStart == start {
		t.Fatal("a new phase should start its own slide")
	}
}
