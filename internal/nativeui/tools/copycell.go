package tools

import (
	"math"

	ui "networktoolkit/internal/nativeui"
)

// copyCell is value-copy.js on a value outside a table (.value-copy-cell):
// the value with 28 px kept free at its right and a 22 px copy control at
// right:2px, centred on the first line, muted at 65% and accent on hover.
// The control shows only while valueCopyable(name, value) holds.
type copyCell struct {
	ui.Node
	name  string
	val   *ui.Label
	btn   ui.Rect
	e     *env
	hover bool
}

func newCopyCell(e *env, name string, val *ui.Label) *copyCell {
	c := &copyCell{name: name, val: val, e: e}
	c.Children = []ui.Widget{val}
	c.Shrink = val.Shrink
	return c
}

func (c *copyCell) on() bool { return !c.val.Hidden && valueCopyable(c.name, c.val.Text) }

func (c *copyCell) Measure(x *ui.Ctx, avail ui.Size) ui.Size {
	w := avail.W
	if !math.IsInf(w, 1) {
		w = math.Max(0, w-28)
	}
	s := ui.MeasureOf(x, c.val, ui.Size{W: w, H: avail.H})
	return ui.Size{W: s.W + 28, H: math.Max(s.H, 22)}
}

func (c *copyCell) Layout(x *ui.Ctx, r ui.Rect) {
	c.Bounds = r
	c.val.Layout(x, ui.Rect{X: r.X, Y: r.Y, W: math.Max(0, r.W-28), H: r.H})
	lh := c.val.Size * 1.5
	if c.val.LineHeight > 0 {
		lh = c.val.Size * c.val.LineHeight
	}
	c.btn = ui.Rect{X: r.Right() - 2 - 22, Y: r.Y + math.Max(0, (lh-22)/2), W: 22, H: 22}
}

func (c *copyCell) Paint(x *ui.Ctx, cv ui.Canvas) {
	ui.PaintChildren(x, cv, &c.Node)
	if !c.on() {
		return
	}
	th := x.Theme
	ic := th.Muted.WithAlpha(0.65)
	if x.Hovered(c) {
		ic = th.Muted
		if c.btn.Contains(x.Pointer()) {
			cv.FillRoundRect(c.btn, 4, th.AccentBg)
			cv.StrokeRoundRect(c.btn, 4, 1, th.Accent)
			ic = th.Accent
		}
	}
	drawIcon(cv, "copy", ui.Rect{X: c.btn.X + 4.5, Y: c.btn.Y + 4.5, W: 13, H: 13}, ic)
}

func (c *copyCell) Event(x *ui.Ctx, e *ui.Event) bool {
	if !c.on() {
		return false
	}
	switch e.Kind {
	case ui.MouseMove:
		if c.btn.Contains(e.Pos) {
			c.Cursor = ui.CursorHand
			c.Tooltip = "Copy " + c.name
		} else {
			c.Cursor, c.Tooltip = ui.CursorArrow, ""
		}
		x.Invalidate()
	case ui.MouseDown:
		return e.Button == ui.ButtonLeft && c.btn.Contains(e.Pos)
	case ui.MouseUp:
		if e.Button == ui.ButtonLeft && c.btn.Contains(e.Pos) {
			c.e.copyText(c.val.Text)
			return true
		}
	}
	return false
}
