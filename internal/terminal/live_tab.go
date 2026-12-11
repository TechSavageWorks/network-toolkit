package terminal

import (
	"errors"
	"strings"
)

var (
	ErrLiveTabChanged = errors.New("Live Tab was not sent because terminal input or output changed. Check the live prompt.")
	ErrLiveTabStaged  = errors.New("Clear the unfinished Live Tab line in the terminal before sending commands.")
)

// LiveTabRequest is scoped to one existing transport and one observed screen.
// Clear releases the local input guard after the operator has cleared the live
// line. It never writes to the terminal.
type LiveTabRequest struct {
	Generation uint64 `json:"generation"`
	OutputSeq  uint64 `json:"outputSeq"`
	BytesSent  uint64 `json:"bytesSent"`
	Prefix     string `json:"prefix,omitempty"`
	Clear      bool   `json:"clear,omitempty"`
}

const maxLiveTabPrefix = 128

// ValidLiveTabPrefix accepts a simple, nonempty ASCII draft fragment. Keep
// this narrow; it is not the existing general-purpose input or paste API.
func ValidLiveTabPrefix(text string) bool {
	if len(text) > maxLiveTabPrefix || strings.TrimSpace(text) == "" {
		return false
	}
	for i := range len(text) {
		c := text[i]
		if c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' ||
			strings.IndexByte(" _-./:@~+=,", c) >= 0 {
			continue
		}
		return false
	}
	return true
}

// LiveTab makes one queue entry containing a checked literal paste and HT.
// The fixed Readline paste delimiters prevent draft characters from becoming
// editing shortcuts; the frontend only requests this in bracketed-paste mode.
// There is no CR or LF anywhere in the packet. It never uses the general Send/review code or adds a line-ending. Validation
// and enqueue share a lock so old output, replacement transports, or queue
// occupants cannot redirect or race this attempt.
func (m *Manager) LiveTab(id string, req LiveTabRequest) error {
	if req.Generation == 0 || req.OutputSeq == 0 ||
		(req.Clear && req.Prefix != "") || (!req.Clear && !ValidLiveTabPrefix(req.Prefix)) {
		return errors.New("Live Tab requires one short plain-text draft line and a current SSH prompt.")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s, err := m.connectedLocked(id)
	if err != nil {
		return err
	}
	if s.info.Type != "ssh" || s.reconnecting || s.generation != req.Generation ||
		s.info.LastOutputSeq != req.OutputSeq || s.info.BytesSent != req.BytesSent ||
		s.queuedInput != 0 || s.info.Prompt != nil {
		return ErrLiveTabChanged
	}
	if req.Clear {
		if s.info.LiveTabPending && req.OutputSeq <= s.liveTabAfterSeq {
			return ErrLiveTabChanged
		}
		s.info.LiveTabPending, s.liveTabAfterSeq = false, 0
		m.statusLocked(s, "")
		return nil
	}
	if s.info.LiveTabPending {
		return ErrLiveTabStaged
	}
	if len(s.automation) != 0 || len(s.input) == cap(s.input) {
		return ErrBusy
	}
	packet := []byte("\x1b[200~" + req.Prefix + "\x1b[201~\t")
	s.info.LiveTabPending, s.liveTabAfterSeq = true, req.OutputSeq
	s.queuedInput += len(packet)
	s.input <- packet
	// Tell every view about the guard, including the one that takes ownership
	// if this terminal is detached before the line is manually cleared.
	m.statusLocked(s, "")
	return nil
}

// WritePager cannot send an automatic pager reply into a staged draft.
func (m *Manager) WritePager(id string, data []byte) error {
	return m.writeInput(id, data, true)
}
