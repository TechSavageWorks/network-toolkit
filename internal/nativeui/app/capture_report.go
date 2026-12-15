package app

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"networktoolkit/internal/capture"
	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/exportdialog"
	"networktoolkit/internal/resultexport"
)

// captureReportData is the engine's single-revision, payload-free snapshot.
// The complete filtered list is represented by packet numbers, independently
// of the 500-row packet window currently held by the virtual table.
type captureReportData struct {
	Capture         captureInfo              `json:"capture"`
	View            string                   `json:"view"`
	Packets         []capture.Packet         `json:"packets"`
	FilteredNumbers []uint64                 `json:"filteredNumbers"`
	AllStatistics   *capture.Statistics      `json:"allStatistics"`
	Statistics      *capture.Statistics      `json:"statistics"`
	Troubleshooting *capture.Troubleshooting `json:"troubleshooting"`
}

type captureReportSelection map[string]map[string]bool

func (p *capturePage) marked(table, id string) bool { return p.reportSelected[table][id] }

func (p *capturePage) markResult(table, id string, on bool) {
	if p.reportSelected == nil {
		p.reportSelected = captureReportSelection{}
	}
	if p.reportSelected[table] == nil {
		p.reportSelected[table] = map[string]bool{}
	}
	if on {
		p.reportSelected[table][id] = true
	} else {
		delete(p.reportSelected[table], id)
	}
	if p.packets != nil {
		p.packets.updateSelectionCount()
	}
	p.layout()
}

func (p *capturePage) clearReportSelection() {
	p.reportSelected = captureReportSelection{}
	if p.packets != nil {
		p.packets.updateSelectionCount()
	}
}

func (p *capturePage) copyResultText(text string) {
	if p.x == nil || p.x.Host == nil {
		return
	}
	if p.x.Host.SetClipboardText(text) {
		p.shell.Toast("Copied.", "success")
	} else {
		p.shell.Toast("Could not copy the results. Try again.", "error")
	}
}

func (p *capturePage) copyResultRow(row resultexport.Row) {
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	w.Comma, w.UseCRLF = '\t', true
	if err := w.Write(row.Values); err != nil {
		p.shell.Toast(err.Error(), "error")
		return
	}
	w.Flush()
	if err := w.Error(); err != nil {
		p.shell.Toast(err.Error(), "error")
		return
	}
	p.copyResultText(b.String())
}

func (p *capturePage) copyResultColumn(table resultexport.Table, column string) {
	if len(table.Rows) == 0 {
		p.shell.Toast("There are no matching results to copy.", "info")
		return
	}
	for i, c := range table.Columns {
		if c.ID != column {
			continue
		}
		values := make([]string, len(table.Rows))
		for n, row := range table.Rows {
			if i < len(row.Values) {
				values[n] = row.Values[i]
			}
		}
		// Keep duplicates and blank fields in their original row positions.
		p.copyResultText(strings.Join(values, "\r\n"))
		return
	}
}

// withReportSnapshot captures options and selection on the window thread,
// then retrieves and prepares the complete report off that thread. A changed
// capture/view/filter cancels delivery; continuing live packets do not alter
// the snapshot that the export dialog receives.
func (p *capturePage) withReportSnapshot(done func(exportdialog.Snapshot)) {
	if p.reportBusy || p.selected == "" {
		return
	}
	id, seq, view := p.selected, p.seq, p.view
	q := p.parameters(true)
	filterSummary := captureFilterSummary(p)
	if view == "troubleshooting" {
		q.Del("filter")
		q.Del("query")
		filterSummary = "Troubleshooting reviews the whole retained capture. Packet-list filters do not change this view."
	}
	q.Set("view", view)
	if p.packets != nil {
		q.Set("sort", p.packets.sortOrDefault())
		q.Set("direction", p.packets.directionOrDefault())
	}
	selection := captureReportSelection{}
	for table, ids := range p.reportSelected {
		selection[table] = map[string]bool{}
		for id, checked := range ids {
			selection[table][id] = checked
		}
	}
	p.reportBusy = true
	p.updateReportButtons()
	p.layout()
	var packetIDs map[string]bool
	var revision uint64
	Go(p.shell, func() (exportdialog.Snapshot, error) {
		var data captureReportData
		if err := p.get("/"+id+"/report-snapshot?"+q.Encode(), &data); err != nil {
			return exportdialog.Snapshot{}, err
		}
		if data.Capture.ID != id || data.View != view {
			return exportdialog.Snapshot{}, fmt.Errorf("The capture report no longer matches this view. Try again.")
		}
		if view == "packets" {
			revision = data.Capture.Revision
			packetIDs = make(map[string]bool, len(data.FilteredNumbers))
			for _, number := range data.FilteredNumbers {
				packetIDs[strconv.FormatUint(number, 10)] = true
			}
		}
		return data.snapshot(selection, filterSummary), nil
	}, func(snapshot exportdialog.Snapshot, err error) {
		p.reportBusy = false
		p.updateReportButtons()
		p.layout()
		if p.selected != id || p.seq != seq {
			p.shell.Toast("The result view changed. Copy or export the current view again.", "info")
			return
		}
		if err != nil {
			p.shell.Toast("Could not prepare results: "+err.Error(), "error")
			return
		}
		if view == "packets" && p.packets != nil {
			p.packets.selectionIDs, p.packets.selectionRevision, p.packets.selectionSeq = packetIDs, revision, seq
			p.packets.updateSelectionCount()
		}
		done(snapshot)
	})
}

