package editor

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/engine"
	"networktoolkit/internal/nativeui/terminal"
)

func TestNativeDetachedEditSenderWaitsForFileReceipt(t *testing.T) {
	for _, outcome := range []string{"opened", "refused"} {
		t.Run(outcome, func(t *testing.T) {
			polls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-Session-Token") != "fixture-view" {
					t.Error("lost the detached capability")
				}
				switch r.URL.Path {
				case "/api/window-send/send":
					var sent map[string]string
					want := map[string]string{"kind": "remote", "window": "main", "session": "s1", "path": "/fixtures/router.cfg"}
					if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&sent) != nil || !reflect.DeepEqual(sent, want) {
						t.Errorf("unexpected file edit payload: %v", sent)
					}
					_ = json.NewEncoder(w).Encode(map[string]string{"requestId": "request1"})
				case "/api/window-send/result":
					if r.Method != "GET" || r.URL.Query().Get("requestId") != "request1" {
						t.Error("wrong receipt")
					}
					polls++
					reply := map[string]string{"state": "taken"}
					if polls > 1 {
						if outcome == "opened" {
							reply = map[string]string{"state": "done", "outcome": "opened"}
						} else {
							reply = map[string]string{"state": "failed", "message": "A dialog is open."}
						}
					}
					_ = json.NewEncoder(w).Encode(reply)
				default:
					t.Error("unexpected endpoint", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			err := sendRemoteEdit(engine.New(server.URL, "fixture-view"), terminal.RemoteFile{SessionID: "s1", Path: "/fixtures/router.cfg", Name: "router.cfg"})
			if (err == nil) != (outcome == "opened") || err != nil && err.Error() != "A dialog is open." {
				t.Fatalf("outcome %s: %v", outcome, err)
			}
		})
	}
}

func TestNativeDetachedEditAcknowledgesLoadedTabAndPreservesUnsavedDuplicate(t *testing.T) {
	e, _, l, backend, _ := newTestEditor(t, ui.Dark)
	path := filepath.Join(t.TempDir(), "router.cfg")
	if err := os.WriteFile(path, []byte("before"), 0600); err != nil {
		t.Fatal(err)
	}
	file := boundFile{id: "terminal:s1:" + path, path: path, kind: "terminal", sessionID: "s1"}
	var received *Document
	e.openBoundFor(file, func(d *Document, err error) {
		if err != nil || d == nil || d.Loading || d.Lease == 0 || d.UID == "" {
			t.Fatalf("acknowledged an invalid tab: %v", err)
		}
		received = d
	})
	if received != nil {
		t.Fatal("file was acknowledged before import completed")
	}
	l.pump(t, func() bool { return received != nil })
	if _, err := received.Replace(Pos{}, Pos{}, "edited "); err != nil {
		t.Fatal(err)
	}
	l.pump(t, func() bool { return !received.Busy() })
	refused := false
	e.openBoundFor(file, func(d *Document, err error) { refused = d == nil && err != nil })
	if !refused || len(e.docs) != 1 || e.docs[0] != received || !received.Dirty() {
		t.Fatal("a duplicate request replaced or took ownership of unsaved work")
	}
	// A modal may open after the remote read starts and before it is acknowledged.
	otherPath := filepath.Join(t.TempDir(), "other.cfg")
	if err := os.WriteFile(otherPath, []byte("other"), 0600); err != nil {
		t.Fatal(err)
	}
	other := boundFile{id: "terminal:s1:" + otherPath, path: otherPath, kind: "terminal", sessionID: "s1"}
	// Close before the posted import completion delivers the allocated lease.
	refused = false
	e.openBoundFor(other, func(d *Document, err error) { refused = d == nil && err != nil })
	closed := e.active
	e.drop(closed)
	l.pump(t, func() bool { return refused && !closed.Busy() })
	deadline := time.Now().Add(5 * time.Second)
	for {
		backend.mu.Lock()
		_, held := backend.docs[closed.UID]
		backend.mu.Unlock()
		if !held {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("closing a loading tab leaked its allocated lease")
		}
		time.Sleep(time.Millisecond)
	}
	refused = false
	e.openBoundFor(other, func(d *Document, err error) { refused = d == nil && err != nil })
	pending := e.active
	e.ask(askOptions{title: "Fixture dialog", accept: "OK"}, nil)
	l.pump(t, func() bool { return refused && !pending.Busy() })
	backend.mu.Lock()
	_, kept := backend.docs[pending.UID]
	backend.mu.Unlock()
	if kept || !e.dialogOpen() || len(e.docs) != 1 || e.active != received || !received.Dirty() || backend.engineText(received.UID) != "edited before" {
		t.Fatal("refusal kept an unacknowledged lease or disturbed the modal or unsaved tab")
	}
}

func TestRemoteEditAckRejectsExpiredTabWithoutTouchingExistingEdits(t *testing.T) {
	for _, found := range []bool{false, true} {
		t.Run(map[bool]string{false: "expired", true: "accepted"}[found], func(t *testing.T) {
			e, _, l, backend, _ := newTestEditor(t, ui.Dark)
			makeFile := func(name string) string {
				p := filepath.Join(t.TempDir(), name)
				if err := os.WriteFile(p, []byte("fixture"), 0600); err != nil {
					t.Fatal(err)
				}
				return p
			}
			open := func(p string) *Document {
				var got *Document
				e.openBoundFor(boundFile{id: p, path: p, kind: "terminal", sessionID: "s1"}, func(d *Document, err error) {
					if err != nil {
						t.Fatal(err)
					}
					got = d
				})
				l.pump(t, func() bool { return got != nil && !got.Busy() })
				return got
			}
			existing := open(makeFile("unsaved.cfg"))
			if _, err := existing.Replace(Pos{}, Pos{}, "keep "); err != nil {
				t.Fatal(err)
			}
			l.pump(t, func() bool { return !existing.Busy() })
			received := open(makeFile("remote.cfg"))
			received.frozen = true
			if _, err := received.Replace(Pos{}, Pos{}, "must not edit"); err == nil {
				t.Fatal("a tab without a confirmed grant accepted edits")
			}
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var payload remoteReceipt
				if r.Method != "POST" || r.URL.Path != "/api/window-send/ack" ||
					json.NewDecoder(r.Body).Decode(&payload) != nil || payload.Document != received.UID || !payload.OK {
					t.Error("incorrect acknowledgement")
				}
				_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true, "found": found})
			}))
			defer s.Close()
			ok := acknowledgeRemoteEdit(context.Background(), engine.New(s.URL, "fixture"), remoteReceipt{
				RequestID: "request-1", Document: received.UID, OK: true, Outcome: "opened",
			})
			e.finishRemoteEdit(received, ok)
			if ok != found || (e.docByUID(received.UID) == received) != found || received.frozen {
				t.Fatal("the tab's lifetime did not follow its acknowledgement")
			}
			if e.docByUID(existing.UID) != existing || !existing.Dirty() || backend.engineText(existing.UID) != "keep fixture" {
				t.Fatal("an unrelated open tab or its unsaved changes were changed")
			}
		})
	}
}
