package app

import (
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"networktoolkit/internal/capture"
	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/exportdialog"
	"networktoolkit/internal/resultexport"
)

func captureClipboardLines(t *testing.T, text string) []string {
	t.Helper()
	if !strings.HasSuffix(text, "\r\n") || strings.Contains(text, "\t") || strings.ContainsAny(strings.ReplaceAll(text, "\r\n", ""), "\r\n") {
		t.Fatalf("copy is not a space-aligned CRLF text table: %q", text)
	}
	return strings.Split(strings.TrimSuffix(text, "\r\n"), "\r\n")
}

func TestCaptureReportProjectionKeepsCompleteFilteredOrderAndSelection(t *testing.T) {
	data := captureReportData{Capture: captureInfo{ID: "fixture", Name: "Synthetic capture", Revision: 17}, View: "packets"}
	for i := 1200; i > 0; i-- {
		packet := capture.Packet{Number: uint64(i), Source: "2001:db8::1", SourcePort: 443, Protocol: "TCP", Length: 66, Captured: 66, Info: "Synthetic row " + strconv.Itoa(i), Interface: "optional column"}
		data.Packets = append(data.Packets, packet)
		if i%2 == 1 {
			data.FilteredNumbers = append(data.FilteredNumbers, packet.Number)
		}
	}
	selected := captureReportSelection{"packets": {"1199": true, "1200": true, "1": true, "1201": true}}
	snapshot := data.snapshot(selected, "Odd synthetic packets, descending")
	if len(snapshot.Tables) != 1 {
		t.Fatal("packet view did not produce one table")
	}
	table := snapshot.Tables[0]
	if len(table.All.Rows) != 1200 || len(table.Filtered.Rows) != 600 || len(table.Selected.Rows) != 2 {
		t.Fatalf("snapshot sizes all=%d filtered=%d selected=%d", len(table.All.Rows), len(table.Filtered.Rows), len(table.Selected.Rows))
	}
	if table.Filtered.Rows[0].ID != "1199" || table.Filtered.Rows[599].ID != "1" || table.Selected.Rows[0].ID != "1199" || table.Selected.Rows[1].ID != "1" {
		t.Fatal("snapshot changed displayed order or retained a hidden selected packet")
	}
	if table.Filtered.Rows[0].Values[2] != "[2001:db8::1]:443" {
		t.Fatalf("IPv6 endpoint lost its brackets: %q", table.Filtered.Rows[0].Values[2])
	}
	defaults := exportdialog.Project(snapshot, "filtered", exportdialog.DefaultColumns(snapshot))
	if len(defaults.Tables[0].Columns) != len(packetVisibleColumns) || len(defaults.Tables[0].Rows[0].Values) != len(packetVisibleColumns) {
		t.Fatal("default copy included hidden packet fields")
	}
	chosen := exportdialog.Project(snapshot, "selected", map[string][]string{"packets": {"number", "interface"}})
	if got := chosen.Tables[0].Rows[0].Values; !reflect.DeepEqual(got, []string{"1199", "optional column"}) {
		t.Fatalf("chosen column projection: %v", got)
	}
	// New packet summaries, selection and filter lists cannot mutate a report
	// already opened for the user to review.
	data.Packets[1].Info = "Changed after opening"
	data.FilteredNumbers[0] = 1200
	selected["packets"]["1199"] = false
	if table.Filtered.Rows[0].Values[7] != "Synthetic row 1199" || table.Selected.Rows[0].ID != "1199" {
		t.Fatal("prepared report followed subsequent UI or capture changes")
	}
	data.FilteredNumbers = nil
	zero := data.snapshot(selected, "No matches")
	if len(zero.Tables[0].Filtered.Rows) != 0 || len(zero.Tables[0].Selected.Rows) != 0 || len(zero.Tables[0].All.Rows) != 1200 {
		t.Fatal("empty filtered report expanded into all results")
	}
}

