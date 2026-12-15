package editor

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	ui "networktoolkit/internal/nativeui"
)

// heldDraftBackend exposes the interval between activating a new tab and
// receiving its first page. Clipboard and typing events must survive that
// interval, even when opening the backend takes longer than a key press.
type heldDraftBackend struct {
	*fakeBackend
	started chan struct{}
	release chan struct{}
	once    sync.Once
	openErr error
	callsMu sync.Mutex
	calls   []Request
}

func (b *heldDraftBackend) Open(ctx context.Context, id Identity, mode string, remote map[string]any) (uint64, error) {
	close(b.started)
	select {
	case <-b.release:
		if err := ctx.Err(); err != nil {
			return 0, err
		}
	case <-ctx.Done():
		return 0, ctx.Err()
	}
	if b.openErr != nil {
		return 0, b.openErr
	}
	return b.fakeBackend.Open(ctx, id, mode, remote)
}

func (b *heldDraftBackend) Buffer(ctx context.Context, uid string, req Request, out any) error {
	b.callsMu.Lock()
	b.calls = append(b.calls, req)
	b.callsMu.Unlock()
	return b.fakeBackend.Buffer(ctx, uid, req, out)
}

func (b *heldDraftBackend) resume() { b.once.Do(func() { close(b.release) }) }

func holdNextDraft(t *testing.T, e *Editor, f *fakeBackend) *heldDraftBackend {
	t.Helper()
	b := &heldDraftBackend{fakeBackend: f, started: make(chan struct{}), release: make(chan struct{})}
	e.backend = b
	t.Cleanup(func() {
		for _, d := range e.docs {
			d.cancel()
		}
		b.resume()
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, d := range f.docs {
			_ = d.imp.Buffer.Close()
		}
	})
	return b
}

func (b *heldDraftBackend) waitStarted(t *testing.T) {
	t.Helper()
	select {
	case <-b.started:
	case <-time.After(5 * time.Second):
		t.Fatal("new document did not start opening")
	}
}

func TestEditorNewDocumentImmediatePastePreservesInput(t *testing.T) {
	e, u, l, f, h := newTestEditor(t, ui.Dark)
	e.New()
	l.pump(t, func() bool { return e.active != nil && !e.active.Loading && !e.active.Busy() })
	previous := e.active
	const previousText = "Existing unsaved document."
	typeText(u, previousText)
	l.pump(t, func() bool { return !previous.Busy() })
	b := holdNextDraft(t, e, f)

	// Keep the same focused editor view, as Ctrl+N followed immediately by
	// Ctrl+V does in a native window. No first-page callback can run yet.
	u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: 'N', Mods: ui.ModCtrl})
	d := e.active
	if d == previous || len(e.docs) != 2 || !d.Loading || u.Focus() != e.view {
		t.Fatal("new document was not activated with the editor focused")
	}
	b.waitStarted(t)

	const firstClipboard = "IP address\tMAC address\r\n192.0.2.10\t02:00:00:00:00:10\r\ncafé 😀"
	const firstText = "IP address\tMAC address\n192.0.2.10\t02:00:00:00:00:10\ncafé 😀"
	h.Clip = firstClipboard
	u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: 'V', Mods: ui.ModCtrl})
	if h.Clip != firstClipboard {
		t.Fatal("pasting changed the clipboard")
	}
	u.Dispatch(&ui.Event{Kind: ui.Char, Rune: '!'})
	const secondClipboard = "\r\nSecond paste."
	const secondText = "\nSecond paste."
	h.Clip = secondClipboard
	u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyInsert, Mods: ui.ModShift})
	if h.Clip != secondClipboard {
		t.Fatal("Shift+Insert changed the clipboard")
	}

	b.resume()
	l.pump(t, func() bool { return !d.Loading && !d.Busy() })
	assertText := func(want string) {
		t.Helper()
		if got := f.engineText(d.UID); got != want {
			t.Fatalf("new document holds %q, want %q (error %q)", got, want, d.Err)
		}
		if got := f.engineText(previous.UID); got != previousText || !previous.Dirty() {
			t.Fatalf("previous unsaved document changed: %q, dirty %v", got, previous.Dirty())
		}
		if h.Clip != secondClipboard {
			t.Fatal("opening or editing the document changed the clipboard")
		}
	}
	assertText(firstText + "!" + secondText)

	// Each input keeps its usual undo boundary after the delayed open.
	for _, want := range []string{firstText + "!", firstText, ""} {
		u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: 'Z', Mods: ui.ModCtrl})
		l.pump(t, func() bool { return !d.Busy() })
		assertText(want)
	}
	for _, want := range []string{firstText, firstText + "!", firstText + "!" + secondText} {
		u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: 'Y', Mods: ui.ModCtrl})
		l.pump(t, func() bool { return !d.Busy() })
		assertText(want)
	}
}

