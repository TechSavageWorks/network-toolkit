package tools

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/appstate"
)

type exportFixtureRow struct {
	ID      int
	Address string
	Name    string
	Secret  string
}

func newResultListFixture(t *testing.T, cfg *ListConfig, preference listPref) (*DataList, *ui.UI, *testHost) {
	t.Helper()
	// No engine or settings load: the fixture never contacts a device and
	// delayed store callbacks are dropped instead of modifying saved state.
	state := appstate.New(nil, func(func()) {})
	e := &env{shell: &app.Shell{}, app: &appstate.App{State: state}}
	e.saveListPref(cfg.View, preference)
	previous := lastCtx
	host := &testHost{}
	lastCtx = &ui.Ctx{Theme: ui.Dark, Host: host}
	d := e.dataList(cfg)
	u := ui.NewUI(ui.Dark, host, pageRoot(d))
	u.Resize(ui.Size{W: 1280, H: 800})
	u.Layout()
	t.Cleanup(func() { lastCtx = previous })
	return d, u, host
}

func exportFixtureConfig() (*ListConfig, []*exportFixtureRow) {
	var values []*exportFixtureRow
	var rows []any
	for n := 1; n <= 254; n++ {
		r := &exportFixtureRow{ID: n, Address: fmt.Sprintf("192.0.2.%d", n), Name: fmt.Sprintf("Device %d", n), Secret: fmt.Sprintf("hidden-field-%d", n)}
		values = append(values, r)
		rows = append(rows, r)
	}
	value := func(field func(*exportFixtureRow) string) func(any) any {
		return func(row any) any { return field(row.(*exportFixtureRow)) }
	}
	address := ListCol{ID: "address", Name: "IP address", Type: "ip", Value: value(func(r *exportFixtureRow) string { return r.Address })}
	name := ListCol{ID: "name", Name: "Hostname", Value: value(func(r *exportFixtureRow) string { return r.Name })}
	status := ListCol{ID: "status", Name: "Response", Pill: func(any) (string, string) { return "good", "Responded" }}
	hidden := ListCol{ID: "hidden", Name: "Additional field", Value: value(func(r *exportFixtureRow) string { return r.Secret })}
	cfg := &ListConfig{ID: "test-run-a", View: "result:fixture:hosts", Name: "Hosts", Results: true, PageSize: 10,
		Columns:       []ListCol{address, name, status, {ID: "actions", Name: "Actions", NoSort: true, Value: func(any) any { return "" }, Button: func(any) (string, func()) { return "View", func() {} }}},
		ExportColumns: []ListCol{address, name, status, hidden}, Rows: func() []any { return rows },
		RowKey: func(row any) string { return itoa(row.(*exportFixtureRow).ID) },
		Search: func(row any) string {
			if row.(*exportFixtureRow).ID <= 20 {
				return "matches"
			}
			return "excluded"
		},
		Extra: func(row any) bool { return row.(*exportFixtureRow).ID <= 22 }, DefaultSort: "address"}
	return cfg, values
}

func resultTextLines(t *testing.T, text string) []string {
	t.Helper()
	if !strings.HasSuffix(text, "\r\n") || strings.Contains(text, "\t") || strings.ContainsAny(strings.ReplaceAll(text, "\r\n", ""), "\r\n") {
		t.Fatalf("copy is not a space-aligned CRLF text table: %q", text)
	}
	return strings.Split(strings.TrimSuffix(text, "\r\n"), "\r\n")
}

