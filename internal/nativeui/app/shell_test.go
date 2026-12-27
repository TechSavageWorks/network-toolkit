package app

import (
	"os"
	"strings"
	"testing"

	"networktoolkit/internal/nativeui"
)

// windowsOnly are the entries the Linux edition's web page does not have.
var windowsOnly = map[string]bool{"troubleshoot": true}

// The sidebar must list the same groups and entries as the web page.
func TestNavigationMatchesThePage(t *testing.T) {
	b, err := os.ReadFile("../../../web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	for _, g := range Navigation {
		if !strings.Contains(src, "['"+g.Label+"',[") {
			t.Errorf("group %s is not in renderNavigation", g.Label)
		}
		for _, it := range g.Items {
			if !windowsOnly[it.ID] && !strings.Contains(src, "'"+it.Name+"','"+it.Icon+"']") {
				t.Errorf("%s (%s) is not in renderNavigation", it.Name, it.Icon)
			}
		}
	}
}

func TestShellSwitchesPages(t *testing.T) {
	Register("test-page", Page{Title: "Test page", Build: func(*Shell) nativeui.Widget { return nativeui.Text("hello", 12, 400, nativeui.ToneText) }})
	s := NewShell(nil, "0.0.0")
	if s.Active != "overview" {
		t.Fatalf("starts on %s", s.Active)
	}
	s.Show("test-page")
	if s.title.Text != "Test page" || len(s.slot.Children) != 1 {
		t.Fatal("page not shown")
	}
	s.Show("terminal")
	if s.title.Text != "Terminal" {
		t.Fatalf("placeholder title %q", s.title.Text)
	}
}

// The app chrome has no page title: the heading is the page's actions,
// from the left, hidden when there are none.
func TestHeadingIsTheActionsRow(t *testing.T) {
	var act *nativeui.Fixed
	Register("actions-page", Page{Title: "Actions", Description: "d", Actions: func(*Shell) nativeui.Widget {
		act = &nativeui.Fixed{Node: nativeui.Node{FixedW: 200, FixedH: 32}}
		return act
	}})
	s := NewShell(nil, "0.0.0")
	s.Show("actions-page")
	x := &nativeui.Ctx{Theme: nativeui.Dark}
	if s.heading.Hidden || !s.titles.Hidden {
		t.Fatal("heading shows titles or hides actions")
	}
	if m := s.heading.Measure(x, nativeui.Size{W: 800}); m.H != 32+headingBottom {
		t.Fatalf("heading height %v", m.H)
	}
	s.heading.Layout(x, nativeui.Rect{W: 800, H: 37})
	if act.Bounds.X != 0 || act.Bounds.W != 200 {
		t.Fatalf("actions at %v", act.Bounds)
	}
	s.SetHeading("", "SFTP", "")
	if s.title.Text != "SFTP" {
		t.Fatal("SetHeading")
	}
	s.Show("overview")
	if s.heading.actions != nil || !s.heading.Hidden {
		t.Fatal("actions kept, or an empty heading shown, on another page")
	}
}

func TestEveryPageUsesWorkspacePadding(t *testing.T) {
	Register("bleed-page", Page{Title: "Bleed", FullBleed: true})
	s := NewShell(nil, "0.0.0")
	for _, id := range []string{"bleed-page", "overview"} {
		s.Show(id)
		if p := s.content.Style.Padding; p.Top != 8 || p.Left != 10 || p.Right != 10 || p.Bottom != 8 {
			t.Fatalf("%s padding %+v", id, p)
		}
	}
	if s.footWrap.Hidden {
		t.Fatal("overview hides the footer")
	}
	s.Show("bleed-page")
	if !s.footWrap.Hidden {
		t.Fatal("a full-bleed page shows the footer")
	}
}

func TestFullBleedFooterAndPaddingOverride(t *testing.T) {
	pad := nativeui.Uniform(5)
	Register("bleed-foot", Page{Title: "F", FullBleed: true, Footer: true, Padding: &pad})
	s := NewShell(nil, "0.0.0")
	s.Show("bleed-foot")
	if s.footWrap.Hidden || s.content.Style.Padding != pad {
		t.Fatalf("footer hidden %v padding %+v", s.footWrap.Hidden, s.content.Style.Padding)
	}
}

// The navigation: 218 px, 196 px up to 1200 px, the 64 px rail when
// collapsed, and a drawer from the heading's button at 1100 px or less.
func TestNavigationFormsFollowTheWindow(t *testing.T) {
	s := NewShell(nil, "0.0.0")
	u := nativeui.NewUI(nativeui.Dark, nil, s)
	lay := func(w, h float64) {
		u.Resize(nativeui.Size{W: w, H: h})
		u.Layout()
	}
	lay(1280, 800)
	if s.side.Bounds.W != 218 || s.content.Bounds.X != 218 || s.footWrap.Hidden || !s.navSlot.Hidden {
		t.Fatalf("wide: side %v content %v", s.side.Bounds, s.content.Bounds)
	}
	lay(1150, 800)
	if s.side.Bounds.W != 196 {
		t.Fatalf("mid: side %v", s.side.Bounds)
	}
	s.SetNavigationCollapsed(true)
	lay(1280, 800)
	if s.side.Bounds.W != 64 || !s.labels[0].Hidden || s.brand.toggle.Label != "Expand navigation" {
		t.Fatalf("rail: side %v", s.side.Bounds)
	}
	s.divider.Event(&u.Ctx, &nativeui.Event{Kind: nativeui.MouseDown, Clicks: 2})
	lay(1280, 800)
	if s.collapsed || s.side.Bounds.W != 218 {
		t.Fatal("a double click on the edge did not expand")
	}
	lay(1050, 600)
	if s.content.Bounds.X != 0 || s.navSlot.Hidden || s.heading.navSlot == nil || !s.footWrap.Hidden {
		t.Fatalf("narrow: content %v slot hidden %v foot hidden %v", s.content.Bounds, s.navSlot.Hidden, s.footWrap.Hidden)
	}
	s.menuBtn.OnClick()
	lay(1050, 600)
	if !s.drawer || s.side.Bounds.X != 0 || s.Children[len(s.Children)-1] != nativeui.Widget(s.side) {
		t.Fatal("the drawer did not open over the page")
	}
	s.Show("overview")
	if s.drawer {
		t.Fatal("choosing a page left the drawer open")
	}
	lay(1280, 800)
	if s.narrow || !s.navSlot.Hidden {
		t.Fatal("wide again")
	}
}

