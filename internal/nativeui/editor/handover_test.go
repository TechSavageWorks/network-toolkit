package editor

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"networktoolkit/internal/editorbuffer"
	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/engine"
	"networktoolkit/internal/nativeui/peersend"
)

// The adapter fixture uses the real disk text/history engine, synthetic
// files and the existing promotion contract. It starts no app or desktop.
type handoverTestBackend struct {
	*fakeBackend
	loading    atomic.Bool
	promotions atomic.Int32
	loseBefore atomic.Bool
	loseAfter  atomic.Bool
	transferAfter atomic.Bool
}

func (b *handoverTestBackend) Buffer(ctx context.Context, uid string, req Request, out any) error {
	if req.Action == "status" && b.loading.Load() {
		return roundTrip(map[string]any{"loading": true}, out)
	}
	return b.fakeBackend.Buffer(ctx, uid, req, out)
}

func (b *handoverTestBackend) Views(ctx context.Context, method, path string, body, out any) error {
	if method == "POST" && strings.HasPrefix(path, "/documents/") && strings.HasSuffix(path, "/release") {
		uid := strings.TrimSuffix(strings.TrimPrefix(path, "/documents/"), "/release")
		var req struct{ Lease, ExpectedRevision uint64 }
		if err := roundTrip(body, &req); err != nil {
			return err
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		d := b.docs[uid]
		if d == nil {
			return nil
		}
		if d.lease != req.Lease || d.imp.Buffer.Metadata().Revision != req.ExpectedRevision {
			return &engine.Error{Status: 409, Message: "The source changed"}
		}
		d.imp.Buffer.Close()
		delete(b.docs, uid)
		return nil
	}
	if method != "POST" || path != "/buffers/promote" {
		return b.fakeBackend.Views(ctx, method, path, body, out)
	}
	var req struct {
		Document DocSnapshot `json:"document"`
		Lease    uint64      `json:"lease"`
	}
	if err := roundTrip(body, &req); err != nil {
		return err
	}
	if b.loseBefore.Swap(false) {
		return errors.New("lost before promotion")
	}
	d := req.Document
	b.mu.Lock()
	defer b.mu.Unlock()
	if got := b.docs[d.UID]; got != nil {
		if req.Lease != got.lease || got.path != d.Path {
			return &engine.Error{Status: 409, Message: "changed ownership"}
		}
		return roundTrip(map[string]any{"lease": got.lease, "disk": true}, out)
	}
	if req.Lease != 0 || d.Disk || len(b.docs) >= 12 {
		return &engine.Error{Status: 409, Message: "invalid fresh promotion"}
	}
	buffer, err := editorbuffer.FromHistory(ctx, "", d.EditRevision, d.Content, d.Saved, d.Undo, d.Redo)
	if err != nil {
		return err
	}
	b.docs[d.UID] = &fakeDoc{imp: &editorbuffer.Imported{Buffer: buffer, Hash: d.Hash, Format: editorbuffer.Format{Encoding: d.Encoding, BOM: d.BOM, EOL: d.EOL}}, path: d.Path, lease: 1}
	b.promotions.Add(1)
	if b.loseAfter.Swap(false) {
		if b.transferAfter.Load() {
			b.docs[d.UID].lease++
		}
		return errors.New("lost successful promotion reply")
	}
	return roundTrip(map[string]any{"lease": 1, "disk": true}, out)
}

func handoverLocalTestAPI(ctx context.Context, method, path string, body, out any) error {
	if method != "POST" || path != "/api/file-editor/local" {
		return errors.New("unexpected route")
	}
	var req struct{ Action, Path string }
	if err := roundTrip(body, &req); err != nil {
		return err
	}
	if req.Action == "canonical-path" {
		path, err := filepath.EvalSymlinks(req.Path)
		if err != nil {
			return err
		}
		return roundTrip(map[string]any{"key": filepath.Clean(path)}, out)
	}
	if req.Action != "read-text" {
		return errors.New("a hand-over attempted a file write")
	}
	file, err := os.Open(req.Path)
	if err != nil {
		return err
	}
	defer file.Close()
	imported, err := editorbuffer.Import(ctx, file, "", nil)
	if err != nil {
		return err
	}
	defer imported.Buffer.Close()
	snapshot, err := imported.Buffer.Snapshot()
	if err != nil {
		return err
	}
	defer snapshot.Close()
	var content strings.Builder
	if err = snapshot.WriteTo(ctx, &content); err != nil {
		return err
	}
	text := content.String()
	if imported.Format.EOL == "CRLF" {
		text = strings.ReplaceAll(text, "\n", "\r\n")
	}
	if imported.Format.EOL == "CR" {
		text = strings.ReplaceAll(text, "\n", "\r")
	}
	return roundTrip(map[string]any{"content": text, "hash": imported.Hash, "encoding": imported.Format.Encoding, "bom": imported.Format.BOM}, out)
}

func newHandoverTestEditor(t *testing.T) (*Editor, *loop, *handoverTestBackend) {
	t.Helper()
	e, _, l, f, _ := newTestEditor(t, ui.Light)
	b := &handoverTestBackend{fakeBackend: f}
	e.backend = b
	e.enableHandover(handoverLocalTestAPI, false)
	t.Cleanup(func() {
		for _, d := range e.docs {
			d.cancel()
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, d := range f.docs {
			d.imp.Buffer.Close()
		}
	})
	return e, l, b
}

func handoverDraft(id, name, text string) handoverItem {
	f := Format{Encoding: "UTF-8", EOL: "LF"}
	return handoverItem{ID: id, Kind: "untitled", Name: name, Dirty: text != "", Text: text, Format: &f, SavedFormat: &f}
}

func receiveHandoverTest(t *testing.T, e *Editor, l *loop, items []handoverItem) []handoverResult {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{"requestId": "fixture-request", "documents": items})
	var result *peersend.Result
	e.documentsProvider().Receive(peersend.Request{RequestID: "fixture-request", Raw: raw}, func(r peersend.Result) { result = &r })
	l.pump(t, func() bool { return result != nil })
	if !result.OK {
		t.Fatal(result.Error)
	}
	var got []handoverResult
	if err := json.Unmarshal(result.Items, &got); err != nil {
		t.Fatal(err)
	}
	return got
}

func TestNativeHandoverReconcilesFreshLeaseAfterLostPromotion(t *testing.T) {
	for _, when := range []string{"before", "after"} {
		t.Run(when, func(t *testing.T) {
			e, l, b := newHandoverTestEditor(t)
			b.loseBefore.Store(when == "before")
			b.loseAfter.Store(when == "after")
			item := handoverDraft("lost", "Pending.cfg", "exact unsaved text\n")
			got := receiveHandoverTest(t, e, l, []handoverItem{item})
			if !got[0].OK || b.promotions.Load() != 1 || len(e.docs) != 1 || e.docs[0].Lease != 1 || b.engineText(e.docs[0].UID) != item.Text {
				t.Fatal("lost reply lost or duplicated the adopted buffer", got)
			}
		})
	}
}

func TestNativeHandoverReconciliationKeepsTransferredLease(t *testing.T) {
	e, _, b := newHandoverTestEditor(t)
	b.loseAfter.Store(true)
	b.transferAfter.Store(true)
	item := handoverDraft("lost", "Pending.cfg", "another owner keeps this")
	id := Identity{UID: "fixture-uid", ID: "localDraft:fixture", Path: item.Name, Untitled: true, Binding: Binding{Kind: "localDraft"}}
	if _, _, err := e.handover.prepare(context.Background(), id, item); err == nil {
		t.Fatal("accepted a grant belonging to another lease")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if got := b.docs[id.UID]; got == nil || got.lease != 2 || b.promotions.Load() != 1 {
		t.Fatal("rollback released or replaced the other owner's buffer")
	}
}

func TestNativeHandoverReceivesClassicDraftWithHistoryFormatAndKeptSession(t *testing.T) {
	e, l, b := newHandoverTestEditor(t)
	store := newMemSession(b.fakeBackend)
	s := e.startSession(store, func() bool { return true }, nil)
	t.Cleanup(s.stop)
	l.pump(t, func() bool { return s.phase == "ready" })
	item := handoverDraft("classic-draft", "Draft.cfg", "interface 1/1/1\n description 😀\n")
	item.Format = &Format{Encoding: "UTF-16BE", BOM: true, EOL: "CRLF"}
	item.Language, item.Undo, item.Redo = "aruba-cx", []string{"", "before\n"}, []string{"after\n"}
	got := receiveHandoverTest(t, e, l, []handoverItem{item})
	if len(got) != 1 || !got[0].OK || got[0].HistoryLost || len(e.docs) != 1 {
		t.Fatal(got)
	}
	d := e.docs[0]
	if d.Path != item.Name || !d.Untitled || !d.Dirty() || d.frozen || d.Format != *item.Format || d.Language != item.Language || !e.SessionKept(d) || b.engineText(d.UID) != item.Text {
		t.Fatal("received draft lost identity, unsaved work, format or session retention", d.Path, d.Format, d.Language, d.Dirty(), e.SessionKept(d))
	}
	for _, want := range []struct {
		redo bool
		text string
	}{{false, "before\n"}, {false, ""}, {true, "before\n"}, {true, item.Text}, {true, "after\n"}} {
		d.History(want.redo, nil)
		l.pump(t, func() bool { return !d.Busy() })
		if b.engineText(d.UID) != want.text || !d.Dirty() {
			t.Fatal("history or format-only dirty state lost", want, b.engineText(d.UID), d.Dirty())
		}
	}
}

func TestNativeHandoverLocalFileUsesDiskBaselineAndCanonicalDuplicateProtection(t *testing.T) {
	e, l, b := newHandoverTestEditor(t)
	path := filepath.Join(t.TempDir(), "switch.cfg")
	original := []byte("before\r\n")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	var file struct{ Hash string }
	if err := handoverLocalTestAPI(context.Background(), "POST", "/api/file-editor/local", map[string]any{"action": "read-text", "path": path}, &file); err != nil {
		t.Fatal(err)
	}
	f, sf := Format{Encoding: "UTF-8", EOL: "LF"}, Format{Encoding: "UTF-8", EOL: "CRLF"}
	item := handoverItem{ID: "dirty-file", Kind: "file", Path: path, Hash: file.Hash, Dirty: true, Text: "after\n", Format: &f, SavedFormat: &sf, Undo: []string{"before\n"}, Language: "text"}
	got := receiveHandoverTest(t, e, l, []handoverItem{item})
	if !got[0].OK || got[0].HistoryLost || len(e.docs) != 1 {
		t.Fatal(got)
	}
	d := e.docs[0]
	if d.Kind != "local" || d.Path != path || d.savedFormat != sf || d.Format != f || b.engineText(d.UID) != item.Text || !d.Dirty() {
		t.Fatal("local binding or saved format lost")
	}
	disk, _ := os.ReadFile(path)
	if string(disk) != string(original) {
		t.Fatal("hand-over wrote the local file")
	}
	// A clean incoming alias reuses this tab, retaining all of its unsaved
	// text and history. A dirty incoming alias must never replace it.
	alias := filepath.Join(filepath.Dir(path), "alias.cfg")
	if err := os.Symlink(path, alias); err != nil {
		t.Skip("host cannot create a synthetic symlink")
	}
	clean := handoverItem{ID: "clean-alias", Kind: "file", Path: alias, Hash: file.Hash, Undo: []string{"older"}}
	got = receiveHandoverTest(t, e, l, []handoverItem{clean})
	if !got[0].OK || !got[0].HistoryLost || len(e.docs) != 1 || e.docs[0] != d || b.engineText(d.UID) != item.Text {
		t.Fatal("clean alias overwrote or duplicated an existing tab", got)
	}
	item.ID, item.Path = "dirty-alias", alias
	got = receiveHandoverTest(t, e, l, []handoverItem{item})
	if got[0].OK || len(e.docs) != 1 || b.engineText(d.UID) != "after\n" {
		t.Fatal("dirty alias overwrote the open tab", got)
	}
}

type failingHandoverSession struct{ *memSession }

func (f failingHandoverSession) Write(context.Context, int, []sessionTab) error {
	return errors.New("synthetic session write failure")
}

func TestNativeHandoverRollsBackOnlyNewUntouchedTabsWhenKeepingFails(t *testing.T) {
	e, l, b := newHandoverTestEditor(t)
	s := e.startSession(failingHandoverSession{newMemSession(b.fakeBackend)}, func() bool { return true }, nil)
	t.Cleanup(s.stop)
	l.pump(t, func() bool { return s.phase == "ready" })
	path := filepath.Join(t.TempDir(), "existing.cfg")
	if err := os.WriteFile(path, []byte("existing\n"), 0600); err != nil {
		t.Fatal(err)
	}
	e.OpenPath(path)
	l.pump(t, func() bool { return e.active != nil && !e.active.Loading && !e.active.Busy() })
	existing := e.active
	b.mu.Lock()
	hash := b.docs[existing.UID].imp.Hash
	b.mu.Unlock()
	items := []handoverItem{{ID: "existing", Kind: "file", Path: path, Hash: hash}, handoverDraft("new-draft", "Unsaved.cfg", "keep this in source\n")}
	got := receiveHandoverTest(t, e, l, items)
	if !got[0].OK || got[1].OK || len(e.docs) != 1 || e.docs[0] != existing || existing.frozen || b.engineText(existing.UID) != "existing\n" {
		t.Fatal("rollback changed a pre-existing document", got, len(e.docs))
	}
}

func TestNativeHandoverRechecksExistingTabBeforeAcknowledgingBatch(t *testing.T) {
	e, l, b := newHandoverTestEditor(t)
	dir := t.TempDir()
	var items []handoverItem
	for _, name := range []string{"existing.cfg", "new.cfg"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
		var file struct{ Hash string }
		if err := handoverLocalTestAPI(context.Background(), "POST", "/api/file-editor/local", map[string]any{"action": "read-text", "path": path}, &file); err != nil {
			t.Fatal(err)
		}
		items = append(items, handoverItem{ID: name, Kind: "file", Path: path, Hash: file.Hash})
	}
	e.OpenPath(items[0].Path)
	l.pump(t, func() bool { return e.active != nil && !e.active.Loading && !e.active.Busy() })
	existing := e.active
	b.loading.Store(true)
	raw, _ := json.Marshal(map[string]any{"requestId": "batch", "documents": items})
	var reply *peersend.Result
	e.documentsProvider().Receive(peersend.Request{RequestID: "batch", Raw: raw}, func(result peersend.Result) { reply = &result })
	l.pump(t, func() bool { return len(e.docs) == 2 })
	// The reused tab was present when its path matched, but disappears
	// while the independent second document is still being imported.
	e.drop(existing)
	b.loading.Store(false)
	l.pump(t, func() bool { return reply != nil })
	var got []handoverResult
	if err := json.Unmarshal(reply.Items, &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].OK || got[0].Error == "" || !got[1].OK || len(e.docs) != 1 || e.active != e.docs[0] {
		t.Fatal("batch acknowledged a closed destination tab or lost the other tab", got)
	}
}

func TestNativeHandoverWaitsForLocalImportAndRefusesChangedDisk(t *testing.T) {
	e, l, b := newHandoverTestEditor(t)
	path := filepath.Join(t.TempDir(), "loading.cfg")
	if err := os.WriteFile(path, []byte("disk\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var file struct{ Hash string }
	_ = handoverLocalTestAPI(context.Background(), "POST", "/api/file-editor/local", map[string]any{"action": "read-text", "path": path}, &file)
	b.loading.Store(true)
	item := handoverItem{ID: "clean", Kind: "file", Path: path, Hash: file.Hash}
	raw, _ := json.Marshal(map[string]any{"requestId": "loading-request", "documents": []handoverItem{item}})
	var result *peersend.Result
	e.documentsProvider().Receive(peersend.Request{RequestID: "loading-request", Raw: raw}, func(r peersend.Result) { result = &r })
	l.pump(t, func() bool { return len(e.docs) == 1 })
	if result != nil || !e.docs[0].frozen || e.beforeClose(func() {}, func() {}) {
		t.Fatal("receiver acknowledged or closed before its file loaded")
	}
	b.loading.Store(false)
	l.pump(t, func() bool { return result != nil })
	if !result.OK || b.engineText(e.docs[0].UID) != "disk\n" {
		t.Fatal(result)
	}
	e.drop(e.docs[0])
	l.pump(t, func() bool { b.mu.Lock(); defer b.mu.Unlock(); return len(b.docs) == 0 })
	if err := os.WriteFile(path, []byte("changed externally\n"), 0600); err != nil {
		t.Fatal(err)
	}
	f := Format{Encoding: "UTF-8", EOL: "LF"}
	item.ID, item.Dirty, item.Text, item.Format, item.SavedFormat = "dirty", true, "old unsaved edits\n", &f, &f
	got := receiveHandoverTest(t, e, l, []handoverItem{item})
	if got[0].OK || len(e.docs) != 0 {
		t.Fatal("changed disk accepted unsaved edits from the old file", got)
	}
}

func TestNativeHandoverSenderReleasesOnlyAcknowledgedDocumentsAndFallsBackForRemote(t *testing.T) {
	e, l, b := newHandoverTestEditor(t)
	e.win = newWindowSync(e, nil, "")
	e.win.available = true
	var docs []*Document
	for _, name := range []string{"accepted.cfg", "refused.cfg", "remote.cfg", "network.cfg"} {
		e.NewNamed(name)
		l.pump(t, func() bool { return e.active != nil && !e.active.Loading && !e.active.Busy() })
		d := e.active
		if _, err := d.Replace(Pos{}, Pos{}, name+"\n"); err != nil {
			t.Fatal(err)
		}
		l.pump(t, func() bool { return !d.Busy() })
		docs = append(docs, d)
	}
	docs[2].Kind, docs[2].SessionID = "terminal", "synthetic-session"
	// UNC files keep the connected lease, including unsaved edits. No real
	// share is opened, and its path must never enter an independent request.
	docs[3].Kind, docs[3].Path, docs[3].Untitled = "local", "//server/share/network.cfg", false
	b.mu.Lock()
	b.docs[docs[3].UID].imp.Hash = strings.Repeat("a", 64)
	b.mu.Unlock()
	var started atomic.Bool
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseReply := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(releaseReply)
	var sent []handoverItem
	e.enableHandover(func(ctx context.Context, method, path string, body, out any) error {
		switch {
		case path == "/api/peer-handover/receiver":
			return roundTrip(map[string]any{"available": true}, out)
		case path == "/api/peer-handover/start":
			var request struct{ Items []handoverItem }
			if err := roundTrip(body, &request); err != nil {
				return err
			}
			sent = request.Items
			started.Store(true)
			l.post(func() {})
			return roundTrip(handoverReply{RequestID: "test-ack", Sent: []string{docs[0].UID, docs[1].UID}}, out)
		default:
			select {
			case <-release:
			case <-ctx.Done():
				return ctx.Err()
			}
			return roundTrip(handoverReply{RequestID: "test-ack", State: "done", Items: []handoverResult{{ID: docs[0].UID, OK: true}, {ID: docs[1].UID, Error: "synthetic refusal"}}}, out)
		}
	}, true)
	finished := false
	e.moveDocuments(append([]*Document(nil), docs...), "new", true, func(err error) {
		if err != nil {
			t.Error(err)
		}
		finished = true
	})
	l.pump(t, func() bool { return started.Load() })
	if len(sent) != 2 || sent[0].Text != "accepted.cfg\n" || len(sent[0].Undo) != 1 || !docs[0].frozen || !docs[1].frozen || finished {
		t.Fatal("source was not frozen with its exact text/history", sent)
	}
	if e.find.writeBlocked(docs[0]) == "" || e.toolBlocked(docs[0]) == "" {
		t.Fatal("Replace All or Text Tools were enabled while the snapshot was in flight")
	}
	refusedReplace := false
	e.find.replaceIn(docs[0], nil, "late", nil, func(_, _, _ int64, err error) { refusedReplace = err != nil })
	if !refusedReplace || b.engineText(docs[0].UID) != "accepted.cfg\n" {
		t.Fatal("Replace All changed a frozen source")
	}
	e.closeDoc(docs[0])
	e.CloseAll()
	e.setFormat(func(f *Format) { f.EOL = "CR" })
	if len(e.docs) != 4 || e.beforeClose(func() {}, func() {}) || e.installBlock() == "" {
		t.Fatal("pending hand-over allowed destructive close or install")
	}
	var saveErr, reloadErr error
	docs[0].Save("", docs[0].Format, false, func(err error) { saveErr = err })
	docs[0].Reload(func(err error) { reloadErr = err })
	if saveErr == nil || reloadErr == nil {
		t.Fatal("pending hand-over allowed save or reload")
	}
	releaseReply()
	l.pump(t, func() bool { return finished })
	l.pump(t, func() bool { b.mu.Lock(); defer b.mu.Unlock(); return b.docs[docs[0].UID] == nil })
	if e.docByUID(docs[0].UID) != nil || e.docByUID(docs[1].UID) != docs[1] || docs[1].frozen || !docs[2].frozen || !docs[3].frozen {
		t.Fatal("acknowledgement did not release only its own document")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.views.order) != 1 {
		t.Fatal("expected one connected window for ineligible tabs")
	}
	connected := b.views.transfers[b.views.order[0]].info.Batch.Documents
	if len(connected) != 2 || connected[0].UID != docs[2].UID || connected[1].UID != docs[3].UID || !connected[1].Dirty || connected[1].Path != docs[3].Path {
		t.Fatal("remote document did not use its connected lease transfer")
	}
}

func TestNativeHandoverSenderKeepsOriginalsOnMissingInvalidAndExpiredAcknowledgement(t *testing.T) {
	for _, state := range []string{"start lost", "invalid IDs", "expired", "wrong request", "not answering", "source changed"} {
		t.Run(state, func(t *testing.T) {
			e, l, b := newHandoverTestEditor(t)
			e.NewNamed("Original.cfg")
			l.pump(t, func() bool { return e.active != nil && !e.active.Loading && !e.active.Busy() })
			d := e.active
			_, _ = d.Replace(Pos{}, Pos{}, "unsaved\n")
			l.pump(t, func() bool { return !d.Busy() })
			before := d.Meta
			e.enableHandover(func(ctx context.Context, method, path string, body, out any) error {
				if strings.HasSuffix(path, "receiver") {
					return roundTrip(handoverReply{Available: true}, out)
				}
				if strings.HasSuffix(path, "start") {
					if state == "start lost" {
						return errors.New("lost start response")
					}
					return roundTrip(handoverReply{RequestID: "expected", Sent: []string{d.UID}}, out)
				}
				reply := handoverReply{RequestID: "expected", State: "done", Items: []handoverResult{{ID: d.UID, OK: true}}}
				switch state {
				case "source changed":
					// A pre-existing engine operation finishes after the snapshot.
					// UI metadata is deliberately unchanged until that job reports.
					var result any
					if err := b.Buffer(ctx, d.UID, Request{Lease: d.Lease, Action: "edit", Revision: before.Revision, From: 0, To: 0, Text: "new "}, &result); err != nil {
						t.Error(err)
					}
				case "invalid IDs":
					reply.Items[0].ID = "another-tab"
				case "expired":
					reply.State = "expired"
				case "wrong request":
					reply.RequestID = "other"
				case "not answering":
					return errors.New("receiver stopped answering")
				}
				return roundTrip(reply, out)
			}, true)
			e.handover.wait, e.handover.poll = 10*time.Millisecond, time.Millisecond
			finished := false
			e.handover.move([]*Document{d}, func(rest []*Document, err error) {
				if err != nil || len(rest) != 0 {
					t.Error(rest, err)
				}
				finished = true
			})
			l.pump(t, func() bool { return finished })
			want := "unsaved\n"
			if state == "source changed" {
				want = "new " + want
				l.pump(t, func() bool { return !d.Busy() && d.Meta.Revision > before.Revision })
				if got, _ := d.Line(0); got != "new unsaved" {
					t.Fatal("the retained edit is missing from the source viewport", got)
				}
			}
			if len(e.docs) != 1 || e.docs[0] != d || d.frozen || state != "source changed" && d.Meta != before || b.engineText(d.UID) != want {
				t.Fatal("an unconfirmed hand-over lost or changed the source")
			}
		})
	}
}

func TestNativeHandoverSingleTabAndEmptyDetachKeepConnectedWindowBehavior(t *testing.T) {
	for _, empty := range []bool{false, true} {
		t.Run(map[bool]string{false: "single tab", true: "empty detach"}[empty], func(t *testing.T) {
			e, l, b := newHandoverTestEditor(t)
			e.win = newWindowSync(e, nil, "")
			e.win.available = true
			var peerCalls atomic.Int32
			e.enableHandover(func(context.Context, string, string, any, any) error {
				peerCalls.Add(1)
				return errors.New("must not use peer handover")
			}, true)
			if empty {
				e.x = nil // Use the posted timer, not the host's synthetic clock.
				e.detachEditor()
			} else {
				e.New()
				l.pump(t, func() bool { return e.active != nil && !e.active.Loading && !e.active.Busy() })
				e.moveDocuments([]*Document{e.active}, "new", false, func(err error) {
					if err != nil {
						t.Error(err)
					}
				})
			}
			l.pump(t, func() bool { b.mu.Lock(); defer b.mu.Unlock(); return b.views != nil && len(b.views.order) == 1 })
			if peerCalls.Load() != 0 {
				t.Fatal("single-tab or empty detach escaped its connected window")
			}
		})
	}
}

func TestNativeHandoverFormatOnlyDirtyStateSurvivesBufferReread(t *testing.T) {
	e, l, b := newHandoverTestEditor(t)
	e.New()
	l.pump(t, func() bool { return e.active != nil && !e.active.Loading && !e.active.Busy() })
	d := e.active
	e.setFormat(func(f *Format) { f.BOM = true; f.EOL = "CRLF" })
	d.ReadRange(0, 0, func(string, error) {})
	d.reread(0)
	l.pump(t, func() bool { return !d.Busy() })
	if !d.Dirty() || b.engineText(d.UID) != "" || d.savedFormat.EOL != "LF" {
		t.Fatal("paging cleared an unsaved format change")
	}
	snap := d.snapshot()
	if snap.SavedEOL != "LF" || !snap.BOM || snap.SavedBOM || !snap.Dirty {
		t.Fatal("window snapshot lost current or saved format", snap)
	}
	if !reflect.DeepEqual(d.Meta, Metadata{Revision: 1, Lines: 1}) {
		t.Fatal("format-only change edited the text buffer", d.Meta)
	}
}

func TestNativeHandoverHistoryLossIsReportedAndLargeDirtyBuffersStayConnected(t *testing.T) {
	e, l, b := newHandoverTestEditor(t)
	e.New()
	l.pump(t, func() bool { return e.active != nil && !e.active.Loading && !e.active.Busy() })
	d := e.active
	for range 81 {
		_, _ = d.Replace(Pos{}, Pos{}, "x")
	}
	l.pump(t, func() bool { return !d.Busy() })
	s := handoverSource{d: d, uid: d.UID, lease: d.Lease, revision: d.Meta.Revision, kind: d.Kind, path: d.Path, name: d.Name(), untitled: true, dirty: true, format: d.Format}
	item, lost, err := e.handover.sourceItem(context.Background(), s, handoverTextLimit)
	if err != nil || !lost || len(item.Undo) != 0 || item.Text != strings.Repeat("x", 81) {
		t.Fatal("history was silently truncated", item, lost, err)
	}
	_, _ = d.Replace(Pos{}, Pos{}, strings.Repeat("\n", handoverLines))
	l.pump(t, func() bool { return !d.Busy() })
	s.revision = d.Meta.Revision
	if _, _, err = e.handover.sourceItem(context.Background(), s, handoverTextLimit); err == nil {
		t.Fatal("a large dirty buffer left its owning engine")
	}
	if b.engineText(d.UID) != strings.Repeat("\n", handoverLines)+strings.Repeat("x", 81) {
		t.Fatal("eligibility check changed a large document")
	}
}

func TestNativeSenderLoopbackFixture(t *testing.T) {
	if os.Getenv("NTK_HANDOVER_NATIVE_SENDER") != "1" {
		t.Skip("started by the editor handover browser fixture")
	}
	var paths struct{ Notes string }
	if err := json.Unmarshal([]byte(os.Getenv("NTK_HANDOVER_FILES")), &paths); err != nil {
		t.Fatal(err)
	}
	client := engine.New(os.Getenv("NTK_HANDOVER_MAIN_URL"), os.Getenv("NTK_HANDOVER_MAIN_TOKEN"))
	l := newLoop()
	e := NewEditor(EngineBackend{Client: client}, l.post)
	e.enableHandover(client.Do, true)
	e.win = newWindowSync(e, nil, "")
	e.OpenPath(paths.Notes)
	ready := func() bool { return e.active != nil && !e.active.Loading && !e.active.Busy() }
	l.pump(t, ready)
	edit := func(text string) {
		if _, err := e.active.Replace(Pos{}, Pos{}, text); err != nil {
			t.Fatal(err)
		}
		l.pump(t, ready)
	}
	edit("native edit\n")
	e.NewNamed("Untitled.txt")
	l.pump(t, ready)
	edit("native draft 😀")

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	for {
		var receiver handoverReply
		if err := client.Get(ctx, "/api/peer-handover/receiver", &receiver); err == nil && receiver.Available {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("Classic did not report a receiving editor")
		case <-time.After(200 * time.Millisecond):
		}
	}
	finished := false
	e.moveDocuments(append([]*Document(nil), e.docs...), "new", true, func(err error) {
		if err != nil {
			t.Error(err)
		}
		finished = true
	})
	for !finished {
		select {
		case fn := <-l.ch:
			fn()
		case <-ctx.Done():
			t.Fatal("Native did not receive the per-document acknowledgement")
		}
	}
	if len(e.docs) != 0 {
		t.Fatal("Native kept a tab after Classic confirmed both documents")
	}
	if err := os.WriteFile(os.Getenv("NTK_HANDOVER_ACK_MARKER"), []byte("confirmed"), 0600); err != nil {
		t.Fatal(err)
	}
}