func TestCaptureReportClipboardPreservesFieldsAndEmptyScope(t *testing.T) {
	h := newPageHarness(t)
	h.settle("the review", func() bool { return h.page.report != nil })
	columns := []resultexport.Column{{ID: "value", Label: "Value"}}
	table := resultexport.Table{ID: "fixture", Columns: columns, Rows: []resultexport.Row{{Values: []string{"duplicate"}}, {Values: []string{""}}, {Values: []string{"duplicate"}}}}
	h.page.copyResultColumn(table, "value")
	if h.host.clip != "duplicate\r\n\r\nduplicate" {
		t.Fatalf("column copy removed duplicate or blank values: %q", h.host.clip)
	}
	h.page.copyResultColumn(resultexport.Table{Columns: columns}, "value")
	if h.host.clip != "duplicate\r\n\r\nduplicate" {
		t.Fatal("no matching rows replaced the clipboard")
	}
	h.page.copyResultColumn(resultexport.Table{Columns: columns, Rows: []resultexport.Row{{Values: []string{""}}}}, "value")
	if h.host.clip != "" {
		t.Fatal("one blank field must remain a valid column value")
	}
	values := []string{"192.0.2.1", "tab\tinside", "line\nbreak", `a "quoted" value`, "café 東京", ""}
	h.page.copyResultRow(resultexport.Row{Values: values})
	lines := captureClipboardLines(t, h.host.clip)
	wantWords := []string{"192.0.2.1", "tab", "inside", "line", "a", "\"quoted\"", "value", "café", "東京"}
	if len(lines) != 2 || !reflect.DeepEqual(strings.Fields(lines[0]), wantWords) || strings.TrimSpace(lines[1]) != "break" {
		t.Fatalf("row copy lost displayed content, literal quotes or a continuation line: %q", lines)
	}
	if strings.Index(lines[0], "line") != strings.Index(lines[1], "break") {
		t.Fatalf("multiline value moved to a different column: %q", lines)
	}
}

func TestCapturePacketRowActionsDoNotOpenInspectorOrSort(t *testing.T) {
	h := newPageHarness(t)
	h.settle("the review", func() bool { return h.page.report != nil })
	h.page.setView("packets")
	v := h.page.packets
	h.settle("packet window", func() bool { return len(v.rows) == 3 && !v.loading })
	h.ui.Resize(ui.Size{W: 1600, H: 1000})
	h.ui.Layout()
	table := v.table
	row := ui.Rect{X: table.Bounds.X, Y: table.Bounds.Y + packetHeadH, W: packetActionsW, H: packetRowH}
	center := func(r ui.Rect) ui.Point { return ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2} }
	click := func(pt ui.Point) {
		h.ui.Dispatch(&ui.Event{Kind: ui.MouseDown, Button: ui.ButtonLeft, Pos: pt})
		h.ui.Dispatch(&ui.Event{Kind: ui.MouseUp, Button: ui.ButtonLeft, Pos: pt})
	}
	click(center(packetRowCopyRect(row)))
	if !strings.Contains(h.host.clip, "192.0.2.10:53000") || v.detail != nil || v.selectedIndex != -1 {
		t.Fatalf("row copy changed inspector or copied the wrong row: %q index=%d", h.host.clip, v.selectedIndex)
	}
	click(center(packetCheckboxRect(row)))
	if !h.page.marked("packets", "1") || v.detail != nil || v.selectedIndex != -1 || v.selectionLabel.Text != "1 selected" {
		t.Fatal("checkbox did not select independently of the packet inspector")
	}
	// Releasing on a different control or row cannot invoke the pressed Copy.
	h.host.clip = "unchanged"
	h.ui.Dispatch(&ui.Event{Kind: ui.MouseDown, Button: ui.ButtonLeft, Pos: center(packetRowCopyRect(row))})
	other := row
	other.Y += packetRowH
	h.ui.Dispatch(&ui.Event{Kind: ui.MouseUp, Button: ui.ButtonLeft, Pos: center(packetRowCopyRect(other))})
	if h.host.clip != "unchanged" {
		t.Fatal("dragging between rows copied an unrequested result")
	}
	// Keyboard copy and selection use the focused packet and displayed fields.
	v.selectedIndex = 1
	table.Event(&h.ui.Ctx, &ui.Event{Kind: ui.KeyDown, Key: ui.KeyC, Mods: ui.ModCtrl})
	if !strings.Contains(h.host.clip, "198.51.100.7:443") || v.detail != nil {
		t.Fatal("Ctrl+C did not copy the focused row independently")
	}
	table.Event(&h.ui.Ctx, &ui.Event{Kind: ui.KeyDown, Key: ui.KeySpace})
	if !h.page.marked("packets", "2") {
		t.Fatal("Space did not mark the focused packet")
	}
	// Column Copy is a separate header target and uses the complete snapshot.
	header := ui.Rect{X: table.Bounds.X + packetActionsW, Y: table.Bounds.Y, W: table.widths()[0], H: packetHeadH}
	click(center(packetHeaderCopyRect(header)))
	h.settle("column copy", func() bool { return !h.page.reportBusy && h.host.clip == "1\r\n2\r\n3" })
	if v.sort != "" || v.direction != "" {
		t.Fatalf("column copy sorted the table: %q %q", v.sort, v.direction)
	}
	// Selection also uses the full filtered snapshot when most matching rows
	// are outside the table's loaded window.
	v.rows = map[int]capture.Packet{0: v.rows[0]}
	v.selectFilteredRows()
	h.settle("select all filtered packets", func() bool { return !h.page.reportBusy })
	if len(h.page.reportSelected["packets"]) != 3 || !h.page.marked("packets", "3") {
		t.Fatal("select-all omitted a filtered packet outside the loaded window")
	}
	h.page.markResult("packets", "999", true)
	if !v.selectionKnown || v.filteredSelected != 3 {
		t.Fatal("a hidden marked packet changed the filtered selection count")
	}
	v.changeFilteredSelection("toggle")
	h.settle("clear filtered packets", func() bool { return !h.page.reportBusy })
	if len(h.page.reportSelected["packets"]) != 1 || !h.page.marked("packets", "999") || v.filteredSelected != 0 {
		t.Fatal("header clear changed an excluded selection or retained a filtered selection")
	}
	hostCopy := h.host.clip
	for _, request := range h.seen() {
		if strings.Contains(request, "/packet/") {
			t.Fatalf("result action requested packet details: %s", request)
		}
	}
	if hostCopy == "" {
		t.Fatal("copy actions did not produce a clipboard value")
	}
}

