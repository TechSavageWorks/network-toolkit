package editor

import (
	"encoding/json"
	"strings"
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/nativeuitest"
)

func click(u *ui.UI, at ui.Point, button int) {
	u.Dispatch(&ui.Event{Kind: ui.MouseDown, Pos: at, Button: button, Clicks: 1})
	u.Dispatch(&ui.Event{Kind: ui.MouseUp, Pos: at, Button: button})
}

func center(r ui.Rect) ui.Point { return ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2} }

func TestSidebarDocumentListFollowsTheTabs(t *testing.T) {
	e, u, l, _, _ := newTestEditor(t, ui.Dark)
	store := &memStore{values: map[string]json.RawMessage{}, subs: map[string][]func(){}}
	e.UsePreferences(store)
	a := openText(t, e, l, "router.cfg", "hostname r1\n")
	b := openText(t, e, l, "notes", "one\n")
	u.Layout()
	// The default panel is Files; the rail opens Docs.
	if e.sidebar.panel() != "files" || e.sidebar.Bounds.W != 300 {
		t.Fatalf("panel %q width %v", e.sidebar.panel(), e.sidebar.Bounds.W)
	}
	click(u, center(e.sidebar.tabs["documents"].Bounds), ui.ButtonLeft)
	u.Layout()
	rows := e.sidebar.docs.rows.Children
	if len(rows) != 2 {
		t.Fatalf("%d rows", len(rows))
	}
	if !strings.Contains(string(store.values[filesPrefKey]), `"panel":"documents"`) {
		t.Fatalf("not kept: %s", store.values[filesPrefKey])
	}
	if base, ext := splitName("router.cfg"); base != "router" || ext != "cfg" {
		t.Fatal(base, ext)
	}
	if base, ext := splitName(".profile"); base != ".profile" || ext != "" {
		t.Fatal(base, ext)
	}
	nativeuitest.Render(t, u, ui.Size{W: 1042, H: 719}, "sidebar-docs")
	// The geometry of the page: rail 43, list rows 26 from 3 px under a 28 px head.
	r0 := rows[0].(*docRow)
	if false || r0.Bounds.H != 26 || r0.Bounds.Y != e.sidebar.Bounds.Y+31 {
		t.Fatalf("row %+v sidebar %+v", r0.Bounds, e.sidebar.Bounds)
	}
	// A click activates a tab; the keyboard moves and chooses.
	if e.active != b {
		t.Fatal("b should be active")
	}
	click(u, center(r0.Bounds), ui.ButtonLeft)
	if e.active != a {
		t.Fatal("click did not activate")
	}
	u.Ctx.Focus(e.sidebar.docs.rows.Children[0])
	u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyArrowDown})
	u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyEnter})
	if e.active != b {
		t.Fatal("Enter did not activate")
	}
	u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyEscape})
	if u.Focus() != e.view {
		t.Fatal("Escape should return to the text")
	}
	// Clicking the open panel's tab closes it; the rail stays.
	click(u, center(e.sidebar.tabs["documents"].Bounds), ui.ButtonLeft)
	u.Layout()
	if !e.sidebar.prefs.Collapsed || e.sidebar.Bounds.W != 44 {
		t.Fatalf("not collapsed: %+v", e.sidebar.Bounds)
	}
	click(u, center(e.sidebar.tabs["documents"].Bounds), ui.ButtonLeft)
	u.Layout()
	// Dragging the edge resizes, within 220..600, and is kept on release.
	edge := e.sidebar.resize.Bounds
	u.Dispatch(&ui.Event{Kind: ui.MouseDown, Pos: center(edge), Button: ui.ButtonLeft, Clicks: 1})
	u.Dispatch(&ui.Event{Kind: ui.MouseMove, Pos: ui.Point{X: 401, Y: edge.Y + 10}})
	u.Dispatch(&ui.Event{Kind: ui.MouseUp, Pos: ui.Point{X: 401, Y: edge.Y + 10}, Button: ui.ButtonLeft})
	u.Layout()
	if e.sidebar.Bounds.W != 400 || !strings.Contains(string(store.values[filesPrefKey]), `"width":400`) {
		t.Fatalf("width %v %s", e.sidebar.Bounds.W, store.values[filesPrefKey])
	}
	u.Ctx.Focus(e.sidebar.resize)
	u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyEnd})
	u.Layout()
	if e.sidebar.Bounds.W != 600 {
		t.Fatalf("End: %v", e.sidebar.Bounds.W)
	}
	// The dock button moves it right of the document.
	click(u, center(e.sidebar.dock.Bounds), ui.ButtonLeft)
	u.Layout()
	if e.sidebar.Bounds.X < e.body.Bounds.Right() || e.sidebar.resize.Bounds.X != e.sidebar.Bounds.X+1 {
		t.Fatalf("not docked right: %+v body %+v", e.sidebar.Bounds, e.body.Bounds)
	}
	// Another window's change is followed; turning tabs off hides them, all
	// three hide the sidebar.
	store.Set(filesPrefKey, map[string]any{"panel": "files", "width": 250, "dock": "left"})
	u.Layout()
	if e.sidebar.panel() != "files" || e.sidebar.Bounds.W != 250 || e.sidebar.Bounds.X != 1 || e.sidebar.rail.Bounds.X != 1 {
		t.Fatalf("not followed: %+v", e.sidebar.Bounds)
	}
	store.Set(prefKey, map[string]any{"sidebarPanels": map[string]bool{"files": false}})
	u.Layout()
	if e.sidebar.panel() != "documents" || !e.sidebar.tabs["files"].Hidden {
		t.Fatal("files should be off")
	}
	store.Set(prefKey, map[string]any{"sidebarPanels": map[string]bool{"files": false, "documents": false, "connections": false}})
	u.Layout()
	if !e.sidebar.Hidden || e.body.Bounds.X > 2 {
		t.Fatalf("sidebar should be gone: body %+v", e.body.Bounds)
	}
}

