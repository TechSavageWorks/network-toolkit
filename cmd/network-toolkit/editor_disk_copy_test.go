package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf16"

	"networktoolkit/internal/editorbuffer"
)

func TestDiskEditorSaveCopyExactRevisionAndOwnership(t *testing.T) {
	a, m, source, lease := diskFixture(t)
	edit := diskCall(a, a.token, lease, map[string]any{"action": "edit", "revision": 1, "from": 0, "to": 6, "text": "after"})
	var meta editorbuffer.Metadata
	if edit.Code != 200 || json.Unmarshal(edit.Body.Bytes(), &meta) != nil {
		t.Fatalf("edit: %d %s", edit.Code, edit.Body)
	}
	dest := filepath.Join(filepath.Dir(source), "independent.txt")
	req := map[string]any{"action": "save-copy", "revision": meta.Revision, "path": dest, "format": editorbuffer.Format{Encoding: "UTF-16LE", BOM: true, EOL: "CRLF"}}
	m.mu.Lock()
	grant := m.documents[editorFixtureUID]
	snap, owner := grant.snapshot, grant.owner
	m.mu.Unlock()
	result := diskCall(a, a.token, lease, req)
	if result.Code != 200 {
		t.Fatalf("save copy: %d %s", result.Code, result.Body)
	}
	raw, _ := os.ReadFile(dest)
	want := []byte{0xff, 0xfe}
	for _, u := range utf16.Encode([]rune("after\r\nλ😀\r\n")) {
		want = append(want, byte(u), byte(u>>8))
	}
	original, _ := os.ReadFile(source)
	if !bytes.Equal(raw, want) || string(original) != "before\r\nλ😀\r\n" {
		t.Fatalf("copy %x; source %q", raw, original)
	}
	m.mu.Lock()
	if grant.owner != owner || grant.lease != lease || !reflect.DeepEqual(snap, grant.snapshot) {
		t.Error("copy changed the open document grant")
	}
	m.mu.Unlock()
	result = diskCall(a, a.token, lease, map[string]any{"action": "undo", "revision": meta.Revision})
	if result.Code != 200 || !strings.Contains(result.Body.String(), `"dirty":false`) {
		t.Fatalf("copy replaced saved baseline or lost undo: %d %s", result.Code, result.Body)
	}
}

func TestDiskEditorSaveCopyRefusesUnsafeDestinations(t *testing.T) {
	a, _, source, lease := diskFixture(t)
	dest := filepath.Join(filepath.Dir(source), "existing.txt")
	const original = "existing content"
	if err := os.WriteFile(dest, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	req := map[string]any{"action": "save-copy", "revision": 1, "path": dest, "format": editorbuffer.Format{Encoding: "UTF-8", EOL: "CRLF"}}
	if r := diskCall(a, a.token, lease+1, req); r.Code != 409 {
		t.Fatal("stale lease accepted", r.Code, r.Body)
	}
	req["revision"] = 2
	if r := diskCall(a, a.token, lease, req); r.Code != 409 {
		t.Fatal("stale revision accepted", r.Code, r.Body)
	}
	req["revision"], req["path"] = 1, source
	if r := diskCall(a, a.token, lease, req); r.Code != 409 {
		t.Fatal("source accepted", r.Code, r.Body)
	}
	alias := filepath.Join(filepath.Dir(source), "source-alias.txt")
	if err := os.Link(source, alias); err == nil {
		req["path"] = alias
		if r := diskCall(a, a.token, lease, req); r.Code != 409 {
			t.Fatal("source alias accepted", r.Code, r.Body)
		}
	}
	req["path"] = dest
	r := diskCall(a, a.token, lease, req)
	var prompt struct {
		ExistingHash string
	}
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &prompt) != nil || prompt.ExistingHash == "" {
		t.Fatalf("destination did not ask for replacement: %d %s", r.Code, r.Body)
	}
	if raw, _ := os.ReadFile(dest); string(raw) != original {
		t.Fatal("replaced before confirmation")
	}
	if err := os.WriteFile(dest, []byte("external change"), 0600); err != nil {
		t.Fatal(err)
	}
	req["copyIfHash"] = prompt.ExistingHash
	if r = diskCall(a, a.token, lease, req); r.Code != 409 {
		t.Fatal("changed destination accepted", r.Code, r.Body)
	}
	if raw, _ := os.ReadFile(dest); string(raw) != "external change" {
		t.Fatal("lost external change")
	}
	delete(req, "copyIfHash")
	r = diskCall(a, a.token, lease, req)
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &prompt) != nil || prompt.ExistingHash == "" {
		t.Fatalf("new destination confirmation missing: %d %s", r.Code, r.Body)
	}
	req["copyIfHash"] = prompt.ExistingHash
	if r = diskCall(a, a.token, lease, req); r.Code != 200 {
		t.Fatal("confirmed replacement failed", r.Code, r.Body)
	}
	if raw, _ := os.ReadFile(dest); string(raw) != "before\r\nλ😀\r\n" {
		t.Fatalf("wrong replacement bytes %q", raw)
	}
}

func TestDiskEditorSaveCopyKeepsMixedEndingsAndBOMAcrossChunks(t *testing.T) {
	original := "\xef\xbb\xbf" + strings.Repeat("alpha\r\nλ\nbeta\rgamma\r\n", 100000)
	f := openMixed(t, original)
	dest := filepath.Join(filepath.Dir(f.path), "mixed-copy.txt")
	f.call(map[string]any{"action": "save-copy", "revision": f.revision, "path": dest, "format": f.format})
	raw, err := os.ReadFile(dest)
	if err != nil || string(raw) != original {
		t.Fatalf("mixed copy differs from its %d original bytes (copied %d): %v", len(original), len(raw), err)
	}
}
