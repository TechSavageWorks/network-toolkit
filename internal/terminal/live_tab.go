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
// line. It never writes to the terminal. Erase only requests the fixed
// Readline line-editing key after a staged draft; it cannot supply input.
type LiveTabRequest struct {
	Generation uint64 `json:"generation"`
	OutputSeq  uint64 `json:"outputSeq"`
	BytesSent  uint64 `json:"bytesSent"`
	Prefix     string `json:"prefix,omitempty"`
	Clear      bool   `json:"clear,omitempty"`
	Erase      bool   `json:"erase,omitempty"`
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

// LiveTab stages a checked literal paste and HT, erases a staged line with a
// single Readline editing key, or releases the guard without writing.
// The fixed Readline paste delimiters prevent draft characters from becoming
// editing shortcuts; the frontend only requests this in bracketed-paste mode.
// Neither packet can contain CR or LF, and neither uses the general Send path.
// Validation and enqueue share a lock to reject stale output, replacement
// transports, and intervening input.
func (m *Manager) LiveTab(id string, req LiveTabRequest) error {
	if req.Generation == 0 || req.OutputSeq == 0 || req.Clear && req.Erase ||
		((req.Clear || req.Erase) && req.Prefix != "") ||
		(!req.Clear && !req.Erase && !ValidLiveTabPrefix(req.Prefix)) {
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
		s.liveTabWritten, s.liveTabErased = 0, false
		m.statusLocked(s, "")
		return nil
	}
	if req.Erase {
		if !s.info.LiveTabPending || s.liveTabErased || req.OutputSeq <= s.liveTabAfterSeq ||
			req.BytesSent != s.liveTabWritten || len(s.automation) != 0 || len(s.input) == cap(s.input) {
			return ErrLiveTabChanged
		}
		// Ctrl+U is Readline's default backward line discard at the end
		// of the input. Never retry it or release on this same output.
		s.liveTabErased, s.liveTabAfterSeq = true, req.OutputSeq
		s.queuedInput++
		s.input <- []byte{0x15}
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
	s.liveTabWritten, s.liveTabErased = req.BytesSent+uint64(len(packet)), false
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