func TestPostWaitsForTheWindowAndKeepsOrder(t *testing.T) {
	s := NewShell(nil, "0.0.0")
	var got []int
	done := make(chan struct{})
	go func() { s.Post(func() { got = append(got, 1) }); close(done) }()
	<-done
	s.Post(func() { got = append(got, 2) })
	if len(got) != 0 {
		t.Fatal("ran before the window existed")
	}
	s.SetPost(func(fn func()) { fn() })
	s.Post(func() { got = append(got, 3) })
	if len(got) != 3 || got[0] != 1 || got[2] != 3 {
		t.Fatalf("order %v", got)
	}
}

// Pages grouped under one sidebar entry light it up, and the entry opens
// the page its function chooses (Test a target opens the last test used).
func TestNavGroupsAndOpenTarget(t *testing.T) {
	for _, id := range []string{"group-a", "group-b"} {
		id := id
		Register(id, Page{Title: id, Build: func(*Shell) nativeui.Widget { return nativeui.Text(id, 12, 400, nativeui.ToneText) }})
		SetNavMember(id, "http")
	}
	last := "group-b"
	SetNavOpen("http", func(*Shell) string { return last })
	defer func() {
		delete(navMembers, "group-a")
		delete(navMembers, "group-b")
		delete(navOpen, "http")
	}()
	s := NewShell(nil, "0.0.0")
	var http *navButton
	var walk func(w nativeui.Widget)
	walk = func(w nativeui.Widget) {
		if b, ok := w.(*navButton); ok && b.item.ID == "http" {
			http = b
		}
		for _, c := range w.Base().Children {
			walk(c)
		}
	}
	walk(s)
	if http == nil {
		t.Fatal("no Test a website entry")
	}
	for _, id := range []string{"group-a", "group-b"} {
		s.Show(id)
		if !http.active() {
			t.Errorf("entry not lit on %s", id)
		}
	}
	s.Show("overview")
	if http.active() {
		t.Error("entry lit on another page")
	}
	http.open()
	if s.Active != "group-b" {
		t.Fatalf("opened %s", s.Active)
	}
	last = ""
	http.open()
	if s.Active != "http" {
		t.Fatalf("empty choice opened %s", s.Active)
	}
}

func TestCollapsedRailSearchKeepsTargetAndKeyboard(t *testing.T) {
	s := NewShell(nil, "synthetic")
	var launches int
	s.OnSearch = func() { launches++ }
	canvas := &textCanvas{}
	u := nativeui.NewUI(nativeui.Dark, &testHost{c: canvas}, s)
	u.Resize(nativeui.Size{W: 1280, H: 800})
	u.Layout()
	button := s.search
	button.Paint(&u.Ctx, canvas)
	if button.IconOnly || len(canvas.texts) != 1 || canvas.texts[0] != "Search" {
		t.Fatalf("expanded search face: icon-only %v, text %v", button.IconOnly, canvas.texts)
	}
	s.SetNavigationCollapsed(true)
	u.Layout()
	canvas.texts = nil
	button.Paint(&u.Ctx, canvas)
	if !button.IconOnly || button.Icon != "search" || len(canvas.texts) != 0 {
		t.Fatalf("collapsed face: icon-only %v, icon %q, drawn text %v", button.IconOnly, button.Icon, canvas.texts)
	}
	iconBounds := button.Bounds
	// Compare the original word face in the same 64 px rail; the rail
	// can constrain either face more than the expanded sidebar.
	button.IconOnly, button.Icon = false, ""
	u.Resize(nativeui.Size{W: 1280, H: 800})
	u.Layout()
	wordBounds := button.Bounds
	button.IconOnly, button.Icon = true, "search"
	if iconBounds != wordBounds || !button.Focusable || button.Label != "Search tools and commands" || !strings.Contains(button.Tooltip, "Ctrl+Shift+P") {
		t.Fatalf("compact search lost size or label: old %v, new %v, label %q", wordBounds, iconBounds, button.Label)
	}
	u.Ctx.Focus(button)
	u.Dispatch(&nativeui.Event{Kind: nativeui.KeyDown, Key: nativeui.KeyEnter})
	u.Dispatch(&nativeui.Event{Kind: nativeui.KeyDown, Key: nativeui.KeySpace})
	u.Dispatch(&nativeui.Event{Kind: nativeui.KeyDown, Key: nativeui.Key('P'), Mods: nativeui.ModCtrl | nativeui.ModShift})
	if launches != 3 {
		t.Fatalf("Enter, Space and Ctrl+Shift+P launched %d times; want 3", launches)
	}
}
