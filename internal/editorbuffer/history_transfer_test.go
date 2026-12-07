package editorbuffer

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func TestBoundedSnapshotPreservesUndoRedoWithoutChangingSource(t *testing.T) {
	b := openTest(t, "saved 😀\n")
	for _, text := range []string{"first λ\n", "second 😀\n", "third\n"} {
		m := b.Metadata()
		if _, err := b.Edit(m.Revision, 0, m.Units, text); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := b.History(b.Metadata().Revision, false); err != nil {
		t.Fatal(err)
	}
	before := b.Metadata()
	snapshot, err := b.BoundedSnapshot(context.Background(), before.Revision, 1024, 80, true)
	if err != nil || snapshot.Metadata != before || snapshot.HistoryLost || snapshot.Content != "second 😀\n" || !reflect.DeepEqual(snapshot.Undo, []string{"saved 😀\n", "first λ\n"}) || !reflect.DeepEqual(snapshot.Redo, []string{"third\n"}) {
		t.Fatalf("snapshot %+v: %v", snapshot, err)
	}
	copy, err := FromHistory(context.Background(), t.TempDir(), before.Revision, snapshot.Content, "saved 😀\n", snapshot.Undo, snapshot.Redo)
	if err != nil {
		t.Fatal(err)
	}
	defer copy.Close()
	for _, redo := range []bool{false, false, true, true, true} {
		if _, err := copy.History(copy.Metadata().Revision, redo); err != nil {
			t.Fatal(err)
		}
		if _, err := b.History(b.Metadata().Revision, redo); err != nil {
			t.Fatal(err)
		}
		if textOf(t, copy) != textOf(t, b) || copy.Metadata().Dirty != b.Metadata().Dirty {
			t.Fatal("undo, redo or saved state changed after hand-over")
		}
	}
}

func TestBoundedSnapshotLimitsNeverTruncateTextOrHistory(t *testing.T) {
	b := openTest(t, "saved")
	if _, err := b.Edit(b.Metadata().Revision, 0, 5, "😀"); err != nil {
		t.Fatal(err)
	}
	before := b.Metadata()
	for _, limits := range []struct {
		bytes, entries int
		history        bool
	}{{4, 80, true}, {20, 0, true}, {20, 80, false}} {
		s, err := b.BoundedSnapshot(context.Background(), before.Revision, limits.bytes, limits.entries, limits.history)
		if err != nil || s.Content != "😀" || !s.HistoryLost || len(s.Undo) != 0 || len(s.Redo) != 0 {
			t.Fatal("history was truncated or content changed", s, err)
		}
	}
	if _, err := b.BoundedSnapshot(context.Background(), before.Revision, 3, 80, true); err == nil {
		t.Fatal("UTF-8 byte budget was not enforced")
	}
	if _, err := b.BoundedSnapshot(context.Background(), before.Revision-1, 100, 80, true); !errors.Is(err, ErrRevision) {
		t.Fatal("stale snapshot was accepted", err)
	}
	if b.Metadata() != before || textOf(t, b) != "😀" {
		t.Fatal("snapshot requests changed the original buffer")
	}
}
