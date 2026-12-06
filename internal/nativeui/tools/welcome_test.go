package tools

import (
	"strings"
	"testing"
)

// TestWelcomeShowsUntilDismissed checks ux-phase5.js: the first-launch
// welcome shows on Overview while firstLaunchWelcomeSeen is not set, a
// choice or Dismiss marks it seen, and the command search opens it again.
func TestWelcomeShowsUntilDismissed(t *testing.T) {
	r := overviewRoutes()
	r["/api/state"] = map[string]any{}
	h := newHarness(t, parityEngine(t, r))
	e := envOf(h.shell)
	h.shell.Show("overview")
	h.pump(func() bool { return strings.Contains(h.painted(), "Welcome to Network Toolkit") })
	if h.shell.OnWelcome == nil {
		t.Fatal("the main window has no Welcome and quick starts")
	}
	h.shell.Show("subnet")
	h.ui.Layout()
	if strings.Contains(h.painted(), "Welcome to Network Toolkit") {
		t.Fatal("the automatic welcome showed outside Overview")
	}
	e.dismissWelcome()
	if !e.welcomeSeen() {
		t.Fatal("Dismiss did not mark the welcome seen")
	}
	h.shell.Show("overview")
	h.ui.Layout()
	if strings.Contains(h.painted(), "Welcome to Network Toolkit") {
		t.Fatal("a dismissed welcome came back")
	}
	h.shell.Show("subnet")
	h.shell.OnWelcome()
	h.ui.Layout()
	if !strings.Contains(h.painted(), "Quick starts") && !strings.Contains(h.painted(), "Check a device") {
		t.Fatal("the welcome did not open again on the page where it was asked for")
	}
	found := false
	for _, c := range e.paletteCatalog() {
		if c.Label == "Reopen recently closed tab" && c.Shortcut == "Ctrl+Shift+T" {
			found = true
		}
	}
	if !found {
		t.Fatal("the command search has no Reopen recently closed tab")
	}
}
