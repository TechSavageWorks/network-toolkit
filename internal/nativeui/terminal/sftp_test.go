package terminal

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
)

// fakeSFTP is /api/remote-browser over a tiny in-memory tree.
type fakeSFTP struct {
	mu       sync.Mutex
	tree     map[string][]sftpEntry
	requests []map[string]any
	probe    bool
}

func newFakeSFTP() *fakeSFTP {
	return &fakeSFTP{probe: true, tree: map[string][]sftpEntry{
		"/home/admin": {
			{Name: "notes10.txt", Path: "/home/admin/notes10.txt", Size: 2048.0},
			{Name: "configs", Path: "/home/admin/configs", Directory: true},
			{Name: "notes9.txt", Path: "/home/admin/notes9.txt", Size: 12.0},
			{Name: "bad/name", Path: "/home/admin/bad/name"},
		},
		"/home/admin/configs": {
			{Name: "core.cfg", Path: "/home/admin/configs/core.cfg", Size: 3000000.0},
		},
	}}
}

func (f *fakeSFTP) serve(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/remote-browser" {
		http.NotFound(w, r)
		return
	}
	var req map[string]any
	json.NewDecoder(r.Body).Decode(&req)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, req)
	out := json.NewEncoder(w)
	p, _ := req["path"].(string)
	switch req["action"] {
	case "probe":
		out.Encode(map[string]any{"ok": true, "supported": f.probe})
	case "list":
		if p == "." {
			p = "/home/admin"
		}
		list, ok := f.tree[p]
		if !ok {
			w.WriteHeader(400)
			out.Encode(map[string]string{"error": "No such folder"})
			return
		}
		out.Encode(map[string]any{"ok": true, "path": p, "entries": list})
	case "preview":
		out.Encode(map[string]any{"binary": false, "content": "hostname core\n"})
	default:
		out.Encode(map[string]any{"ok": true})
	}
}

func (f *fakeSFTP) actions() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, r := range f.requests {
		a, _ := r["action"].(string)
		if p, ok := r["path"].(string); ok {
			a += " " + p
		}
		if p, ok := r["newPath"].(string); ok {
			a += " -> " + p
		}
		out = append(out, a)
	}
	return out
}

func rowNames(f *sftpUI) []string {
	var out []string
	for _, c := range f.list.Children {
		if r, ok := c.(*sftpRow); ok {
			out = append(out, r.e.Name)
		}
	}
	return out
}

