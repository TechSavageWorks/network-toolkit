package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestInterfaceRestartSavesOnlyTheChosenMode(t *testing.T) {
	t.Setenv("NETWORK_TOOLKIT_WINDOW", "")
	p := filepath.Join(t.TempDir(), "Network_Toolkit.settings.json")
	if err := os.WriteFile(p, []byte(`{"theme":"light","interfaceMode":"native"}`), 0600); err != nil {
		t.Fatal(err)
	}
	a := newApplication(context.Background(), p)
	defer a.stop()
	launches := 0
	launch := func() error { launches++; return nil }
	if err := a.stageInterfaceRestart("classic", launch); err != nil {
		t.Fatal(err)
	}
	if a.nativeInterfaceChosen() || launches != 1 {
		t.Fatal("the replacement would not pick Classic")
	}
	got, err := readRootSettings(p)
	if err != nil || string(got.members["theme"]) != `"light"` {
		t.Fatalf("restart lost an existing setting: %+v (%v)", got, err)
	}
	want := errors.New("could not open replacement")
	if err := a.stageInterfaceRestart("native", func() error { return want }); !errors.Is(err, want) || a.nativeInterfaceChosen() {
		t.Fatalf("a failed launch changed the current choice: %v", err)
	}
	a.jobs["fixture"] = &Job{Status: "running"}
	if err := a.stageInterfaceRestart("native", launch); err == nil || launches != 1 {
		t.Fatalf("a running task did not block reopening: %v, %d launches", err, launches)
	}
	delete(a.jobs, "fixture")
	if err := a.stageInterfaceRestart("native", launch); err != nil || !a.nativeInterfaceChosen() || launches != 2 {
		t.Fatalf("the replacement would not pick Native: %v, %d launches", err, launches)
	}
}

func TestInterfaceRestartRejectsInvalidAndUnauthenticatedShutdown(t *testing.T) {
	a := testApplication(t)
	defer a.stop()
	if got := requestApp(a, http.MethodPost, "/api/shutdown?interface=classic", "{}", false).Code; got != http.StatusForbidden && got != http.StatusUnauthorized {
		t.Fatalf("unauthenticated switch returned %d", got)
	}
	if got := requestApp(a, http.MethodPost, "/api/shutdown?interface=classic&interface=native", "{}", true).Code; got != http.StatusBadRequest {
		t.Fatalf("ambiguous switch returned %d", got)
	}
	if a.ctx.Err() != nil || a.shutdownRequested.Load() {
		t.Fatal("rejected restart closed the current app")
	}
}
