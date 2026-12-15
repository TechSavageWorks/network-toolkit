package tools

import (
	"strings"
	"testing"

	ui "networktoolkit/internal/nativeui"
)

func findListTable(w ui.Widget) *listTable {
	if t, ok := w.(*listTable); ok {
		return t
	}
	for _, c := range w.Base().Children {
		if t := findListTable(c); t != nil {
			return t
		}
	}
	return nil
}

// TestReportColumnsHaveThePagesWidths: the Reports table takes the page's
// estimated column widths (prepareTables), a drag on a heading's edge
// resizes its column and saves it in tableWidths, and Reset widths
// restores the estimate.
func TestReportColumnsHaveThePagesWidths(t *testing.T) {
	r := overviewRoutes()
	h := newHarness(t, fakeEngine(t, r))
	h.shell.Show("reports")
	h.pump(func() bool { return strings.Contains(h.painted(), "Ping") })
	tb := findListTable(h.shell)
	if tb == nil {
		t.Fatal("no table")
	}
	targetCol := -1
	for i, col := range tb.cols() {
		if col.ID == "target" {
			targetCol = i
		}
	}
	if targetCol < 0 || tb.widths[targetCol] < colMinW {
		t.Fatalf("missing usable Target column: %v", tb.widths)
	}
	originalWidth := tb.widths[targetCol]
	// Drag the Target column's edge 40 px to the right.
	edge := tb.colX(targetCol) + tb.widths[targetCol]
	y := tb.headY() + tb.thH()/2
	h.ui.Dispatch(&ui.Event{Kind: ui.MouseMove, Pos: ui.Point{X: edge, Y: y}})
	h.ui.Dispatch(&ui.Event{Kind: ui.MouseDown, Button: ui.ButtonLeft, Clicks: 1, Pos: ui.Point{X: edge, Y: y}})
	h.ui.Dispatch(&ui.Event{Kind: ui.MouseMove, Pos: ui.Point{X: edge + 40, Y: y}})
	h.ui.Dispatch(&ui.Event{Kind: ui.MouseUp, Button: ui.ButtonLeft, Pos: ui.Point{X: edge + 40, Y: y}})
	h.painted()
	if got := envOf(h.shell).tableWidths()["reports:session"]["target"]; got != originalWidth+40 {
		t.Fatalf("saved width %v", got)
	}
	if tb.widths[targetCol] != originalWidth+40 {
		t.Fatalf("width %v", tb.widths[targetCol])
	}
	b := findButton(h, "Reset widths")
	if b == nil {
		t.Fatal("no Reset widths")
	}
	b.OnClick()
	h.painted()
	if _, ok := envOf(h.shell).tableWidths()["reports:session"]; ok || tb.widths[targetCol] != originalWidth {
		t.Fatalf("after reset %v", tb.widths)
	}
}
