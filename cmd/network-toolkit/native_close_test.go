package main

import (
	"errors"
	"testing"
)

func TestNativePrimaryCloseSavesThenStopsTheApp(t *testing.T) {
	var steps []string
	var notes []string
	flushErr, shutdownErr := error(nil), error(nil)
	c := &nativePrimaryClose{
		flush:    func(done func(error)) { steps = append(steps, "flush"); done(flushErr) },
		shutdown: func(done func(error)) { steps = append(steps, "shutdown"); done(shutdownErr) },
		notify:   func(m string) { notes = append(notes, m) },
		closed:   func() { steps = append(steps, "closed") },
	}
	c.request()
	if got := join(steps); got != "flush,shutdown,closed" {
		t.Fatalf("steps %s", got)
	}

	// A refused shutdown keeps the window open and says why.
	steps, shutdownErr = nil, errors.New("Restore recovered editor documents before closing this workspace.")
	c.request()
	if got := join(steps); got != "flush,shutdown" || len(notes) != 1 {
		t.Fatalf("steps %s notes %q", got, notes)
	}

	// A failed save asks for a second close, which closes without it.
	steps, notes, shutdownErr, flushErr = nil, nil, nil, errors.New("the lock is busy")
	c.request()
	if got := join(steps); got != "flush" || len(notes) != 1 {
		t.Fatalf("steps %s notes %q", got, notes)
	}
	steps = nil
	c.request()
	if got := join(steps); got != "shutdown,closed" {
		t.Fatalf("second close steps %s", got)
	}
}

func TestNativePrimaryCloseIgnoresRepeatedClicks(t *testing.T) {
	var pending func(error)
	shutdowns := 0
	c := &nativePrimaryClose{
		flush:    func(done func(error)) { done(nil) },
		shutdown: func(done func(error)) { shutdowns++; pending = done },
		notify:   func(string) {},
		closed:   func() {},
	}
	c.request()
	c.request()
	if shutdowns != 1 {
		t.Fatalf("%d shutdown requests while one was running", shutdowns)
	}
	pending(nil)
}

func join(steps []string) string {
	out := ""
	for i, s := range steps {
		if i > 0 {
			out += ","
		}
		out += s
	}
	return out
}