func TestSFTPSidebarBrowsesAndChangesFiles(t *testing.T) {
	fake := newFakeSFTP()
	w, u, settle := engineWorkspace(t, http.HandlerFunc(fake.serve))
	likely(w)
	f := w.files
	if !f.available() || w.sidebar.railBtn["files"].Hidden {
		t.Fatal("SFTP tab not offered for a connected SSH terminal")
	}
	// Nothing is probed until the tab is shown.
	if len(fake.actions()) != 0 {
		t.Fatalf("probed early: %v", fake.actions())
	}
	w.sidebar.show("files")
	if f.check.Hidden || !strings.Contains(f.checkMsg.Text, "Checking") {
		t.Fatalf("check note: %q", f.checkMsg.Text)
	}
	settle()
	if f.browser.Hidden {
		t.Fatal("browser not shown")
	}
	if got := strings.Join(rowNames(f), ","); got != "configs,notes9.txt,notes10.txt" {
		t.Fatalf("rows %s", got)
	}
	if f.address.Value != "/home/admin" || f.status.Text != "3 items" || f.title.Text != "switch-core" {
		t.Fatalf("address %q status %q title %q", f.address.Value, f.status.Text, f.title.Text)
	}
	// Filter, then select and open a folder.
	f.filter.SetValue("notes")
	f.filter.OnChange("notes")
	if got := strings.Join(rowNames(f), ","); got != "notes9.txt,notes10.txt" {
		t.Fatalf("filter rows %s", got)
	}
	f.filter.SetValue("")
	f.filter.OnChange("")
	m := f.current()
	m.selected = "/home/admin/notes9.txt"
	f.paint()
	for _, b := range f.needFile {
		if b.Disabled {
			t.Fatal("file buttons disabled with a selection")
		}
	}
	f.open(m, m.entries[0])
	settle()
	if f.address.Value != "/home/admin/configs" || len(f.list.Children) != 1 {
		t.Fatalf("open folder: %q %d", f.address.Value, len(f.list.Children))
	}
	if got := f.list.Children[0].(*sftpRow).size; got != "2.9 MB" {
		t.Errorf("size %q", got)
	}
	f.command("up")
	settle()
	if f.address.Value != "/home/admin" {
		t.Fatalf("up: %q", f.address.Value)
	}

	// Rename through its dialog.
	m.selected = "/home/admin/notes9.txt"
	f.command("rename")
	d := topDialog(u)
	if d == nil {
		t.Fatal("no rename dialog")
	}
	var field *ui.TextField
	ui.Walk(d, func(x ui.Widget) bool {
		if tf, ok := x.(*ui.TextField); ok && field == nil {
			field = tf
		}
		return true
	})
	field.SetValue("notes-old.txt")
	field.OnEnter()
	settle()
	// Delete needs its confirmation box.
	m.selected = "/home/admin/configs"
	f.command("delete")
	d = topDialog(u)
	var box *ui.Checkbox
	var del *ui.Button
	ui.Walk(d, func(x ui.Widget) bool {
		if c, ok := x.(*ui.Checkbox); ok {
			box = c
		}
		if b, ok := x.(*ui.Button); ok && b.Text == "Delete" {
			del = b
		}
		return true
	})
	del.OnClick()
	settle()
	box.Checked = true
	del.OnClick()
	settle()
	want := []string{
		"rename /home/admin/notes9.txt -> /home/admin/notes-old.txt",
		"list /home/admin/configs", "remove /home/admin/configs/core.cfg", "rmdir /home/admin/configs",
	}
	got := strings.Join(fake.actions(), "\n")
	for _, s := range want {
		if !strings.Contains(got, s) {
			t.Errorf("missing %q in\n%s", s, got)
		}
	}
	if strings.Count(got, "rmdir") != 1 {
		t.Errorf("deleted without confirmation:\n%s", got)
	}

	// Copy and paste into another folder copies the tree.
	fake.mu.Lock()
	fake.requests = nil
	fake.mu.Unlock()
	m.selected = "/home/admin/configs"
	f.command("copy")
	f.load(m, "/home/admin/configs")
	settle()
	f.command("paste")
	settle()
	if got := strings.Join(fake.actions(), "|"); !strings.Contains(got, "mkdir /home/admin/configs/configs") && !strings.Contains(got, "Cannot copy") {
		// copying a folder inside itself is refused before any request
		if strings.Contains(got, "mkdir") {
			t.Errorf("copied a folder into itself: %s", got)
		}
	}
	if !strings.Contains(f.noteText.Text, "inside itself") {
		t.Errorf("note %q", f.noteText.Text)
	}

	// Every request names only the session and the file operation.
	fake.mu.Lock()
	for _, r := range fake.requests {
		for k := range r {
			switch k {
			case "protocol", "sessionId", "action", "path", "newPath", "localPath", "overwrite", "confirm", "permissions":
			default:
				t.Errorf("unexpected field %q", k)
			}
		}
	}
	fake.mu.Unlock()
}

// likely marks the fixture's sessions as OpenSSH-like servers (the engine's
// sftpLikely) so their SFTP tab shows from the start.
func likely(w *Workspace) {
	var list []SessionInfo
	for _, id := range w.order {
		info := w.sessions[id].info
		info.SFTPLikely = true
		list = append(list, info)
	}
	w.apply(&Batch{Sessions: list})
	w.sync()
}

// standaloneBrowse makes Browse SFTP the standalone Terminal's (the sidebar
// tab, not the File Transfer page).
func standaloneBrowse(t *testing.T) {
	saved := OpenSFTPTool
	OpenSFTPTool = nil
	t.Cleanup(func() { OpenSFTPTool = saved })
}