func TestResultSnapshotCopiesFullFilteredModelAndVisibleFields(t *testing.T) {
	cfg, rows := exportFixtureConfig()
	d, _, host := newResultListFixture(t, cfg, listPref{Query: "matches", Sort: "address", Direction: "desc", Status: "all"})
	if len(d.table.rows) != 10 {
		t.Fatalf("page has %d rows", len(d.table.rows))
	}
	snapshot := d.ResultSnapshot()
	if len(snapshot.All.Rows) != 254 || len(snapshot.Filtered.Rows) != 20 || len(snapshot.Selected.Rows) != 0 {
		t.Fatalf("scope counts: all=%d filtered=%d selected=%d", len(snapshot.All.Rows), len(snapshot.Filtered.Rows), len(snapshot.Selected.Rows))
	}
	if snapshot.All.Rows[0].Values[0] != "192.0.2.254" || snapshot.Filtered.Rows[0].Values[0] != "192.0.2.20" || snapshot.Filtered.Rows[19].Values[0] != "192.0.2.1" {
		t.Fatal("copy scopes do not retain the IP sort")
	}
	if !reflect.DeepEqual(snapshot.VisibleColumns, []string{"address", "name", "status"}) || len(snapshot.All.Columns) != 4 {
		t.Fatalf("visible/available fields: %v, %v", snapshot.VisibleColumns, snapshot.All.Columns)
	}
	d.CopyColumn("address")
	if got := strings.Split(host.clip, "\r\n"); len(got) != 20 || got[0] != "192.0.2.20" || got[19] != "192.0.2.1" {
		t.Fatalf("column copy includes wrong rows: %q", got)
	}
	d.CopyFiltered()
	got := resultTextLines(t, host.clip)
	if len(got) != 22 || got[0] != "IP address  Hostname   Response" || got[1] != "----------  ---------  ---------" {
		t.Fatalf("main copy: %#v", got)
	}
	for i, line := range got[2:] {
		n := 20 - i
		want := fmt.Sprintf("%-10s  %-9s  Responded", fmt.Sprintf("192.0.2.%d", n), fmt.Sprintf("Device %d", n))
		if line != want {
			t.Fatalf("filtered row %d is missing, misaligned or out of order: got %q, want %q", i, line, want)
		}
	}
	if strings.Contains(host.clip, "hidden-field") || strings.Contains(host.clip, "Actions") {
		t.Fatal("copy contains hidden data or action controls")
	}
	d.CopyRow(rows[19])
	if host.clip != "192.0.2.20  Device 20  Responded\r\n" {
		t.Fatalf("row copy: %q", host.clip)
	}
	rows[19].Name, rows[19].Secret = "Changed while running", "new-hidden-value"
	if snapshot.Filtered.Rows[0].Values[1] != "Device 20" || snapshot.Filtered.Rows[0].Values[3] != "hidden-field-20" {
		t.Fatal("snapshot retained live row storage")
	}
}

func TestResultSelectionSurvivesSortRefreshAndExcludesHiddenRows(t *testing.T) {
	cfg, rows := exportFixtureConfig()
	d, _, host := newResultListFixture(t, cfg, listPref{Query: "matches", Sort: "address", Direction: "desc", Status: "all"})
	d.table.toggleResultRow(1) // .19, first page
	d.page = 1
	d.Refresh()
	d.table.toggleResultRow(4) // .6, second page
	p := d.e.listPref(cfg.View, cfg.DefaultSort, cfg.DefaultDesc)
	p.Direction = "asc"
	d.e.saveListPref(cfg.View, p)
	d.Refresh()
	s := d.ResultSnapshot()
	if len(s.Selected.Rows) != 2 || s.Selected.Rows[0].Values[0] != "192.0.2.6" || s.Selected.Rows[1].Values[0] != "192.0.2.19" {
		t.Fatalf("selected rows moved with sort: %+v", s.Selected.Rows)
	}
	rows[5].Name = "Updated hostname"
	rebuilt := d.e.dataList(cfg)
	if selected := rebuilt.ResultSnapshot().Selected.Rows; len(selected) != 2 || selected[0].Values[1] != "Updated hostname" {
		t.Fatalf("selection did not survive a refreshed model: %+v", selected)
	}
	p.Query = "excluded"
	d.e.saveListPref(cfg.View, p)
	d.Refresh()
	if s = d.ResultSnapshot(); len(s.Filtered.Rows) != 2 || len(s.Selected.Rows) != 0 {
		t.Fatal("filtered-out selections entered Selected scope")
	}
	p.Query = "no matching row"
	d.e.saveListPref(cfg.View, p)
	d.Refresh()
	host.clip = "keep previous clipboard"
	d.CopyFiltered()
	if host.clip != "keep previous clipboard" || !d.copyResults.Disabled || d.exportResults.Disabled {
		t.Fatal("empty filtered copy fell back to all rows or disabled explicit All export")
	}
	newRun := *cfg
	newRun.ID = "test-run-b"
	if selected := d.e.dataList(&newRun).ResultSnapshot().Selected.Rows; len(selected) != 0 {
		t.Fatal("selection leaked to a new run")
	}
	if d.e.app.State.Has("resultSelections") {
		t.Fatal("result selection was persisted")
	}
}

