package app

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/engine"
	"networktoolkit/internal/nativeui/nativeuitest"
)

// fakeTransferEngine answers the File Transfer routes with fictional data.
func fakeTransferEngine(t *testing.T) (*httptest.Server, func() []map[string]any) {
	var mu sync.Mutex
	var posts []map[string]any
	h := http.NewServeMux()
	write := func(w http.ResponseWriter, v any) { json.NewEncoder(w).Encode(v) }
	mod := "2026-11-01T06:00:00Z"
	h.HandleFunc("/api/transfer/local", func(w http.ResponseWriter, r *http.Request) {
		write(w, map[string]any{"path": `C:\Users\operator`, "parent": `C:\Users`, "separator": `\`, "roots": []string{`C:\`},
			"drives": []map[string]any{{"path": `C:\`, "label": "Local Disk", "kind": "fixed"}},
			"entries": []map[string]any{
				{"name": "archive", "path": `C:\Users\operator\archive`, "directory": true, "modified": mod},
				{"name": "switch-2-2026-11-01.cfg", "path": `C:\Users\operator\switch-2-2026-11-01.cfg`, "size": 9830, "modified": mod},
				{"name": "switch-10-2026-11-01.cfg", "path": `C:\Users\operator\switch-10-2026-11-01.cfg`, "size": 8192, "modified": mod},
			}})
	})
	h.HandleFunc("/api/transfer/local-files", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		posts = append(posts, body)
		mu.Unlock()
		write(w, map[string]any{"ok": true})
	})
	h.HandleFunc("/api/credentials", func(w http.ResponseWriter, r *http.Request) {
		write(w, map[string]any{"entries": []map[string]any{{"id": "cred1", "name": "Lab switch", "username": "operator", "kind": "password"}}})
	})
	// Saved connections of the Text Editor's Connections panel.
	h.HandleFunc("/api/editor-views/saved-connections", func(w http.ResponseWriter, r *http.Request) {
		write(w, map[string]any{"profiles": []map[string]any{
			{"id": "ssh:s1", "name": "Core", "protocol": "ssh", "host": "192.0.2.12", "port": 22},
			{"id": "ftp:f9", "name": "Backups", "protocol": "ftps", "host": "192.0.2.40", "port": 21},
		}, "pendingRequest": ""})
	})
	h.HandleFunc("/api/editor-views/saved-connections/request", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		posts = append(posts, map[string]any{"savedRequest": body["id"]})
		mu.Unlock()
		write(w, map[string]any{"requestId": "0123456789abcdef0123456789abcdef", "pending": true})
	})
	h.HandleFunc("/api/remote-browser", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			write(w, map[string]any{"sessions": []any{}})
			return
		}
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		posts = append(posts, body)
		mu.Unlock()
		switch body["action"] {
		case "fingerprint":
			write(w, map[string]any{"fingerprint": "SHA256:exampleexampleexample"})
		case "connect", "list":
			write(w, map[string]any{"ok": true, "connectionId": "conn1", "path": "/backups", "parent": "/",
				"entries": []map[string]any{
					{"name": "2026-11", "path": "/backups/2026-11", "directory": true, "modified": mod},
					{"name": "ap-floor2.cfg", "path": "/backups/ap-floor2.cfg", "size": 13312, "modified": mod},
				}})
		default:
			write(w, map[string]any{"ok": true})
		}
	})
	running := map[string]bool{}
	status := func(p string) map[string]any {
		st := map[string]any{"running": running[p], "protocol": p, "root": `C:\Shares\backups`, "bind": "192.0.2.10", "port": 2222, "access": "readwrite", "active": 0,
			"transfers": []map[string]any{{"time": mod, "peer": "192.0.2.21", "operation": "Download", "file": "core-sw1.cfg", "bytes": 18234, "status": "Completed", "detail": "Transfer completed"},
				{"time": mod, "peer": "192.0.2.22", "operation": "Upload", "file": "edge-sw4.cfg", "bytes": 0, "status": "Failed", "detail": "permission denied"}}}
		if running[p] {
			st["address"], st["fingerprint"] = "192.0.2.10:2222", "SHA256:serverserverserver"
		}
		return st
	}
	h.HandleFunc("/api/transfer/drop-upload", func(w http.ResponseWriter, r *http.Request) {
		reader, err := r.MultipartReader()
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		meta, err := reader.NextPart()
		if err != nil || meta.FormName() != "destination" {
			http.Error(w, "missing destination", 400)
			return
		}
		var dest map[string]any
		if err := json.NewDecoder(meta).Decode(&dest); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		part, err := reader.NextPart()
		if err != nil || part.FormName() != "file" {
			http.Error(w, "missing file", 400)
			return
		}
		data, err := io.ReadAll(part)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		dest["action"], dest["bytes"] = "drop-upload", string(data)
		mu.Lock()
		posts = append(posts, dest)
		mu.Unlock()
		write(w, map[string]any{"ok": true})
	})
	h.HandleFunc("/api/transfer/server", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			mu.Lock()
			defer mu.Unlock()
			write(w, status(r.URL.Query().Get("protocol")))
			return
		}
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		defer mu.Unlock()
		posts = append(posts, body)
		p, _ := body["protocol"].(string)
		switch body["action"] {
		case "start":
			running[p] = true
		case "stop":
			running[p] = false
		}
		write(w, status(p))
	})
	h.HandleFunc("/api/transfer/files", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			if r.URL.Query().Get("preview") != "" {
				write(w, map[string]any{"binary": false, "content": "hostname core-sw1\n"})
				return
			}
			write(w, map[string]any{"root": `C:\Shares\backups`, "path": "", "parent": "", "entries": []map[string]any{
				{"name": "firmware", "path": "firmware", "directory": true, "size": 0, "modified": mod},
				{"name": "core-sw1.cfg", "path": "core-sw1.cfg", "directory": false, "size": 18234, "modified": mod},
			}})
			return
		}
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		posts = append(posts, body)
		mu.Unlock()
		write(w, map[string]any{"ok": true, "message": "Folder created"})
	})
	h.HandleFunc("/api/system", func(w http.ResponseWriter, r *http.Request) {
		write(w, map[string]any{"hostname": "lab-pc", "interfaces": []map[string]any{{"name": "Ethernet", "description": "Example Ethernet Adapter", "up": true, "addresses": []string{"192.0.2.10/24"}}}})
	})
	var job map[string]any
	h.HandleFunc("/api/jobs", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Method == http.MethodPost {
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			posts = append(posts, body)
			job = map[string]any{"id": "job1", "tool": body["tool"], "target": body["target"], "options": body["options"], "status": "completed", "started": mod, "finished": mod,
				"events": []map[string]any{{"time": mod, "level": "info", "message": "Requesting core-sw1.cfg from 192.0.2.30"}, {"time": mod, "level": "info", "message": "Transfer progress", "data": map[string]any{"type": "transfer-progress", "bytes": 18234, "totalBytes": 18234}}},
				"result": map[string]any{"summary": "Downloaded core-sw1.cfg (18,234 bytes).", "data": map[string]any{"server": "192.0.2.30", "port": 69, "operation": "download", "remotePath": "core-sw1.cfg", "localPath": `C:\Users\operator\core-sw1.cfg`, "bytesTransferred": 18234, "negotiatedBlockSize": 1428, "elapsedMs": 412}}}
			write(w, job)
			return
		}
		if job == nil {
			write(w, []any{})
			return
		}
		write(w, []any{job})
	})
	h.HandleFunc("/api/jobs/", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		write(w, job)
	})
	h.HandleFunc("/api/explorer-transfer", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			if r.URL.Query().Get("id") == "prepared1" {
				write(w, map[string]any{"state": "ready"})
				return
			}
			write(w, map[string]any{"state": "finished", "message": "Copied 2 items to Windows Explorer.", "entries": 2, "bytes": 18022})
			return
		}
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		posts = append(posts, body)
		mu.Unlock()
		if body["action"] == "prepare" {
			write(w, map[string]any{"id": "prepared1", "state": "ready"})
			return
		}
		write(w, map[string]any{"id": "drag1", "state": "ready"})
	})
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv, func() []map[string]any { mu.Lock(); defer mu.Unlock(); return append([]map[string]any(nil), posts...) }
}

type transferHarness struct {
	t     *testing.T
	shell *Shell
	ui    *ui.UI
	page  *transferPage
	queue chan func()
	posts func() []map[string]any
}

func newTransferHarness(t *testing.T, theme ui.Theme) *transferHarness {
	nativeuitest.LoadIcons(t)
	srv, posts := fakeTransferEngine(t)
	h := &transferHarness{t: t, queue: make(chan func(), 512), posts: posts}
	h.shell = NewShell(engine.New(srv.URL, "token"), "0.0.0")
	h.shell.SetPost(func(fn func()) { h.queue <- fn })
	h.ui = ui.NewUI(theme, nativeuitest.NewHost(), h.shell)
	h.ui.Resize(ui.Size{W: 1440, H: 900})
	h.shell.Show("sftp")
	h.page = h.shell.built["sftp"].(*transferPage)
	h.ui.Layout()
	return h
}

func (h *transferHarness) settle(what string, cond func() bool) {
	h.t.Helper()
	deadline := time.After(5 * time.Second)
	for !cond() {
		select {
		case fn := <-h.queue:
			fn()
			h.ui.Layout()
		case <-deadline:
			h.t.Fatalf("timed out waiting for %s", what)
		}
	}
	h.ui.Layout()
}

func (h *transferHarness) text() string { return nativeuitest.SVG(h.ui, ui.Size{W: 1440, H: 900}) }

func TestTransferClientBrowsesAndConnects(t *testing.T) {
	h := newTransferHarness(t, ui.Light)
	h.page.setMode("client")
	v := h.page.views["ssh"]
	c := v.c
	h.settle("the local folder", func() bool { return c.local.loaded })
	// Folders first, then natural name order.
	rows := c.local.visible()
	if rows[0].Name != "archive" || rows[1].Name != "switch-2-2026-11-01.cfg" || rows[2].Name != "switch-10-2026-11-01.cfg" {
		t.Fatalf("local order %v", rows)
	}
	c.cfg.Host, c.cfg.Username = "192.0.2.12", "operator"
	c.connect()
	if !strings.Contains(c.note, "fingerprint") {
		t.Fatalf("SFTP connected without a verified fingerprint: %q", c.note)
	}
	c.cfg.Fingerprint = "SHA256:exampleexampleexample"
	c.cfg.password = "secret"
	c.connect()
	h.settle("the connection", func() bool { return c.connected && c.remote.loaded })
	if c.connID != "conn1" || c.cfg.password != "" {
		t.Errorf("connection %q; the typed password is kept: %v", c.connID, c.cfg.password != "")
	}
	text := h.text()
	for _, want := range []string{"SFTP connection", "Connected", "This computer", "Remote SFTP server", "ap-floor2.cfg", "Transfer queue and activity", "Connected SSH file browser to 192.0.2.12", "Upload", "Rename / move", "Active session"} {
		if !strings.Contains(text, want) {
			t.Errorf("client does not show %q", want)
		}
	}
	nativeuitest.Render(t, h.ui, ui.Size{W: 1440, H: 900}, "transfer-client")
	// Download one file into the local folder.
	c.remote.selected = map[string]bool{"/backups/ap-floor2.cfg": true}
	c.perform(rbOp{action: "download", entries: c.remote.chosen()})
	h.settle("the download", func() bool { return !c.busy })
	var got map[string]any
	for _, p := range h.posts() {
		if p["action"] == "download" {
			got = p
		}
	}
	if got == nil || got["connectionId"] != "conn1" || got["localPath"] != `C:\Users\operator\ap-floor2.cfg` || got["password"] != nil {
		t.Errorf("download request %v", got)
	}
	// The rail's open tab collapses the sidebar on a second press.
	v.selectTab("settings", true)
	if !v.layoutPrefs().Collapsed {
		t.Error("the open rail tab did not collapse the sidebar")
	}
	v.selectTab("settings", true)
	if v.layoutPrefs().Collapsed {
		t.Error("the rail tab did not reopen the sidebar")
	}
}

func TestTransferNamesAndPaths(t *testing.T) {
	for _, bad := range []string{"", ".", "..", "a/b", `a\b`, "x\n"} {
		if rbSimpleName(bad) {
			t.Errorf("%q accepted as a file name", bad)
		}
	}
	if rbJoinRemote("/", "a") != "/a" || rbJoinRemote("/x/", "a") != "/x/a" || rbJoinRemote("", "a") != "./a" {
		t.Error("joinRemote")
	}
	if rbJoinLocal(`C:\Users\`, "a") != `C:\Users\a` || rbJoinLocal("/home", "a") != "/home/a" {
		t.Error("joinLocal")
	}
	if rbDirname("/a/b", "remote") != "/a" || rbDirname("/a", "remote") != "/" || rbDirname("a", "remote") != "." {
		t.Error("dirname")
	}
	if rbBytes(float64(9830)) != "9.6 KB" || rbBytes(float64(512)) != "512 B" || rbBytes(nil) != "-" {
		t.Errorf("bytes %q %q", rbBytes(float64(9830)), rbBytes(float64(512)))
	}
}

func TestTransferExplorerDropUpload(t *testing.T) {
	for _, surface := range []string{"file row", "folder address", "empty pane"} {
		t.Run(surface, func(t *testing.T) { testTransferExplorerDropUpload(t, surface, false) })
	}
	t.Run("existing name with manual overwrite enabled", func(t *testing.T) {
		testTransferExplorerDropUpload(t, "folder address", true)
	})
}

func testTransferExplorerDropUpload(t *testing.T, surface string, existing bool) {
	h := newTransferHarness(t, ui.Dark)
	h.page.setMode("client")
	v := h.page.views["ssh"]
	c := v.c
	c.cfg.Host, c.cfg.Username, c.cfg.Fingerprint = "192.0.2.12", "operator", "SHA256:exampleexampleexample"
	c.cfg.password = "example"
	c.connect()
	h.settle("connection", func() bool { return c.connected && c.remote.loaded && c.local.loaded })
	name := "test fixture.cfg"
	if existing {
		name = "ap-floor2.cfg"
		if !slices.ContainsFunc(c.remote.entries, func(e rbEntry) bool { return e.Name == name }) {
			t.Fatal("existing remote destination is missing from the synthetic listing")
		}
		c.overwrite = true // the user enabled Overwrite for explicit transfers
	}
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	list := c.remote.lists[0]
	bounds := list.Bounds
	var at = ui.Point{X: bounds.X + 12, Y: bounds.Y + 42}
	if surface == "folder address" {
		b := v.panes.remote.path.Bounds
		at = ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2}
		if h.ui.Ctx.PointerTarget(at) == list {
			t.Fatal("address fixture accidentally targets the file list")
		}
	}
	if surface == "empty pane" {
		// A filter leaves the open directory in place but clears the rows.
		c.remote.filter = "fixture no existing matches"
		if len(list.rows()) != 0 {
			t.Fatal("fixture list is not empty")
		}
	}
	if !h.ui.Ctx.PointerWithin(v.panes.remote, at) {
		t.Fatalf("hidden or covered pane at %+v", at)
	}
	h.ui.Dispatch(&ui.Event{Kind: ui.FileDrop, Pos: at, Files: []string{path}})
	h.settle("upload confirmation", func() bool { return len(h.ui.Overlays()) > 0 })
	var upload *ui.Button
	overlay := h.ui.Overlays()[len(h.ui.Overlays())-1]
	ui.Walk(overlay.Widget, func(e ui.Widget) bool {
		if b, ok := e.(*ui.Button); ok && b.Text == "Upload" {
			upload = b
		}
		return true
	})
	for _, r := range h.posts() {
		if r["action"] == "upload" {
			t.Fatal("drop uploaded without confirmation")
		}
	}
	if upload == nil {
		t.Fatal("missing upload button")
	}
	upload.OnClick()
	h.settle("upload", func() bool { return !c.busy })
	for _, r := range h.posts() {
		if r["action"] == "upload" && r["localPath"] == path && r["path"] == "/backups/"+name && r["connectionId"] == "conn1" {
			if r["overwrite"] != false {
				t.Fatalf("unrelated manual Overwrite selection leaked into a Windows Explorer drop onto an existing name: %v", r)
			}
			if existing && !c.overwrite {
				t.Fatal("drop cleared the manual transfer preference")
			}
			return
		}
	}
	t.Fatalf("missing exact upload request: %v", h.posts())
}

// The independent, manual file picker still honors a deliberately enabled
// manual Overwrite option. Only the external Explorer path loses that option.
func TestManualSFTPUploadKeepsOverwriteChoice(t *testing.T) {
	h := newTransferHarness(t, ui.Dark)
	h.page.setMode("client")
	v := h.page.views["ssh"]
	c := v.c
	c.cfg.Host, c.cfg.Username, c.cfg.Fingerprint = "192.0.2.12", "operator", "SHA256:exampleexampleexample"
	c.cfg.password = "fixture"
	c.connect()
	h.settle("connection", func() bool { return c.connected && c.remote.loaded })
	path := filepath.Join(t.TempDir(), "ap-floor2.cfg")
	if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	c.overwrite = true
	v.uploadPaths([]string{path}, false)
	h.settle("manual upload confirmation", func() bool { return len(h.ui.Overlays()) > 0 })
	for _, req := range h.posts() {
		if req["action"] == "upload" {
			t.Fatal("manual selection bypassed confirmation")
		}
	}
	var upload *ui.Button
	ui.Walk(h.ui.Overlays()[0].Widget, func(w ui.Widget) bool {
		if b, ok := w.(*ui.Button); ok && b.Text == "Upload" {
			upload = b
		}
		return true
	})
	if upload == nil {
		t.Fatal("manual Upload confirmation is missing")
	}
	upload.OnClick()
	h.settle("manual upload", func() bool { return !c.busy })
	for _, req := range h.posts() {
		if req["action"] == "upload" && req["path"] == "/backups/ap-floor2.cfg" && req["overwrite"] == true {
			return
		}
	}
	t.Fatal("manual file chooser did not honor explicit Overwrite")
}

func TestTransferExplorerDropRefusesFTPRemotePane(t *testing.T) {
	h := newTransferHarness(t, ui.Dark)
	h.page.setProtocol("ftp")
	h.page.setMode("client")
	v := h.page.views["ftp"]
	c := v.c
	c.cfg.Host, c.cfg.Username, c.cfg.Security = "192.0.2.12", "operator", "plain"
	c.cfg.password = "fixture"
	c.connect()
	h.settle("connection", func() bool { return c.connected && c.remote.loaded })
	b := v.panes.remote.path.Bounds
	at := ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2}
	if !h.ui.Ctx.PointerWithin(v.panes.remote, at) {
		t.Fatal("FTP address control was not hit")
	}
	h.ui.Dispatch(&ui.Event{Kind: ui.FileDrop, Pos: at, Files: []string{filepath.Join(t.TempDir(), "fixture.cfg")}})
	if !strings.Contains(c.note, "atomic collision handling") || len(h.ui.Overlays()) != 0 || c.busy {
		t.Fatalf("FTP drop should be refused without review or transfer: %q", c.note)
	}
	for _, p := range h.posts() {
		if p["action"] == "upload" {
			t.Fatal("FTP external drop started a transfer")
		}
	}
}

func TestTransferExplorerDropWaitsForValidConfirmation(t *testing.T) {
	for _, mode := range []string{"Cancel", "Remote changed", "Local changed", "Reconnected"} {
		t.Run(mode, func(t *testing.T) {
			h := newTransferHarness(t, ui.Dark)
			h.page.setMode("client")
			c := h.page.views["ssh"].c
			c.cfg.Host, c.cfg.Username, c.cfg.Fingerprint = "192.0.2.12", "operator", "SHA256:exampleexampleexample"
			c.cfg.password = "fictional"
			c.connect()
			h.settle("connection", func() bool { return c.connected && c.remote.loaded && c.local.loaded })
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "fixture.cfg"), []byte("fixture"), 0600); err != nil {
				t.Fatal(err)
			}
			b := c.remote.lists[0].Bounds
			h.ui.Dispatch(&ui.Event{Kind: ui.FileDrop, Pos: ui.Point{X: b.X + 12, Y: b.Y + 42}, Files: []string{dir}})
			h.settle("folder drop confirmation", func() bool { return len(h.ui.Overlays()) > 0 })
			text := "Upload"
			switch mode {
			case "Cancel":
				text = "Cancel"
			case "Remote changed":
				c.remote.request++
			case "Local changed":
				c.local.request++
			case "Reconnected":
				c.epoch++
			}
			var chosen *ui.Button
			top := h.ui.Overlays()[len(h.ui.Overlays())-1]
			ui.Walk(top.Widget, func(w ui.Widget) bool {
				if b, ok := w.(*ui.Button); ok && b.Text == text {
					chosen = b
				}
				return true
			})
			if chosen == nil {
				t.Fatalf("missing %s button", text)
			}
			chosen.OnClick()
			if c.busy {
				t.Fatal("queued a transfer after cancel or a changed target")
			}
			for _, req := range h.posts() {
				if req["action"] == "upload" || req["action"] == "mkdir" {
					t.Fatalf("sent filesystem operation after invalid confirmation: %v", req["action"])
				}
			}
		})
	}
}

func TestTransferDragBetweenPanes(t *testing.T) {
	for _, tc := range []struct {
		name, from, to, action, path, local string
		cancel, stale, covered, address     bool
		captureLost, staleSource            bool
	}{
		{name: "upload", from: "local", to: "remote", action: "upload", path: "/backups/switch-2-2026-11-01.cfg", local: `C:\Users\operator\switch-2-2026-11-01.cfg`},
		{name: "download", from: "remote", to: "local", action: "download", path: "/backups/ap-floor2.cfg", local: `C:\Users\operator\ap-floor2.cfg`},
		{name: "address upload", from: "local", to: "remote", action: "upload", path: "/backups/switch-2-2026-11-01.cfg", local: `C:\Users\operator\switch-2-2026-11-01.cfg`, address: true},
		{name: "escape", from: "local", to: "remote", cancel: true},
		{name: "capture stolen", from: "local", to: "remote", captureLost: true},
		{name: "source list refreshed", from: "local", to: "remote", staleSource: true},
		{name: "same pane", from: "local", to: "local"},
		{name: "refreshed target", from: "local", to: "remote", stale: true},
		{name: "modal covers target", from: "local", to: "remote", covered: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newTransferHarness(t, ui.Dark)
			h.page.setMode("client")
			c := h.page.views["ssh"].c
			c.cfg.Host, c.cfg.Username, c.cfg.Fingerprint = "192.0.2.12", "operator", "SHA256:exampleexampleexample"
			c.cfg.password = "fictional"
			c.connect()
			h.settle("connection", func() bool { return c.connected && c.remote.loaded && c.local.loaded })
			row := func(side string) ui.Point {
				b := c.pane(side).lists[0].Bounds
				return ui.Point{X: b.X + 38, Y: b.Y + fileHeadH + 1.5*fileRowH}
			}
			from, to := row(tc.from), row(tc.to)
			if tc.address {
				b := c.view.panes.remote.path.Bounds
				to = ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2}
				if h.ui.Ctx.PointerTarget(to) == c.remote.lists[0] || !h.ui.Ctx.PointerWithin(c.view.panes.remote, to) {
					t.Fatal("address fixture does not hit the pane outside the list")
				}
			}
			if tc.from == tc.to {
				to.X += 15
			}
			cueVisible := func() bool {
				cv := &textCanvas{}
				h.ui.Paint(cv)
				return strings.Contains(strings.Join(cv.texts, " "), fileCopyDragHint)
			}
			target := h.ui.Ctx.PointerTarget(to)
			h.ui.Dispatch(&ui.Event{Kind: ui.MouseDown, Pos: from, Button: ui.ButtonLeft})
			if cueVisible() {
				t.Fatal("showed copy cue before the pointer moved")
			}
			h.ui.Dispatch(&ui.Event{Kind: ui.MouseMove, Pos: to})
			if !cueVisible() || h.ui.Ctx.PointerTarget(to) != target || len(c.pane(tc.from).chosen()) != 1 {
				t.Fatal("active copy cue did not paint, intercepted the target, or reset the selection")
			}
			if tc.captureLost && !h.ui.CancelCopyDragHint() {
				t.Fatal("could not cancel captured drag without dropping")
			}
			if tc.staleSource {
				c.pane(tc.from).request++
				h.ui.Dispatch(&ui.Event{Kind: ui.MouseMove, Pos: to})
			}
			if (tc.captureLost || tc.staleSource) && cueVisible() {
				t.Fatal("cue persisted after cancellation or a stale source")
			}
			if tc.cancel {
				h.ui.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyEscape})
			}
			if tc.stale {
				c.remote.request++
			}
			var cover *ui.Dialog
			if tc.covered {
				cover = ui.NewDialog("Unrelated dialog", ui.Text("Fixture", 12, ui.WeightNormal, ui.ToneText))
				cover.Show(c.page.x)
			}
			h.ui.Dispatch(&ui.Event{Kind: ui.MouseUp, Pos: to, Button: ui.ButtonLeft})
			if cueVisible() {
				t.Fatal("copy cue leaked into the drop review")
			}
			if cover != nil {
				cover.Close()
			}
			var dialog ui.Widget
			for _, o := range h.ui.Overlays() {
				if o.Modal {
					dialog = o.Widget
				}
			}
			if tc.action == "" {
				if dialog != nil || c.busy {
					t.Fatal("invalid drag started a transfer")
				}
				return
			}
			if dialog == nil || c.busy {
				t.Fatal("cross-pane drag must confirm before transferring")
			}
			var confirm *ui.Button
			ui.Walk(dialog, func(w ui.Widget) bool {
				if b, ok := w.(*ui.Button); ok && strings.EqualFold(b.Text, tc.action) {
					confirm = b
				}
				return true
			})
			if confirm == nil {
				t.Fatal("wrong confirmation")
			}
			confirm.OnClick()
			h.settle("copy completion", func() bool { return !c.busy })
			for _, p := range h.posts() {
				if p["action"] == tc.action && p["path"] == tc.path && p["localPath"] == tc.local && p["connectionId"] == "conn1" && p["overwrite"] == false {
					return
				}
			}
			t.Fatalf("did not copy to the opposite pane: %v", h.posts())
		})
	}
}