func TestSFTPSidebarUnsupportedAndClosedTerminal(t *testing.T) {
	standaloneBrowse(t)
	fake := newFakeSFTP()
	fake.probe = false
	w, _, settle := engineWorkspace(t, http.HandlerFunc(fake.serve))
	probes := func() (n int) {
		for _, a := range fake.actions() {
			if a == "probe" {
				n++
			}
		}
		return
	}
	// A server not known to offer SFTP (a switch) gets no SFTP tab and no
	// check from the start (owner request on 1.21.130).
	w.sync()
	if !w.sidebar.railBtn["files"].Hidden || w.actionBtns["sftp"].Disabled {
		t.Fatalf("SFTP tab hidden %v, Browse SFTP disabled %v", w.sidebar.railBtn["files"].Hidden, w.actionBtns["sftp"].Disabled)
	}
	w.sidebar.show("files")
	settle()
	if w.sidebar.tab == "files" || probes() != 0 {
		t.Fatalf("tab %q, probes %d", w.sidebar.tab, probes())
	}
	// Browse SFTP checks once; the device says no, so the tab stays hidden
	// and Browse SFTP is turned off.
	w.openSFTP()
	settle()
	if probes() != 1 || !w.sidebar.railBtn["files"].Hidden || w.sidebar.tab == "files" || !w.actionBtns["sftp"].Disabled || !w.files.refused() {
		t.Fatalf("probes %d, hidden %v, tab %q, disabled %v", probes(), w.sidebar.railBtn["files"].Hidden, w.sidebar.tab, w.actionBtns["sftp"].Disabled)
	}
	// Another session to the same device is never asked again, even if its
	// server software usually offers SFTP.
	first := w.current().info
	again := first
	again.ID = first.ID + "-again"
	again.SFTPLikely = true
	w.apply(&Batch{Sessions: []SessionInfo{first, again}})
	w.activate(again.ID)
	w.sync()
	w.sidebar.show("files")
	w.openSFTP()
	settle()
	if w.current() == nil || w.current().info.ID != again.ID {
		t.Fatalf("active session %+v", w.current())
	}
	if probes() != 1 || !w.sidebar.railBtn["files"].Hidden || w.sidebar.tab == "files" {
		t.Fatalf("probes %d, hidden %v, tab %q", probes(), w.sidebar.railBtn["files"].Hidden, w.sidebar.tab)
	}
	// A likely server that answers no loses its tab as soon as it answers.
	other := SessionInfo{ID: "c", Type: "ssh", Label: "linux", Host: "192.0.2.9", Port: 22, State: "connected", SFTPLikely: true}
	w.apply(&Batch{Sessions: []SessionInfo{first, again, other}})
	w.activate("c")
	w.sync()
	if w.sidebar.railBtn["files"].Hidden {
		t.Fatal("no SFTP tab for an OpenSSH server")
	}
	w.sidebar.show("files")
	settle()
	if probes() != 2 || !w.sidebar.railBtn["files"].Hidden || w.sidebar.tab != "saved" {
		t.Fatalf("probes %d, hidden %v, tab %q", probes(), w.sidebar.railBtn["files"].Hidden, w.sidebar.tab)
	}
	// A terminal that is not a connected SSH session has no SFTP tab.
	w.apply(&Batch{Sessions: []SessionInfo{{ID: "a", Type: "ssh", Label: "switch-core", Host: "192.0.2.5", State: "disconnected"}, {ID: "b", Type: "ssh", Label: "switch-2", Host: "192.0.2.6", State: "disconnected"}}})
	w.sync()
	if !w.sidebar.railBtn["files"].Hidden || w.sidebar.tab != "saved" {
		t.Fatalf("tab %q hidden %v", w.sidebar.tab, w.sidebar.railBtn["files"].Hidden)
	}
}

