package main

import (
	"errors"
	"net/http"
	"net/url"

	"networktoolkit/internal/capture"
)

// packetCaptureReport is a reportable view of one retained capture revision.
// Packets are sent once; FilteredNumbers identifies the complete filtered set
// in the displayed order. Packet's JSON representation deliberately excludes
// Record and Layers, so this route does not transfer raw captured payload.
type packetCaptureReport struct {
	Capture         packetCaptureInfo        `json:"capture"`
	View            string                   `json:"view"`
	Packets         []capture.Packet         `json:"packets,omitempty"`
	FilteredNumbers []uint64                 `json:"filteredNumbers"`
	AllStatistics   *capture.Statistics      `json:"allStatistics,omitempty"`
	Statistics      *capture.Statistics      `json:"statistics,omitempty"`
	Troubleshooting *capture.Troubleshooting `json:"troubleshooting,omitempty"`
}

// packetCaptureReportSnapshot reuses the authenticated handler's single
// manager snapshot and filter result. It never pages a moving capture or
// changes the recording, display filters, original packets or raw exports.
func packetCaptureReportSnapshot(w http.ResponseWriter, info packetCaptureInfo, packets, filtered []capture.Packet, q url.Values) {
	report, err := makePacketCaptureReport(info, packets, filtered, q.Get("view"), q.Get("sort"), q.Get("direction"))
	if err != nil {
		jsonError(w, http.StatusBadRequest, err.Error())
		return
	}
	jsonResponse(w, http.StatusOK, report)
}

func makePacketCaptureReport(info packetCaptureInfo, packets, filtered []capture.Packet, view, sortField, direction string) (packetCaptureReport, error) {
	if len(packets) > capture.MaxPackets || len(filtered) > capture.MaxPackets {
		return packetCaptureReport{}, errors.New("This capture exceeds the report packet limit. Open a smaller capture and try again.")
	}
	if view == "" {
		view = "packets"
	}
	report := packetCaptureReport{Capture: info, View: view, FilteredNumbers: make([]uint64, 0, len(filtered))}
	switch view {
	case "packets":
		// Sorting only the shallow copies preserves the recording's order and
		// the packet objects retained by other readers of this snapshot.
		report.Packets = append([]capture.Packet(nil), packets...)
		sortPackets(report.Packets, sortField, direction)
		shown := append([]capture.Packet(nil), filtered...)
		sortPackets(shown, sortField, direction)
		for _, p := range shown {
			report.FilteredNumbers = append(report.FilteredNumbers, p.Number)
		}
	case "conversations", "endpoints", "statistics":
		all := capture.Stats(packets)
		shown := capture.Stats(filtered)
		report.AllStatistics, report.Statistics = &all, &shown
	case "troubleshooting":
		// The Troubleshooting view explicitly reviews the full capture. Its
		// report has the same scope; packet-list filters never remove the
		// surrounding evidence required to explain a connection problem.
		f := info.Options.Filter
		keepFiltered := f.Protocol != "" && f.Protocol != "any" || f.Host != "" || len(f.Ports) != 0 || f.MAC != "" || f.VLAN != nil || f.Direction != "" && f.Direction != "any"
		r := capture.Troubleshoot(packets, capture.TroubleshootContext{Active: captureActive(info.State), Lost: info.Lost, Overwritten: info.Overwritten, KeepFiltered: keepFiltered, FileMode: info.Engine == "file"})
		report.Troubleshooting = &r
	default:
		return packetCaptureReport{}, errors.New("Choose Packets, Conversations, Devices / endpoints, Statistics or Troubleshooting for the report.")
	}
	return report, nil
}
