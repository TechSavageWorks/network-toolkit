package main

import (
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Paths come only from verified retention work, never a browser-supplied path.
type updateCleanupFailure struct {
	message string
	files   []string
}

func (e *updateCleanupFailure) Error() string { return e.message }

func cleanupFailure(err error, fallback string) error {
	path := fallback
	var pe *os.PathError
	if errors.As(err, &pe) {
		path = pe.Path
	}
	return &updateCleanupFailure{message: err.Error(), files: []string{path}}
}

type updateCleanupFile struct {
	ID   string `json:"id"`
	Path string `json:"path"`
}

type updateCleanupStatus struct {
	Pending     bool                `json:"pending"`
	Busy        bool                `json:"busy"`
	Message     string              `json:"message"`
	Files       []updateCleanupFile `json:"files,omitempty"`
	NextRetry   int64               `json:"nextRetry,omitempty"`
	AutoRetries int                 `json:"autoRetries"`
}

// Caller holds updater.mu. A retry never invents a deletion list: it reruns
// retention's committed-plan, current-executable and rollback verification.
func (a *application) recordUpdateCleanupLocked(err error) {
	c := &a.updater.cleanup
	c.Busy = false
	if err == nil && c.Pending {
		for _, file := range c.Files {
			if _, checkErr := os.Lstat(file.Path); !os.IsNotExist(checkErr) {
				err = &updateCleanupFailure{message: "A previously preserved update file still needs review", files: []string{file.Path}}
				break
			}
		}
	}
	if err == nil {
		message := ""
		if c.Pending || c.AutoRetries > 0 {
			message = "Update cleanup completed. The current app and rollback copy were kept."
		}
		*c = updateCleanupStatus{Message: message, AutoRetries: c.AutoRetries}
		updateNamingState.Lock()
		if strings.HasPrefix(updateNamingState.status.Warning, "Update cleanup pending: ") {
			updateNamingState.status.Warning = ""
		}
		updateNamingState.Unlock()
		return
	}
	var failure *updateCleanupFailure
	c.Pending = true
	if errors.As(err, &failure) {
		c.Files = nil
		seen := map[string]bool{}
		for _, path := range failure.files {
			if path == "" || seen[path] || !filepath.IsAbs(path) {
				continue
			}
			seen[path] = true
			c.Files = append(c.Files, updateCleanupFile{ID: updateHash([]byte(path)), Path: path})
		}
	}
	c.Message = "Cleanup could not complete: " + err.Error() + ". Files were preserved."
	updateNamingState.Lock()
	updateNamingState.status.Warning = "Update cleanup pending: " + err.Error()
	updateNamingState.Unlock()
}

func (a *application) startUpdateCleanupLocked(run func() error) bool {
	c := &a.updater.cleanup
	if !c.Pending || c.Busy || a.updateFinalizing.Load() || a.updater.installing || a.updater.networkBusy || a.companionsBlockLocked("/api/updates/cleanup-retry") != "" || a.ctx.Err() != nil {
		return false
	}
	c.Busy, c.Message = true, "Retrying update cleanup…"
	go func() {
		err := run()
		a.updater.mu.Lock()
		a.recordUpdateCleanupLocked(err)
		a.updater.mu.Unlock()
	}()
	return true
}

// Four quiet attempts per application start; manual retries do not reset this
// budget. Cancellation stops the timer. Permission failures remain actionable.
func (a *application) retryUpdateCleanupAutomatically(delays []time.Duration, run func() error) {
	for _, delay := range delays {
		a.updater.mu.Lock()
		if !a.updater.cleanup.Pending {
			a.updater.mu.Unlock()
			return
		}
		a.updater.cleanup.NextRetry = time.Now().Add(delay).UnixMilli()
		a.updater.mu.Unlock()
		timer := time.NewTimer(delay)
		select {
		case <-a.ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		a.updater.mu.Lock()
		a.updater.cleanup.NextRetry = 0
		if a.startUpdateCleanupLocked(run) {
			a.updater.cleanup.AutoRetries++
		}
		a.updater.mu.Unlock()
	}
}

func (a *application) handleUpdateCleanupLocked(w http.ResponseWriter, r *http.Request) bool {
	switch r.URL.Path {
	case "/api/updates/cleanup-retry":
		var request struct{}
		if err := decodeBody(w, r, 4096, &request); err != nil {
			jsonError(w, 400, err.Error())
		} else if !a.startUpdateCleanupLocked(a.updateRetentionAfterHealthyStartup) {
			jsonError(w, 409, "Cleanup is unavailable or another update action is running. Refresh status and try again.")
		} else {
			jsonResponse(w, 200, a.updateStatusLocked())
		}
		return true
	case "/api/updates/cleanup-show":
		var request struct {
			ID string `json:"id"`
		}
		if err := decodeBody(w, r, 4096, &request); err != nil {
			jsonError(w, 400, err.Error())
			return true
		}
		path := ""
		for _, file := range a.updater.cleanup.Files {
			if file.ID == request.ID && a.updater.cleanup.Pending {
				path = file.Path
				break
			}
		}
		if path == "" {
			jsonError(w, 409, "This cleanup file is no longer listed. Refresh update status.")
			return true
		}
		if err := showUpdateCleanupFile(path); err != nil {
			jsonError(w, 409, "Could not show the preserved file: "+err.Error())
		} else {
			jsonResponse(w, 200, map[string]bool{"ok": true})
		}
		return true
	}
	return false
}

func showUpdateCleanupFile(path string) error {
	if err := updateNamingCheckDirectory(filepath.Dir(path)); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if storageIsLink(info) {
		return errors.New("The preserved path changed; refresh update status")
	}
	// Direct argument, never a shell command or a caller-provided location.
	cmd := exec.Command("explorer.exe", "/select,"+path)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
