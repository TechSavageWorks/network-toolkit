package main

import (
	"context"
	"strings"
	"testing"
)

func TestRestartCleanupStopsOnlyOptedInSafeWork(t *testing.T) {
	a := testApplication(t)
	defer a.stop()
	called := false
	a.jobs["safe"] = &Job{Tool: "ping", Status: "running", cancel: func() {
		called = true
		a.mu.Lock()
		a.jobs["safe"].Status = "cancelled"
		a.mu.Unlock()
	}}
	if err := a.stageInterfaceRestart("classic", func() error { t.Fatal("restart with no opt-in"); return nil }); err == nil || called {
		t.Fatal("ordinary restart must not stop safe work")
	}
	if err := a.closeActivitiesForRestart(context.Background(), false); err != nil || !called {
		t.Fatalf("opt-in did not stop diagnostic: %v", err)
	}
	if err := a.stageInterfaceRestart("classic", func() error { return nil }); err != nil {
		t.Fatalf("stopped diagnostic still blocks restart: %v", err)
	}
}

func TestRestartCleanupKeepsSafeWorkWhenHardBlockerExists(t *testing.T) {
	a := testApplication(t)
	defer a.stop()
	called := false
	a.jobs["safe"] = &Job{Tool: "ping", Status: "running", cancel: func() { called = true }}
	a.jobs["danger"] = &Job{Tool: "sftp", Status: "running", cancel: func() { t.Error("file transfer was cancelled") }}
	if err := a.closeActivitiesForRestart(context.Background(), true); err == nil || !strings.Contains(err.Error(), "No activities were stopped") || called {
		t.Fatalf("mixed plan stopped work: %v", err)
	}
	delete(a.jobs, "danger")
	stopTransfer := a.activity.begin(context.Background(), "sftp")
	if err := a.closeActivitiesForRestart(context.Background(), false); err == nil || !strings.Contains(err.Error(), "remote file operations") || called {
		t.Fatalf("active file operation not protected: %v", err)
	}
	stopTransfer()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := a.closeActivitiesForRestart(ctx, true); err == nil || called {
		t.Fatalf("cancelled request interrupted work: %v", err)
	}
}
