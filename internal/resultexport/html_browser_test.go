package resultexport

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// This gate opens actual Encode output in the existing isolated Playwright
// browser. It needs no application engine, server or live network results.
func TestResultExportHTMLBrowser(t *testing.T) {
	if os.Getenv("NTK_RESULT_EXPORT_BROWSER") != "1" {
		t.Skip("requires the isolated Playwright browser")
	}
	table := Table{ID: "PRIVATE-TABLE-ID", Title: "Discovery results", Columns: []Column{
		{ID: "PRIVATE-ADDRESS-ID", Label: "IP address", Type: "ip"},
		{ID: "PRIVATE-HOSTNAME-ID", Label: "Hostname"},
		{ID: "PRIVATE-LATENCY-ID", Label: "Latency (ms)", Type: "number"},
		{ID: "PRIVATE-RECORDED-ID", Label: "Recorded", Type: "date"},
	}}
	for i := 1; i <= 75; i++ {
		hostname := fmt.Sprintf("lab-switch-%02d", i)
		switch i {
		case 1:
			hostname = `Ångström <img src="https://invalid.example/never-request" onerror="window.reportInjection=true">`
		case 2, 3:
			hostname = "duplicate-hostname"
		case 4:
			hostname = "中文 😀"
		}
		latency := fmt.Sprintf("%d ms", 76-i)
		switch i {
		case 1:
			latency = "1,024.5 ms"
		case 4:
			latency = ""
		case 5:
			latency = "Not available"
		case 73:
			latency = "2.11 ms"
		case 74:
			latency = "2.5 ms"
		}
		date := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC).AddDate(0, 0, 76-i)
		table.Rows = append(table.Rows, Row{ID: fmt.Sprintf("PRIVATE-ROW-%d", i), Values: []string{
			fmt.Sprintf("192.0.2.%d", i), hostname, latency, date.Format(time.RFC3339),
		}, Severity: "good"})
	}
	report := Report{Title: "Filtered network results", Subtitle: "Synthetic export interaction fixture", Scope: "Filtered results", Generated: "2026-12-14T16:00:00Z", Tables: []Table{
		table,
		{ID: "PRIVATE-SUMMARY-ID", Title: "Summary", Columns: []Column{{ID: "field", Label: "Field"}, {ID: "value", Label: "Value"}}, Rows: []Row{
			{ID: "status", Values: []string{"Status", "Completed"}},
			{ID: "note", Values: []string{"Note", "Filtered selection only"}},
		}},
		{ID: "PRIVATE-MEASUREMENTS-ID", Title: "Formatted measurements", Columns: []Column{
			{ID: "sample", Label: "Sample"}, {ID: "rate", Label: "Transfer rate", Type: "number"}, {ID: "signal", Label: "Signal", Type: "number"},
		}, Rows: []Row{
			{ID: "a", Values: []string{"A", "900 Mbps", "-62.5 dBm"}},
			{ID: "b", Values: []string{"B", "1 Gbps", "-61.5 dBm"}},
			{ID: "c", Values: []string{"C", "999.5 Mbps", "-61.11 dBm"}},
			{ID: "d", Values: []string{"D", "125 MB/s", "-70 dBm"}},
		}},
	}}
	data, err := Encode(report, "html")
	if err != nil {
		t.Fatal(err)
	}
	output := os.Getenv("TOOLKIT_TEST_OUTPUT")
	if output == "" {
		output = t.TempDir()
	}
	output, err = filepath.Abs(output)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(output, 0o700); err != nil {
		t.Fatal(err)
	}
	reportPath := filepath.Join(output, "result-export.html")
	if err := os.WriteFile(reportPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, "node", "scripts/result-export.browser.cjs")
	command.Dir = filepath.Join("..", "..")
	command.Env = append(os.Environ(), "NTK_RESULT_EXPORT_HTML="+reportPath, "TOOLKIT_TEST_OUTPUT="+output)
	log, err := command.CombinedOutput()
	t.Log(string(log))
	if err != nil {
		t.Fatalf("exported HTML interaction check: %v", err)
	}
}
