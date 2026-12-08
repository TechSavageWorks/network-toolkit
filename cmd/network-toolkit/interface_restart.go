package main

import (
	"errors"
	"strings"
)

const interfaceReopenArg = "--interface-reopen"

func validInterfaceMode(mode string) bool {
	return mode == "native" || mode == "classic"
}

// stageInterfaceRestart starts a replacement that waits for the current
// process to exit, then saves only the selected shared setting. On any
// failure the current app stays open in its existing interface.
func (a *application) stageInterfaceRestart(mode string, launch func() error) error {
	if !validInterfaceMode(mode) {
		return errors.New("Choose Native or Classic.")
	}
	if a.windowMode != "main" || a.headless {
		return errors.New("Switch interfaces from Network Toolkit's main window.")
	}
	if a.interfaceRestartHasDetachedViews() {
		return errors.New("Close or reattach detached Terminal and Text Editor windows before switching interfaces.")
	}
	if busy := a.workspaceRestartBusy(); len(busy) > 0 {
		return errors.New("Finish or stop these before switching interfaces: " + strings.Join(busy, ", ") + ".")
	}
	if err := launch(); err != nil {
		return err
	}
	if busy := a.workspaceRestartBusy(); len(busy) > 0 || (a.interfaceRestartHasDetachedViews()) {
		adminRestartState.cancel()
		return errors.New("A connection or operation started. Finish it before switching interfaces.")
	}
	a.stateMu.Lock()
	defer a.stateMu.Unlock()
	a.ensureShared()
	if err := a.updateSharedLocked(func(shared map[string]any) error {
		shared["interfaceMode"] = mode
		return nil
	}); err != nil {
		adminRestartState.cancel()
		return errors.New("The interface setting could not be saved. Network Toolkit is still open.")
	}
	return nil
}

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

func (a *application) checkInterfaceRestartHost() error {
	if !adminRestartSupported() {
		return errors.New("Switching interfaces is available on Windows only.")
	}
	if a.windowMode != "main" || a.headless {
		return errors.New("Switch interfaces from Network Toolkit’s main window.")
	}
	return nil
}

func (a *application) startInterfaceRestart(mode string) error {
	if err := a.checkInterfaceRestartHost(); err != nil {
		return err
	}
	return a.stageInterfaceRestart(mode, func() error { return a.startReopen(a.launchInterfaceRestart) })
}