func TestEditorNewDocumentFailedOpenPastePreservesOtherTab(t *testing.T) {
	e, u, l, f, h := newTestEditor(t, ui.Light)
	e.New()
	l.pump(t, func() bool { return e.active != nil && !e.active.Loading && !e.active.Busy() })
	previous := e.active
	const previousText = "Keep these unsaved notes."
	typeText(u, previousText)
	l.pump(t, func() bool { return !previous.Busy() })
	previousCaret, previousAnchor := previous.Caret, previous.Anchor
	b := holdNextDraft(t, e, f)
	b.openErr = errors.New("synthetic draft open failure")

	u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: 'N', Mods: ui.ModCtrl})
	d := e.active
	b.waitStarted(t)
	b.resume()
	l.pump(t, func() bool { return !d.Loading && !d.Busy() })
	if e.active != d || d == previous || d.Err == "" {
		t.Fatal("failed new draft did not retain its tab and report the open error")
	}

	const clipboard = "Keep this clipboard text.\r\n192.0.2.30\tready"
	h.Clip = clipboard
	u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: 'V', Mods: ui.ModCtrl})
	u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyInsert, Mods: ui.ModShift})
	l.pump(t, func() bool { return !d.Busy() && !previous.Busy() })
	if got := f.engineText(previous.UID); got != previousText || !previous.Dirty() {
		t.Fatalf("paste into failed draft changed previous unsaved document: %q, dirty %v", got, previous.Dirty())
	}
	if previous.Caret != previousCaret || previous.Anchor != previousAnchor {
		t.Fatal("paste into failed draft changed the previous document's selection")
	}
	if h.Clip != clipboard {
		t.Fatal("paste into failed draft changed the clipboard")
	}
	if e.active != d || e.view.Doc != d || len(e.docs) != 2 {
		t.Fatal("paste into failed draft changed the open tabs")
	}
}

func TestEditorNewDocumentPendingPasteStaysWithOriginalTab(t *testing.T) {
	e, u, l, f, h := newTestEditor(t, ui.Dark)
	e.New()
	l.pump(t, func() bool { return e.active != nil && !e.active.Loading && !e.active.Busy() })
	previous := e.active
	const previousText = "Original tab has unsaved notes."
	typeText(u, previousText)
	l.pump(t, func() bool { return !previous.Busy() })
	previousCaret, previousAnchor := previous.Caret, previous.Anchor
	b := holdNextDraft(t, e, f)

	u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: 'N', Mods: ui.ModCtrl})
	d := e.active
	b.waitStarted(t)
	const clipboard = "For the new draft only.\r\n192.0.2.40\tready"
	const pasted = "For the new draft only.\n192.0.2.40\tready"
	h.Clip = clipboard
	u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: 'V', Mods: ui.ModCtrl})
	e.activate(previous)
	// A delayed paste uses the clipboard captured at the key press, even
	// when both the selected tab and clipboard change before opening ends.
	const nextClipboard = "A later clipboard value."
	h.Clip = nextClipboard
	b.resume()
	l.pump(t, func() bool { return !d.Loading && !d.Busy() && !previous.Busy() })

	if got := f.engineText(d.UID); got != pasted {
		t.Fatalf("deferred paste holds %q in the original draft, want %q (error %q)", got, pasted, d.Err)
	}
	if got := f.engineText(previous.UID); got != previousText || !previous.Dirty() {
		t.Fatalf("deferred paste changed previous unsaved document: %q, dirty %v", got, previous.Dirty())
	}
	if previous.Caret != previousCaret || previous.Anchor != previousAnchor {
		t.Fatal("deferred paste changed the previous document's selection")
	}
	if e.active != previous || e.view.Doc != previous {
		t.Fatal("opening the draft changed the selected tab")
	}
	if h.Clip != nextClipboard {
		t.Fatal("deferred paste changed the current clipboard")
	}
}

