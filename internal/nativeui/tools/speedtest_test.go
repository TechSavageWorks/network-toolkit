package tools

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/engine"
	"networktoolkit/internal/nativeui/nativeuitest"
)

// speedEngine answers /api/speed-test with a finished LAN result, a running
// server and a history, and records what the page posts (documentation
// addresses only).
type speedEngine struct {
	mu    sync.Mutex
	posts map[string]map[string]any
	state map[string]any
}

func newSpeedEngine(t *testing.T, state map[string]any) (*speedEngine, *engine.Client) {
	se := &speedEngine{posts: map[string]map[string]any{}, state: state}
	result := map[string]any{"kind": "lan", "server": "192.0.2.20:5299", "started": "2026-12-05T10:00:00Z", "finished": "2026-12-05T10:00:25Z",
		"latencyMs": 0.42, "latencyMinMs": 0.31, "latencyMaxMs": 0.9, "jitterMs": 0.05, "latencySamples": 20,
		"downloadMbps": 941.3, "downloadBytes": 1176625000, "downloadLatencyMs": 1.8, "downloadSeries": []any{map[string]any{"t": 0.5, "mbps": 900}, map[string]any{"t": 1, "mbps": 940}, map[string]any{"t": 1.5, "mbps": 945}},
		"uploadMbps": 12450, "uploadBytes": 1100000000, "uploadSeries": []any{map[string]any{"t": 0.5, "mbps": 12000}, map[string]any{"t": 1, "mbps": 12450}},
		"streams": 4, "durationSeconds": 10, "notes": []any{"Upload was limited by this computer."}}
	status := map[string]any{
		"run":       map[string]any{"id": "r1", "kind": "lan", "status": "completed", "result": result},
		"history":   []any{result},
		"server":    map[string]any{"port": 5299, "code": "482913", "started": "2026-12-05T09:59:00Z", "active": 0, "addresses": []any{"192.0.2.25"}, "events": []any{map[string]any{"time": "2026-12-05T10:00:05Z", "remote": "192.0.2.30", "mode": "download", "bytes": 1176625000, "seconds": 10, "streams": 4}}},
		"addresses": []any{"192.0.2.25"},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		se.mu.Lock()
		defer se.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/state":
			_ = json.NewEncoder(w).Encode(se.state)
		case r.URL.Path == "/api/speed-test" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(status)
		case strings.HasPrefix(r.URL.Path, "/api/speed-test/") && r.Method == http.MethodPost:
			b, _ := io.ReadAll(r.Body)
			var body map[string]any
			_ = json.Unmarshal(b, &body)
			se.posts[r.URL.Path] = body
			_ = json.NewEncoder(w).Encode(status)
		case r.URL.Path == "/api/status" || r.URL.Path == "/api/jobs":
			_ = json.NewEncoder(w).Encode(map[string]any{})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return se, engine.New(srv.URL, "tok")
}

func (se *speedEngine) posted(path string) map[string]any {
	se.mu.Lock()
	defer se.mu.Unlock()
	return se.posts[path]
}

func speedHarness(t *testing.T, state map[string]any) (*harness, *speedEngine) {
	nativeuitest.LoadIcons(t)
	se, e := newSpeedEngine(t, state)
	h := &harness{queue: make(chan func(), 256), t: t}
	h.shell = app.NewShell(e, "0.0.0")
	h.shell.SetPost(func(fn func()) { h.queue <- fn })
	h.ui = ui.NewUI(ui.Dark, nativeuitest.NewHost(), h.shell)
	h.ui.Resize(ui.Size{W: 1280, H: 1600})
	return h, se
}

func TestSpeedTestShowsTheResultServerAndHistory(t *testing.T) {
	h, _ := speedHarness(t, map[string]any{"speedTest": map[string]any{"mode": "lan", "lanHost": "192.0.2.20", "lanCode": "123456"}})
	h.shell.Show("speedtest")
	h.pump(func() bool { return strings.Contains(strings.ReplaceAll(h.painted(), " ", ""), "482913") })
	h.ui.Layout()
	nativeuitest.Render(t, h.ui, ui.Size{W: 1280, H: 1600}, "speedtest-lan")
	s := h.painted()
	for _, want := range []string{"Speed test", "Internet", "LAN", "Test to another computer", "Other computer", "Access code", "Seconds each way", "Connections", "Measure", "Download", "Upload", "Start LAN test",
		"Let other computers test to this one", "Server running on port 5299.", "192.0.2.25", "Stop server", "Waiting for a test", "Recent tests", "192.0.2.30", "Download, 4 connections, 1.18 GB",
		"LAN result", "Copy result", "941 Mbps", "12.4 Gbps", "Latency while downloading 1.8 ms", "0.42 ms", "Idle, median of 20 · 0.31 ms to 0.90 ms", "0.05 ms", "Change between replies",
		"Server: 192.0.2.20:5299", "4 connections, 10 s each way", "Upload was limited by this computer.", "Download · peak 945 Mbps", "Upload · peak 12.4 Gbps",
		"History", "This session only", "Clear"} {
		if !strings.Contains(s, want) && !strings.Contains(strings.ReplaceAll(s, " ", ""), strings.ReplaceAll(want, " ", "")) {
			t.Errorf("Speed test does not show %q", want)
		}
	}
	// The access code is never saved and never filled from the saved form.
	if strings.Contains(s, "123456") {
		t.Error("an access code was read from the saved form")
	}
}

func TestSpeedTestStartsWithTheFormAndKeepsTheCodeOut(t *testing.T) {
	h, se := speedHarness(t, map[string]any{"speedTest": map[string]any{"mode": "lan", "lanHost": "192.0.2.20", "seconds": 5, "streams": 2}})
	h.shell.Show("speedtest")
	h.pump(func() bool { return strings.Contains(strings.ReplaceAll(h.painted(), " ", ""), "482913") })
	p := speedPages[h.shell]
	p.code.OnChange("12a34-56789")
	if p.code.Value != "123456" || p.lanCode != "123456" {
		t.Fatalf("access code %q", p.code.Value)
	}
	p.upload.Checked = false
	p.start()
	h.pump(func() bool { return se.posted("/api/speed-test/start") != nil })
	got := se.posted("/api/speed-test/start")
	want := map[string]any{"kind": "lan", "host": "192.0.2.20", "port": float64(5299), "code": "123456", "streams": float64(2), "seconds": float64(5), "download": true, "upload": false}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("start %s = %v, want %v", k, got[k], v)
		}
	}
	var saved map[string]any
	envOf(h.shell).app.State.Get("speedTest", &saved)
	if _, ok := saved["lanCode"]; ok || saved["upload"] != false || saved["mode"] != "lan" {
		t.Fatalf("saved form %v", saved)
	}
	b, _ := json.Marshal(saved)
	if strings.Contains(string(b), "123456") {
		t.Fatal("the access code was saved")
	}
}

