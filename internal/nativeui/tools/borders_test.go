package tools

import (
	"math"
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/nativeuitest"
)

// TestCardsCountTheirBorder: in the page a 1 px border takes room inside
// the box, so a card's content starts at padding + 1 and the card is 2 px
// taller than its padding and content (.notice.info with one line: 41 px).
func TestCardsCountTheirBorder(t *testing.T) {
	x := &ui.Ctx{Theme: ui.Light, Host: nativeuitest.NewHost()}
	n := notice("info", "info", "", "IP configuration is available in the Windows application.")
	if h := n.Measure(x, ui.Size{W: 1000, H: math.Inf(1)}).H; h != 41 {
		t.Errorf("one-line notice is %v px, want 41", h)
	}
	inner := &ui.Fixed{Node: ui.Node{FixedW: 40, FixedH: 40}}
	c := card(ui.Sym(16, 18), inner)
	if h := c.Measure(x, ui.Size{W: 500, H: math.Inf(1)}).H; h != 74 {
		t.Errorf("card with 16 px padding around 40 px is %v px, want 74 (.network-entry)", h)
	}
	c.Layout(x, ui.Rect{X: 0, Y: 0, W: 500, H: 74})
	if inner.Bounds.X != 19 || inner.Bounds.Y != 17 {
		t.Errorf("card content at %v,%v, want 19,17", inner.Bounds.X, inner.Bounds.Y)
	}
}