func captureFilterSummary(p *capturePage) string {
	var parts []string
	if f := p.filterExpression(true); f != "" {
		parts = append(parts, "Filter: "+f)
	}
	if p.query != "" {
		parts = append(parts, "Search: "+p.query)
	}
	if len(parts) == 0 {
		return "No display filters. Every retained result is included."
	}
	return strings.Join(parts, " | ")
}

func (p *capturePage) updateReportButtons() {
	off := p.selected == "" || p.reportBusy
	if p.copyResults != nil {
		p.copyResults.Disabled = off
	}
	if p.exportResults != nil {
		p.exportResults.Disabled = off
	}
}

func (p *capturePage) copyFilteredResults() {
	id, seq := p.selected, p.seq
	p.withReportSnapshot(func(snapshot exportdialog.Snapshot) {
		rows := 0
		for _, t := range snapshot.Tables {
			rows += len(t.Filtered.Rows)
		}
		if rows == 0 {
			p.shell.Toast("There are no matching results to copy.", "info")
			return
		}
		p.reportBusy = true
		p.updateReportButtons()
		p.layout()
		Go(p.shell, func() ([]byte, error) {
			report := exportdialog.Project(snapshot, "filtered", exportdialog.DefaultColumns(snapshot))
			return resultexport.Encode(report, "txt")
		}, func(b []byte, err error) {
			p.reportBusy = false
			p.updateReportButtons()
			p.layout()
			if p.selected != id || p.seq != seq {
				p.shell.Toast("The result view changed. Copy the current view again.", "info")
				return
			}
			if err != nil {
				p.shell.Toast("Could not copy results: "+err.Error(), "error")
				return
			}
			p.copyResultText(string(b))
		})
	})
}

func (p *capturePage) showResultExport() {
	p.withReportSnapshot(func(snapshot exportdialog.Snapshot) {
		exportdialog.Show(p.x, snapshot, p.copyResultText, func(format string, report resultexport.Report) {
			p.shell.SaveResultReport(report, format)
		})
	})
}

// Keep original packet-file formats together without using the result view's
// space for a second toolbar. The existing raw export path is unchanged.
func (p *capturePage) showCaptureFileExport() {
	if p.x == nil || p.selected == "" {
		return
	}
	var dialog *ui.Dialog
	closeButton := ui.NewButton("Cancel", "", ui.BtnGhost, func() { dialog.Close() })
	p.exportShown.OnClick = func() { dialog.Close(); p.exportCapture(false) }
	p.exportAll.OnClick = func() { dialog.Close(); p.exportCapture(true) }
	body := ui.VBox(10, para("PCAPNG and PCAP retain original packets for packet analysis tools. For selectable columns and formatted reports, use Export results.", 12, ui.ToneMuted),
		ui.HBox(8, ui.Text("File format", 12, ui.WeightMedium, ui.ToneText), p.exportFmt),
		para(captureFilterSummary(p), 11, ui.ToneMuted))
	dialog = ui.NewDialog("Save packet file", body, closeButton, p.exportShown, p.exportAll)
	dialog.Show(p.x)
}

