package tools

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/appstate"
	"networktoolkit/internal/nativeui/exportdialog"
	"networktoolkit/internal/nativeui/nativeuitest"
	"networktoolkit/internal/resultexport"
)

func TestResultExportDiscoveryUsesDisplayedFilters(t *testing.T) {
	nativeuitest.LoadIcons(t)
	job := diagJobs(t)["discover"]
	h := newSVGHarness(t, fakeEngine(t, diagRoutes(job)))
	diagPanelViews["discover"] = "results"
	defer delete(diagPanelViews, "discover")
	h.shell.Show("discover")
	var results *diagResults
	var workspace *discoverWorkspace
	h.pump(func() bool {
		ui.Walk(h.ui.Root, func(w ui.Widget) bool {
			if r, ok := w.(*diagResults); ok {
				results = r
			}
			if d, ok := w.(*discoverWorkspace); ok {
				workspace = d
			}
			return true
		})
		return results != nil && workspace != nil && len(workspace.list.cfg.Rows()) > 0
	})
	e := envOf(h.shell)
	pref := e.discoverFilter()
	pref.Query = "192.0.2.1,192.0.2.5"
	pref.RespondedOnly = false
	pref.Status = "all"
	e.saveListPref("network:discover", pref)
	workspace.refresh()
	h.ui.Layout()
	// Pagination may render just one row. Main Copy must retain both matches.
	workspace.list.cfg.PageSize = 1
	workspace.list.Refresh()
	results.copyJob()
	text, _ := h.ui.Ctx.Host.ClipboardText()
	if !strings.Contains(text, "gateway.example.com") || !strings.Contains(text, "switch-core.example.com") || strings.Contains(text, "printer-2f.example.com") {
		t.Fatalf("main copy ignored the visible filters: %s", text)
	}
	snapshot := results.snapshot()
	if len(snapshot.Tables) != 1 || len(snapshot.Tables[0].Filtered.Rows) != 2 || len(snapshot.Tables[0].All.Rows) <= 2 {
		t.Fatalf("incorrect discovery scopes: %#v", snapshot)
	}
	// The hidden Model column is available for an explicit export choice.
	model := false
	for _, c := range snapshot.Tables[0].All.Columns {
		if c.ID == "model" {
			model = true
		}
	}
	if !model {
		t.Fatal("hidden available columns cannot be selected for export")
	}
	for _, theme := range []struct {
		name  string
		value ui.Theme
	}{{"dark", ui.Dark}, {"light", ui.Light}} {
		h.ui.SetTheme(theme.value)
		for _, size := range []ui.Size{{W: 1280, H: 800}, {W: 960, H: 600}} {
			h.ui.Resize(size)
			h.ui.Layout()
			name := "results-export-" + theme.name
			if size.W == 960 {
				name += "-compact"
			}
			nativeuitest.Render(t, h.ui, size, name+"-list")
			e.showResultsExport(snapshot)
			h.ui.Layout()
			if !strings.Contains(h.painted(), "2 rows,") {
				t.Fatal("export dialog lost filtered count")
			}
			var dialog *ui.Dialog
			for _, o := range h.ui.Overlays() {
				if d, ok := o.Widget.(*ui.Dialog); ok {
					dialog = d
				}
			}
			if dialog == nil {
				t.Fatal("export dialog did not open")
			}
			copy := findButton(h, "Copy")
			save := findButton(h, "Export")
			if copy == nil || save == nil || copy.Disabled || save.Disabled {
				t.Fatal("export actions unavailable")
			}
			if copy.Bounds.Bottom() > dialog.Bounds.Bottom() || save.Bounds.Bottom() > dialog.Bounds.Bottom() {
				t.Fatal("export footer is cut off")
			}
			nativeuitest.Render(t, h.ui, size, name+"-dialog")
			dialog.Close()
		}
	}
	pref.Query = "does-not-exist.invalid"
	e.saveListPref("network:discover", pref)
	workspace.refresh()
	h.ui.Ctx.Host.SetClipboardText("unchanged")
	results.copyJob()
	if got, _ := h.ui.Ctx.Host.ClipboardText(); got != "unchanged" {
		t.Fatal("zero matches copied unfiltered data")
	}
}