func TestCaptureMainCopyUsesFilteredSnapshotAndRejectsStaleView(t *testing.T) {
	h := newPageHarness(t)
	h.settle("the review", func() bool { return h.page.report != nil })
	h.page.applyFilter("tcp.flags.rst", "")
	h.settle("filtered packet window", func() bool { return len(h.page.packets.rows) == 1 && !h.page.packets.loading })
	// The rendered window is deliberately different. Main Copy must ask the
	// engine for its immutable filtered revision, never iterate these rows.
	h.page.packets.rows[0] = capture.Packet{Number: 999, Info: "rendered-only-sentinel"}
	h.page.copyResults.OnClick()
	h.settle("main filtered copy", func() bool { return strings.Contains(h.host.clip, "RST, ACK") })
	if strings.Contains(h.host.clip, "Standard query") || strings.Contains(h.host.clip, "rendered-only-sentinel") || strings.Contains(h.host.clip, "Source MAC") {
		t.Fatalf("main Copy included excluded rows or hidden fields: %q", h.host.clip)
	}
	lines := captureClipboardLines(t, h.host.clip)
	if len(lines) != 3 || strings.Trim(lines[1], "- ") != "" || strings.Count(lines[1], "  ") != 7 {
		t.Fatalf("filtered clipboard must contain eight columns and one result: %q", lines)
	}
	headings := []string{"No.", "Recorded (", "Source", "Destination", "Protocol", "Length", "Severity", "Info"}
	want := []string{"3", "", "198.51.100.7:443", "192.0.2.10:51000", "TCP", "60", "Informational note", "443 \u2192 51000 [RST, ACK]"}
	starts := make([]int, len(headings))
	for i, heading := range headings {
		starts[i] = strings.Index(lines[0], heading)
		if starts[i] < 0 || i == 0 && starts[i] != 0 || i > 0 && starts[i] <= starts[i-1] {
			t.Fatalf("filtered clipboard headings changed order or are missing: %q", lines[0])
		}
	}
	for i, start := range starts {
		end := len(lines[2])
		if i+1 < len(starts) {
			end = starts[i+1] - 2
		}
		if end < start || end > len(lines[2]) {
			t.Fatalf("filtered result does not align with heading %q: %q", headings[i], lines[2])
		}
		value := strings.TrimSpace(lines[2][start:end])
		if i == 1 && value == "" || i != 1 && value != want[i] {
			t.Fatalf("filtered clipboard column %q: got %q, want %q", headings[i], value, want[i])
		}
		if i+1 < len(starts) && lines[2][end:starts[i+1]] != "  " {
			t.Fatalf("filtered clipboard column %q has no aligned separator: %q", headings[i], lines[2])
		}
	}
	h.host.clip = "keep clipboard"
	h.page.query = "no-match"
	h.page.copyResults.OnClick()
	h.settle("empty filtered snapshot", func() bool { return !h.page.reportBusy })
	if h.host.clip != "keep clipboard" {
		t.Fatal("zero matches copied full results or headers over the clipboard")
	}
	called := false
	h.page.withReportSnapshot(func(exportdialog.Snapshot) { called = true })
	h.page.seq++ // Filter, view, capture or sort changed before delivery.
	h.settle("stale snapshot discarded", func() bool { return !h.page.reportBusy })
	if called {
		t.Fatal("a snapshot opened after its requesting view had changed")
	}
}