func TestSFTPExplorerDropConfirmsAndPinsFolder(t *testing.T) {
	fake := newFakeSFTP()
	w, u, settle := engineWorkspace(t, http.HandlerFunc(fake.serve))
	likely(w)
	w.sidebar.show("files")
	settle()
	f := w.files
	file := filepath.Join(t.TempDir(), "new fixture.cfg")
	if err := os.WriteFile(file, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	accept := func() {
		d := topDialog(u)
		if d == nil {
			t.Fatal("drop did not offer confirmation")
		}
		var accept *ui.Button
		ui.Walk(d, func(el ui.Widget) bool {
			if b, ok := el.(*ui.Button); ok && b.Text == "Upload" {
				accept = b
			}
			return true
		})
		if accept == nil {
			t.Fatal("missing upload action")
		}
		accept.OnClick()
	}
	in := f.scroll.Base().Bounds
	at := ui.Point{X: in.X + 10, Y: in.Y + 10}
	drop := func() { u.Dispatch(&ui.Event{Kind: ui.FileDrop, Pos: at, Files: []string{file}}) }
	drop()
	if strings.Contains(strings.Join(fake.actions(), "\n"), "upload ") {
		t.Fatal("uploaded before consent")
	}
	f.current().gen++
	accept()
	settle()
	if strings.Contains(strings.Join(fake.actions(), "\n"), "upload ") {
		t.Fatal("stale confirmed drop reached the engine")
	}
	drop()
	accept()
	settle()
	if !strings.Contains(strings.Join(fake.actions(), "\n"), "upload /home/admin/new fixture.cfg") {
		t.Fatal(fake.actions())
	}
	fake.mu.Lock()
	requests := fake.requests
	fake.requests = nil
	fake.mu.Unlock()
	var uploaded int
	for _, req := range requests {
		if req["action"] == "upload" {
			uploaded++
			if req["protocol"] != "ssh" || req["sessionId"] != f.current().id || req["overwrite"] != false || req["localPath"] != file {
				t.Fatalf("wrong terminal-owned SFTP upload: %v", req)
			}
		}
	}
	if uploaded != 1 {
		t.Fatalf("sent %d uploads", uploaded)
	}
	u.Dispatch(&ui.Event{Kind: ui.FileDrop, Pos: at, Files: []string{file, filepath.Dir(file)}})
	accept()
	settle()
	if strings.Contains(strings.Join(fake.actions(), "\n"), "upload ") {
		t.Fatal("mixed regular file and folder wrote a partial batch")
	}
}

func TestSFTPBrowseChecksAnUnknownServerAndRemembersIt(t *testing.T) {
	standaloneBrowse(t)
	fake := newFakeSFTP()
	w, _, settle := engineWorkspace(t, http.HandlerFunc(fake.serve))
	w.sync()
	if !w.sidebar.railBtn["files"].Hidden {
		t.Fatal("SFTP tab shown before any check")
	}
	w.openSFTP()
	settle()
	if w.sidebar.railBtn["files"].Hidden || w.sidebar.tab != "files" {
		t.Fatalf("Browse SFTP did not open the tab: hidden %v tab %q", w.sidebar.railBtn["files"].Hidden, w.sidebar.tab)
	}
	// Another session to the same device shows the tab from the start.
	first := w.current().info
	again := first
	again.ID = "again"
	w.apply(&Batch{Sessions: []SessionInfo{first, again}})
	w.activate("again")
	w.sidebar.show("saved")
	w.sync()
	if w.sidebar.railBtn["files"].Hidden {
		t.Fatal("a device that offered SFTP lost its tab")
	}
}

func TestSFTPExplorerDropDetachedIsReadOnlyAndDragOutUsesTheFileName(t *testing.T) {
	fake := newFakeSFTP()
	var mu sync.Mutex
	var exports []map[string]any
	w, u, settle := engineWorkspace(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/explorer-transfer" {
			fake.serve(w, r)
			return
		}
		if r.Method == http.MethodGet {
			_ = json.NewEncoder(w).Encode(map[string]any{"state": "finished", "message": "Fixture copy complete"})
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		exports = append(exports, body)
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "fixture-drag", "ok": true})
	}))
	likely(w)
	w.dv.view = &app.ViewInfo{Kind: app.ViewTerminal, ID: "v1"}
	w.dv.workspace, w.dv.ready = true, true
	delete(w.files.models, w.current().info.ID)
	w.dv.views.Owners = map[string]viewOwner{"a": {ViewID: "v1", Revision: 7}}
	w.noteOwners(json.RawMessage(`{"owners":{"a":{"revision":7}}}`))
	oldEdit := EditRemoteFile
	defer func() { EditRemoteFile = oldEdit }()
	var opened RemoteFile
	EditRemoteFile = func(_ *app.Shell, file RemoteFile) error { opened = file; return nil }
	if w.app.Status == nil {
		w.app.Status = map[string]json.RawMessage{}
	}
	w.app.Status["windowSend"] = json.RawMessage("true")
	w.app.Status["windowSendRemote"] = json.RawMessage("true")
	hostCalls := 0
	w.shell.SetExplorerDrag(func() (string, error) { hostCalls++; return "copied", nil })
	w.sidebar.show("files")
	settle()
	f := w.files
	m := f.current()
	if m == nil || !m.readOnly || !strings.Contains(f.foot.Text, "Read-only") {
		t.Fatal("detached SFTP did not explain its read-only state")
	}
	for _, b := range f.writeOnly {
		if !b.Hidden {
			t.Fatal("detached write button is visible")
		}
	}
	m.selected = "/home/admin/notes9.txt"
	for _, action := range []string{"upload", "uploadWindows", "download", "paste", "delete", "rename", "new", "newFile", "permissions", "cut"} {
		f.command(action)
		if topDialog(u) != nil {
			t.Fatalf("detached %s opened a mutation dialog", action)
		}
	}
	if _, err := f.request(m, "write-text", map[string]any{"path": m.selected, "content": "fixture"}); err == nil {
		t.Fatal("accepted a detached SFTP mutation request")
	}
	if f.uploadTarget(m, m.folder, m.gen) {
		t.Fatal("accepted detached upload")
	}
	f.command("edit")
	if opened.Path != m.selected || opened.SessionID != m.id || opened.Create {
		t.Fatalf("explicit workspace Edit opened the wrong file: %+v", opened)
	}
	w.dv.workspace = false
	if f.allows(m, "edit") {
		t.Fatal("single-session view offered workspace Edit")
	}
	w.dv.workspace = true
	var row *sftpRow
	for _, w := range f.list.Children {
		if r, ok := w.(*sftpRow); ok && r.e.Path == m.selected {
			row = r
		}
	}
	if row == nil {
		t.Fatal("fixture file row missing")
	}
	u.Layout()
	b := row.name.Bounds
	at := ui.Point{X: b.X + 2, Y: b.Y + b.H/2}
	if u.Ctx.PointerTarget(at) != row.name {
		t.Fatal("fixture did not hit the actual file name")
	}
	u.Dispatch(&ui.Event{Kind: ui.MouseDown, Button: ui.ButtonLeft, Clicks: 1, Pos: at})
	u.Dispatch(&ui.Event{Kind: ui.MouseMove, Pos: ui.Point{X: at.X + 8, Y: at.Y}})
	settle()
	u.Dispatch(&ui.Event{Kind: ui.MouseMove, Pos: ui.Point{X: w.shell.Bounds.Right() + 20, Y: at.Y}})
	settle()
	u.Dispatch(&ui.Event{Kind: ui.MouseUp, Button: ui.ButtonLeft, Pos: at})
	mu.Lock()
	calls := append([]map[string]any(nil), exports...)
	mu.Unlock()
	if hostCalls != 1 || len(calls) < 2 || calls[0]["action"] != "direct" || calls[1]["action"] != "arm" {
		t.Fatalf("drag-out did not reach copy-only host: calls=%v host=%d", calls, hostCalls)
	}
	binding, _ := calls[0]["binding"].(map[string]any)
	paths, _ := calls[0]["paths"].([]any)
	if binding["kind"] != "terminal" || binding["sessionId"] != m.id || binding["revision"] != float64(7) || len(paths) != 1 || paths[0] != m.selected {
		t.Fatalf("drag-out lost ownership or path: %+v", calls[0])
	}
	f.open(m, row.e)
	settle()
	if !strings.Contains(strings.Join(fake.actions(), "\n"), "preview "+m.selected) || topDialog(u) == nil {
		t.Fatal("double-click in read-only SFTP did not preview the file")
	}
}

