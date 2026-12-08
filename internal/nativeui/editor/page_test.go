package editor

import (
	"os"
	"path/filepath"
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/nativeuitest"
)

// newTestEditor puts an editor in a window of the reference size (the web
// page's editor window at 1280 x 800 is 1042 x 719).
func newTestEditor(t *testing.T, theme ui.Theme) (*Editor, *ui.UI, *loop, *fakeBackend, *nativeuitest.Host) {
	nativeuitest.LoadIcons(t)
	f, l := newFake(), newLoop()
	e := NewEditor(f, l.post)
	h := nativeuitest.NewHost()
	root := &ui.Box{Node: ui.Node{Children: []ui.Widget{e}}, Axis: ui.AxisColumn, Align: ui.AlignStretch}
	u := ui.NewUI(theme, h, root)
	u.Resize(ui.Size{W: 1042, H: 719})
	e.x = &u.Ctx
	return e, u, l, f, h
}

func typeText(u *ui.UI, s string) {
	for _, r := range s {
		if r == '\n' {
			u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyEnter})
			continue
		}
		u.Dispatch(&ui.Event{Kind: ui.Char, Rune: r})
	}
}

func TestEditorTypesSavesAndRendersLikeThePage(t *testing.T) {
	for _, theme := range []ui.Theme{ui.Dark, ui.Light} {
		e, u, l, f, h := newTestEditor(t, theme)
		nativeuitest.Render(t, u, ui.Size{W: 1042, H: 719}, "empty-"+theme.Name)
		e.New()
		l.pump(t, func() bool { return e.active != nil && !e.active.Loading })
		u.Layout()
		if u.Focus() != e.view {
			t.Fatal("the new document does not have the keyboard")
		}
		sample := "! synthetic switch configuration\nhostname lab-switch-01\nip domain-name example.com\n!\ninterface GigabitEthernet0/1\n description uplink to 192.0.2.10\n no shutdown\n!\nend"
		typeText(u, sample)
		l.pump(t, func() bool { return !e.active.Busy() })
		if got := f.engineText(e.active.UID); got != sample {
			t.Fatalf("engine holds %q", got)
		}
		if e.position.Text != "Ln 9, Col 4" || e.size.Text != "166 chars, 9 lines · Unsaved" {
			t.Fatalf("status %q %q", e.position.Text, e.size.Text)
		}
		// Select a word by double click on line 2 and copy it.
		u.Layout()
		nativeuitest.Render(t, u, ui.Size{W: 1042, H: 719}, "doc-"+theme.Name)
		e.active.Caret, e.active.Anchor = Pos{1, 9}, Pos{1, 22}
		e.view.Copy(&u.Ctx, false)
		if h.Clip != "lab-switch-01" {
			t.Fatalf("copied %q", h.Clip)
		}
		path := filepath.Join(t.TempDir(), "lab.cfg")
		e.pickSave = func(string) (string, error) { return path, nil }
		u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: 'S', Mods: ui.ModCtrl})
		l.pump(t, func() bool { return !e.active.Busy() })
		b, _ := os.ReadFile(path)
		if string(b) != sample || e.active.Dirty() || e.active.Name() != "lab.cfg" {
			t.Fatalf("saved %q dirty %v name %s (%s)", b, e.active.Dirty(), e.active.Name(), e.message.Text)
		}
		// Undo by shortcut goes back through the engine.
		u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: 'Z', Mods: ui.ModCtrl})
		l.pump(t, func() bool { return !e.active.Busy() })
		if s, _ := e.active.Line(8); s != "en" {
			t.Fatalf("after undo line 9 is %q", s)
		}
	}
}

func TestEditorClosesWithAQuestionForUnsavedText(t *testing.T) {
	e, u, l, _, _ := newTestEditor(t, ui.Dark)
	e.New()
	l.pump(t, func() bool { return e.active != nil && !e.active.Loading })
	typeText(u, "x")
	e.closeDoc(e.active)
	if len(u.Overlays()) != 1 || len(e.docs) != 1 {
		t.Fatal("no question before discarding")
	}
	nativeuitest.Render(t, u, ui.Size{W: 1042, H: 719}, "close-question")
	u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyEscape})
	if len(e.docs) != 1 {
		t.Fatal("Escape closed the document")
	}
	e.closeDoc(e.active)
	card := u.Overlays()[0].Widget.(*askCard)
	card.answer(true)
	l.pump(t, func() bool { return len(e.docs) == 0 })
	if e.message.Text != "No open documents." || e.tabs.Hidden || e.empty.Hidden {
		t.Fatalf("last close should leave the blank editor and New document strip: %q", e.message.Text)
	}
}

// TestTypingWithoutADocumentStartsOne: like the page, the empty editor is a
// text area; what is typed there becomes Untitled.txt.
func TestTypingWithoutADocumentStartsOne(t *testing.T) {
	e, u, l, _, _ := newTestEditor(t, ui.Light)
	if e.tabs.Hidden || e.empty.Hidden {
		t.Fatal("the blank text area and New document strip must both be available")
	}
	u.Ctx.Focus(e.empty)
	typeText(u, "abc")
	l.pump(t, func() bool { return len(e.docs) == 1 && !e.active.Loading && !e.active.Busy() && e.active.Units() == 3 })
	if len(e.docs) != 1 || e.active.Name() != "Untitled.txt" || !e.active.Dirty() {
		t.Fatalf("docs %d name %q", len(e.docs), e.active.Name())
	}
	if !e.empty.Hidden || e.tabs.Hidden {
		t.Fatal("the document replaces the blank area")
	}
}

// TestClosedLocalFilesAreRemembered: rememberClosedDocument records a saved
// local file the user closed, never an untitled or unsaved one.
func TestClosedLocalFilesAreRemembered(t *testing.T) {
	e, _, l, _, _ := newTestEditor(t, ui.Dark)
	var got []string
	e.onClosed = func(p string) { got = append(got, p) }
	path := filepath.Join(t.TempDir(), "kept.cfg")
	if err := os.WriteFile(path, []byte("hostname lab\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.OpenPath(path)
	l.pump(t, func() bool { return e.active != nil && !e.active.Loading })
	e.New()
	l.pump(t, func() bool { return e.active != nil && !e.active.Loading && e.active.Untitled })
	e.closeDoc(e.active)
	e.closeDoc(e.active)
	l.pump(t, func() bool { return len(e.docs) == 0 })
	if len(got) != 1 || got[0] != path {
		t.Fatalf("remembered %v", got)
	}
}
