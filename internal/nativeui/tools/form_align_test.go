package tools

import (
	"testing"
	"time"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/nativeuitest"
)

// labelY finds the first visible label with this text.
func labelY(t *testing.T, root ui.Widget, text string) ui.Rect {
	t.Helper()
	var r ui.Rect
	ui.Walk(root, func(w ui.Widget) bool {
		if l, ok := w.(*ui.Label); ok && l.Text == text && r.Empty() && !l.Bounds.Empty() {
			r = l.Bounds
		}
		return true
	})
	if r.Empty() {
		t.Fatalf("no %q label", text)
	}
	return r
}

// TestFormFieldsInARowLineUp: a field with extra controls under its input
// (Samples with Run until stopped and its hint) must not push its
// neighbour (Check method) down; both labels start on the same line
// (James, 2026-12-17).
func TestFormFieldsInARowLineUp(t *testing.T) {
	nativeuitest.LoadIcons(t)
	h := newSVGHarness(t, parityEngine(t, parityRoutes()))
	h.ui.Resize(ui.Size{W: 1280, H: 800})
	h.shell.Show("monitor")
	h.settle(600 * time.Millisecond)
	h.ui.Layout()
	s, m := labelY(t, h.ui.Root, "Samples"), labelY(t, h.ui.Root, "Check method")
	if s.Y != m.Y {
		t.Fatalf("Samples label at y=%v, Check method at y=%v; want the same line", s.Y, m.Y)
	}
	nativeuitest.Render(t, h.ui, ui.Size{W: 1280, H: 800}, "form-align-monitor")
}

// TestScanScopesShowOneClearButton: the Scan scopes box draws only its own
// Clear button; no second button overlaps it (James, 2026-12-17).
func TestScanScopesShowOneClearButton(t *testing.T) {
	nativeuitest.LoadIcons(t)
	h := newSVGHarness(t, parityEngine(t, parityRoutes()))
	h.ui.Resize(ui.Size{W: 1280, H: 800})
	h.shell.Show("discover")
	h.settle(600 * time.Millisecond)
	var ta *ui.TextArea
	ui.Walk(h.ui.Root, func(w ui.Widget) bool {
		if a, ok := w.(*ui.TextArea); ok && a.Label == "Scan scopes" {
			ta = a
		}
		return true
	})
	if ta == nil {
		t.Fatal("no Scan scopes box")
	}
	if ta.Value == "" {
		ta.SetValue("192.0.2.0/24")
	}
	h.ui.Layout()
	if !ta.Clear {
		t.Fatal("Scan scopes lost its Clear button")
	}
	ui.Walk(h.ui.Root, func(w ui.Widget) bool {
		if b, ok := w.(*xbtn); ok && ui.Visible(b) && !b.Bounds.Empty() && !b.Bounds.Intersect(ta.Bounds).Empty() {
			t.Fatalf("a second button %q sits on the Scan scopes box", b.Label)
		}
		return true
	})
	nativeuitest.Render(t, h.ui, ui.Size{W: 1280, H: 800}, "form-scan-scopes")
}
