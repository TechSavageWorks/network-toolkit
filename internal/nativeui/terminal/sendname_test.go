package terminal

import (
	"encoding/json"
	"os"
	"testing"
)

// TestSendNamesMatchThePage checks sendname.go against the vectors that
// scripts/terminal-send-names.test.cjs checks the page with.
func TestSendNamesMatchThePage(t *testing.T) {
	raw, err := os.ReadFile("../../../scripts/fixtures/terminal-send-names.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Commands []struct{ Line, Command string }
		Labels   []struct{ Source, Command, Terminal, Label string }
		Names    []struct{ Label, Text, Name string }
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	for _, c := range v.Commands {
		if got := commandOf(c.Line); got != c.Command {
			t.Errorf("commandOf(%q) = %q, want %q", c.Line, got, c.Command)
		}
	}
	for _, c := range v.Labels {
		if got := sendLabel(c.Source, c.Command, c.Terminal); got != c.Label {
			t.Errorf("sendLabel(%q, %q, %q) = %q, want %q", c.Source, c.Command, c.Terminal, got, c.Label)
		}
	}
	for _, c := range v.Names {
		if got := DocumentName(c.Label, c.Text); got != c.Name {
			t.Errorf("DocumentName(%q, %q) = %q, want %q", c.Label, c.Text, got, c.Name)
		}
	}
}