func TestResultExportMACCopyUsesFilteredRows(t *testing.T) {
	h := newHarness(t, fakeEngine(t, overviewRoutes()))
	e := envOf(h.shell)
	e.app.State.Set("macInput", "00:00:5E:00:53:01\n00:00:5E:00:53:02")
	tab := newMacTab(e).(*macTab)
	h.ui.Root = pageRoot(tab)
	h.ui.Resize(ui.Size{W: 1280, H: 800})
	pref := e.listPref(tab.list.cfg.View, "order", false)
	pref.Query = "00:00:5E:00:53:02"
	e.saveListPref(tab.list.cfg.View, pref)
	tab.list.Refresh()
	rows := tab.filteredRows()
	if len(rows) != 1 || rows[0].Colon != "00:00:5E:00:53:02" {
		t.Fatalf("MAC filtering lost: %#v", rows)
	}
	tab.copyBtn.OnClick()
	if text, _ := h.ui.Ctx.Host.ClipboardText(); strings.Contains(text, "53:01") || !strings.Contains(strings.ToUpper(text), "53:02") {
		t.Fatalf("copied unfiltered MAC addresses: %s", text)
	}
}

func resultExportFixtureJob(t *testing.T, tool, id string, data map[string]any) *appstate.Job {
	t.Helper()
	raw, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	return &appstate.Job{ID: id, Tool: tool, Target: "fixture.example", Status: "completed", Started: "2026-12-14T12:00:00Z",
		Result: &appstate.Result{Summary: "Synthetic result", Data: raw}}
}

func resultExportAllColumns(s exportdialog.Snapshot) map[string][]string {
	columns := make(map[string][]string)
	for _, table := range s.Tables {
		for _, col := range table.All.Columns {
			columns[table.All.ID] = append(columns[table.All.ID], col.ID)
		}
	}
	return columns
}

