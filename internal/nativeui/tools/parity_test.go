package tools

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/editor"
	"networktoolkit/internal/nativeui/engine"
	"networktoolkit/internal/nativeui/nativeuitest"
	"networktoolkit/internal/nativeui/terminal"
)

// paritySpec is one screen drawn by both interfaces from the same engine
// answers: the native one here, the Classic page by
// scripts/parity-shots.browser.cjs from parity-fixtures.json.
type paritySpec struct {
	Name       string         `json:"name"`
	Page       string         `json:"page"`
	Routes     map[string]any `json:"routes"`
	Classic    string         `json:"classic,omitempty"` // script the Classic page runs after opening Page
	beforeShow func(h *harness, e *env)
	native     func(h *harness, e *env)
	cleanup    func()
}

func parityRoutes() map[string]any {
	r := settingsRoutes()
	for k, v := range map[string]any{
		"/api/status":                     map[string]any{"version": "1.21.120", "os": "windows", "arch": "amd64", "portable": true, "uiHost": "webview2", "uiZoom": 1},
		"/api/terminals":                  map[string]any{"sessions": []any{}},
		"/api/remote-browser":             map[string]any{"sessions": []any{}},
		"/api/terminal-views":             map[string]any{"available": false, "views": []any{}, "owners": map[string]any{}},
		"/api/terminal-window/requests":   map[string]any{"requests": []any{}, "after": 0},
		"/api/editor-views":               map[string]any{"available": true, "ownerInstanceId": "x", "views": []any{}, "incoming": []any{}, "outgoing": []any{}, "owned": map[string]any{}, "recovery": []any{}},
		"/api/editor-views/current":       map[string]any{"available": true, "ownerInstanceId": "x", "views": []any{}, "incoming": []any{}, "outgoing": []any{}, "owned": map[string]any{}, "recovery": []any{}},
		"/api/credentials":                map[string]any{"entries": []any{}, "vault": map[string]any{"available": false, "state": "unavailable"}},
		"/api/credential-vault":           map[string]any{"available": false, "state": "unavailable"},
		"/api/packet-captures":            map[string]any{"captures": []any{}},
		"/api/packet-captures/interfaces": map[string]any{"interfaces": []any{map[string]any{"id": "nics", "name": "All network adapters", "engine": "auto"}}},
		"/api/packet-captures/capabilities": map[string]any{"available": true, "live": true, "file": true, "elevated": false, "note": "Uses Windows Packet Monitor.",
			"interfaces": []any{map[string]any{"id": "nics", "name": "All network adapters", "engine": "auto"}}},
		"/api/transfer/local": map[string]any{"path": `C:\Users\example`, "entries": []any{}, "separator": `\`, "roots": []any{`C:\`},
			"drives": []any{map[string]any{"path": `C:\`, "label": "Local Disk", "kind": "local"}}},
		"/api/terminals/events": map[string]any{"events": []any{}, "sessions": []any{}, "after": 0},
	} {
		r[k] = v
	}
	// Classic's side always runs with the first-launch welcome seen.
	st := map[string]any{}
	if old, ok := r["/api/state"].(map[string]any); ok {
		for k, v := range old {
			st[k] = v
		}
	}
	st["firstLaunchWelcomeSeen"] = true
	r["/api/state"] = st
	return r
}

func paritySpecs(t *testing.T) []paritySpec {
	var specs []paritySpec
	for _, id := range []string{"overview", "profiles", "reports", "ping", "http", "smtp", "discover", "capture", "speedtest", "terminal", "wol", "sftp", "local", "subnet", "editor"} {
		scene := paritySpec{Name: "page-" + id, Page: id, Routes: parityRoutes()}
		if id == "capture" {
			scene.native = checkCaptureStartRow
		}
		if id == "sftp" {
			// An unset SFTP mode opens Server. Capture Client deliberately so
			// this and the running server scene exercise different workspaces.
			state := scene.Routes["/api/state"].(map[string]any)
			state["fileTransferProtocol"] = "sftp"
			state["transferModes"] = map[string]any{"sftp": "client"}
			scene.beforeShow = func(h *harness, e *env) {
				h.pump(func() bool { return e.app.State.Loaded() })
			}
		}
		specs = append(specs, scene)
	}
	// The regular SFTP scene is a client. Keep a running server scene too:
	// its shared-files area, activity panel and splitter have their own layout.
	serverRoutes := parityRoutes()
	serverState := serverRoutes["/api/state"].(map[string]any)
	serverState["fileTransferProtocol"] = "sftp"
	serverState["transferModes"] = map[string]any{"sftp": "server"}
	serverState["transferServerSettings"] = map[string]any{"sftp": map[string]any{
		"bind": "192.0.2.25", "port": 2222, "root": `C:\Shares\backups`, "username": "operator", "access": "readwrite",
	}}
	serverRoutes["/api/transfer/server"] = map[string]any{
		"running": true, "protocol": "sftp", "root": `C:\Shares\backups`, "bind": "192.0.2.25", "port": 2222,
		"address": "192.0.2.25:2222", "fingerprint": "SHA256:exampleexampleexample", "access": "readwrite", "active": 0,
		"transfers": []map[string]any{
			{"time": "2026-12-05T10:00:00Z", "peer": "192.0.2.30", "operation": "Download", "file": "lab-switch.cfg", "bytes": 8192, "status": "Completed", "detail": "Transfer completed"},
			{"time": "2026-12-05T10:01:00Z", "peer": "192.0.2.31", "operation": "Upload", "file": "lab-edge.cfg", "bytes": 0, "status": "Failed", "detail": "Permission denied"},
		},
	}
	serverRoutes["/api/transfer/files"] = map[string]any{"root": `C:\Shares\backups`, "path": "", "parent": "", "entries": []map[string]any{
		{"name": "firmware", "path": "firmware", "directory": true, "modified": "2026-12-05T10:00:00Z"},
		{"name": "lab-switch.cfg", "path": "lab-switch.cfg", "size": 8192, "modified": "2026-12-05T10:00:00Z"},
	}}
	specs = append(specs, paritySpec{Name: "page-sftp-server", Page: "sftp", Routes: serverRoutes,
		beforeShow: func(h *harness, e *env) {
			// Classic waits for saved preferences before navigating. A
			// server restores its configuration when the page is first built.
			h.pump(func() bool { return e.app.State.Loaded() })
		}})
	jobs := diagJobs(t)
	for _, name := range []string{"ping", "dns", "tcp", "trace", "http", "tls", "smtp", "discover"} {
		job := jobs[name]
		tool := job["tool"].(string)
		r := parityRoutes()
		for k, v := range diagRoutes(job) {
			r[k] = v
		}
		// The engine's /api/jobs (without brief=1) lists whole jobs, which
		// the Classic page keeps as they are.
		r["/api/jobs"] = []any{job}
		s := paritySpec{Name: "results-" + name, Page: tool, Routes: r,
			Classic: `document.querySelector('[data-tool-panel="results"]')?.click()`}
		s.native = func(h *harness, e *env) { diagPanelViews[tool] = "results" }
		s.cleanup = func() { delete(diagPanelViews, tool) }
		if name == "discover" {
			s.Name = "results-discover-details"
			key := "readme-discover|2026-11-02T09:00:00.000Z"
			s.Classic += `;setTimeout(()=>{const r=[...document.querySelectorAll('#toolResultsScroll tr, #toolResultsScroll [role=row]')].find(r=>r.textContent.includes('192.0.2.10'));r&&r.click()},300)`
			s.native = func(h *harness, e *env) {
				diagPanelViews[tool] = "results"
				discoverSelected[key] = "readme-discover|192.0.2.10"
			}
			s.cleanup = func() { delete(diagPanelViews, tool); delete(discoverSelected, key) }
		}
		specs = append(specs, s)
	}
	for _, sec := range []string{"General", "Appearance", "Terminal", "Editor", "Graphs", "Transfers", "Network", "Updates", "Confirmations"} {
		sec := sec
		key := map[string]string{"General": "general", "Appearance": "appearance", "Terminal": "terminal", "Editor": "editor", "Graphs": "graphs",
			"Transfers": "transfers", "Network": "network", "Updates": "updates", "Confirmations": "confirmations"}[sec]
		specs = append(specs, paritySpec{Name: "settings-" + key, Page: "overview", Routes: parityRoutes(),
			Classic: fmt.Sprintf(`appSettings();setTimeout(()=>[...document.querySelectorAll('[data-settings-section]')].find(b=>b.textContent.trim()===%q)?.click(),100)`, sec),
			native:  func(h *harness, e *env) { e.openAppSettings(key) },
			cleanup: func() {
				if openSettings != nil {
					openSettings.dlg.Close()
				}
			}})
	}
	specs = append(specs,
		paritySpec{Name: "welcome", Page: "overview", Routes: parityRoutes(),
			Classic: `NetworkToolkitPhase5.open(true)`, native: func(h *harness, e *env) { e.openWelcome(true) }},
		paritySpec{Name: "dialog-status-colors", Page: "ping", Routes: parityRoutes(),
			Classic: `openDiagnosticColorSettings()`, native: func(h *harness, e *env) { e.diagnosticColors() }},
		paritySpec{Name: "dialog-customize", Page: "overview", Routes: parityRoutes(),
			Classic: `[...document.querySelectorAll('button')].find(b=>b.textContent.trim()==='Customize')?.click()`,
			native:  func(h *harness, e *env) { openOverviewCustomize(e) }},
		paritySpec{Name: "dialog-commands", Page: "overview", Routes: parityRoutes(),
			Classic: `document.querySelector('#uxCommandLauncher')?.click()`, native: func(h *harness, e *env) { e.openPalette("commands") },
			cleanup: func() {
				if openPalette != nil {
					openPalette.dlg.Close()
				}
			}},
		paritySpec{Name: "dialog-help", Page: "overview", Routes: parityRoutes(),
			Classic: `document.querySelector('#uxHelpLauncher')?.click()`, native: func(h *harness, e *env) { e.openPalette("help") },
			cleanup: func() {
				if openPalette != nil {
					openPalette.dlg.Close()
				}
			}},
	)
	hosts := parityRoutes()
	hosts["/api/local-tools/hosts"] = hostsRoutes()["/api/local-tools/hosts"]
	specs = append(specs,
		paritySpec{Name: "navigation-hosts", Page: "local", Routes: hosts,
			native: func(h *harness, e *env) { resetHosts(); clickHostsTab(h) }},
		paritySpec{Name: "navigation-local-subnet", Page: "subnet", Routes: parityRoutes(), native: useReportedSubnet},
		paritySpec{Name: "navigation-settings-sftp", Page: "overview", Routes: parityRoutes(), native: openSFTPFromSettings},
		paritySpec{Name: "settings-search-choice", Page: "overview", Routes: parityRoutes(),
			native: searchClockFormat, cleanup: func() { openSettings.dlg.Close() }},
	)
	return specs
}

func parityEngine(t *testing.T, routes map[string]any) *engine.Client {
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		v, ok := routes[r.Method+" "+r.URL.Path]
		if !ok {
			v, ok = routes[r.URL.Path]
		}
		if !ok {
			v = map[string]any{}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}))
	t.Cleanup(srv.Close)
	return engine.New(srv.URL, "tok")
}

// settle runs the window's queued work for d, laying out after each step.
func (h *harness) settle(d time.Duration) {
	end := time.Now().Add(d)
	for time.Now().Before(end) {
		select {
		case fn := <-h.queue:
			fn()
		case <-time.After(20 * time.Millisecond):
		}
		h.ui.Layout()
	}
}

// TestParityScreens draws every page, results view, App settings section and
// dialog listed in paritySpecs into NTK_PARITY (PNG with the window's own
// drawing code on Windows with NTK_PREVIEW_GDI, SVG elsewhere) and writes
// parity-fixtures.json for the Classic side. The parity workflow puts both
// side by side.
func TestParityScreens(t *testing.T) {
	dir := os.Getenv("NTK_PARITY")
	if dir == "" {
		t.Skip("set NTK_PARITY to a folder to draw the parity screens")
	}
	t.Setenv("NTK_PREVIEW", dir)
	nativeuitest.LoadIcons(t)
	specs := paritySpecs(t)
	data, err := json.MarshalIndent(specs, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "parity-fixtures.json"), data, 0644); err != nil {
		t.Fatal(err)
	}
	for _, th := range []ui.Theme{ui.Dark, ui.Light} {
		for _, s := range specs {
			t.Run(s.Name+"-"+th.Name, func(t *testing.T) {
				h := newSVGHarness(t, parityEngine(t, s.Routes))
				h.ui.SetTheme(th)
				e := envOf(h.shell)
				if s.beforeShow != nil {
					s.beforeShow(h, e)
				}
				if s.native != nil && strings.HasPrefix(s.Name, "results-") {
					s.native(h, e)
				}
				h.shell.Show(s.Page)
				h.settle(600 * time.Millisecond)
				if s.native != nil && !strings.HasPrefix(s.Name, "results-") {
					s.native(h, e)
					h.settle(400 * time.Millisecond)
				}
				// These workspaces register outside the tools package. A shell
				// placeholder can otherwise pass the screenshot existence checks.
				if s.Page == "terminal" || s.Page == "editor" {
					found := false
					ui.Walk(h.ui.Root, func(w ui.Widget) bool {
						switch w.(type) {
						case *editor.Editor:
							found = found || s.Page == "editor"
						case *terminal.Workspace:
							found = found || s.Page == "terminal"
						}
						return true
					})
					if !found {
						t.Fatalf("the real %s workspace was not mounted", s.Page)
					}
				}
				nativeuitest.Render(t, h.ui, ui.Size{W: 1280, H: 800}, s.Name+"-"+th.Name)
				if os.Getenv("NTK_PARITY_DUMP") != "" {
					dumpWidgets(t, h.shell, filepath.Join(dir, s.Name+"-"+th.Name+".txt"))
				}
				if s.cleanup != nil {
					s.cleanup()
				}
			})
		}
	}
}

// dumpWidgets writes each widget's type, bounds and text, indented by depth
// (NTK_PARITY_DUMP=1), to compare positions with the Classic page's.
func dumpWidgets(t *testing.T, root ui.Widget, file string) {
	var b strings.Builder
	var walk func(w ui.Widget, d int)
	walk = func(w ui.Widget, d int) {
		n := w.Base()
		r := n.Bounds
		if r.Empty() {
			return
		}
		text := ""
		if v := reflect.Indirect(reflect.ValueOf(w)); v.Kind() == reflect.Struct {
			if f := v.FieldByName("Text"); f.IsValid() && f.Kind() == reflect.String {
				text = f.String()
			}
		}
		fmt.Fprintf(&b, "%s%T y=%.0f h=%.0f x=%.0f w=%.0f %q\n", strings.Repeat(" ", d), w, r.Y, r.H, r.X, r.W, text)
		for _, c := range n.Children {
			walk(c, d+1)
		}
	}
	walk(root, 0)
	if err := os.WriteFile(file, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}
