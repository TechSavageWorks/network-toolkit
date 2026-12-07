package tools

import (
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/engine"
	"networktoolkit/internal/nativeui/nativeuitest"
)

// diagJobs are the README screenshot jobs (scripts/readme-screenshots.browser.cjs
// data): synthetic, documentation addresses only.
func diagJobs(t *testing.T) map[string]map[string]any {
	b, err := os.ReadFile("testdata/diag-jobs.json")
	if err != nil {
		t.Fatal(err)
	}
	var jobs map[string]map[string]any
	if err := json.Unmarshal(b, &jobs); err != nil {
		t.Fatal(err)
	}
	return jobs
}

func diagRoutes(job map[string]any) map[string]any {
	r := overviewRoutes()
	brief := map[string]any{}
	for k, v := range job {
		if k != "events" && k != "result" {
			brief[k] = v
		}
	}
	tool := job["tool"].(string)
	r["/api/jobs"] = []any{brief}
	r["/api/jobs/"+job["id"].(string)] = job
	r["/api/state"] = map[string]any{
		"resultTimePreferences": map[string]any{"hourFormat": "12", "zoneMode": "utc"},
		"target":                job["target"],
		"forms":                 map[string]any{tool: job["options"]},
		"networkRange":          job["target"],
	}
	return r
}

func TestDiagnosticResultsShowEachTool(t *testing.T) {
	nativeuitest.LoadIcons(t)
	jobs := diagJobs(t)
	want := map[string][]string{
		"dns":      {"DNS lookup results", "Resolved IP addresses", "192.0.2.10, 192.0.2.11, 2001:db8::10", "Resolver", "192.0.2.53", "9 of 9 records include a resolver-reported TTL", "mail.example.com"},
		"tcp":      {"Checked", "Open", "SSH", "No response before the timeout"},
		"trace":    {"Destination reached.", "gateway.example.com", "Hop"},
		"ping":     {"Total elapsed", "Received", "Response time"},
		"http":     {"HTTP status", "200"},
		"tls":      {"Certificate validation passed."},
		"smtp":     {"TCP connection", "STARTTLS"},
		"monitor":  {"595"},
		"discover": {"Network discovery", "responded", "hosts finished", "printer-2f.example.com", "Device details", "Copy details"},
	}
	discoverSelected["readme-discover|2026-11-02T09:00:00.000Z"] = "readme-discover|192.0.2.10"
	for name, words := range want {
		t.Run(name, func(t *testing.T) {
			job := jobs[name]
			tool := job["tool"].(string)
			h := newSVGHarness(t, fakeEngine(t, diagRoutes(job)))
			diagPanelViews[tool] = "results"
			defer delete(diagPanelViews, tool)
			h.shell.Show(tool)
			h.pump(func() bool {
				p := h.painted()
				for _, w := range words {
					if !strings.Contains(p, w) {
						return false
					}
				}
				return true
			})
			nativeuitest.Render(t, h.ui, ui.Size{W: 1280, H: 800}, "diag-"+name)
			diagPanelViews[tool] = "configuration"
			h.ui.Layout()
			nativeuitest.Render(t, h.ui, ui.Size{W: 1280, H: 800}, "diag-"+name+"-config")
		})
	}
}

func newSVGHarness(t *testing.T, e *engine.Client) *harness {
	h := newHarness(t, e)
	h.ui = ui.NewUI(ui.Dark, nativeuitest.NewHost(), h.shell)
	h.ui.Resize(ui.Size{W: 1280, H: 800})
	return h
}

