//go:build windows

package desktop

import (
	"path/filepath"
	"testing"
)

// The native window keeps its place in the same file as the WebView2 window.
func TestWindowPlacementRoundTripsThroughTheSharedFile(t *testing.T) {
	dir := t.TempDir()
	if _, _, ok := LoadWindowPlacement(dir, 960, 600); ok {
		t.Fatal("nothing saved yet")
	}
	work := workAreaFor(Rect{Right: 1, Bottom: 1})
	want := Rect{Left: work.Left + 10, Top: work.Top + 20, Right: work.Left + 10 + 980, Bottom: work.Top + 20 + 620}
	if err := SaveWindowPlacement(dir, want, true); err != nil {
		t.Fatal(err)
	}
	state, err := readWindowState(filepath.Join(dir, windowStateFilename))
	if err != nil || state.Bounds != want || !state.Maximized {
		t.Fatalf("shared file: %+v %v", state, err)
	}
	got, maximized, ok := LoadWindowPlacement(dir, 960, 600)
	if !ok || !maximized || got != fitWindowBounds(want, work, 960, 600) {
		t.Fatalf("loaded %+v %v %v", got, maximized, ok)
	}
	if err := SaveWindowPlacement("", want, false); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := LoadWindowPlacement("", 960, 600); ok {
		t.Fatal("no folder, no placement")
	}
}
