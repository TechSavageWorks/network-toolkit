package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
	"reflect"
	"testing"

	"networktoolkit/internal/capture"
)

func TestPacketCaptureReportSnapshotIncludesEveryFilteredPacket(t *testing.T) {
	a := testApplication(t)
	records := make([]capture.Record, 1200)
	for i := range records {
		port := uint16(22)
		if i%2 == 0 {
			port = 443
		}
		records[i] = captureFixtureRecord(port)
	}
	dns := []byte{0x12, 0x34, 1, 0, 0, 1, 0, 0, 0, 0, 0, 0, 7, 'e', 'x', 'a', 'm', 'p', 'l', 'e', 4, 't', 'e', 's', 't', 0, 0, 1, 0, 1}
	records = append(records, captureUDPDetailFixture(53, dns))
	var file bytes.Buffer
	if err := capture.WritePCAPNG(&file, records); err != nil {
		t.Fatal(err)
	}
	w := captureRequest(a, http.MethodPost, "/api/packet-captures/import?name=report-fixture.pcapng", file.Bytes(), a.token)
	var info packetCaptureInfo
	if err := json.Unmarshal(w.Body.Bytes(), &info); err != nil || w.Code != http.StatusCreated {
		t.Fatalf("import: %d %v %s", w.Code, err, w.Body)
	}
	base := "/api/packet-captures/" + info.ID
	before := captureRequest(a, http.MethodGet, base+"/export?format=pcapng", nil, a.token).Body.Bytes()
	q := url.Values{"view": {"packets"}, "filter": {"tcp.port == 443"}, "sort": {"number"}, "direction": {"desc"}, "limit": {"1"}, "offset": {"1100"}}
	w = captureRequest(a, http.MethodGet, base+"/report-snapshot?"+q.Encode(), nil, a.token)
	var report packetCaptureReport
	if err := json.Unmarshal(w.Body.Bytes(), &report); err != nil || w.Code != http.StatusOK {
		t.Fatalf("report: %d %v %s", w.Code, err, w.Body)
	}
	if report.Capture.Revision != info.Revision || report.Capture.Count != 1201 || len(report.Packets) != 1201 || len(report.FilteredNumbers) != 600 {
		t.Fatalf("incomplete snapshot: revision=%d count=%d all=%d filtered=%d", report.Capture.Revision, report.Capture.Count, len(report.Packets), len(report.FilteredNumbers))
	}
	for i, n := range report.FilteredNumbers {
		if want := uint64(1199 - i*2); n != want {
			t.Fatalf("filtered row %d is packet %d, want %d in descending display order", i, n, want)
		}
	}
	if report.Packets[0].Number != 1201 || bytes.Contains(w.Body.Bytes(), []byte(`"data":`)) || bytes.Contains(w.Body.Bytes(), []byte(`"layers":`)) {
		t.Fatal("report changed sort order or included raw payload/layers")
	}
	// DNS request filtering needs retained packet bytes. It must run in the
	// engine before summary JSON is returned, never on the page's summaries.
	w = captureRequest(a, http.MethodGet, base+"/report-snapshot?filter=dns.request", nil, a.token)
	if err := json.Unmarshal(w.Body.Bytes(), &report); err != nil || w.Code != http.StatusOK || !reflect.DeepEqual(report.FilteredNumbers, []uint64{1201}) {
		t.Fatalf("payload-aware filtering: %v %s", err, w.Body)
	}
	for _, view := range []string{"conversations", "endpoints", "statistics"} {
		w = captureRequest(a, http.MethodGet, base+"/report-snapshot?view="+view+"&filter=dns.request", nil, a.token)
		var aggregate packetCaptureReport
		if err := json.Unmarshal(w.Body.Bytes(), &aggregate); err != nil || w.Code != http.StatusOK || aggregate.AllStatistics == nil || aggregate.Statistics == nil {
			t.Fatalf("%s report: %v %s", view, err, w.Body)
		}
		if aggregate.AllStatistics.Protocols["TCP"] != 1200 || aggregate.Statistics.Protocols["DNS"] != 1 || aggregate.Statistics.Protocols["TCP"] != 0 || len(aggregate.Packets) != 0 {
			t.Fatalf("%s aggregate scope does not match the snapshot", view)
		}
	}
	w = captureRequest(a, http.MethodGet, base+"/report-snapshot?view=troubleshooting", nil, a.token)
	var review packetCaptureReport
	if err := json.Unmarshal(w.Body.Bytes(), &review); err != nil || review.Troubleshooting == nil || review.Troubleshooting.PacketCount != len(records) {
		t.Fatalf("troubleshooting scope: %v %s", err, w.Body)
	}
	// A zero-match filter stays empty and cannot fall back to the full set.
	w = captureRequest(a, http.MethodGet, base+"/report-snapshot?query=no-match-in-this-fixture", nil, a.token)
	if err := json.Unmarshal(w.Body.Bytes(), &report); err != nil || len(report.FilteredNumbers) != 0 || len(report.Packets) != len(records) {
		t.Fatalf("zero-match report: %v %s", err, w.Body)
	}
	for _, path := range []string{"/report-snapshot?view=unknown", "/report-snapshot?filter=unsupported.field"} {
		if w := captureRequest(a, http.MethodGet, base+path, nil, a.token); w.Code != http.StatusBadRequest {
			t.Fatalf("invalid report request accepted: %s %d", path, w.Code)
		}
	}
	if w := captureRequest(a, http.MethodGet, base+"/report-snapshot", nil, ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated report: %d", w.Code)
	}
	after := captureRequest(a, http.MethodGet, base+"/export?format=pcapng", nil, a.token).Body.Bytes()
	if !bytes.Equal(before, after) {
		t.Fatal("report snapshot changed the raw capture export")
	}
}

func TestPacketCaptureReportSnapshotDoesNotMutateItsSource(t *testing.T) {
	packets := []capture.Packet{{Number: 1, Source: "192.0.2.2"}, {Number: 2, Source: "192.0.2.1"}}
	filtered := append([]capture.Packet(nil), packets...)
	report, err := makePacketCaptureReport(packetCaptureInfo{ID: "fixture", Count: 2, Revision: 7}, packets, filtered, "packets", "source", "asc")
	if err != nil {
		t.Fatal(err)
	}
	if report.Packets[0].Number != 2 || packets[0].Number != 1 || filtered[0].Number != 1 {
		t.Fatal("report sorting changed its snapshot source")
	}
	// Replacing the retained source cannot change the already prepared report.
	packets[0] = capture.Packet{Number: 3, Source: "192.0.2.3"}
	if report.Packets[1].Number != 1 || report.Capture.Revision != 7 {
		t.Fatal("report followed a newer capture revision")
	}
}
