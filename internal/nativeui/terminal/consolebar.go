package terminal

import (
	"math"

	ui "networktoolkit/internal/nativeui"
)

// consoleRow lays out .terminal-consolebar: the output actions on the left and the
// session controls on the right of one row (justify-content:space-between,
// gap 4px 10px). The session controls wrap to their own line, at its start,
// only when the row cannot hold both; in a window up to 1100 px wide each
// group takes a whole line and the scroll buttons go to the line's end
// (@media(max-width:1100px)).
type consoleRow struct {
	ui.Node
	out    ui.Widget
	live   []ui.Widget // Auto pager, its key, Auto scroll, Review paste
	scroll ui.Widget   // .terminal-scroll-actions
}

const (
	consoleGap      = 4  // gap inside a group
	consoleGroupGap = 10 // column gap between the groups
	consoleRowGap   = 4
	consoleNarrow   = 1100
	scrollMarginL   = 2
)

func (b *consoleRow) kids() {
	b.Children = append(append([]ui.Widget{b.out}, b.live...), b.scroll)
}

func (b *consoleRow) narrow(x *ui.Ctx) bool {
	w := x.WindowSize().W
	return w > 0 && w <= consoleNarrow
}

// liveSize is the session group's natural size.
func (b *consoleRow) liveSize(x *ui.Ctx, av ui.Size) (ui.Size, []ui.Size, ui.Size) {
	var s ui.Size
	sizes := make([]ui.Size, len(b.live))
	for i, w := range b.live {
		sizes[i] = w.Measure(x, av)
		if i > 0 {
			s.W += consoleGap
		}
		s.W += sizes[i].W
		s.H = math.Max(s.H, sizes[i].H)
	}
	sc := b.scroll.Measure(x, av)
	s.W += consoleGap + scrollMarginL + sc.W
	s.H = math.Max(s.H, sc.H)
	return s, sizes, sc
}

func (b *consoleRow) oneRow(x *ui.Ctx, w float64, out, live ui.Size) bool {
	return !b.narrow(x) && out.W+consoleGroupGap+live.W <= w
}

func (b *consoleRow) Measure(x *ui.Ctx, av ui.Size) ui.Size {
	b.kids()
	out := b.out.Measure(x, av)
	live, _, _ := b.liveSize(x, av)
	if b.oneRow(x, av.W, out, live) {
		return ui.Size{W: av.W, H: math.Max(out.H, live.H)}
	}
	return ui.Size{W: av.W, H: out.H + consoleRowGap + live.H}
}

func (b *consoleRow) Layout(x *ui.Ctx, r ui.Rect) {
	b.Bounds = r
	b.kids()
	av := ui.Size{W: r.W, H: r.H}
	out := b.out.Measure(x, av)
	live, sizes, sc := b.liveSize(x, av)
	var lx, ly, lh float64
	if b.oneRow(x, r.W, out, live) {
		h := math.Max(out.H, live.H)
		b.out.Layout(x, ui.Rect{X: r.X, Y: r.Y + (h-out.H)/2, W: out.W, H: out.H})
		lx, ly, lh = r.Right()-live.W, r.Y, h
	} else {
		b.out.Layout(x, ui.Rect{X: r.X, Y: r.Y, W: math.Min(out.W, r.W), H: out.H})
		lx, ly, lh = r.X, r.Y+out.H+consoleRowGap, live.H
	}
	for i, w := range b.live {
		s := sizes[i]
		w.Layout(x, ui.Rect{X: lx, Y: ly + (lh-s.H)/2, W: s.W, H: s.H})
		lx += s.W + consoleGap
	}
	sx := lx + scrollMarginL
	if b.narrow(x) {
		// .terminal-scroll-actions{margin-left:auto}
		sx = math.Max(sx, r.Right()-sc.W)
	}
	b.scroll.Layout(x, ui.Rect{X: sx, Y: ly + (lh-sc.H)/2, W: sc.W, H: sc.H})
}

func (b *consoleRow) Paint(x *ui.Ctx, c ui.Canvas)  { ui.PaintChildren(x, c, &b.Node) }
func (b *consoleRow) Event(*ui.Ctx, *ui.Event) bool { return false }
