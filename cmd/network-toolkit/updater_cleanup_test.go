package main

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestUpdateCleanupExactFileAndRejectsUnlistedReveal(t *testing.T) {
	retentionTestResetState(t)
	path := filepath.Join(t.TempDir(), ".network-toolkit-swap-fixture-previous.exe")
	a := &application{ctx: context.Background()}
	a.recordUpdateCleanupLocked(cleanupFailure(&os.PathError{Op: "remove", Path: path, Err: os.ErrPermission}, t.TempDir()))
	if !a.updater.cleanup.Pending || len(a.updater.cleanup.Files) != 1 || a.updater.cleanup.Files[0].Path != path {
		t.Fatalf("lost exact preserved file: %+v", a.updater.cleanup)
	}
	for _, body := range []string{`{"id":"unlisted"}`, `{"path":"C:\\arbitrary.exe"}`, `{"id":"` + a.updater.cleanup.Files[0].ID + `","path":"C:\\arbitrary.exe"}`} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/api/updates/cleanup-show", strings.NewReader(body))
		a.handleUpdateCleanupLocked(w, r)
		if w.Code != 400 && w.Code != 409 {
			t.Fatalf("unlisted path accepted: %d %s", w.Code, w.Body)
		}
	}
}

func TestUpdateCleanupSerializesAndStopsOnSuccess(t *testing.T) {
	retentionTestResetState(t)
	a := &application{ctx: context.Background()}
	a.updater.cleanup.Pending = true
	entered, release, finished := make(chan struct{}), make(chan struct{}), make(chan struct{})
	run := func() error { close(entered); <-release; close(finished); return nil }
	a.updater.mu.Lock()
	if !a.startUpdateCleanupLocked(run) || a.startUpdateCleanupLocked(run) {
		t.Fatal("retry was not serialized")
	}
	a.updater.mu.Unlock()
	<-entered
	close(release)
	<-finished
	deadline := time.Now().Add(time.Second)
	for {
		a.updater.mu.Lock()
		busy, pending := a.updater.cleanup.Busy, a.updater.cleanup.Pending
		a.updater.mu.Unlock()
		if !busy {
			if pending {
				t.Fatal("successful retry still pending")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("retry did not finish")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestUpdateCleanupAutomaticRetryBudgetAndCancellation(t *testing.T) {
	retentionTestResetState(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a := &application{ctx: ctx}
	a.updater.cleanup.Pending = true
	var calls atomic.Int32
	run := func() error { calls.Add(1); return errors.New("permission remains denied") }
	a.retryUpdateCleanupAutomatically([]time.Duration{20 * time.Millisecond, 20 * time.Millisecond, 20 * time.Millisecond}, run)
	time.Sleep(30 * time.Millisecond)
	if calls.Load() != 3 {
		t.Fatalf("retry budget: %d", calls.Load())
	}
	a.updater.mu.Lock()
	if a.updater.cleanup.NextRetry != 0 || !a.updater.cleanup.Pending {
		t.Fatal("permanent failure lost actionable status")
	}
	a.updater.mu.Unlock()
	ctx2, cancel2 := context.WithCancel(context.Background())
	b := &application{ctx: ctx2}
	b.updater.cleanup.Pending = true
	done := make(chan struct{})
	go func() { b.retryUpdateCleanupAutomatically([]time.Duration{time.Hour}, run); close(done) }()
	cancel2()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("shutdown did not stop retry timer")
	}
	if calls.Load() != 3 {
		t.Fatal("shutdown retried cleanup")
	}
}

func TestUpdateCleanupProtectsCurrentAndRollbackPaths(t *testing.T) {
	for _, name := range []string{"candidate", "previous"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			c := retentionTestStage(t, t.TempDir(), dir, "1.17.60", "1.17.61")
			path := filepath.Join(dir, ".network-toolkit-swap-"+c.plan.Nonce+"-"+name+".exe")
			data := updateTestPE("1.17.61")
			if name == "previous" {
				data = c.previous
			}
			namingTestWrite(t, path, data)
			if cleanupCompletedUpdate(c, path) == nil {
				t.Fatal("protected file accepted for cleanup")
			}
			if updateHash(namingTestBytes(t, path)) != updateHash(data) {
				t.Fatal("protected file changed")
			}
		})
	}
}