func captureColumns(ids, labels []string) []resultexport.Column {
	columns := make([]resultexport.Column, len(ids))
	for i, id := range ids {
		columns[i] = resultexport.Column{ID: id, Label: labels[i]}
	}
	return columns
}

var packetVisibleColumns = []string{"number", "time", "source", "destination", "protocol", "length", "severity", "info"}

func capturePacketColumns() []resultexport.Column {
	cols := captureColumns(
		[]string{"number", "time", "source", "destination", "protocol", "length", "severity", "info", "relative", "source_port", "destination_port", "transport", "captured", "interface", "direction", "source_mac", "destination_mac", "notes"},
		[]string{"No.", "Recorded (" + zoneLabel() + ")", "Source", "Destination", "Protocol", "Length", "Severity", "Info", "Elapsed seconds", "Source port", "Destination port", "Transport", "Captured bytes", "Interface", "Direction", "Source MAC", "Destination MAC", "Decoder notes"})
	for i := range cols {
		switch cols[i].ID {
		case "number", "length", "relative", "source_port", "destination_port", "captured":
			cols[i].Type = "number"
		case "time":
			cols[i].Type = "date"
		}
	}
	return cols
}

func capturePacketRow(pk capture.Packet) resultexport.Row {
	level := packetLevel(pk)
	severity, tone := "No recorded clue", ""
	switch level {
	case "error":
		severity, tone = "Decoder error", "bad"
	case "warn":
		severity, tone = "Warning", "warn"
	case "note":
		severity, tone = "Informational note", "info"
	}
	length := strconv.FormatUint(uint64(pk.Length), 10)
	if uint32(pk.Captured) < pk.Length {
		length += "*"
	}
	return resultexport.Row{ID: strconv.FormatUint(pk.Number, 10), Severity: tone, Values: []string{
		strconv.FormatUint(pk.Number, 10), packetClock(pk.Time), endpointText(pk, "source"), endpointText(pk, "destination"), pk.Protocol, length, severity, pk.Info,
		strconv.FormatFloat(pk.Relative, 'f', 6, 64), strconv.Itoa(int(pk.SourcePort)), strconv.Itoa(int(pk.DestinationPort)), pk.Transport, strconv.Itoa(pk.Captured), pk.Interface, pk.Direction, pk.SrcMAC, pk.DstMAC, strings.Join(pk.Expert, "; "),
	}}
}

func captureWho(address, name string) string {
	if name == "" {
		return address
	}
	return name + "\n" + address
}

func captureConversations(s *capture.Statistics) resultexport.Table {
	t := resultexport.Table{ID: "conversations", Title: "Conversations", Columns: captureColumns(
		[]string{"result", "service", "from", "to", "packets", "bytes", "duration", "first", "last", "resets", "repeated", "from_packets", "to_packets", "protocol", "service_port"},
		[]string{"Result", "Service", "From", "To", "Packets", "Bytes", "Duration", "First seen (" + zoneLabel() + ")", "Last seen (" + zoneLabel() + ")", "Resets", "Repeated payloads", "Packets from A to B", "Packets from B to A", "Protocol", "Service port"})}
	if s == nil {
		return t
	}
	for _, c := range s.Conversations {
		outcome, tone := c.Protocol, ""
		if text, ok := outcomeText[c.Outcome]; ok {
			outcome = text[0]
		}
		switch c.Outcome {
		case "worked", "replied":
			tone = "good"
		case "refused":
			tone = "bad"
		case "no-reply":
			tone = "warn"
		}
		service := c.Service
		if service == "" {
			service = c.Protocol
		}
		start := c.Start
		t.Rows = append(t.Rows, resultexport.Row{ID: c.ID, Severity: tone, Values: []string{outcome, service, captureWho(c.A, c.NameA), captureWho(c.B, c.NameB), strconv.Itoa(c.Packets), formatBytes(float64(c.Bytes)), fmt.Sprintf("%.3f s", c.Duration), packetLocalTime(&start), packetLocalTime(c.End), strconv.Itoa(c.Resets), strconv.Itoa(c.Retransmissions), strconv.Itoa(c.AToB), strconv.Itoa(c.BToA), c.Protocol, strconv.Itoa(int(c.ServicePort))}})
	}
	return t
}