func TestSpeedTestRefusesAnIncompleteLANForm(t *testing.T) {
	h, se := speedHarness(t, map[string]any{"speedTest": map[string]any{"mode": "lan"}})
	h.shell.Show("speedtest")
	h.pump(func() bool { return strings.Contains(strings.ReplaceAll(h.painted(), " ", ""), "482913") })
	p := speedPages[h.shell]
	p.start()
	p.host.SetValue("192.0.2.20")
	p.start()
	p.download.Checked, p.upload.Checked = false, false
	p.code.OnChange("123456")
	p.start()
	h.ui.Layout()
	if se.posted("/api/speed-test/start") != nil {
		t.Fatal("an incomplete form started a test")
	}
}

func TestSpeedTestInternetTabAndRunningProgress(t *testing.T) {
	h, _ := speedHarness(t, map[string]any{})
	h.shell.Show("speedtest")
	h.pump(func() bool { return strings.Contains(h.painted(), "Internet speed") })
	p := speedPages[h.shell]
	// A running test is always shown, with its live phase and partial result.
	p.status = &speedStatus{}
	_ = json.Unmarshal([]byte(`{"run":{"id":"r2","kind":"internet","status":"running","progress":{"phase":"download","fraction":0.4,"currentMbps":312.5,"series":[{"t":0.5,"mbps":300},{"t":1,"mbps":312}],"partial":{"kind":"internet","server":"speed.cloudflare.com","latencyMs":12.3,"latencySamples":20}}}}`), p.status)
	p.paint(true)
	h.ui.Layout()
	h.ui.Layout()
	nativeuitest.Render(t, h.ui, ui.Size{W: 1280, H: 1600}, "speedtest-internet-running")
	s := h.painted()
	for _, want := range []string{"Internet speed", "speed.cloudflare.com", "about 250 MB", "Measuring download…", "40%", "313 Mbps", "12.3 ms", "Stop test", "Download · peak 312 Mbps", "Internet result"} {
		if !strings.Contains(s, want) && !strings.Contains(strings.ReplaceAll(s, " ", ""), strings.ReplaceAll(want, " ", "")) {
			t.Errorf("running test does not show %q", want)
		}
	}
	if !p.seconds.Disabled || !p.download.Disabled {
		t.Error("the form stays editable while a test runs")
	}
}