func TestSFTPExplorerDropCompanionFileDialogs(t *testing.T) {
	fake := newFakeSFTP()
	var dirs []string
	var dirMu sync.Mutex
	w, u, settle := engineWorkspace(t, http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/transfer/local-files" {
			var req map[string]string
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req["action"] != "mkdir" {
				http.Error(out, "unexpected local operation", http.StatusBadRequest)
				return
			}
			dirMu.Lock()
			dirs = append(dirs, req["path"])
			dirMu.Unlock()
			_ = json.NewEncoder(out).Encode(map[string]bool{"ok": true})
			return
		}
		fake.serve(out, r)
	}))
	likely(w)
	w.sidebar.show("files")
	settle()
	f := w.files
	run := func(action, selected, dest string) {
		t.Helper()
		f.current().selected = selected
		f.command(action)
		d := topDialog(u)
		if d == nil {
			t.Fatalf("%s dialog did not open", action)
		}
		var path *ui.TextField
		ui.Walk(d, func(widget ui.Widget) bool {
			if input, ok := widget.(*ui.TextField); ok {
				path = input
			}
			return true
		})
		if path == nil {
			t.Fatal("missing local path input")
		}
		path.SetValue(dest)
		path.OnEnter()
		settle()
		if msg := f.current().err; msg != "" {
			t.Fatal(msg)
		}
	}
	root := t.TempDir()
	file := filepath.Join(root, "sample.cfg")
	run("upload", "", file)
	run("download", "/home/admin/notes9.txt", file)
	run("download", "/home/admin/configs", root)
	sub := localJoin(root, "configs")
	dirMu.Lock()
	defer dirMu.Unlock()
	if len(dirs) != 1 || dirs[0] != sub {
		t.Fatalf("unexpected local folder requests: %v", dirs)
	}
	want := map[string]string{
		"upload /home/admin/sample.cfg": file,
		"download /home/admin/notes9.txt": file,
		"download /home/admin/configs/core.cfg": localJoin(sub, "core.cfg"),
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	for _, req := range fake.requests {
		action, _ := req["action"].(string)
		if action != "upload" && action != "download" {
			continue
		}
		p, _ := req["path"].(string)
		key := action + " " + p
		dest, ok := want[key]
		if !ok || req["localPath"] != dest || req["overwrite"] != false || req["protocol"] != "ssh" || req["sessionId"] != f.current().id {
			t.Fatalf("unexpected transfer: %v", req)
		}
		delete(want, key)
	}
	if len(want) != 0 {
		t.Fatalf("missing expected transfers: %v", want)
	}
}
