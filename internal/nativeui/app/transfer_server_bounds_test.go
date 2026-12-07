package app

import "testing"

// TestServerActivityBoundsMatchThePage is activityBounds of
// transfer-server.js: the shared files keep 190 px, the splitter 8 px and
// three 6 px gaps; never under 180 px, never over 1200 px.
func TestServerActivityBoundsMatchThePage(t *testing.T) {
	for _, c := range []struct{ h, card, hi float64 }{
		{700, 140, 700 - 140 - 216},
		{300, 140, 180},
		{3000, 140, 1200},
	} {
		lo, hi := srvActivityBounds(c.h, c.card)
		if lo != 180 || hi != c.hi {
			t.Errorf("bounds(%v, %v) = %v..%v, want 180..%v", c.h, c.card, lo, hi, c.hi)
		}
	}
}
