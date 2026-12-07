//go:build windows

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"
)

func (h *nativeEditorFixture) editorFileCueInput(view, source, label string) error {
	state, err := h.command(view, nativeEditorCommand{Action: "cue-plan", Destination: source})
	if err != nil {
		return err
	}
	var plan map[string]any
	if err := json.Unmarshal(state.Diagnostic, &plan); err != nil {
		return err
	}
	pid, executable, err := h.identity(view)
	if err != nil {
		return err
	}
	// The driver's HWND lookup is PID/executable/class scoped. Pass zero here
	// and have it resolve that one known Classic host itself.
	plan["hwnd"] = 0
	out := filepath.Join(h.output, label)
	if err := os.MkdirAll(out, 0700); err != nil {
		return err
	}
	file := filepath.Join(out, "plan.json")
	raw, _ := json.Marshal(plan)
	if err := os.WriteFile(file, raw, 0600); err != nil {
		return err
	}
	cmd := exec.CommandContext(h.ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-File", filepath.Join(h.root, "scripts", "native-editor-file-cue.ps1"), "-OwnerProcessID", strconv.Itoa(pid), "-ExecutablePath", executable, "-PlanFile", file, "-Evidence", out, "-WindowClass", "NetworkToolkit.WebView2.Window")
	done := make(chan error, 1)
	go func() {
		log, err := cmd.CombinedOutput()
		if err != nil {
			err = fmt.Errorf("Classic held Editor gesture: %w: %s", err, log)
		}
		done <- err
	}()
	observed := map[string]bool{}
	for {
		select {
		case err := <-done:
			if err != nil {
				return err
			}
			if len(observed) != 7 {
				return fmt.Errorf("Classic observed %d gesture phases", len(observed))
			}
			return nil
		case <-h.ctx.Done():
			return h.ctx.Err()
		case <-time.After(40 * time.Millisecond):
		}
		if raw, err := os.ReadFile(filepath.Join(out, "phase")); err == nil {
			phase := string(raw)
			if phase != "" && !observed[phase] {
				if _, err := h.command(view, nativeEditorCommand{Action: "verify-cue-phase", Destination: phase}); err != nil {
					return err
				}
				observed[phase] = true
				if err := os.WriteFile(filepath.Join(out, phase+".observed"), []byte("observed"), 0600); err != nil {
					return err
				}
			}
		}
	}
}