func TestCaptureAggregateActionsAndProjection(t *testing.T) {
	h := newPageHarness(t)
	h.settle("the review", func() bool { return h.page.report != nil })
	started := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	stats := capture.Statistics{Protocols: map[string]int{"TCP": 4, "DNS": 2}, Bytes: 600, Duration: 1, Started: &started, Finished: &started, TimedBytes: 600,
		Endpoints:     []capture.Endpoint{{Address: "192.0.2.1", Name: "Synthetic device", Packets: 4}, {Address: "198.51.100.1", Packets: 2}},
		Conversations: []capture.Conversation{{ID: "one", A: "192.0.2.1", B: "198.51.100.1", Packets: 6, Outcome: "refused", Protocol: "TCP"}}}
	filtered := stats
	filtered.Endpoints = stats.Endpoints[:1]
	for _, view := range []string{"conversations", "endpoints", "statistics"} {
		data := captureReportData{View: view, AllStatistics: &stats, Statistics: &filtered}
		snapshot := data.snapshot(captureReportSelection{"endpoints": {"192.0.2.1": true, "198.51.100.1": true}}, "Synthetic subset")
		if len(snapshot.Tables) == 0 {
			t.Fatalf("%s omitted result tables", view)
		}
		if view == "endpoints" && (len(snapshot.Tables[0].All.Rows) != 2 || len(snapshot.Tables[0].Filtered.Rows) != 1 || len(snapshot.Tables[0].Selected.Rows) != 1) {
			t.Fatal("aggregate export expanded its filtered selection")
		}
	}
	data := captureEndpoints(&filtered)
	table := newSummaryTable("Device", "First seen", "Last seen", "Packets", "Sent", "Received", "Bytes")
	row := data.Rows[0]
	var cells []ui.Widget
	for _, value := range row.Values {
		cells = append(cells, para(value, 11, ui.ToneText))
	}
	table.add(cells...)
	table.enableResultActions(h.page, data, 0)
	var headerCopy *ui.IconButton
	ui.Walk(table, func(w ui.Widget) bool {
		if b, ok := w.(*ui.IconButton); ok && b.Tooltip == "Copy all filtered Device values" {
			headerCopy = b
		}
		return true
	})
	if headerCopy == nil {
		t.Fatal("aggregate column lacks its Copy control")
	}
	headerCopy.OnClick()
	if h.host.clip != "Synthetic device\n192.0.2.1" {
		t.Fatalf("aggregate column copy: %q", h.host.clip)
	}
	selectAll := table.heads[0].(*ui.Checkbox)
	selectAll.OnChange(true)
	if !h.page.marked("endpoints", "192.0.2.1") {
		t.Fatal("aggregate select-all did not mark the filtered result")
	}
	controls := table.rows[0][0].(*ui.Box)
	copyRow := controls.Children[1].(*ui.IconButton)
	copyRow.OnClick()
	if !strings.Contains(h.host.clip, "Synthetic device") || strings.Contains(h.host.clip, "198.51.100.1") {
		t.Fatal("aggregate row copied another result")
	}
}
