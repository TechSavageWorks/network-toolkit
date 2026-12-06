package app

import (
	"errors"
	"testing"
)

func TestReopenRecentlyClosedTab(t *testing.T) {
	s := NewShell(nil, "0.0.0")
	var opened []string
	RegisterReopener("test-kind", func(_ *Shell, v string) error {
		if v == "bad" {
			return errors.New("gone")
		}
		opened = append(opened, v)
		return nil
	})
	defer delete(reopeners, "test-kind")
	if s.RecordClosed("unknown", "x") {
		t.Fatal("a kind nobody can reopen was recorded")
	}
	for i := 0; i < 12; i++ {
		s.RecordClosed("test-kind", string(rune('a'+i)))
	}
	s.RecordClosed("test-kind", "c")
	got := s.ClosedTabs()
	if len(got) != maxClosedTabs || got[0].Value != "c" || got[1].Value != "l" {
		t.Fatalf("list = %v", got)
	}
	if !s.ReopenClosed() || opened[0] != "c" || len(s.ClosedTabs()) != maxClosedTabs-1 {
		t.Fatalf("reopen: opened %v, left %v", opened, s.ClosedTabs())
	}
}