func captureEndpoints(s *capture.Statistics) resultexport.Table {
	t := resultexport.Table{ID: "endpoints", Title: "Devices / endpoints", Columns: captureColumns(
		[]string{"device", "first", "last", "packets", "sent", "received", "bytes"},
		[]string{"Device", "First seen (" + zoneLabel() + ")", "Last seen (" + zoneLabel() + ")", "Packets", "Sent", "Received", "Bytes"})}
	if s != nil {
		for _, e := range s.Endpoints {
			t.Rows = append(t.Rows, resultexport.Row{ID: e.Address, Values: []string{captureWho(e.Address, e.Name), packetLocalTime(e.Start), packetLocalTime(e.End), strconv.Itoa(e.Packets), strconv.Itoa(e.Sent), strconv.Itoa(e.Received), formatBytes(float64(e.Bytes))}})
		}
	}
	return t
}

func captureProtocols(s *capture.Statistics) resultexport.Table {
	t := resultexport.Table{ID: "protocols", Title: "Protocol distribution", Columns: captureColumns([]string{"protocol", "packets", "share"}, []string{"Protocol", "Packets", "Share of displayed packets"})}
	if s == nil {
		return t
	}
	var names []string
	total := 0
	for name, count := range s.Protocols {
		names = append(names, name)
		total += max(0, count)
	}
	sort.SliceStable(names, func(i, j int) bool {
		if s.Protocols[names[i]] != s.Protocols[names[j]] {
			return s.Protocols[names[i]] > s.Protocols[names[j]]
		}
		return names[i] < names[j]
	})
	for _, name := range names {
		share := 0.0
		if total > 0 {
			share = float64(s.Protocols[name]) / float64(total) * 100
		}
		t.Rows = append(t.Rows, resultexport.Row{ID: name, Values: []string{name, groupInt(int64(s.Protocols[name])), trimNumber(share, 1) + "%"}})
	}
	return t
}

func captureStatisticsSummary(s *capture.Statistics) resultexport.Table {
	t := resultexport.Table{ID: "capture-summary", Title: "Traffic summary", Columns: captureColumns([]string{"statistic", "value"}, []string{"Statistic", "Value"})}
	if s == nil {
		return t
	}
	total := 0
	for _, n := range s.Protocols {
		total += max(0, n)
	}
	average, traffic := "Not measured", "Not measured"
	if total > 0 {
		average = trimNumber(float64(s.Bytes)/float64(total), 2) + " B"
		if float64(s.Bytes)/float64(total) >= 1024 {
			average = formatBytes(float64(s.Bytes) / float64(total))
		}
	}
	if s.Duration > 0 && s.Started != nil && s.Finished != nil {
		traffic = trimNumber(float64(s.TimedBytes)*8/s.Duration, 2) + " bit/s"
	}
	for _, v := range [][3]string{{"packets", "Packets", groupInt(int64(total))}, {"bytes", "Bytes", formatBytes(float64(s.Bytes))}, {"duration", "Duration", fmt.Sprintf("%.3f s", s.Duration)}, {"expert", "Decoder notes", groupInt(int64(s.Expert))}, {"average", "Average packet", average}, {"traffic", "Average traffic", traffic}} {
		t.Rows = append(t.Rows, resultexport.Row{ID: v[0], Values: []string{v[1], v[2]}})
	}
	return t
}

func captureFindings(r *capture.Troubleshooting) resultexport.Table {
	t := resultexport.Table{ID: "findings", Title: "Troubleshooting findings", Columns: captureColumns(
		[]string{"severity", "finding", "observed", "meaning", "next", "count", "packets", "technical"},
		[]string{"Severity", "Finding", "Observed", "Meaning", "What to check next", "Observations", "Example packets", "Technical details"})}
	if r == nil {
		return t
	}
	for i, f := range r.Findings {
		id, title := f.ID, f.Headline
		if id == "" {
			id = strconv.Itoa(i)
		}
		if title == "" {
			title = f.Title
		}
		severity, tone := "Good to know", "info"
		if f.Severity == "attention" {
			severity, tone = "Problem", "warn"
		}
		numbers := make([]string, len(f.PacketNumbers))
		for j, n := range f.PacketNumbers {
			numbers[j] = strconv.FormatUint(n, 10)
		}
		t.Rows = append(t.Rows, resultexport.Row{ID: id, Severity: tone, Values: []string{severity, title, f.Observation, f.Meaning, strings.Join(f.NextSteps, "\n"), strconv.Itoa(f.Count), strings.Join(numbers, ", "), f.Technical}})
	}
	return t
}

