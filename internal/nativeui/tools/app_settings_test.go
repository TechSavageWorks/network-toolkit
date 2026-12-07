package tools

import (
	"os"
	"strings"
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/engine"
	"networktoolkit/internal/nativeui/nativeuitest"
)

func TestMain(m *testing.M) {
	// The update scheduler's timers would outlive each test's window.
	autoUpdates = false
	os.Exit(m.Run())
}

func settingsRoutes() map[string]any {
	r := overviewRoutes()
	r["/api/storage"] = map[string]any{"rootDir": `C:\Tools\Network Toolkit\Data`, "workspaceDir": `C:\Tools\Network Toolkit\Data`, "defaultDir": `C:\Users\example\AppData\Local\Network Toolkit`}
	r["/api/vendors/status"] = map[string]any{"source": "IEEE MA-L", "sourceDate": "2026-11-01", "entries": 38412, "bundled": true}
	r["/api/updates/status"] = map[string]any{"currentVersion": "1.21.110", "supported": true, "channel": "stable", "hasUpdate": true,
		"executable": map[string]any{"currentPath": `C:\Tools\Network Toolkit\Network_Toolkit.exe`},
		"latest":     map[string]any{"version": "1.21.111", "notes": "## What's new\n- Pages open faster.\n- **Clearer** update steps.\n## Additional details\n- Engine timing fixes."}}
	return r
}

func TestAppSettingsDialog(t *testing.T) {
	cases := []struct {
		name, section string
		words         []string
	}{
		{"settings-general", "general", []string{"Search settings", "Interface size", "Automatic", "Default report label", "App data location", "Current data folder",
			`C:\Tools\Network Toolkit\Data`, "Apply for next launch", "Delete data and close", "Vendor database", "Bundled database", "38,412", "Update database"}},
		{"settings-appearance", "appearance", []string{"Choose a neutral dark or light interface.", "App accent color", "Default", "Timestamps", "Clock format", "Preview:"}},
		{"settings-updates", "updates", []string{"Automatic update checks", "Beta updates (opt in)", "Installed version: 1.21.110", "Check for updates",
			"Latest release: 1.21.111 (Stable)", "What's new", "Pages open faster.", "Clearer update steps.", "Additional details", "Download update",
			"Import a downloaded update instead"}},
		{"settings-transfers", "transfers", []string{"Protocol-specific transfer preferences", "Open SFTP preferences", "Open TFTP preferences"}},
		{"settings-confirmations", "confirmations", []string{"Stop the app", "Quit app"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			nativeuitest.LoadIcons(t)
			h := newSVGHarness(t, fakeEngine(t, settingsRoutes()))
			e := envOf(h.shell)
			h.shell.Show("overview")
			h.pump(func() bool { h.painted(); return lastCtx != nil && e.app.State.Loaded() && e.app.Jobs.Online() })
			e.openAppSettings(c.section)
			defer func() {
				if openSettings != nil {
					openSettings.dlg.Close()
				}
				delete(updaters, e)
			}()
			var missing []string
			defer func() {
				if t.Failed() {
					t.Logf("missing %q", missing)
				}
			}()
			h.pump(func() bool {
				p := h.painted()
				missing = nil
				for _, w := range c.words {
					if !strings.Contains(p, w) {
						missing = append(missing, w)
					}
				}
				return len(missing) == 0
			})
			nativeuitest.Render(t, h.ui, ui.Size{W: 1280, H: 800}, c.name)
		})
	}
}

func TestSettingsSearchFiltersSections(t *testing.T) {
	h := newHarness(t, fakeEngine(t, settingsRoutes()))
	e := envOf(h.shell)
	h.shell.Show("overview")
	h.pump(func() bool { h.painted(); return lastCtx != nil })
	e.openAppSettings("")
	defer openSettings.dlg.Close()
	openSettings.search.SetValue("vendor")
	openSettings.filter()
	for key, sec := range openSettings.sections {
		if want := key != "general"; sec.Hidden != want {
			t.Errorf("section %s hidden=%v", key, sec.Hidden)
		}
	}
}

