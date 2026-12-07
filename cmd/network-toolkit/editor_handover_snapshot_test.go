package main

import (
	"encoding/json"
	"os"
	"testing"

	"networktoolkit/internal/editorbuffer"
)

func TestEditorHandoverSnapshotIsBoundedReadOnlyAndLeaseScoped(t *testing.T) {
	a, _, path, lease := diskFixture(t)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if r := diskCall(a, a.token, lease, map[string]any{"action": "edit", "revision": 1, "from": 0, "to": 6, "text": "unsaved"}); r.Code != 200 {
		t.Fatal(r.Body.String())
	}
	request := func(revision uint64, limit int, kind string) map[string]any {
		return map[string]any{"action": "handover-snapshot", "revision": revision, "limit": limit, "kind": kind}
	}
	r := diskCall(a, a.token, lease, request(2, peerHandoverTextLimit, "history"))
	var snapshot editorbuffer.TransferSnapshot
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &snapshot) != nil || snapshot.Content != "unsaved\nλ😀\n" || len(snapshot.Undo) != 1 || snapshot.Undo[0] != "before\nλ😀\n" || !snapshot.Metadata.Dirty {
		t.Fatal("snapshot lost current text or undo", r.Code, r.Body.String())
	}
	for name, payload := range map[string]map[string]any{
		"stale revision":   request(1, peerHandoverTextLimit, "history"),
		"text too large":   request(2, 1, "text"),
		"oversized budget": request(2, peerHandoverTextLimit+1, "history"),
		"negative budget":  request(2, -1, "history"),
		"unknown mode":     request(2, 100, "unbounded"),
	} {
		t.Run(name, func(t *testing.T) {
			if r := diskCall(a, a.token, lease, payload); r.Code < 400 {
				t.Fatal("invalid snapshot accepted", r.Code, r.Body.String())
			}
		})
	}
	if r := diskCall(a, a.token, lease+1, request(2, peerHandoverTextLimit, "history")); r.Code != 409 {
		t.Fatal("snapshot bypassed ownership", r.Code)
	}
	if r := diskCall(a, "", lease, request(2, peerHandoverTextLimit, "history")); r.Code < 400 {
		t.Fatal("snapshot bypassed authentication")
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(before) {
		t.Fatal("taking a hand-over snapshot wrote the file", err)
	}
}

func TestEditorHandoverConditionalReleaseKeepsLateEdits(t *testing.T) {
	a, _, _, lease := diskFixture(t)
	route := "/api/editor-views/documents/"+editorFixtureUID+"/release"
	release := func(l, revision uint64) int {
		return editorHTTP(a, a.token, route, map[string]uint64{"lease": l, "expectedRevision": revision}).Code
	}
	if r := diskCall(a, a.token, lease, map[string]any{"action": "edit", "revision": 1, "from": 0, "to": 0, "text": "late "}); r.Code != 200 {
		t.Fatal(r.Body.String())
	}
	if release(lease, 1) != 409 || release(lease+1, 2) != 409 {
		t.Fatal("a stale snapshot or lease released the buffer")
	}
	r := diskCall(a, a.token, lease, map[string]any{"action": "handover-snapshot", "revision": 2, "limit": 512, "kind": "history"})
	var snap editorbuffer.TransferSnapshot
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &snap) != nil || snap.Content != "late before\nλ😀\n" {
		t.Fatalf("the editor lost the newer text: %s", r.Body.String())
	}
	if release(lease, 2) != 200 || release(lease, 2) != 200 {
		t.Fatal("exact-revision release or its retry failed")
	}
}