func TestEditorNewDocumentPendingPasteCloseRequiresDiscard(t *testing.T) {
	for _, discard := range []bool{false, true} {
		name := "Escape retains queued input"
		if discard {
			name = "Discard releases delayed buffer"
		}
		t.Run(name, func(t *testing.T) {
			e, u, l, f, h := newTestEditor(t, ui.Dark)
			e.New()
			l.pump(t, func() bool { return e.active != nil && !e.active.Loading && !e.active.Busy() })
			previous := e.active
			const previousText = "Existing unsaved document stays open."
			typeText(u, previousText)
			l.pump(t, func() bool { return !previous.Busy() })
			b := holdNextDraft(t, e, f)
			f.mu.Lock()
			editsBefore := f.edits
			f.mu.Unlock()

			u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: 'N', Mods: ui.ModCtrl})
			d := e.active
			t.Cleanup(d.cancel)
			b.waitStarted(t)
			const clipboard = "Pending draft text.\r\n192.0.2.50\tready"
			const pasted = "Pending draft text.\n192.0.2.50\tready"
			h.Clip = clipboard
			u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: 'V', Mods: ui.ModCtrl})
			if !d.Dirty() {
				t.Fatal("queued paste is not treated as unsaved input")
			}
			e.closeDoc(d)
			if len(u.Overlays()) != 1 || len(e.docs) != 2 || e.active != d {
				t.Fatal("closing a loading draft with queued input did not ask to discard it")
			}
			u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyEscape})
			if len(u.Overlays()) != 0 || len(e.docs) != 2 || e.active != d || !d.Dirty() {
				t.Fatal("Escape did not preserve the loading draft and its pending input")
			}

			if discard {
				e.closeDoc(d)
				if len(u.Overlays()) != 1 {
					t.Fatal("second close did not ask before discarding queued input")
				}
				card, ok := u.Overlays()[0].Widget.(*askCard)
				if !ok {
					t.Fatal("close prompt is not a discard confirmation")
				}
				card.answer(true)
				if len(e.docs) != 1 || e.active != previous || e.view.Doc != previous {
					t.Fatal("discard did not leave the previous tab selected")
				}
			}

			b.resume()
			l.pump(t, func() bool { return !d.Loading && !d.Busy() && !previous.Busy() })
			if discard {
				f.mu.Lock()
				_, retained := f.docs[d.UID]
				edits := f.edits
				f.mu.Unlock()
				if retained || edits != editsBefore {
					t.Fatalf("discarded draft retained a buffer or received an edit: retained %v, edits %d, previously %d", retained, edits, editsBefore)
				}
				if d.ctx.Err() == nil {
					t.Fatal("discarded draft worker was not stopped")
				}
			} else if got := f.engineText(d.UID); got != pasted {
				t.Fatalf("Escape lost pending input: got %q, want %q", got, pasted)
			}
			if got := f.engineText(previous.UID); got != previousText || !previous.Dirty() {
				t.Fatalf("closing the new draft changed the previous unsaved document: %q, dirty %v", got, previous.Dirty())
			}
			if h.Clip != clipboard {
				t.Fatal("closing the new draft changed the clipboard")
			}
		})
	}
}