func TestReleaseNotesParse(t *testing.T) {
	h, full := parseReleaseNotes("# Network Toolkit 1.2.3\n## What's new\n- One.\n- Two `code`.\n## Additional details\n- Tech.", "1.2.3")
	if strings.Join(h, "|") != "One.|Two code." || full != "• Tech." {
		t.Fatalf("%q %q", h, full)
	}
	h, full = parseReleaseNotes("- a\n- b\n- c\n- d\n- e\n\nMore text.", "1")
	if len(h) != 4 || full != "• e\nMore text." {
		t.Fatalf("%q %q", h, full)
	}
}

func TestCommandPaletteAndHelp(t *testing.T) {
	nativeuitest.LoadIcons(t)
	h := newSVGHarness(t, fakeEngine(t, settingsRoutes()))
	e := envOf(h.shell)
	h.shell.Show("overview")
	h.pump(func() bool { h.painted(); return lastCtx != nil })
	h.shell.OnSearch()
	h.pump(func() bool { return strings.Contains(h.painted(), "Arrow keys to choose") })
	openPalette.input.SetValue("trace")
	e.renderPalette()
	h.pump(func() bool {
		p := h.painted()
		return strings.Contains(p, "Trace route") && strings.Contains(p, "Diagnose")
	})
	nativeuitest.Render(t, h.ui, ui.Size{W: 1280, H: 800}, "palette-search")
	ran := ""
	openPalette.items[0].Run = func() { ran = "yes" }
	e.runCommand(openPalette.items[0])
	if ran != "yes" || openPalette != nil {
		t.Fatalf("command did not run or palette stayed open")
	}
	h.shell.OnHelp()
	h.pump(func() bool { return strings.Contains(h.painted(), "Open this help sheet") })
	nativeuitest.Render(t, h.ui, ui.Size{W: 1280, H: 800}, "palette-help")
	openPalette.dlg.Close()
}

// TestSharedAccentNativeWindow is driven by TestSharedDataBrowser in two
// fresh processes. It exercises the production Settings control and store.
func TestSharedAccentNativeWindow(t *testing.T) {
	phase := os.Getenv("NTK_ACCENT_PHASE")
	if phase == "" {
		t.Skip("requires the isolated shared-data browser fixture")
	}
	client := engine.New(os.Getenv("NTK_ACCENT_URL"), os.Getenv("NTK_ACCENT_TOKEN"))
	h := newHarness(t, client)
	e := envOf(h.shell)
	h.shell.Show("overview")
	h.pump(func() bool {
		h.painted()
		return lastCtx != nil && e.app.State.Loaded()
	})
	e.openAppSettings("appearance")
	defer openSettings.dlg.Close()
	switch phase {
	case "choose":
		if accentControls.hex.Value != "#6eabff" {
			t.Fatalf("unexpected starting accent %q", accentControls.hex.Value)
		}
		var swatch *ui.Box
		ui.Walk(openSettings.sections["appearance"], func(w ui.Widget) bool {
			if choice, ok := w.(*ui.Box); ok && choice.Label == "Use accent #82b6ff" {
				swatch = choice
			}
			return true
		})
		if swatch == nil || swatch.OnClick == nil {
			t.Fatal("the Native accent swatch is missing")
		}
		swatch.OnClick()
		if accentControls.hex.Value != "#82b6ff" {
			t.Fatalf("Native accent field after selection: %q", accentControls.hex.Value)
		}
		saved := false
		e.app.State.Flush(func(err error) {
			if err != nil {
				t.Fatalf("saving Native preference: %v", err)
			}
			saved = true
		})
		h.pump(func() bool { return saved })
	case "reopen":
		if accentControls.hex.Value != "#398c6d" {
			t.Fatalf("reopened Native field shows %q; expected Classic's accent", accentControls.hex.Value)
		}
	default:
		t.Fatalf("unknown fixture phase %q", phase)
	}
}

