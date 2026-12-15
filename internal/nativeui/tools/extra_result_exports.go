package tools

import (
	"strconv"
	"strings"

	"networktoolkit/internal/nativeui/exportdialog"
	"networktoolkit/internal/resultexport"
	"networktoolkit/internal/speedtest"
)

func (t *bandwidthTab) resultSnapshot() exportdialog.Snapshot {
	return exportdialog.Snapshot{Title: "Transfer time estimate", Tables: []ResultListSnapshot{keyValueSnapshot("transfer-estimate", "Transfer time estimate", t.exportFields)}}
}

func (t *subnetTab) detailsSnapshot() exportdialog.Snapshot {
	return exportdialog.Snapshot{Title: "Subnet details", Tables: []ResultListSnapshot{keyValueSnapshot("subnet-details", "Subnet details", t.detailFields)}}
}

func speedResultColumns() []ListCol {
	return []ListCol{
		{ID: "finished", Name: "Time", Type: "date", Value: func(row any) any { return row.(speedtest.Result).Finished }, Text: func(row any) string { return dateTime(row.(speedtest.Result).Finished) }},
		{ID: "kind", Name: "Test", Value: func(row any) any { return speedKindName(row.(speedtest.Result).Kind) }},
		{ID: "server", Name: "Server", Value: func(row any) any { r := row.(speedtest.Result); return speedServer(&r) }},
		{ID: "download", Name: "Download", Type: "number", Value: func(row any) any { return row.(speedtest.Result).DownloadMbps }, Text: func(row any) string { return speedMbps(row.(speedtest.Result).DownloadMbps) }},
		{ID: "upload", Name: "Upload", Type: "number", Value: func(row any) any { return row.(speedtest.Result).UploadMbps }, Text: func(row any) string { return speedMbps(row.(speedtest.Result).UploadMbps) }},
		{ID: "latency", Name: "Latency", Type: "number", Value: func(row any) any { return row.(speedtest.Result).LatencyMs }, Text: func(row any) string { return speedMs(row.(speedtest.Result).LatencyMs) }},
		{ID: "jitter", Name: "Jitter", Type: "number", Value: func(row any) any { return row.(speedtest.Result).JitterMs }, Text: func(row any) string { return speedMs(row.(speedtest.Result).JitterMs) }},
	}
}

func speedSnapshot(r *speedtest.Result) exportdialog.Snapshot {
	s := exportdialog.Snapshot{Title: "Speed test results"}
	if r == nil {
		return s
	}
	items := [][2]string{{"Test", speedKindName(r.Kind)}, {"Started", dateTime(r.Started)}, {"Finished", dateTime(r.Finished)},
		{"Server", speedServer(r)}, {"Client IP", r.ClientIP}, {"Download", speedMbps(r.DownloadMbps)}, {"Upload", speedMbps(r.UploadMbps)},
		{"Latency", speedMs(r.LatencyMs)}, {"Jitter", speedMs(r.JitterMs)}, {"Minimum latency", speedMs(r.LatencyMinMs)}, {"Maximum latency", speedMs(r.LatencyMaxMs)},
		{"Latency samples", strconv.Itoa(r.LatencySamples)}, {"Lost samples", strconv.Itoa(r.LatencyLost)},
		{"Download bytes", strconv.FormatInt(r.DownloadBytes, 10)}, {"Upload bytes", strconv.FormatInt(r.UploadBytes, 10)},
		{"Download latency", speedMs(r.DownloadLatencyMs)}, {"Upload latency", speedMs(r.UploadLatencyMs)},
		{"Notes", strings.Join(r.Notes, "\n")}}
	s.Tables = []ResultListSnapshot{keyValueSnapshot("speed-result", s.Title, items)}
	return s
}

func (p *speedTestPage) historyResults(history []speedtest.Result) *DataList {
	rows := make([]any, len(history))
	for i, r := range history {
		rows[i] = r
	}
	return p.e.dataList(&ListConfig{ID: "speed:history", View: "speed:history", Name: "speed test history", Results: true,
		Columns: speedResultColumns(), Rows: func() []any { return rows }, DefaultSort: "finished", DefaultDesc: true,
		RowKey: func(row any) string { r := row.(speedtest.Result); return r.Started + "|" + r.Finished + "|" + r.Kind },
		Empty:  "Finished tests from this session are listed here. They are kept until you close the app."})
}

func plannerExportRows(plan *plannerPlan) []resultexport.Row {
	if plan == nil {
		return nil
	}
	rows := make([]resultexport.Row, len(plan.Rows))
	for i, r := range plan.Rows {
		rangeText := r.FirstAddress
		if r.First != r.Last {
			rangeText += " to " + r.LastAddress
		}
		rows[i] = resultexport.Row{ID: r.CIDR, Values: []string{r.NetworkAddress, rangeText, orText(r.BroadcastAddress, "Not applicable"), r.CIDR}, Severity: "info"}
	}
	return rows
}

func (t *subnetTab) possibleSnapshot() exportdialog.Snapshot {
	cols := []resultexport.Column{{ID: "network", Label: "Network address", Type: "ip"}, {ID: "range", Label: "Usable host range"}, {ID: "broadcast", Label: "Broadcast address", Type: "ip"}, {ID: "cidr", Label: "CIDR", Type: "ip"}}
	part := simpleResultSnapshot("possible-networks", "Possible networks", cols, plannerExportRows(t.plan))
	part.VisibleColumns = []string{"network", "range", "broadcast"}
	part.FilterSummary = subnetPlanState.filter
	if t.selected != nil {
		if plan, err := plannerPage(*t.selected, "", subnetPlanState.sort, plannerPageMax); err == nil {
			part.All.Rows = plannerExportRows(&plan)
		}
	}
	return exportdialog.Snapshot{Title: "Possible networks", Subtitle: mathematicalNote, Tables: []ResultListSnapshot{part}}
}

func (p *possibleTable) copyColumn(column int) {
	var values []string
	for _, r := range plannerExportRows(p.plan) {
		if column < len(r.Values) {
			values = append(values, r.Values[column])
		}
	}
	if len(values) > 0 {
		p.e.copyText(strings.Join(values, "\n"))
	}
}