func TestResultSelectionKeepsDuplicateRecordsSeparate(t *testing.T) {
	rows := []any{map[string]any{"value": "same"}, map[string]any{"value": "same"}}
	cfg := &ListConfig{ID: "duplicate-run", View: "result:fixture:duplicates", Results: true, Rows: func() []any { return rows },
		Columns: []ListCol{{ID: "value", Name: "Value", Value: func(r any) any { return r.(map[string]any)["value"] }}}}
	d, _, host := newResultListFixture(t, cfg, listPref{Sort: "value", Direction: "asc", Status: "all"})
	d.table.toggleResultRow(1)
	s := d.ResultSnapshot()
	if len(s.Selected.Rows) != 1 || s.Selected.Rows[0].ID != s.Filtered.Rows[1].ID || s.Filtered.Rows[0].ID == s.Filtered.Rows[1].ID {
		t.Fatal("identical rows cannot be independently selected")
	}
	rows = []any{map[string]any{"value": "same"}, map[string]any{"value": "same"}}
	d.Refresh()
	if selected := d.ResultSnapshot().Selected.Rows; len(selected) != 1 || selected[0].ID != s.Selected.Rows[0].ID {
		t.Fatal("selection did not survive reconstructed duplicate records")
	}
	d.CopyColumn("value")
	if host.clip != "same\r\nsame" {
		t.Fatalf("column copy removed duplicates: %q", host.clip)
	}
}

func TestResultControlsDoNotSortOrOpenRowsWhenCopying(t *testing.T) {
	cfg, _ := exportFixtureConfig()
	opened := 0
	cfg.OnRow = func(any) { opened++ }
	d, u, host := newResultListFixture(t, cfg, listPref{Query: "matches", Sort: "address", Direction: "desc", Status: "all"})
	table := d.table
	click := func(rect ui.Rect) {
		point := ui.Point{X: rect.X + rect.W/2, Y: rect.Y + rect.H/2}
		u.Dispatch(&ui.Event{Kind: ui.MouseMove, Pos: point})
		u.Dispatch(&ui.Event{Kind: ui.MouseDown, Button: ui.ButtonLeft, Pos: point})
		u.Dispatch(&ui.Event{Kind: ui.MouseUp, Button: ui.ButtonLeft, Pos: point})
		u.Layout()
	}
	column := -1
	for i, c := range table.cols() {
		if c.ID == "address" {
			column = i
		}
	}
	click(table.headerCopyRect(column))
	if p := d.e.listPref(cfg.View, "", false); p.Sort != "address" || p.Direction != "desc" || opened != 0 || len(strings.Split(host.clip, "\r\n")) != 20 {
		t.Fatal("column copy also sorted, opened a row, or missed another page")
	}
	click(table.buttonRect(lastCtx, 0, 1))
	if host.clip != "192.0.2.20  Device 20  Responded\r\n" || opened != 0 {
		t.Fatal("row copy changed row detail selection")
	}
	click(ui.Rect{X: table.colX(0) + 6, Y: table.rowY[0] + table.vpad(), W: 14, H: 14})
	if len(d.ResultSnapshot().Selected.Rows) != 1 || opened != 0 {
		t.Fatal("export checkbox also opened row details")
	}
	sortPoint := ui.Point{X: table.colX(column) + 8, Y: table.headY() + table.thH()/2}
	copyRect := table.headerCopyRect(column)
	copyPoint := ui.Point{X: copyRect.X + 11, Y: copyRect.Y + 11}
	host.clip = "unchanged"
	u.Dispatch(&ui.Event{Kind: ui.MouseDown, Button: ui.ButtonLeft, Pos: sortPoint})
	u.Dispatch(&ui.Event{Kind: ui.MouseUp, Button: ui.ButtonLeft, Pos: copyPoint})
	if p := d.e.listPref(cfg.View, "", false); p.Direction != "desc" || host.clip != "unchanged" {
		t.Fatal("dragging across header actions activated the wrong control")
	}
	u.SetFocus(table)
	u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyHome, Mods: ui.ModCtrl})
	for range column {
		u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyArrowRight})
	}
	u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyC, Mods: ui.ModCtrl})
	if len(strings.Split(host.clip, "\r\n")) != 20 {
		t.Fatal("keyboard column copy missed filtered rows")
	}
	u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyA, Mods: ui.ModCtrl})
	if len(d.ResultSnapshot().Selected.Rows) != 20 {
		t.Fatal("Select all did not include the full filtered model")
	}
}