// TestDiscoveryKeepsStatusAndFiltersInPlace checks Classic's pinned scan
// status (.network-pinned-status) and the list's own scroll: scrolling the
// addresses leaves the progress, the filter bar and the column headings
// where they were.
func TestDiscoveryKeepsStatusAndFiltersInPlace(t *testing.T) {
	nativeuitest.LoadIcons(t)
	job := diagJobs(t)["discover"]
	h := newSVGHarness(t, fakeEngine(t, diagRoutes(job)))
	h.ui.Resize(ui.Size{W: 1280, H: 600})
	diagPanelViews["discover"] = "results"
	defer delete(diagPanelViews, "discover")
	h.shell.Show("discover")
	var w *discoverWorkspace
	h.pump(func() bool {
		ui.Walk(h.ui.Root, func(v ui.Widget) bool {
			if d, ok := v.(*discoverWorkspace); ok {
				w = d
			}
			return true
		})
		return w != nil && w.list.table != nil && len(w.list.table.rows) > 0
	})
	h.ui.Layout()
	head, bar, top := w.head.Base().Bounds, w.listUI.Children[0].Base().Bounds, w.list.table.headY()
	if top != w.list.table.Bounds.Y {
		t.Fatalf("heading %v starts away from its table %v", top, w.list.table.Bounds.Y)
	}
	p := w.rows.Bounds
	h.ui.Dispatch(&ui.Event{Kind: ui.MouseMove, Pos: ui.Point{X: p.X + 40, Y: p.Y + 80}})
	h.ui.Dispatch(&ui.Event{Kind: ui.MouseWheel, Pos: ui.Point{X: p.X + 40, Y: p.Y + 80}, Wheel: -3})
	h.ui.Layout()
	if w.rows.Offset <= 0 {
		t.Fatal("the address list did not scroll")
	}
	if w.head.Base().Bounds != head || w.listUI.Children[0].Base().Bounds != bar {
		t.Fatalf("status or filters moved: %v %v, were %v %v", w.head.Base().Bounds, w.listUI.Children[0].Base().Bounds, head, bar)
	}
	if got := w.list.table.headY(); got != p.Y {
		t.Fatalf("column headings at %v, want the list's top %v", got, p.Y)
	}
	if w.list.table.Bounds.Y >= p.Y {
		t.Fatal("rows did not move under the headings")
	}
	nativeuitest.Render(t, h.ui, ui.Size{W: 1280, H: 600}, "diag-discover-scrolled")
}

// TestResultListsKeepToolsAndHeadingsAtTheTop checks #toolResultsScroll's
// sticky .data-list-tools and table headings: once the results scroll past
// a list's filter row, the row and the column headings stay at the top.
func TestResultListsKeepToolsAndHeadingsAtTheTop(t *testing.T) {
	nativeuitest.LoadIcons(t)
	checked := 0
	for name, job := range diagJobs(t) {
		if name == "discover" {
			continue
		}
		tool := job["tool"].(string)
		h := newSVGHarness(t, fakeEngine(t, diagRoutes(job)))
		h.ui.Resize(ui.Size{W: 1280, H: 600})
		diagPanelViews[tool] = "results"
		h.shell.Show(tool)
		var lists []*DataList
		find := func() bool {
			lists = nil
			ui.Walk(h.ui.Root, func(v ui.Widget) bool {
				switch d := v.(type) {
				case *DataList:
					if d.stick != nil && d.table != nil && len(d.table.rows) > 3 {
						lists = append(lists, d)
					}
				}
				return true
			})
			return len(lists) > 0
		}
		for end := time.Now().Add(400 * time.Millisecond); !find() && time.Now().Before(end); {
			select {
			case fn := <-h.queue:
				fn()
				h.ui.Layout()
			case <-time.After(20 * time.Millisecond):
			}
		}
		delete(diagPanelViews, tool)
		if len(lists) == 0 {
			continue
		}
		d := lists[0]
		h.ui.Layout()
		s := d.stick
		// Scroll until the list's top has left the area.
		s.Offset += d.Bounds.Y - s.Bounds.Y + 30
		s.Layout(&h.ui.Ctx, s.Bounds)
		if d.table.Bounds.Y >= s.Bounds.Y || d.table.Bounds.Bottom()-d.table.thH() <= s.Bounds.Y+60 {
			continue // too short to scroll under its headings here
		}
		top := s.Bounds.Y
		if d.tools != nil {
			if !d.pinned || d.tools.Base().Bounds.Y != s.Bounds.Y {
				t.Fatalf("%s: tools row at %v, want pinned at %v", name, d.tools.Base().Bounds.Y, s.Bounds.Y)
			}
			if ui.HitTest(d, ui.Point{X: d.tools.Base().Bounds.X + 5, Y: d.tools.Base().Bounds.Y + 5}) == ui.Widget(d.table) {
				t.Fatalf("%s: the rows under the pinned tools row take its clicks", name)
			}
			top = d.tools.Base().Bounds.Bottom()
		}
		if got, want := d.table.headY(), math.Max(d.table.Bounds.Y, top); got != want || d.table.Bounds.Y >= got {
			t.Fatalf("%s: headings at %v, want %v (table at %v)", name, got, want, d.table.Bounds.Y)
		}
		checked++
	}
	if checked == 0 {
		t.Fatal("no result table scrolled under its headings")
	}
}

