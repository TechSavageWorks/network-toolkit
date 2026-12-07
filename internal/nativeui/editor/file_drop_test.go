package editor

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"networktoolkit/internal/editorbuffer"
	ui "networktoolkit/internal/nativeui"
)

type dropFixtureBackend struct {
	*fakeBackend
	uploadsMu sync.Mutex
	uploads   map[string]*bytes.Buffer
}

func (f *dropFixtureBackend) Open(ctx context.Context, id Identity, mode string, remote map[string]any) (uint64, error) {
	if mode != "upload" {
		return f.fakeBackend.Open(ctx, id, mode, remote)
	}
	if filepath.IsAbs(id.Path) || id.Binding.Kind != "localDraft" || !id.Untitled || id.Source != "Desktop import" {
		return 0, errors.New("drop must open a named draft, not the disk source")
	}
	f.uploadsMu.Lock()
	f.uploads[id.UID] = &bytes.Buffer{}
	f.uploadsMu.Unlock()
	return f.fakeBackend.Open(ctx, id, "draft", remote)
}

func (f *dropFixtureBackend) Buffer(ctx context.Context, uid string, req Request, out any) error {
	switch req.Action {
	case "import-chunk":
		f.uploadsMu.Lock()
		defer f.uploadsMu.Unlock()
		b := f.uploads[uid]
		if b == nil || int64(b.Len()) != req.Offset {
			return errors.New("invalid import chunk")
		}
		_, err := b.Write(req.Data)
		return err
	case "import-finish":
		f.uploadsMu.Lock()
		defer f.uploadsMu.Unlock()
		b := f.uploads[uid]
		if b == nil || int64(b.Len()) != req.Size {
			return errors.New("invalid final import length")
		}
		imp, err := editorbuffer.Import(ctx, b, "", nil)
		if err != nil {
			return err
		}
		f.mu.Lock()
		f.docs[uid].imp = imp
		f.mu.Unlock()
		delete(f.uploads, uid)
		return nil
	}
	return f.fakeBackend.Buffer(ctx, uid, req, out)
}

func TestNativeEditorExplorerDropImportsADraft(t *testing.T) {
	e, u, l, backend, _ := newTestEditor(t, ui.Dark)
	e.backend = &dropFixtureBackend{fakeBackend: backend, uploads: map[string]*bytes.Buffer{}}
	path := filepath.Join(t.TempDir(), "drop fixture.cfg")
	src := []byte("hostname fixture\r\ninterface 1/1/1\r\n")
	if err := os.WriteFile(path, src, 0600); err != nil {
		t.Fatal(err)
	}
	b := e.body.Bounds
	at := ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2}
	u.Dispatch(&ui.Event{Kind: ui.FileDrop, Pos: at, Files: []string{path, path}})
	l.pump(t, func() bool { return e.active != nil && !e.active.Loading })
	d := e.active
	if len(e.docs) != 1 || d.Name() != "drop fixture.cfg" || !d.Untitled || d.Dirty() || d.Format.EOL != "CRLF" {
		t.Fatalf("wrong imported document: %v, status %s", d, e.message.Text)
	}
	if got := backend.engineText(d.UID); got != strings.ReplaceAll(string(src), "\r\n", "\n") {
		t.Fatalf("wrong document content %q", got)
	}
	called := false
	e.pickSave = func(string) (string, error) { called = true; return "", errCancelled }
	e.Save(false)
	unchanged, err := os.ReadFile(path)
	if !called || err != nil || !bytes.Equal(unchanged, src) {
		t.Fatal("Save must ask for a path and not touch the dropped source")
	}

	u.Dispatch(&ui.Event{Kind: ui.FileDrop, Pos: at, Files: []string{filepath.Dir(path)}})
	l.pump(t, func() bool { return !e.fileDropBusy })
	if len(e.docs) != 1 || !strings.Contains(e.message.Text, "is a folder") {
		t.Fatal("a folder must not create or replace a tab")
	}
}

func TestNativeEditorExplorerDropOnStatusBar(t *testing.T) {
	e, u, l, backend, _ := newTestEditor(t, ui.Dark)
	e.backend = &dropFixtureBackend{fakeBackend: backend, uploads: map[string]*bytes.Buffer{}}
	dir := t.TempDir()
	a, b := filepath.Join(dir, "first.cfg"), filepath.Join(dir, "second.cfg")
	for _, path := range []string{a, b} {
		if err := os.WriteFile(path, []byte("fixture\r\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	area := e.message.Bounds
	at := ui.Point{X: area.X + area.W/2, Y: area.Y + area.H/2}
	if !u.Ctx.PointerWithin(e, at) || e.acceptsFileDrop(&u.Ctx, at) {
		t.Fatal("fixture did not select editor chrome outside the document")
	}
	u.Dispatch(&ui.Event{Kind: ui.FileDrop, Pos: at, Files: []string{a, b}})
	l.pump(t, func() bool { return len(e.docs) == 2 && !e.docs[0].Loading && !e.docs[1].Loading })
	if e.docs[0].Name() != "first.cfg" || e.docs[1].Name() != "second.cfg" || !e.docs[0].Untitled || !e.docs[1].Untitled {
		t.Fatal("status-area drop did not open the two imported drafts in order")
	}
}

func TestNativeEditorDropStreamsBoundedExactBytes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "large fixture.cfg")
	want := bytes.Repeat([]byte("hostname fixture\r\n"), 70000)
	if err := os.WriteFile(path, want, 0600); err != nil {
		t.Fatal(err)
	}
	var got bytes.Buffer
	chunks, finishes := 0, 0
	err := streamDroppedFile(context.Background(), path, func(r Request) error {
		if r.Action == "import-finish" {
			finishes++
			if r.Size != int64(len(want)) {
				return errors.New("wrong finish length")
			}
			return nil
		}
		chunks++
		if r.Action != "import-chunk" || r.Offset != int64(got.Len()) || len(r.Data) > 1<<20 {
			return errors.New("invalid import chunk")
		}
		_, err := got.Write(r.Data)
		return err
	})
	if err != nil || chunks < 2 || finishes != 1 || !bytes.Equal(got.Bytes(), want) {
		t.Fatalf("incomplete stream, chunks %d, finish %d, error %v", chunks, finishes, err)
	}
}