func TestResultExportReusesExistingSelectionAndSkipsActionColumns(t *testing.T) {
	cfg, _ := exportFixtureConfig()
	selected := map[int]bool{6: true, 24: true}
	cfg.Exportable, cfg.Results = true, false
	cfg.ExportSelected = func(row any) bool { return selected[row.(*exportFixtureRow).ID] }
	cfg.Columns = append([]ListCol{{ID: "check", NoSort: true, Check: func(row any) (bool, func()) {
		r := row.(*exportFixtureRow)
		return selected[r.ID], func() { selected[r.ID] = !selected[r.ID] }
	}}}, cfg.Columns...)
	d, _, _ := newResultListFixture(t, cfg, listPref{Query: "matches", Sort: "address", Direction: "asc", Status: "all"})
	checkboxes := 0
	for _, col := range d.table.cols() {
		if col.ID == resultSelectColumnID || col.Check != nil {
			checkboxes++
		}
	}
	if checkboxes != 1 {
		t.Fatalf("duplicate selection columns: %d", checkboxes)
	}
	s := d.ResultSnapshot()
	if len(s.Selected.Rows) != 1 || s.Selected.Rows[0].Values[0] != "192.0.2.6" || len(s.All.Columns) != 4 {
		t.Fatal("existing selection or action-column exclusion is incorrect")
	}
	for _, c := range s.All.Columns {
		if c.ID == "check" || c.ID == "actions" || c.ID == resultCopyColumnID {
			t.Fatalf("control entered export: %s", c.ID)
		}
	}
}

func TestConfigurationListsDoNotAcquireResultExportControls(t *testing.T) {
	cfg, _ := exportFixtureConfig()
	cfg.Results, cfg.Exportable = false, false
	d, _, _ := newResultListFixture(t, cfg, listPref{Sort: "address", Direction: "asc", Status: "all"})
	if d.copyResults != nil || d.exportResults != nil || len(d.table.cols()) != len(cfg.Columns) || d.table.Focusable {
		t.Fatal("configuration-only list acquired export controls")
	}
}

func TestResultRowCopyAlignsTabsNewlinesAndUnicode(t *testing.T) {
	row := map[string]string{"name": "switch\t\"east\"\nCafé", "value": "2001:db8::1"}
	cfg := &ListConfig{ID: "text-run", View: "result:fixture:text", Results: true, Rows: func() []any { return []any{row} },
		Columns: []ListCol{{ID: "name", Name: "Name", Value: func(any) any { return row["name"] }}, {ID: "value", Name: "Value", Value: func(any) any { return row["value"] }}}}
	d, _, _ := newResultListFixture(t, cfg, listPref{Status: "all"})
	got := resultTextLines(t, d.RowCopyText(row))
	if len(got) != 2 || !reflect.DeepEqual(strings.Fields(got[0]), []string{"switch", "\"east\"", "2001:db8::1"}) || strings.TrimSpace(got[1]) != "Café" {
		t.Fatalf("row text lost content, literal quotes or a continuation line: %#v", got)
	}
	if !strings.HasPrefix(got[1], "Café") || strings.Index(got[0], "2001:db8::1") <= strings.Index(got[0], "\"east\"")+len("\"east\"")+1 {
		t.Fatalf("row text did not keep its displayed columns: %#v", got)
	}
}

