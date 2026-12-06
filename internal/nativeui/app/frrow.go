package app

import (
	"math"

	ui "networktoolkit/internal/nativeui"
)

// frRow is a one-row CSS grid of minmax(min, Nfr) tracks with a gap; the
// cells are aligned at the top (align-items:start).
type frRow struct {
	ui.Node
	fr, min []float64
	gap     float64
}

func newFrRow(gap float64, fr, min []float64, cells ...ui.Widget) *frRow {
	r := &frRow{fr: fr, min: min, gap: gap}
	r.Children = cells
	return r
}

// widths is the grid's track sizing for flexible tracks: an fr is the
// space left over the flexible tracks' fr sum; a track whose share falls
// under its minimum keeps the minimum and leaves the rest to the others.
func (r *frRow) widths(w float64) []float64 {
	n := len(r.Children)
	out := make([]float64, n)
	fixed := make([]bool, n)
	space := w - r.gap*float64(n-1)
	for {
		left, sum := space, 0.0
		for i := 0; i < n; i++ {
			if fixed[i] {
				left -= r.min[i]
			} else {
				sum += r.fr[i]
			}
		}
		again := false
		for i := 0; i < n; i++ {
			if fixed[i] {
				out[i] = r.min[i]
				continue
			}
			out[i] = math.Max(0, left) * r.fr[i] / math.Max(sum, 1e-9)
			if out[i] < r.min[i] {
				fixed[i], again = true, true
			}
		}
		if !again {
			return out
		}
	}
}

func (r *frRow) Measure(x *ui.Ctx, a ui.Size) ui.Size {
	h := 0.0
	for i, w := range r.widths(a.W) {
		h = math.Max(h, r.Children[i].Measure(x, ui.Size{W: w, H: math.Inf(1)}).H)
	}
	return ui.Size{W: a.W, H: h}
}

func (r *frRow) Layout(x *ui.Ctx, b ui.Rect) {
	r.Bounds = b
	px := b.X
	for i, w := range r.widths(b.W) {
		h := r.Children[i].Measure(x, ui.Size{W: w, H: math.Inf(1)}).H
		r.Children[i].Layout(x, ui.Rect{X: px, Y: b.Y, W: w, H: h})
		px += w + r.gap
	}
}

func (r *frRow) Paint(x *ui.Ctx, c ui.Canvas)  { ui.PaintChildren(x, c, &r.Node) }
func (r *frRow) Event(*ui.Ctx, *ui.Event) bool { return false }
