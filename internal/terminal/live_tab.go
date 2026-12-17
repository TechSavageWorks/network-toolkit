package terminal

import (
	"bytes"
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
	// Bracketed wraps Prefix in the shell's bracketed-paste delimiters. Only
	// request it when the terminal turned bracketed paste on.
	Bracketed bool `json:"bracketed,omitempty"`
	// Tabs is 1 (default) or 2. Two asks Bash-style shells to list choices.
	Tabs  int  `json:"tabs,omitempty"`
	Clear bool `json:"clear,omitempty"`
	Erase bool `json:"erase,omitempty"`
	// EraseCount is how many Backspace (DEL) keys remove the staged line.
	// Zero keeps the older single Readline Ctrl+U.
	EraseCount int `json:"eraseCount,omitempty"`
}

const (
	maxLiveTabPrefix = 256
	maxLiveTabErase  = 512
)

// LiveTabTypes are the terminal kinds whose own Tab completion the Command
// bar may use: device CLIs over SSH, Telnet and serial, and local shells.
func LiveTabType(kind string) bool {
	switch kind {
	case "ssh", "telnet", "serial", "cmd", "powershell":
		return true
	}
	return false
}

// ValidLiveTabPrefix accepts a nonempty line of printable ASCII. It never
// carries a line ending, control key or '?', which device CLIs treat as help.
// It is not the general-purpose input or paste API.
func ValidLiveTabPrefix(text string) bool {
	if len(text) > maxLiveTabPrefix || strings.TrimSpace(text) == "" {
		return false
	}
	for i := range len(text) {
		if c := text[i]; c < 0x20 || c > 0x7e || c == '?' {
			return false
		}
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
		(!req.Clear && !req.Erase && !ValidLiveTabPrefix(req.Prefix)) ||
		req.Tabs < 0 || req.Tabs > 2 || req.EraseCount < 0 || req.EraseCount > maxLiveTabErase ||
		(req.EraseCount != 0 && !req.Erase) {
		return errors.New("Live Tab requires one short plain-text draft line and a current terminal prompt.")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s, err := m.connectedLocked(id)
	if err != nil {
		return err
	}
	if !LiveTabType(s.info.Type) || s.reconnecting || s.generation != req.Generation ||
		s.info.LastOutputSeq != req.OutputSeq || s.info.BytesSent != req.BytesSent ||
		s.queuedInput != 0 || s.info.Prompt != nil {
		return ErrLiveTabChanged
	}
	if req.Clear {
		if s.info.LiveTabPending && req.OutputSeq <= s.liveTabAfterSeq {
			return ErrLiveTabChanged
		}
		s.info.LiveTabPending, s.liveTabAfterSeq = false, 0
		s.liveTabWritten, s.liveTabErased = 0, 0
		m.statusLocked(s, "")
		return nil
	}
	if req.Erase {
		if !s.info.LiveTabPending || s.liveTabErased != 0 || req.OutputSeq <= s.liveTabAfterSeq ||
			req.BytesSent != s.liveTabWritten || len(s.automation) != 0 || len(s.input) == cap(s.input) {
			return ErrLiveTabChanged
		}
		// Backspace (DEL) once per staged character removes the line at the
		// end of input on device CLIs, Readline and Windows consoles alike.
		// Zero keeps Readline's Ctrl+U. Never retry it or release on this
		// same output.
		packet := []byte{0x15}
		if req.EraseCount > 0 {
			packet = bytes.Repeat([]byte{0x7f}, req.EraseCount)
		}
		s.liveTabErased, s.liveTabAfterSeq = len(packet), req.OutputSeq
		s.queuedInput += len(packet)
		s.input <- packet
		return nil
	}
	if s.info.LiveTabPending {
		return ErrLiveTabStaged
	}
	if len(s.automation) != 0 || len(s.input) == cap(s.input) {
		return ErrBusy
	}
	text := req.Prefix
	if req.Bracketed {
		text = "\x1b[200~" + text + "\x1b[201~"
	}
	packet := []byte(text + strings.Repeat("\t", max(req.Tabs, 1)))
	s.info.LiveTabPending, s.liveTabAfterSeq = true, req.OutputSeq
	s.liveTabWritten, s.liveTabErased = req.BytesSent+uint64(len(packet)), 0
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