func (d captureReportData) snapshot(selected captureReportSelection, filters string) exportdialog.Snapshot {
	snapshot := exportdialog.Snapshot{Title: "Packet capture results", Subtitle: fmt.Sprintf("%s | Capture revision %d", d.Capture.Name, d.Capture.Revision)}
	if filters != "" {
		snapshot.Subtitle += " | " + filters
	}
	add := func(all, filtered resultexport.Table, visible int) {
		t := exportdialog.TableSnapshot{All: all, Filtered: filtered, Selected: resultexport.Table{ID: filtered.ID, Title: filtered.Title, Columns: filtered.Columns}, FilterSummary: filters}
		for i, col := range all.Columns {
			if visible <= 0 || i < visible {
				t.VisibleColumns = append(t.VisibleColumns, col.ID)
			}
		}
		for _, row := range filtered.Rows {
			if selected[filtered.ID][row.ID] {
				t.Selected.Rows = append(t.Selected.Rows, row)
			}
		}
		snapshot.Tables = append(snapshot.Tables, t)
	}
	switch d.View {
	case "packets":
		all := resultexport.Table{ID: "packets", Title: "Packets", Columns: capturePacketColumns()}
		rows := make(map[uint64]resultexport.Row, len(d.Packets))
		for _, packet := range d.Packets {
			row := capturePacketRow(packet)
			all.Rows = append(all.Rows, row)
			rows[packet.Number] = row
		}
		filtered := resultexport.Table{ID: all.ID, Title: all.Title, Columns: all.Columns}
		for _, n := range d.FilteredNumbers {
			if row, ok := rows[n]; ok {
				filtered.Rows = append(filtered.Rows, row)
			}
		}
		add(all, filtered, len(packetVisibleColumns))
	case "conversations":
		add(captureConversations(d.AllStatistics), captureConversations(d.Statistics), 11)
	case "endpoints":
		add(captureEndpoints(d.AllStatistics), captureEndpoints(d.Statistics), 0)
	case "statistics":
		add(captureStatisticsSummary(d.AllStatistics), captureStatisticsSummary(d.Statistics), 0)
		add(captureProtocols(d.AllStatistics), captureProtocols(d.Statistics), 0)
	case "troubleshooting":
		findings := captureFindings(d.Troubleshooting)
		add(findings, findings, 0)
		if r := d.Troubleshooting; r != nil {
			context := resultexport.Table{ID: "review-summary", Title: "Capture review", Columns: captureColumns([]string{"detail", "value"}, []string{"Detail", "Value"}), Rows: []resultexport.Row{{ID: "verdict", Values: []string{"Finding", r.Verdict.Headline}}, {ID: "detail", Values: []string{"Explanation", r.Verdict.Detail}}, {ID: "summary", Values: []string{"Summary", r.Summary}}, {ID: "scope", Values: []string{"Scope", r.Scope}}, {ID: "limits", Values: []string{"What this capture cannot show", strings.Join(r.Limitations, "\n")}}}}
			add(context, context, 0)
		}
	}
	return snapshot
}

func (v *packetsView) updateSelectionCount() {
	v.filteredSelected = 0
	v.selectionKnown = v.selectionIDs != nil && v.selectionRevision == v.windowRevision && v.selectionSeq == v.p.seq
	if v.selectionKnown {
		for id := range v.p.reportSelected["packets"] {
			if v.selectionIDs[id] {
				v.filteredSelected++
			}
		}
	} else if len(v.rows) == v.total {
		v.selectionKnown = true
		for i := 0; i < v.total; i++ {
			packet, ok := v.rows[i]
			if !ok {
				v.selectionKnown = false
				break
			}
			if v.p.marked("packets", strconv.FormatUint(packet.Number, 10)) {
				v.filteredSelected++
			}
		}
	}
	if v.selectionLabel != nil {
		if v.selectionKnown {
			v.selectionLabel.Text = fmt.Sprintf("%d selected", v.filteredSelected)
		} else {
			v.selectionLabel.Text = fmt.Sprintf("%d marked", len(v.p.reportSelected["packets"]))
		}
	}
}