func TestDiscoveryHorizontalBarStaysVisibleAndKeepsCurrentRows(t *testing.T) {
	nativeuitest.LoadIcons(t)
	job := diagJobs(t)["discover"]
	job["id"] = "discovery-horizontal-test"
	data := job["result"].(map[string]any)["data"].(map[string]any)
	data["note"] = "Long synthetic probe methodology should not consume the results area."
	h := newSVGHarness(t, fakeEngine(t, diagRoutes(job)))
	h.ui.Resize(ui.Size{W: 1024, H: 640})
	diagPanelViews["discover"] = "results"
	defer delete(diagPanelViews, "discover")
	h.shell.Show("discover")
	var w *discoverWorkspace
	h.pump(func() bool {
		ui.Walk(h.ui.Root, func(v ui.Widget) bool {
			if d, ok := v.(*discoverWorkspace); ok {
				w = d
			}
			return true
		})
		return w != nil && w.list.table != nil && len(w.list.table.rows) > 0
	})
	defer delete(discoverOffsets, w.run)
	h.ui.Layout()
	table := w.list.table
	viewport := w.rows.Bounds
	if !table.overflow() || table.Bounds.Bottom() <= viewport.Bottom()+10 {
		t.Fatalf("fixture must overflow on both axes: table %v, viewport %v", table.Bounds, viewport)
	}
	track, thumb := table.hbar()
	if track.Empty() || track.Bottom() > viewport.Bottom() || track.Y < viewport.Bottom()-hbarH {
		t.Fatalf("horizontal bar %v not at viewport edge %v", track, viewport)
	}
	start := ui.Point{X: thumb.X + thumb.W/2, Y: thumb.Y + thumb.H/2}
	end := ui.Point{X: track.Right() - 2, Y: start.Y}
	h.ui.Dispatch(&ui.Event{Kind: ui.MouseDown, Button: ui.ButtonLeft, Pos: start})
	h.ui.Dispatch(&ui.Event{Kind: ui.MouseMove, Pos: end})
	h.ui.Dispatch(&ui.Event{Kind: ui.MouseUp, Button: ui.ButtonLeft, Pos: end})
	if table.sx <= 0 || w.rows.Offset != 0 {
		t.Fatalf("drag moved to x=%v y=%v; expected horizontal motion only", table.sx, w.rows.Offset)
	}
	sx := table.sx
	w.rows.Offset = 40
	w.rows.Layout(&h.ui.Ctx, viewport)
	after, _ := table.hbar()
	if track.Y != after.Y {
		t.Fatalf("bar moved from %v to %v after vertical scrolling", track.Y, after.Y)
	}
	sy := w.rows.Offset
	w.refresh()
	w.Layout(&h.ui.Ctx, w.Bounds)
	if w.list.table.sx != sx || w.rows.Offset != sy {
		t.Fatalf("refresh lost scroll positions: x=%v y=%v; want x=%v y=%v", w.list.table.sx, w.rows.Offset, sx, sy)
	}
	if strings.Contains(h.painted(), "Long synthetic probe methodology") {
		t.Fatal("probe methodology is still taking space in Discovery results")
	}
}