func TestNativeInterfaceSwitchConfirmsBeforeRequestingRestart(t *testing.T) {
	h := newSVGHarness(t, fakeEngine(t, settingsRoutes()))
	e := envOf(h.shell)
	h.shell.Show("subnet")
	h.pump(func() bool { h.painted(); return lastCtx != nil && e.app.State.Loaded() })
	var requested []string
	var closeRequested []bool
	h.shell.OnInterfaceRestart = func(mode string, closeActivities bool) {
		requested = append(requested, mode)
		closeRequested = append(closeRequested, closeActivities)
	}
	e.openAppSettings("general")
	t.Cleanup(func() {
		if openSettings != nil {
			openSettings.dlg.Close()
		}
	})
	var field *ui.Select
	ui.Walk(openSettings.sections["general"], func(w ui.Widget) bool {
		if selectBox, ok := w.(*ui.Select); ok && len(selectBox.Options) == 2 && selectBox.Options[0].Value == "native" {
			field = selectBox
			return false
		}
		return true
	})
	if field == nil || field.Disabled {
		t.Fatal("Native interface selector unavailable")
	}
	dialog := func() *ui.Dialog {
		t.Helper()
		all := h.ui.Overlays()
		d, ok := all[len(all)-1].Widget.(*ui.Dialog)
		if !ok || d.Title != "Switch to Classic?" {
			t.Fatal("no switch confirmation appeared")
		}
		return d
	}
	e.app.State.Set("utilityTab", "mac")
	field.Value = "classic"
	field.OnChange("classic")
	dialog().Foot[0].(*ui.Button).OnClick()
	if len(requested) != 0 || field.Value != "native" {
		t.Fatal("Cancel changed the interface or launched the app")
	}
	if h.shell.Active != "subnet" || e.app.State.String("activePage", "") != "subnet" || e.app.State.String("utilityTab", "") != "mac" {
		t.Fatal("Cancel changed the current tool, its saved route, or its subview")
	}
	field.OnChange("classic")
	d := dialog()
	var checkbox *ui.Checkbox
	ui.Walk(d, func(w ui.Widget) bool {
		if c, ok := w.(*ui.Checkbox); ok && strings.Contains(c.Text, "Close connections") {
			checkbox = c
			return false
		}
		return true
	})
	if checkbox == nil || checkbox.Checked {
		t.Fatal("closing activities must be unchecked for each restart")
	}
	checkbox.Checked = true
	d.Foot[1].(*ui.Button).OnClick()
	h.pump(func() bool { return len(requested) == 1 })
	if requested[0] != "classic" || len(closeRequested) != 1 || !closeRequested[0] {
		t.Fatalf("restart chose %q and close options %v", requested[0], closeRequested)
	}
}

func TestNativeFooterInterfaceSwitchUsesSharedConfirmation(t *testing.T) {
	h := newHarness(t, fakeEngine(t, settingsRoutes()))
	h.shell.Show("overview")
	e := envOf(h.shell)
	h.pump(func() bool { h.painted(); return lastCtx != nil && e.app.State.Loaded() })
	var requested []string
	h.shell.OnInterfaceRestart = func(mode string, closeActivities bool) {
		if closeActivities {
			t.Error("footer restart opted in without checking the box")
		}
		requested = append(requested, mode)
	}
	var button *ui.IconButton
	h.painted()
	ui.Walk(h.shell, func(w ui.Widget) bool {
		if b, ok := w.(*ui.IconButton); ok && b.Label == "Switch to Classic interface" {
			button = b
			return false
		}
		return true
	})
	if button == nil || button.Hidden || button.Bounds.W == 0 {
		t.Fatal("sidebar switch not visible")
	}
	activate := func() {
		p := ui.Point{X: button.Bounds.X + button.Bounds.W/2, Y: button.Bounds.Y + button.Bounds.H/2}
		h.ui.Dispatch(&ui.Event{Kind: ui.MouseDown, Button: ui.ButtonLeft, Pos: p})
		h.ui.Dispatch(&ui.Event{Kind: ui.MouseUp, Button: ui.ButtonLeft, Pos: p})
	}
	confirmation := func() *ui.Dialog {
		t.Helper()
		for _, ov := range h.ui.Overlays() {
			if d, ok := ov.Widget.(*ui.Dialog); ok && d.Title == "Switch to Classic?" {
				return d
			}
		}
		t.Fatal("sidebar did not open the restart confirmation")
		return nil
	}
	activate()
	confirmation().Foot[0].(*ui.Button).OnClick()
	if len(requested) != 0 || openSettings != nil && openSettings.e == e {
		t.Fatal("cancel changed mode or opened Settings")
	}
	h.painted()
	activate()
	confirmation().Foot[1].(*ui.Button).OnClick()
	h.pump(func() bool { return len(requested) == 1 })
	if requested[0] != "classic" {
		t.Fatalf("unexpected restart mode: %v", requested)
	}
}