// The right-click menu of a row is the tab menu.
func TestDocumentListMenuIsTheTabMenu(t *testing.T) {
	e, u, l, _, _ := newTestEditor(t, ui.Dark)
	openText(t, e, l, "a.txt", "a\n")
	e.sidebar.open("documents")
	u.Layout()
	r := e.sidebar.docs.rows.Children[0].(*docRow)
	click(u, center(r.Bounds), ui.ButtonRight)
	svg := nativeuitest.SVG(u, ui.Size{W: 1042, H: 719})
	if !strings.Contains(svg, "Close other tabs in this view") || !strings.Contains(svg, "Copy path") {
		t.Fatal("the tab menu did not open")
	}
}

func TestDetachedEditorSidebarLayoutStaysInItsWindow(t *testing.T) {
	store := &memStore{values: map[string]json.RawMessage{}, subs: map[string][]func(){}}
	main, _, _, _, _ := newTestEditor(t, ui.Light)
	main.UsePreferences(store)
	main.sidebar.swapDock()
	main.sidebar.show("documents")
	original := string(store.Raw(filesPrefKey))

	detached, _, _, _, _ := newTestEditor(t, ui.Dark)
	detached.useEditorPreferences(store)
	if detached.sidebar.prefs.Dock != "left" || detached.sidebar.panel() != "files" {
		t.Fatalf("detached window inherited the main layout: %+v", detached.sidebar.prefs)
	}
	detached.sidebar.show("connections")
	detached.sidebar.setWidth(450)
	detached.sidebar.remember()
	if string(store.Raw(filesPrefKey)) != original || main.sidebar.panel() != "documents" {
		t.Fatal("detached changes overwrote the main editor layout")
	}
	main.sidebar.show("files")
	if detached.sidebar.panel() != "connections" || detached.sidebar.prefs.Width != 450 {
		t.Fatal("main layout changes overwrote the detached editor layout")
	}
	if err := store.Set(prefKey, map[string]any{"wordWrap": true}); err != nil {
		t.Fatal(err)
	}
	if !main.wordWrap || !detached.wordWrap {
		t.Fatal("normal editing preferences must still reach both windows")
	}
}

func TestCompactEditorSidebarAtDetachedMinimum(t *testing.T) {
	for _, theme := range []ui.Theme{ui.Light, ui.Dark} {
		e, u, loop, _, _ := newTestEditor(t, theme)
		store := &memStore{values: map[string]json.RawMessage{}, subs: map[string][]func(){}}
		e.useEditorPreferences(store)
		first := openText(t, e, loop, "first.cfg", "hostname first\n")
		second := openText(t, e, loop, "second.cfg", "hostname second\n")
		s := e.sidebar
		s.show("documents")
		s.setWidth(410)
		s.remember()
		u.Ctx.Focus(s.docs.rows.Children[0])
		size := ui.Size{W: 640, H: 400}
		u.Resize(size)
		if !s.collapsed() || s.Bounds.W != 44 || u.Focus() != s.tabs["documents"] || s.prefs.Collapsed {
			t.Fatalf("compact initial state: collapsed=%v width=%v focus=%T prefs=%+v", s.collapsed(), s.Bounds.W, u.Focus(), s.prefs)
		}
		nativeuitest.Render(t, u, size, "editor-compact-closed-"+theme.Name)
		u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyEnter})
		if !s.drawer() || s.Bounds.W != 360 || !s.resize.Hidden || s.Bounds.Y != e.Bounds.Y || s.Bounds.H != e.Bounds.H || e.body.Bounds.W <= 500 {
			t.Fatalf("drawer=%+v body=%+v resizeHidden=%v", s.Bounds, e.body.Bounds, s.resize.Hidden)
		}
		nativeuitest.Render(t, u, size, "editor-compact-docs-"+theme.Name)
		u.Ctx.Focus(s.docs.rows.Children[0])
		u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyEnter})
		if e.active != first || !s.collapsed() || u.Focus() != e.view {
			t.Fatal("choosing a Docs row did not return to the document")
		}
		click(u, center(s.tabs["documents"].Bounds), ui.ButtonLeft)
		u.Ctx.Focus(s.docs.rows.Children[1])
		u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyEscape})
		if !s.collapsed() || u.Focus() != e.view || e.active == second {
			t.Fatal("Escape changed the active document or lost text focus")
		}
		u.Ctx.Focus(s.tabs["documents"])
		u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyEnd})
		if !s.drawer() || s.panel() != "files" || u.Focus() != s.tabs["files"] {
			t.Fatal("End did not open and focus Files")
		}
		u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyEscape})
		if !s.collapsed() || u.Focus() != s.tabs["files"] {
			t.Fatal("sidebar Escape did not focus its reopen tab")
		}
		u.Resize(ui.Size{W: 681, H: 450})
		if s.compact || s.collapsed() || s.Bounds.W != 410 || s.resize.Hidden {
			t.Fatalf("wide layout was not restored: %+v", s.prefs)
		}
		s.toggle() // A deliberately closed wide sidebar stays closed.
		u.Resize(ui.Size{W: 680, H: 450})
		click(u, center(s.tabs["documents"].Bounds), ui.ButtonLeft)
		s.swapDock()
		if !s.drawer() || s.Bounds.Right() != e.Bounds.Right() {
			t.Fatal("compact drawer did not follow its dock")
		}
		u.Resize(ui.Size{W: 900, H: 600})
		if !s.collapsed() || s.prefs.Width != 410 || store.Raw(filesPrefKey) != nil {
			t.Fatal("compact use altered the saved wide or main-window layout")
		}
	}
}
