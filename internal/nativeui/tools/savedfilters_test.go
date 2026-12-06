package tools

import (
	"strings"
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/nativeuitest"
)

// TestSavedFiltersSaveAndLoad checks saved-result-filters.js: the discovery
// list's Saved filters saves the query and outcome, and loading it puts
// them back without starting anything.
func TestSavedFiltersSaveAndLoad(t *testing.T) {
	nativeuitest.LoadIcons(t)
	job := diagJobs(t)["discover"]
	h := newSVGHarness(t, fakeEngine(t, diagRoutes(job)))
	diagPanelViews["discover"] = "results"
	defer delete(diagPanelViews, "discover")
	h.shell.Show("discover")
	h.pump(func() bool { return strings.Contains(h.painted(), "Saved filters (0)") })
	e := envOf(h.shell)
	p := e.discoverFilter()
	p.Query, p.Status = "192.0.2.10", "open"
	e.saveListPref("network:discover", p)
	c := &sfContext{scope: "network:discover", network: true, capture: func() *sfFilter {
		f := e.discoverFilter()
		return sfClean(map[string]any{"query": f.Query, "status": f.Status, "respondedOnly": f.RespondedOnly}, "network:discover")
	}}
	id, err := e.mutateSavedFilter(c.scope, "create", "", "Open ports", c.capture(), false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.mutateSavedFilter(c.scope, "create", "", "open PORTS", c.capture(), false); err == nil {
		t.Fatal("a second filter with the same name was saved")
	}
	if _, err := e.mutateSavedFilter(c.scope, "delete", id, "", nil, false); err == nil {
		t.Fatal("Delete ran without its confirmation")
	}
	h.ui.Layout()
	if !strings.Contains(h.painted(), "Saved filters (1)") {
		t.Fatal("the button did not count the new filter")
	}
	rows := e.savedFilters().scopes["network:discover"]
	if len(rows) != 1 || rows[0].Filter.Query != "192.0.2.10" || rows[0].Filter.Status != "open" {
		t.Fatalf("saved %+v", rows)
	}
	// Loading through the toolbar's button puts the options back.
	p.Query, p.Status = "", "all"
	e.saveListPref("network:discover", p)
	var w *discoverWorkspace
	ui.Walk(h.ui.Root, func(v ui.Widget) bool {
		if d, ok := v.(*discoverWorkspace); ok {
			w = d
		}
		return true
	})
	b := w.savedFilters().(*sfButton)
	b.OnClick()
	h.ui.Layout()
	if !strings.Contains(h.painted(), "Choose a saved filter") {
		t.Fatal("the Saved filters dialog did not open")
	}
	var choice *ui.Select
	ui.Walk(h.ui.Root, func(v ui.Widget) bool {
		if s, ok := v.(*ui.Select); ok && s.Label == "Saved filter" {
			choice = s
		}
		return true
	})
	for _, o := range h.ui.Overlays() {
		ui.Walk(o.Widget, func(v ui.Widget) bool {
			if s, ok := v.(*ui.Select); ok && s.Label == "Saved filter" {
				choice = s
			}
			return true
		})
	}
	if choice == nil {
		t.Fatal("no saved filter choice")
	}
	choice.OnChange(id)
	var load *ui.Button
	for _, o := range h.ui.Overlays() {
		ui.Walk(o.Widget, func(v ui.Widget) bool {
			if bt, ok := v.(*ui.Button); ok && bt.Text == "Load" {
				load = bt
			}
			return true
		})
	}
	if load == nil || load.Disabled {
		t.Fatal("Load is not available for the chosen filter")
	}
	load.OnClick()
	if f := e.discoverFilter(); f.Query != "192.0.2.10" || f.Status != "open" {
		t.Fatalf("loaded %+v", f)
	}
}

func TestSavedFiltersNormalize(t *testing.T) {
	if sfClean(map[string]any{"query": "x", "status": "<bad>"}, "network:discover") != nil {
		t.Fatal("an unsafe token was accepted")
	}
	if sfClean(map[string]any{"query": "x", "statistic": "median"}, "result:ping:samples") != nil {
		t.Fatal("an unknown statistic was accepted")
	}
	f := sfClean(map[string]any{"query": "a\nb"}, "result:ping:samples")
	if f == nil || f.Query != "a b" || f.Status != "all" || f.LegacyStatus != "all" || f.Type != "all" {
		t.Fatalf("clean %+v", f)
	}
	for _, s := range []string{"result:ping", "network:discover", "result:ping:samples"} {
		if !sfSafeScope(s) {
			t.Fatal(s)
		}
	}
	for _, s := range []string{"result:__proto__", "Result:ping", "other:x"} {
		if sfSafeScope(s) {
			t.Fatal(s)
		}
	}
}
