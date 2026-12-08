package app

import (
	"errors"
	"strings"
	"testing"

	ui "networktoolkit/internal/nativeui"
)

func TestFileRowSourceNoticeSurvivesOLEAndClears(t *testing.T) {
	for _, result := range []string{"copied", "cancelled", "unavailable", "error"} {
		t.Run(result, func(t *testing.T) {
			h := newTransferHarness(t, ui.Dark)
			h.page.setMode("client")
			c := h.page.views["ssh"].c
			h.settle("local files", func() bool { return c.local.loaded })
			l := c.local.lists[0]
			at := ui.Point{X: l.Bounds.X + 40, Y: l.Bounds.Y + fileHeadH + 1.5*fileRowH}
			visible := func() bool {
				cv := &textCanvas{}
				h.ui.Paint(cv)
				return strings.Contains(strings.Join(cv.texts, " "), "Copying to Windows Explorer")
			}
			ran := false
			h.shell.SetExplorerDrag(func() (string, error) {
				ran = true
				if !visible() || len(h.ui.Overlays()) != 0 {
					t.Fatal("handoff needs a painted, noninteractive source notice")
				}
				// OLE owns capture now; ending the widget pointer cannot erase
				// the independently owned source notice while the host is busy.
				h.ui.CancelCopyDragHint()
				h.ui.Dispatch(&ui.Event{Kind: ui.MouseUp, Button: ui.ButtonLeft, Pos: at})
				if !visible() || h.ui.Ctx.PointerTarget(at) != l || len(c.local.chosen()) != 1 {
					t.Fatal("OLE capture transition hid the source notice or changed selection/hit testing")
				}
				if result == "error" {
					return "", errors.New("fixture failure")
				}
				if result == "unavailable" {
					return "", nil
				}
				return result, nil
			})
			h.ui.Dispatch(&ui.Event{Kind: ui.MouseDown, Button: ui.ButtonLeft, Pos: at})
			h.ui.Dispatch(&ui.Event{Kind: ui.MouseMove, Pos: ui.Point{X: h.shell.Bounds.Right() + 20, Y: at.Y}})
			h.settle("OLE outcome", func() bool { return ran })
			if visible() {
				t.Fatal("source notice survived terminal outcome")
			}
			for _, p := range h.posts() {
				if p["action"] == "upload" || p["action"] == "download" || p["action"] == "copy" {
					t.Fatal("presentation started a destination write")
				}
			}
		})
	}
}

// Dragging a pane's selection out of the window hands a "direct" job to
// Windows' copy drag; a drag that stays inside cancels it.
func TestTransferPaneDragsToExplorer(t *testing.T) {
	h := newTransferHarness(t, ui.Light)
	h.page.setMode("client")
	v := h.page.views["ssh"]
	c := v.c
	h.settle("the local folder", func() bool { return c.local.loaded })
	l := v.panes.local.list
	runs := 0
	h.shell.SetExplorerDrag(func() (string, error) { runs++; return "copied", nil })
	rowAt := func(i int) ui.Point {
		return ui.Point{X: l.Bounds.X + 40, Y: l.Bounds.Y + fileHeadH + float64(i)*fileRowH + fileRowH/2 - l.offset}
	}
	press := func(at ui.Point, mods ui.Mods) {
		h.ui.Dispatch(&ui.Event{Kind: ui.MouseDown, Button: ui.ButtonLeft, Pos: at, Clicks: 1, Mods: mods})
	}
	// Select two files, then press on one of them: the selection stays.
	press(rowAt(1), 0)
	h.ui.Dispatch(&ui.Event{Kind: ui.MouseUp, Button: ui.ButtonLeft, Pos: rowAt(1)})
	press(rowAt(2), ui.ModCtrl)
	h.ui.Dispatch(&ui.Event{Kind: ui.MouseUp, Button: ui.ButtonLeft, Pos: rowAt(2)})
	if n := len(c.local.chosen()); n != 2 {
		t.Fatalf("selected %d", n)
	}
	press(rowAt(1), 0)
	if n := len(c.local.chosen()); n != 2 || l.out == nil {
		t.Fatalf("a press on the selection changed it (%d) or offered no drag", n)
	}
	inside := rowAt(1)
	inside.Y += 20
	h.ui.Dispatch(&ui.Event{Kind: ui.MouseMove, Pos: inside})
	h.settle("the job", func() bool { return l.out != nil && l.out.ready })
	outside := ui.Point{X: h.shell.Bounds.Right() + 30, Y: inside.Y}
	h.ui.Dispatch(&ui.Event{Kind: ui.MouseMove, Pos: outside})
	h.settle("the copy", func() bool { return strings.Contains(c.note, "Copied 2 items") })
	h.ui.Dispatch(&ui.Event{Kind: ui.MouseUp, Button: ui.ButtonLeft, Pos: outside})
	if runs != 1 {
		t.Errorf("the Windows drag ran %d times", runs)
	}
	var direct, cancel map[string]any
	for _, p := range h.posts() {
		switch p["action"] {
		case "direct":
			direct = p
		case "cancel":
			cancel = p
		}
	}
	paths, _ := direct["paths"].([]any)
	if direct == nil || direct["binding"].(map[string]any)["kind"] != "local" || len(paths) != 2 {
		t.Errorf("direct request %v", direct)
	}
	if cancel != nil {
		t.Errorf("a copied drag was cancelled: %v", cancel)
	}
	// A click without a drag selects the row alone.
	press(rowAt(1), 0)
	h.ui.Dispatch(&ui.Event{Kind: ui.MouseUp, Button: ui.ButtonLeft, Pos: rowAt(1)})
	if n := len(c.local.chosen()); n != 1 {
		t.Errorf("a click kept %d selected", n)
	}

	// Leave and release in the same UI turn, before registration completes.
	press(rowAt(1), 0)
	h.ui.Dispatch(&ui.Event{Kind: ui.MouseMove, Pos: outside})
	h.ui.Dispatch(&ui.Event{Kind: ui.MouseUp, Button: ui.ButtonLeft, Pos: outside})
	h.settle("the cancelled late registration", func() bool {
		for _, post := range h.posts() {
			if post["action"] == "cancel" {
				return true
			}
		}
		return false
	})
	if runs != 1 {
		t.Fatal("a released pointer started a second Explorer drag")
	}
}
