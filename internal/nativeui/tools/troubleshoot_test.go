package tools

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/appstate"
	"networktoolkit/internal/nativeui/engine"
	"networktoolkit/internal/nativeui/nativeuitest"
)

func troubleJob(target, status string, data map[string]any) *appstate.Job {
	raw, _ := json.Marshal(data)
	return &appstate.Job{ID: "trouble1", Tool: troubleTool, Target: target, Status: status, Started: "2026-12-27T21:00:00Z", Result: &appstate.Result{Data: raw}}
}

func troubleSample() map[string]any {
	step := func(id, name, status, detail string) map[string]any {
		return map[string]any{"id": id, "name": name, "status": status, "detail": detail}
	}
	return map[string]any{"steps": []any{
		step("adapter", "Network adapter", "success", "Ethernet is connected (Example Gigabit Adapter)"),
		step("address", "IP address", "success", "192.0.2.25/24, from DHCP"),
		step("gateway", "Router (default gateway)", "success", "192.0.2.1 answers in 1 ms"),
		step("internet", "Internet connection", "success", "Reached the Internet (1.1.1.1)"),
		step("dns", "Name lookup (DNS)", "error", "No answer from 192.0.2.53"),
		step("web", "Web access", "skipped", "Not tested because the test site's name could not be looked up"),
		step("quality", "Connection quality", "success", "0% of replies lost, 12 ms average delay"),
	}, "verdict": map[string]any{"status": "problem", "title": "The Internet works, but names cannot be looked up",
		"cause": "This computer's DNS servers do not answer, while a public DNS server answers normally. The DNS servers are the problem.",
		"actions": []any{
			map[string]any{"text": "Restart the DNS server or the router that provides it."},
			map[string]any{"text": "Use another DNS server, or clear the DNS cache.", "label": "IP configuration", "page": "ipconfig"},
			map[string]any{"text": "On a company network, ask before changing DNS: internal names need the company's servers."},
			map[string]any{"text": "Test a name against another DNS server.", "label": "DNS lookup", "page": "dns", "target": "www.msftconnecttest.com"},
		}}}
}

type troubleEngine struct {
	mu     sync.Mutex
	posted map[string]any
	job    *appstate.Job
}

func troubleHarness(t *testing.T, size ui.Size, theme ui.Theme) (*harness, *troubleEngine) {
	nativeuitest.LoadIcons(t)
	delete(selectedJob, troubleTool)
	te := &troubleEngine{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		te.mu.Lock()
		defer te.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/jobs" && r.Method == http.MethodPost:
			_ = json.NewDecoder(r.Body).Decode(&te.posted)
			te.job = troubleJob("", "completed", troubleSample())
			_ = json.NewEncoder(w).Encode(te.job)
		case r.URL.Path == "/api/jobs":
			list := []*appstate.Job{}
			if te.job != nil {
				list = append(list, te.job)
			}
			_ = json.NewEncoder(w).Encode(list)
		case r.URL.Path == "/api/jobs/trouble1" && te.job != nil:
			_ = json.NewEncoder(w).Encode(te.job)
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{})
		}
	}))
	t.Cleanup(srv.Close)
	h := &harness{queue: make(chan func(), 256), t: t}
	h.shell = app.NewShell(engine.New(srv.URL, "tok"), "0.0.0")
	h.shell.SetPost(func(fn func()) { h.queue <- fn })
	h.ui = ui.NewUI(theme, nativeuitest.NewHost(), h.shell)
	h.ui.Resize(size)
	return h, te
}

func TestTroubleshootPage(t *testing.T) {
	for name, c := range map[string]struct {
		size  ui.Size
		theme ui.Theme
	}{"dark": {ui.Size{W: 1280, H: 900}, ui.Dark}, "light": {ui.Size{W: 1280, H: 900}, ui.Light}, "small": {ui.Size{W: 960, H: 600}, ui.Dark}} {
		t.Run(name, func(t *testing.T) {
			h, te := troubleHarness(t, c.size, c.theme)
			e := envOf(h.shell)
			h.shell.Show(troubleTool)
			e.app.Jobs.PollSoon()
			h.pump(func() bool { h.painted(); return e.app.Jobs.Online() })
			if s := h.painted(); !strings.Contains(s, "Start troubleshooting") || !strings.Contains(s, "Something not connecting?") {
				t.Fatalf("first view: %s", s)
			}
			nativeuitest.Render(t, h.ui, c.size, "troubleshoot-start-"+name)
			p := troublePages[h.shell]
			p.target.SetValue("https://user:secret@example.com/private?x=1")
			p.start()
			h.pump(func() bool { return strings.Contains(h.painted(), "What to try") })
			te.mu.Lock()
			posted := te.posted
			te.mu.Unlock()
			if posted["tool"] != troubleTool || posted["target"] != "example.com:443" {
				t.Fatalf("posted %v", posted)
			}
			h.ui.Layout()
			nativeuitest.Render(t, h.ui, c.size, "troubleshoot-result-"+name)
			s := h.painted()
			for _, want := range []string{"The Internet works, but names cannot be looked up", "IP configuration", "Run again"} {
				if !strings.Contains(s, want) {
					t.Errorf("missing %q in %s", want, s)
				}
			}
			if name != "small" && !strings.Contains(s, "No answer from 192.0.2.53") {
				t.Error("the checks are not shown")
			}
			e.troubleOpen(p.trouble().Verdict.Actions[3])
			if h.shell.Active != "dns" || e.currentTarget("dns") != "www.msftconnecttest.com" {
				t.Errorf("suggestion opened %s for %q", h.shell.Active, e.currentTarget("dns"))
			}
			e.troubleOpen(p.trouble().Verdict.Actions[1])
			if h.shell.Active != "local" || e.localTab() != "ipconfig" {
				t.Errorf("suggestion opened %s", h.shell.Active)
			}
		})
	}
}

func TestTroubleshootLiveStepsReplaceEachOther(t *testing.T) {
	event := func(id, status, detail string) appstate.Event {
		raw, _ := json.Marshal(map[string]any{"type": "step", "value": map[string]any{"id": id, "name": id, "status": status, "detail": detail}})
		return appstate.Event{Data: raw}
	}
	j := &appstate.Job{ID: "x", Tool: troubleTool, Status: "running", Events: []appstate.Event{event("adapter", "running", ""), event("adapter", "success", "up"), event("gateway", "running", "")}}
	got := readTrouble(j)
	if len(got.Steps) != 2 || got.Steps[0].Status != "success" || got.Steps[1].Status != "running" || got.Verdict != nil {
		t.Fatalf("%+v", got)
	}
	snap := troubleSnapshot(readTrouble(troubleJob("example.com", "completed", troubleSample())))
	if len(snap.Tables) != 2 || len(snap.Tables[1].All.Rows) != 7 || snap.Subtitle != "example.com" {
		t.Fatalf("snapshot %+v", snap)
	}
}

func TestTroubleTargetText(t *testing.T) {
	for in, want := range map[string]string{"": "", " example.com ": "example.com", "http://example.com/a": "example.com:80", "192.0.2.10:3389": "192.0.2.10:3389", "[2001:db8::5]:22": "[2001:db8::5]:22", "2001:db8::5": "2001:db8::5"} {
		if got, ok := troubleTargetText(in); !ok || got != want {
			t.Errorf("%q = %q, %v", in, got, ok)
		}
	}
	for _, in := range []string{"192.0.2.0/24", "two words", "ftp://example.com"} {
		if got, ok := troubleTargetText(in); ok {
			t.Errorf("%q was accepted as %q", in, got)
		}
	}
}
