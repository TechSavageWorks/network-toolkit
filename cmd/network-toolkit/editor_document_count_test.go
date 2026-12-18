package main

import (
	"fmt"
	"testing"
)

// Owner report (2026-12-18): after 12 documents a window's new tabs could not
// take text, pasting or dropped files. One window must open far more.
func TestEditorWindowOpensManyNewDocuments(t *testing.T) {
	a, m, _ := editorFixture(t)
	const want = 40
	for i := 0; i < want; i++ {
		s := editorFixtureBatch().Documents[0]
		s.UID = fmt.Sprintf("11111111-1111-4111-8111-%012x", i+1)
		s.ID = fmt.Sprintf("local-fixture-%d", i)
		s.Content, s.Original, s.Saved, s.Dirty = "", "", "", false
		s.Undo, s.Redo, s.EditRevision = nil, nil, 0
		r := editorHTTP(a, a.token, "/api/editor-views/buffers/open", map[string]any{"document": s, "mode": "draft"})
		if r.Code != 202 {
			t.Fatalf("new document %d refused: %d %s", i+1, r.Code, r.Body.String())
		}
	}
	m.mu.Lock()
	n := len(m.documents)
	m.mu.Unlock()
	if n != want {
		t.Fatalf("documents held = %d, want %d", n, want)
	}
	if editorWindowDocumentLimit < 500 || editorDocumentCountLimit < editorWindowDocumentLimit || editorSessionTabLimit < editorWindowDocumentLimit {
		t.Fatal("editor document limits must stay far above real use")
	}
}