func (v *packetsView) copyColumn(id string) {
	v.p.withReportSnapshot(func(s exportdialog.Snapshot) {
		for _, t := range s.Tables {
			if t.Filtered.ID == "packets" {
				v.p.copyResultColumn(t.Filtered, id)
			}
		}
	})
}

func (v *packetsView) selectFilteredRows() {
	v.changeFilteredSelection("select")
}

func (v *packetsView) changeFilteredSelection(mode string) {
	v.p.withReportSnapshot(func(s exportdialog.Snapshot) {
		for _, table := range s.Tables {
			if table.Filtered.ID != "packets" {
				continue
			}
			if v.p.reportSelected == nil {
				v.p.reportSelected = captureReportSelection{}
			}
			if v.p.reportSelected["packets"] == nil {
				v.p.reportSelected["packets"] = map[string]bool{}
			}
			allMarked := len(table.Filtered.Rows) > 0
			for _, row := range table.Filtered.Rows {
				if !v.p.marked("packets", row.ID) {
					allMarked = false
					break
				}
			}
			clear := mode == "clear" || mode == "toggle" && allMarked
			for _, row := range table.Filtered.Rows {
				if clear {
					delete(v.p.reportSelected["packets"], row.ID)
				} else {
					v.p.reportSelected["packets"][row.ID] = true
				}
			}
		}
		v.updateSelectionCount()
		v.p.layout()
	})
}

func captureRowVisible(row resultexport.Row, n int) resultexport.Row {
	if len(row.Values) > n {
		row.Values = row.Values[:n]
	}
	return row
}

// enableResultActions adds ordinary controls to the small aggregate tables.
// All rows are held here, so column copy includes the full filtered set.
func (t *summaryTable) enableResultActions(p *capturePage, data resultexport.Table, visible int) {
	if visible <= 0 {
		visible = len(data.Columns)
	}
	for i := 0; i < visible && i < len(t.heads); i++ {
		col := data.Columns[i]
		button := ui.NewIconButton("copy", "Copy all filtered "+col.Label+" values", func() { p.copyResultColumn(data, col.ID) })
		button.Size, button.IconSize = 22, 12
		header := ui.VBox(2, t.heads[i], button)
		header.Align = ui.AlignStart
		t.heads[i] = header
	}
	all := ui.NewCheckbox("", false, nil)
	all.Label, all.Tooltip = "Select all filtered rows", "Select all filtered rows in this table"
	selected := 0
	for _, row := range data.Rows {
		if p.marked(data.ID, row.ID) {
			selected++
		}
	}
	all.Checked = selected > 0 && selected == len(data.Rows)
	var rowChecks []*ui.Checkbox
	all.OnChange = func(on bool) {
		if p.reportSelected == nil {
			p.reportSelected = captureReportSelection{}
		}
		if p.reportSelected[data.ID] == nil {
			p.reportSelected[data.ID] = map[string]bool{}
		}
		for i, row := range data.Rows {
			if on {
				p.reportSelected[data.ID][row.ID] = true
			} else {
				delete(p.reportSelected[data.ID], row.ID)
			}
			if i < len(rowChecks) {
				rowChecks[i].Checked = on
			}
		}
		p.layout()
	}
	t.heads = append([]ui.Widget{all}, t.heads...)
	for i, row := range data.Rows {
		if i >= len(t.rows) {
			break
		}
		row := row
		check := ui.NewCheckbox("", p.marked(data.ID, row.ID), func(on bool) { p.markResult(data.ID, row.ID, on); all.Checked = false })
		check.Label = "Select result " + row.ID
		rowChecks = append(rowChecks, check)
		copyButton := ui.NewIconButton("copy", "Copy this result", func() { p.copyResultRow(captureRowVisible(row, visible)) })
		copyButton.Size, copyButton.IconSize = 22, 12
		t.rows[i] = append([]ui.Widget{ui.HBox(3, check, copyButton)}, t.rows[i]...)
	}
	t.Children = append([]ui.Widget(nil), t.heads...)
	for _, row := range t.rows {
		t.Children = append(t.Children, row...)
	}
}
