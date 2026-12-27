package main

import (
	"context"
	"errors"
	"strings"
	"time"
)

// restartCleanupPlan is built under the exclusive local request gate. Only
// these typed groups can be stopped. Everything else remains a hard blocker.
type restartCleanupPlan struct {
	jobs            []context.CancelFunc
	sessions        []string
	fileConnections bool
	blocked         []string
}

func restartCanCancelJob(tool string) bool {
	switch tool {
	case "quick", "troubleshoot", "ping", "trace", "dns", "tcp", "monitor", "identify", "discover", "routes", "arp", "connections", "ipconfig":
		return true
	default:
		return false
	}
}

func (a *application) restartExplorerActive() bool {
	m := &a.explorerTransfers
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.imports) > 0 {
		return true
	}
	for _, j := range m.jobs {
		switch j.state {
		case "preparing", "claimed", "dragging":
			return true
		}
	}
	return false
}

func (a *application) planRestartCleanup(install bool) restartCleanupPlan {
	p := restartCleanupPlan{}
	if a.interfaceRestartHasDetachedViews() {
		p.blocked = append(p.blocked, "detached Terminal or Text Editor windows")
	}
	if install && a.windowMode == "main" && a.shared != nil {
		p.blocked = append(p.blocked, standaloneAppsOpen(a.shared.root)...)
	}
	a.mu.RLock()
	unsafeJobs := false
	for _, j := range a.jobs {
		if j.Status != "running" && j.Status != "queued" {
			continue
		}
		if !restartCanCancelJob(j.Tool) || j.cancel == nil {
			unsafeJobs = true
			continue
		}
		p.jobs = append(p.jobs, j.cancel)
	}
	a.mu.RUnlock()
	if unsafeJobs {
		p.blocked = append(p.blocked, "a file transfer or other operation that must finish")
	}
	if a.terminals != nil {
		for _, s := range a.terminals.List() {
			if s.State != "closed" && s.State != "error" && s.State != "disconnected" {
				p.sessions = append(p.sessions, s.ID)
			}
		}
	}
	if a.packetCaptures != nil {
		for _, s := range a.packetCaptures.list() {
			if captureActive(s.State) {
				p.blocked = append(p.blocked, "packet capture (stop it and save any capture you need)")
				break
			}
		}
	}
	if a.transfers != nil {
		a.transfers.mu.Lock()
		if len(a.transfers.servers) > 0 {
			p.blocked = append(p.blocked, "file transfer servers")
		}
		a.transfers.mu.Unlock()
	}
	if a.localTools != nil {
		a.localTools.mu.Lock()
		if a.localTools.busy || a.localTools.wifiBusy {
			p.blocked = append(p.blocked, "local configuration change")
		}
		a.localTools.mu.Unlock()
	}
	a.browserMu.Lock()
	if a.browserConnecting > 0 {
		p.blocked = append(p.blocked, "a remote file connection is still opening")
	}
	p.fileConnections = len(a.browserConnections) > 0
	a.browserMu.Unlock()
	a.activity.mu.Lock()
	transferring := len(a.activity.entries) > 0
	a.activity.mu.Unlock()
	if transferring {
		p.blocked = append(p.blocked, "active remote file operations")
	}
	if a.restartExplorerActive() {
		p.blocked = append(p.blocked, "Windows Explorer file transfers")
	}
	return p
}

// closeActivitiesForRestart is called only after explicit consent and the
// editor's prepare step. The gate excludes other API operations, including
// file streams. Never interrupt clipboard/Explorer, in-flight writes, or
// configuration just to make a restart succeed.
func (a *application) closeActivitiesForRestart(ctx context.Context, install bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	plan := a.planRestartCleanup(install)
	if len(plan.blocked) > 0 {
		return errors.New("Finish or close these before restarting: " + strings.Join(plan.blocked, ", ") + ". No activities were stopped.")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	for _, cancel := range plan.jobs {
		cancel()
	}
	for _, id := range plan.sessions {
		_ = a.terminals.Disconnect(id)
	}
	if plan.fileConnections {
		a.closeBrowserConnections()
	}
	// Cancellation is a request. Do not launch until those jobs actually stop.
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for {
		unfinished := a.workspaceRestartBusy()
		if install {
			unfinished = a.updateBusy()
		}
		if len(unfinished) == 0 && !a.restartExplorerActive() {
			return ctx.Err()
		}
		delay := time.NewTimer(50 * time.Millisecond)
		select {
		case <-delay.C:
		case <-ctx.Done():
			delay.Stop()
			return errors.New("Toolkit is still waiting for work to stop. It did not restart; check the remaining activity and try again.")
		}
	}
}

// interfaceRestartHasDetachedViews reports popped-out Terminal or Text Editor
// windows (or their recovery), which a restart of the main window would leave.
func (a *application) interfaceRestartHasDetachedViews() bool {
	if a.views != nil && a.views.count() > 0 {
		return true
	}
	if a.editorViews == nil {
		return false
	}
	m := a.editorViews
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.recovery) > 0 {
		return true
	}
	for _, view := range m.views {
		if view.info.State != "closed" {
			return true
		}
	}
	for _, doc := range m.documents {
		if doc.orphan || doc.owner != "" {
			return true
		}
	}
	return false
}