func TestResultCardsCopyDisplayedDetailsAndSelectIndependently(t *testing.T) {
	cfg, _ := exportFixtureConfig()
	base, u, host := newResultListFixture(t, cfg, listPref{Status: "all"})
	data, err := parseOrdered([]byte(`{"checks":[{"name":"DNS","status":"success","detail":"Resolved café.example to 192.0.2.8"},{"name":"TCP","status":"failed","detail":"Connection timed out"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	jd := &jobData{j: &appstate.Job{ID: "device-check-fixture", Tool: "quick"}, d: data}
	widgets := base.e.renderQuick(jd)
	if len(widgets) != 1 {
		t.Fatal("device check cards were not rendered")
	}
	list := widgets[0].(*DataList)
	u.Root = pageRoot(list)
	u.Layout()
	var rowCopy *ui.Button
	var checkbox *ui.Checkbox
	ui.Walk(list, func(w ui.Widget) bool {
		if b, ok := w.(*ui.Button); ok && b.Text == "Copy" && rowCopy == nil {
			rowCopy = b
		}
		if c, ok := w.(*ui.Checkbox); ok && checkbox == nil {
			checkbox = c
		}
		return true
	})
	if rowCopy == nil || checkbox == nil || list.cfg.Card == nil {
		t.Fatal("card result actions are missing")
	}
	rowCopy.OnClick()
	if host.clip != "1  DNS  success  Resolved café.example to 192.0.2.8\r\n" {
		t.Fatalf("card copy lost displayed details: %q", host.clip)
	}
	checkbox.OnChange(true)
	if selected := list.ResultSnapshot().Selected.Rows; len(selected) != 1 || selected[0].Values[1] != "DNS" {
		t.Fatalf("card selection lost: %#v", selected)
	}
	list.CopyFiltered()
	if !strings.Contains(host.clip, "Connection timed out") || !strings.Contains(host.clip, "Resolved café.example") {
		t.Fatal("card main copy did not include all displayed results")
	}
	var selectAll *ui.Checkbox
	ui.Walk(list, func(w ui.Widget) bool {
		if c, ok := w.(*ui.Checkbox); ok && c.Text == "Select all filtered" {
			selectAll = c
		}
		return true
	})
	if selectAll == nil {
		t.Fatal("card list has no select-all action")
	}
	selectAll.OnChange(true)
	if len(list.ResultSnapshot().Selected.Rows) != 2 {
		t.Fatal("card select-all missed a displayed result")
	}
}

func TestResultControlsIgnoreCapturedReleaseOutsideViewport(t *testing.T) {
	cfg, _ := exportFixtureConfig()
	opened := 0
	cfg.OnRow = func(any) { opened++ }
	d, u, host := newResultListFixture(t, cfg, listPref{Query: "matches", Sort: "address", Direction: "asc", Status: "all"})
	table := d.table
	headerCopy := table.headerCopyRect(2)
	// A partly clipped copy button remains visible on the left. Releasing
	// over its hidden part must cancel the original press.
	scroll := ui.NewScroll(d.content)
	scroll.Bounds = table.Bounds
	scroll.Bounds.W = headerCopy.X + headerCopy.W/2 - table.Bounds.X
	d.stick = scroll
	inside := ui.Point{X: headerCopy.X + 2, Y: headerCopy.Y + 11}
	outside := ui.Point{X: headerCopy.Right() - 2, Y: headerCopy.Y + 11}
	host.clip = "unchanged"
	u.Dispatch(&ui.Event{Kind: ui.MouseDown, Button: ui.ButtonLeft, Pos: inside})
	u.Dispatch(&ui.Event{Kind: ui.MouseUp, Button: ui.ButtonLeft, Pos: outside})
	if host.clip != "unchanged" || opened != 0 || len(d.ResultSnapshot().Selected.Rows) != 0 {
		t.Fatal("clipped header control activated outside the viewport")
	}
	// Captured row releases below the scrolling viewport cannot select or
	// open a hidden result either.
	scroll.Bounds = table.Bounds
	scroll.Bounds.H = table.rowY[0] + table.rowH[0]/2 - table.Bounds.Y
	inside = ui.Point{X: table.colX(0) + 13, Y: table.rowY[0] + 1}
	outside = ui.Point{X: inside.X, Y: table.rowY[0] + table.rowH[0] - 1}
	u.Dispatch(&ui.Event{Kind: ui.MouseDown, Button: ui.ButtonLeft, Pos: inside})
	u.Dispatch(&ui.Event{Kind: ui.MouseUp, Button: ui.ButtonLeft, Pos: outside})
	if host.clip != "unchanged" || opened != 0 || len(d.ResultSnapshot().Selected.Rows) != 0 {
		t.Fatal("clipped checkbox activated outside the viewport")
	}
}