func TestSpeedFormats(t *testing.T) {
	for _, c := range [][2]string{{speedMbps(0), "—"}, {speedMbps(5.123), "5.12 Mbps"}, {speedMbps(55.55), "55.5 Mbps"}, {speedMbps(941.3), "941 Mbps"}, {speedMbps(1234), "1.23 Gbps"}, {speedMbps(12450), "12.4 Gbps"},
		{speedMs(0.005), "<0.01 ms"}, {speedMs(0.42), "0.42 ms"}, {speedMs(12.34), "12.3 ms"}, {speedMs(123.4), "123 ms"}, {speedBytes(0), "0 MB"}, {speedBytes(2.5e9), "2.50 GB"}} {
		if c[0] != c[1] {
			t.Errorf("got %q, want %q", c[0], c[1])
		}
	}
	if got := speedEstimateText(speedPrefs{Seconds: 30, Download: true, Upload: true}); got != "750 MB" {
		t.Errorf("estimate %q", got)
	}
}

func TestSpeedServerAndFileShareControls(t *testing.T) {
	h, se := speedHarness(t, map[string]any{})
	h.shell.Show("speedtest")
	h.pump(func() bool { return strings.Contains(h.painted(), "Internet speed") })
	p := speedPages[h.shell]
	choose := func(label, value string) {
		t.Helper()
		var sel *ui.Select
		ui.Walk(p, func(w ui.Widget) bool {
			if s, ok := w.(*ui.Select); ok && s.Label == label {
				sel = s
			}
			return true
		})
		if sel == nil {
			t.Fatal("missing selector " + label)
		}
		sel.OnChange(value)
	}
	run := func() {
		t.Helper()
		var b *ui.Button
		ui.Walk(p, func(w ui.Widget) bool {
			if btn, ok := w.(*ui.Button); ok && btn.ID == "speed-start" {
				b = btn
			}
			return true
		})
		if b == nil {
			t.Fatal("missing Start button")
		}
		b.OnClick()
		h.pump(func() bool { return !p.busy })
	}
	if p.site != "cloudflare" {
		t.Fatal("Cloudflare default lost")
	}
	choose("Internet test server", "hetzner-hel")
	if se.posted("/api/speed-test/start") != nil {
		t.Fatal("selecting a server started a test")
	}
	run()
	got := se.posted("/api/speed-test/start")
	if got["site"] != "hetzner-hel" || got["download"] != true || got["upload"] != nil {
		t.Fatal("incorrect regional test")
	}
	if runtime.GOOS != "windows" {
		return
	}
	p.setMode("lan")
	choice := func(label string, selected bool) *xbtn {
		t.Helper()
		var found *xbtn
		ui.Walk(p, func(w ui.Widget) bool {
			if button, ok := w.(*xbtn); ok && button.Text == label {
				found = button
			}
			return true
		})
		if found == nil || found.Disabled || found.Selected != selected {
			t.Fatalf("missing enabled %q button with selected=%t", label, selected)
		}
		return found
	}
	choice("Toolkit peer", true)
	choice("File Share (SMB)", false).OnClick()
	choice("File Share (SMB)", true)
	choice("Toolkit peer", false)
	choice("Read existing file", true)
	choice("Write temporary file", false)
	if se.posted("/api/speed-test/start")["site"] != "hetzner-hel" {
		t.Fatal("selecting LAN method started a test")
	}
	p.sharePath.SetValue(`\\fixture\share\existing.bin`)
	run()
	got = se.posted("/api/speed-test/start")
	if got["download"] != true || got["kind"] != "share" || got["sharePath"] != p.sharePath.Value {
		t.Fatal("incorrect share read")
	}
	choice("Write temporary file", false).OnClick()
	choice("Read existing file", false)
	choice("Write temporary file", true)
	if p.sharePath.Value != "" {
		t.Fatal("write reused a read path")
	}
	var browse *ui.Button
	ui.Walk(p, func(w ui.Widget) bool {
		if button, ok := w.(*ui.Button); ok && button.Text == "Choose folder" {
			browse = button
		}
		return true
	})
	if browse == nil || browse.Disabled {
		t.Fatal("missing enabled write folder chooser")
	}
	const original = `\\fixture\share`
	const nested = original + `\selected folder`
	p.sharePath.SetValue(original)
	choice("Write temporary file", true).OnClick()
	if p.sharePath.Value != original {
		t.Fatal("reselecting write cleared the destination")
	}
	var answer string
	p.chooseFolder = func(done func(string, error)) { done(answer, nil) }
	for _, tc := range []struct{ picked, want string }{{"", original}, {`C:\local`, original}, {nested, nested}} {
		answer = tc.picked
		browse.OnClick()
		if p.sharePath.Value != tc.want {
			t.Fatalf("after choosing %q got %q, want %q", answer, p.sharePath.Value, tc.want)
		}
		if se.posted("/api/speed-test/start")["upload"] != false {
			t.Fatal("browsing started a write test")
		}
	}

	// Drive the actual write form and its modal, with no network access.
	const serverPath = `\\fixture`
	const shareRoot = serverPath + `\shared documents`
	const selected = shareRoot + `\nested`
	p.browseShares = func(path string, level shareLevel) ([]string, error) {
		switch {
		case level == shareNetwork && path == "":
			return []string{"fixture", `bad\name`}, nil
		case level == shareServer && path == serverPath:
			return []string{"shared documents"}, nil
		case level == shareFolder && path == shareRoot:
			return []string{"nested"}, nil
		case level == shareFolder && path == selected:
			return nil, nil
		default:
			return nil, os.ErrPermission
		}
	}
	button := func(root ui.Widget, name string) *ui.Button {
		var match *ui.Button
		ui.Walk(root, func(w ui.Widget) bool {
			if b, ok := w.(*ui.Button); ok && b.Text == name {
				match = b
			}
			return true
		})
		return match
	}
	openBrowser := func() *ui.Dialog {
		b := button(p, "Browse server shares")
		if b == nil || b.Disabled {
			t.Fatal("missing server browser")
		}
		b.OnClick()
		for _, overlay := range h.ui.Overlays() {
			if d, ok := overlay.Widget.(*ui.Dialog); ok && d.Title == "Browse server shares" {
				return d
			}
		}
		t.Fatal("server browser did not open")
		return nil
	}
	dialog := openBrowser()
	var address *ui.TextField
	ui.Walk(dialog, func(w ui.Widget) bool {
		if f, ok := w.(*ui.TextField); ok && f.Label == "Server or share path" {
			address = f
		}
		return true
	})
	if address == nil {
		t.Fatal("server address unavailable")
	}
	// An empty box lists the network's computers; a computer opens its shares and Up goes back.
	address.SetValue("")
	button(dialog, "Browse").OnClick()
	h.pump(func() bool { return button(dialog, "fixture") != nil })
	if button(dialog, `bad\name`) != nil || !button(dialog, "Up").Disabled || !button(dialog, "Use this folder").Disabled {
		t.Fatal("network list offered an invalid computer, Up or a selection")
	}
	if computer := button(dialog, "fixture"); computer.Icon != "server" {
		t.Fatalf("computer row icon %q", computer.Icon)
	}
	button(dialog, "fixture").OnClick()
	h.pump(func() bool { return button(dialog, "shared documents") != nil })
	if address.Value != serverPath {
		t.Fatalf("address after choosing a computer %q", address.Value)
	}
	button(dialog, "Up").OnClick()
	h.pump(func() bool { return button(dialog, "fixture") != nil })
	address.SetValue("fixture")
	button(dialog, "Browse").OnClick()
	h.pump(func() bool { return button(dialog, "shared documents") != nil })
	if !button(dialog, "Use this folder").Disabled {
		t.Fatal("server accepted as folder")
	}
	button(dialog, "shared documents").OnClick()
	h.pump(func() bool { return button(dialog, "nested") != nil })
	button(dialog, "nested").OnClick()
	h.pump(func() bool { return !button(dialog, "Use this folder").Disabled })
	button(dialog, "Use this folder").OnClick()
	if p.sharePath.Value != selected {
		t.Fatalf("selected folder %q", p.sharePath.Value)
	}
	dialog = openBrowser()
	button(dialog, "Cancel").OnClick()
	if p.sharePath.Value != selected || se.posted("/api/speed-test/start")["upload"] != false {
		t.Fatal("Cancel changed destination or browsing started a test")
	}
	if os.Getenv("NTK_HOSTED_SHARE_FIXTURE") == "1" && os.Getenv("GITHUB_ACTIONS") == "true" {
		shares, err := listShareFolders(`\\localhost`, shareServer)
		if err != nil {
			t.Fatal("hosted Windows share enumeration:", err)
		}
		computers, err := listShareFolders("", shareNetwork)
		if err != nil {
			t.Fatal("hosted Windows network computer enumeration:", err)
		}
		t.Logf("Network computers on the hosted runner: %q", computers)
		dir := t.TempDir()
		drive := filepath.VolumeName(dir)
		if len(drive) == 2 && slices.Contains(shares, drive[:1]+"$") {
			if err := os.Mkdir(filepath.Join(dir, "browse fixture"), 0700); err != nil {
				t.Fatal(err)
			}
			folders, err := listShareFolders(`\\localhost\`+drive[:1]+"$"+dir[len(drive):], shareFolder)
			if err != nil || !slices.Contains(folders, "browse fixture") {
				t.Fatalf("hosted directory listing: %v %v", folders, err)
			}
			t.Log("Verified Windows server enumeration and nested folder listing on hosted loopback")
		}
	}

	run()
	got = se.posted("/api/speed-test/start")
	if got["upload"] != true || got["download"] != false || got["sharePath"] != p.sharePath.Value {
		t.Fatal("incorrect share write")
	}
}

func TestShareBrowsePathLevels(t *testing.T) {
	for _, tc := range []struct {
		input, path string
		level       shareLevel
		bad         bool
	}{
		{"", "", shareNetwork, false},
		{`  \\ `, "", shareNetwork, false},
		{"fileserver", `\\fileserver`, shareServer, false},
		{`\\fileserver\`, `\\fileserver`, shareServer, false},
		{"bad:name", "", shareNetwork, true},
	} {
		path, level, err := shareBrowsePath(tc.input)
		if (err != nil) != tc.bad || (!tc.bad && (path != tc.path || level != tc.level)) {
			t.Errorf("%q: got %q %v %v", tc.input, path, level, err)
		}
	}
}