func resultExportText(t *testing.T, s exportdialog.Snapshot, columns map[string][]string) string {
	t.Helper()
	data, err := resultexport.Encode(exportdialog.Project(s, "filtered", columns), "txt")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestResultExportCollectsSiblingAndCollapsedResultLists(t *testing.T) {
	cfg, _ := exportFixtureConfig()
	first, u, host := newResultListFixture(t, cfg, listPref{Query: "matches", Sort: "address", Direction: "asc", Status: "all"})
	makeList := func(id, value string, results bool) *DataList {
		return first.e.dataList(&ListConfig{ID: id, View: "result:collector:" + id, Name: id, Results: results,
			Rows:    func() []any { return []any{value} },
			Columns: []ListCol{{ID: "value", Name: "Value", Value: func(row any) any { return row }}}})
	}
	second := makeList("second-table", "second sibling result", true)
	third := makeList("collapsed-table", "collapsed result", true)
	hidden := makeList("hidden-table", "hidden control value", true)
	hidden.Hidden = true
	nonResult := makeList("configuration-list", "configuration control value", false)
	hiddenField := kvGridOf([][2]string{{"Hidden field", "hidden field value"}})
	hiddenField.Hidden = true
	collapsed := ui.NewDisclosure("Recorded details", false, ui.VBox(0, third, hiddenField))
	root := ui.VBox(0, first, second, collapsed, hidden, nonResult, kvGridOf([][2]string{{"Run total", "whole-run metadata"}}))
	u.Root = pageRoot(root)
	u.Layout()
	if !collapsed.Body.Base().Hidden {
		t.Fatal("fixture disclosure did not collapse")
	}
	job := resultExportFixtureJob(t, "tcp", "collector-fixture", nil)
	snapshot := snapshotResultWidgets(job, []ui.Widget{root})
	var ids []string
	for _, table := range snapshot.Tables {
		ids = append(ids, table.All.ID)
	}
	if !reflect.DeepEqual(ids, []string{cfg.ID, "second-table", "collapsed-table", job.ID + ":summary"}) {
		t.Fatalf("collector lost a sibling/collapsed list or included a hidden control: %v", ids)
	}
	if !collapsed.Body.Base().Hidden || collapsed.Open {
		t.Fatal("export changed the disclosure state")
	}
	first.e.copyResultsSnapshot(snapshot)
	for _, want := range []string{"192.0.2.20", "second sibling result", "collapsed result"} {
		if !strings.Contains(host.clip, want) {
			t.Fatalf("filtered copy omitted %q: %s", want, host.clip)
		}
	}
	for _, unwanted := range []string{"192.0.2.254", "whole-run metadata", "hidden control value", "configuration control value", "hidden field value"} {
		if strings.Contains(host.clip, unwanted) {
			t.Fatalf("filtered copy added %q", unwanted)
		}
	}
	text := resultExportText(t, snapshot, resultExportAllColumns(snapshot))
	if !strings.Contains(text, "whole-run metadata") || strings.Contains(text, "hidden field value") {
		t.Fatalf("explicit companion metadata projection is incorrect: %s", text)
	}
}

func TestResultExportHTTPRetainsCollapsedHeadersBodyAndStatistics(t *testing.T) {
	cfg, _ := exportFixtureConfig()
	base, u, host := newResultListFixture(t, cfg, listPref{Status: "all"})
	job := resultExportFixtureJob(t, "http", "http-export-fixture", map[string]any{
		"statusCode": 200, "elapsedMs": 12.5, "bodyBytesRead": 37,
		"url": "https://fixture.example/", "finalUrl": "https://fixture.example/final",
		"headers":     map[string]any{"Content-Type": []string{"text/html; charset=utf-8"}, "X-Fixture": "recorded-header"},
		"bodyPreview": "<h1>Café fixture</h1>",
	})
	widgets := base.e.renderHTTP(readJobData(job))
	u.Root = pageRoot(ui.VBox(0, widgets...))
	u.Layout()
	var disclosures []*ui.Disclosure
	ui.Walk(u.Root, func(w ui.Widget) bool {
		if d, ok := w.(*ui.Disclosure); ok {
			disclosures = append(disclosures, d)
		}
		return true
	})
	if len(disclosures) != 2 {
		t.Fatalf("expected collapsed headers and body: %d", len(disclosures))
	}
	for _, d := range disclosures {
		if d.Open || !d.Body.Base().Hidden {
			t.Fatal("HTTP result details are not collapsed in the fixture")
		}
	}
	snapshot := snapshotResultWidgets(job, widgets)
	text := resultExportText(t, snapshot, resultExportAllColumns(snapshot))
	for _, want := range []string{"text/html; charset=utf-8", "recorded-header", "<h1>Café fixture</h1>", "https://fixture.example/final"} {
		if !strings.Contains(text, want) {
			t.Fatalf("HTTP export lost %q: %s", want, text)
		}
	}
	for _, pair := range [][2]string{{"HTTP status", "200"}, {"Total time", "12.5 ms"}, {"Response bytes", "37"}} {
		found := false
		for _, line := range resultTextLines(t, text) {
			if strings.HasPrefix(line, pair[0]+"  ") && strings.TrimSpace(line[len(pair[0]):]) == pair[1] {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("HTTP export lost the field/value pair %q: %s", pair, text)
		}
	}
	base.e.copyResultsSnapshot(snapshot)
	if !strings.Contains(host.clip, "text/html; charset=utf-8") {
		t.Fatal("main copy omitted the filtered header-result table")
	}
	for _, unwanted := range []string{"HTTP status", "Total time", "Response body preview", "recorded-header"} {
		if strings.Contains(host.clip, unwanted) {
			t.Fatalf("main copy silently included companion metadata %q", unwanted)
		}
	}
	for _, d := range disclosures {
		if d.Open || !d.Body.Base().Hidden {
			t.Fatal("HTTP export changed disclosure state")
		}
	}
}

func TestResultExportTLSRetainsVerificationOutcome(t *testing.T) {
	for _, tc := range []struct {
		name, want, detail string
		valid, certificate bool
	}{
		{name: "passed-scalar", valid: true, want: "Certificate validation passed."},
		{name: "failed-with-table", certificate: true, want: "Certificate validation failed.", detail: "certificate name does not match fixture.example"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, _ := exportFixtureConfig()
			base, u, host := newResultListFixture(t, cfg, listPref{Status: "all"})
			data := map[string]any{"serverName": "fixture.example", "verification": map[string]any{"valid": tc.valid, "error": tc.detail}}
			if tc.certificate {
				data["certificates"] = []map[string]any{{"subject": "CN=fixture.example", "issuer": "Fixture CA", "serialNumber": "01"}}
			}
			job := resultExportFixtureJob(t, "tls", "tls-export-"+tc.name, data)
			widgets := base.e.renderTLS(readJobData(job))
			u.Root = pageRoot(ui.VBox(0, widgets...))
			u.Layout()
			snapshot := snapshotResultWidgets(job, widgets)
			text := resultExportText(t, snapshot, resultExportAllColumns(snapshot))
			if !strings.Contains(text, tc.want) || (tc.detail != "" && !strings.Contains(text, tc.detail)) {
				t.Fatalf("TLS export lost verification outcome: %s", text)
			}
			base.e.copyResultsSnapshot(snapshot)
			if tc.certificate {
				if !strings.Contains(host.clip, "CN=fixture.example") || strings.Contains(host.clip, "Certificate validation") {
					t.Fatalf("filtered certificate copy included whole-run metadata: %s", host.clip)
				}
			} else if !strings.Contains(host.clip, tc.want) {
				t.Fatalf("scalar TLS copy omitted its validation result: %s", host.clip)
			}
		})
	}
}
