package app

import "strings"

// ClosedTab is one entry of Reopen recently closed tab (ux-tab-recovery.js).
// The list is memory only: no credentials, console output or document text,
// and live terminal sessions are never resurrected.
type ClosedTab struct{ Kind, Value string }

const maxClosedTabs = 10

var reopeners = map[string]func(s *Shell, value string) error{}

// RegisterReopener names how a kind of closed tab opens again. Call from init.
func RegisterReopener(kind string, fn func(s *Shell, value string) error) { reopeners[kind] = fn }

// RecordClosed adds a closed tab to the window's list (newest first, at most
// ten; a local file closed again moves to the front).
func (s *Shell) RecordClosed(kind, value string) bool {
	value = strings.TrimSpace(value)
	if reopeners[kind] == nil || value == "" || len(value) > 4096 || s.view != nil {
		return false
	}
	for i, it := range s.closed {
		if it.Kind == kind && it.Value == value {
			s.closed = append(s.closed[:i:i], s.closed[i+1:]...)
			break
		}
	}
	s.closed = append([]ClosedTab{{kind, value}}, s.closed...)
	if len(s.closed) > maxClosedTabs {
		s.closed = s.closed[:maxClosedTabs]
	}
	return true
}

// ClosedTabs is the window's list, newest first.
func (s *Shell) ClosedTabs() []ClosedTab { return append([]ClosedTab(nil), s.closed...) }

// ReopenClosed opens the most recently closed tab again (Ctrl+Shift+T).
func (s *Shell) ReopenClosed() bool {
	if len(s.closed) == 0 {
		return false
	}
	it := s.closed[0]
	fn := reopeners[it.Kind]
	if fn == nil {
		return false
	}
	if err := fn(s, it.Value); err != nil {
		s.Toast("Could not reopen the tab: "+err.Error(), "error")
		return false
	}
	if len(s.closed) > 0 && s.closed[0] == it {
		s.closed = s.closed[1:]
	}
	return true
}