func TestEditorNewDocumentBlankEditorFirstPastePreservesInput(t *testing.T) {
	e, u, l, f, h := newTestEditor(t, ui.Light)
	b := holdNextDraft(t, e, f)
	u.Ctx.Focus(e.empty)
	const clipboard = "First paste from the empty editor.\r\ncafé 😀"
	const pasted = "First paste from the empty editor.\ncafé 😀"
	h.Clip = clipboard
	u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: 'V', Mods: ui.ModCtrl})
	d := e.active
	if d == nil || len(e.docs) != 1 || !d.Loading {
		t.Fatal("pasting into the blank editor did not create a loading draft")
	}
	b.waitStarted(t)
	u.Dispatch(&ui.Event{Kind: ui.Char, Rune: '!'})
	const nextClipboard = "A clipboard value copied after pasting."
	h.Clip = nextClipboard
	b.resume()
	l.pump(t, func() bool { return !d.Loading && !d.Busy() })
	if got := f.engineText(d.UID); got != pasted+"!" {
		t.Fatalf("blank editor paste and following typing produced %q, want %q", got, pasted+"!")
	}
	if !d.Dirty() || u.Focus() != e.view || h.Clip != nextClipboard {
		t.Fatal("first paste lost its unsaved state, editor focus, or current clipboard")
	}
	for _, want := range []string{pasted, ""} {
		u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: 'Z', Mods: ui.ModCtrl})
		l.pump(t, func() bool { return !d.Busy() })
		if got := f.engineText(d.UID); got != want {
			t.Fatalf("first paste undo produced %q, want %q", got, want)
		}
	}
}

func TestEditorNewDocumentReadyCallbackKeepsInputOrder(t *testing.T) {
	e, u, l, f, h := newTestEditor(t, ui.Dark)
	e.New()
	l.pump(t, func() bool { return e.active != nil && !e.active.Loading && !e.active.Busy() })
	previous := e.active
	const previousText = "Previous unsaved notes."
	typeText(u, previousText)
	l.pump(t, func() bool { return !previous.Busy() })
	b := holdNextDraft(t, e, f)

	u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: 'N', Mods: ui.ModCtrl})
	d := e.active
	b.waitStarted(t)
	const firstClipboard = "First queued paste.\r\ncafé 😀"
	const firstText = "First queued paste.\ncafé 😀"
	h.Clip = firstClipboard
	u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: 'V', Mods: ui.ModCtrl})
	u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: 'A', Mods: ui.ModCtrl})
	if d.Caret.Col >= 0 {
		t.Fatal("select all before the first page did not create an unknown end column")
	}

	b.resume()
	// Stop at the ready callback itself. Accepted input still has separate
	// callbacks in the UI queue, so Loading alone does not mean input is done.
	l.pump(t, func() bool { return !d.Loading })
	if d.openingInput != 1 || !d.Busy() {
		t.Fatal("the first input callback ran before the test reached the ready gap")
	}
	u.Dispatch(&ui.Event{Kind: ui.Char, Rune: '!'})
	const secondClipboard = "\r\nSecond queued paste."
	const secondText = "\nSecond queued paste."
	h.Clip = secondClipboard
	u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyInsert, Mods: ui.ModShift})

	savePicks := 0
	e.pickSave = func(string) (string, error) {
		savePicks++
		return "", nil
	}
	u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: 'S', Mods: ui.ModCtrl})
	u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: 'Z', Mods: ui.ModCtrl})
	if savePicks != 0 {
		t.Fatal("Save opened its picker before accepted input was applied")
	}
	l.pump(t, func() bool { return !d.Busy() })

	want := firstText + "!" + secondText
	if got := f.engineText(d.UID); got != want {
		t.Fatalf("ready-gap input produced %q, want %q (error %q)", got, want, d.Err)
	}
	if got := f.engineText(previous.UID); got != previousText || !previous.Dirty() {
		t.Fatalf("ready-gap input changed the previous unsaved document: %q, dirty %v", got, previous.Dirty())
	}
	if d.Caret != endAfter(Pos{}, want) || d.Anchor != d.Caret || d.openingInput != 0 || d.Err != "" {
		t.Fatalf("ready-gap input left an invalid selection or pending state: caret %v, anchor %v, pending %d, error %q", d.Caret, d.Anchor, d.openingInput, d.Err)
	}
	if h.Clip != secondClipboard {
		t.Fatal("ready-gap input changed the clipboard")
	}
	b.callsMu.Lock()
	defer b.callsMu.Unlock()
	edits := 0
	for _, req := range b.calls {
		switch req.Action {
		case "undo", "redo", "save", "save-copy":
			t.Fatalf("%s reached the backend before startup input was ready", req.Action)
		case "edit":
			edits++
			if req.From < 0 || req.To < req.From {
				t.Fatalf("unknown selection end became an invalid edit range: %d to %d", req.From, req.To)
			}
		}
	}
	if edits != 3 {
		t.Fatalf("backend received %d edits for three accepted inputs", edits)
	}
}
