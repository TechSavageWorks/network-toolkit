package tools

import (
	"strings"
	"testing"

	ui "networktoolkit/internal/nativeui"
)

func runToolCommand(h *harness, name string) {
	h.t.Helper()
	for _, cmd := range envOf(h.shell).paletteCatalog() {
		if cmd.Label == name {
			cmd.Run()
			return
		}
	}
	h.t.Fatalf("command %q is missing", name)
}

func clickHostsTab(h *harness) {
	h.t.Helper()
	var tab *xbtn
	ui.Walk(h.shell, func(w ui.Widget) bool {
		if b, ok := w.(*xbtn); ok && b.Text == "Hosts file" {
			tab = b
		}
		return true
	})
	if tab == nil {
		h.t.Fatal("Local network Hosts file tab is missing")
	}
	tab.OnClick()
	h.pump(func() bool { return strings.Contains(h.painted(), "Review and save") })
}

func TestMainToolNavigation(t *testing.T) {
	resetHosts()
	h := newHarness(t, fakeEngine(t, hostsRoutes()))
	e := envOf(h.shell)
	h.shell.Show("local")
	h.pump(func() bool { h.painted(); return e.app.State.Loaded() })
	clickHostsTab(h)
	for _, item := range []struct{ command, page string }{
		{"DNS lookup", "dns"}, {"Test a target", "dns"},
		{"TLS certificate", "tls"}, {"Test a website", "tls"},
		{"Hosts file", "hosts"},
	} {
		h.shell.Show("overview")
		runToolCommand(h, item.command)
		if h.shell.Active != item.page {
			t.Fatalf("%q opened %q, want %q", item.command, h.shell.Active, item.page)
		}
	}
	for _, item := range []struct{ command, protocol string }{
		{"FTP / FTPS", "ftp"}, {"TFTP", "tftp"}, {"SFTP", "sftp"},
	} {
		runToolCommand(h, item.command)
		if got := e.app.State.String("fileTransferProtocol", ""); got != item.protocol {
			t.Fatalf("%q selected %q, want %q", item.command, got, item.protocol)
		}
	}
}

func searchClockFormat(h *harness, e *env) {
	e.openAppSettings("general")
	openSettings.search.SetValue("24-hour (15:30)")
	openSettings.filter()
	for key, section := range openSettings.sections {
		if section.Hidden != (key != "appearance") {
			h.t.Fatalf("search for 24-hour clock: section %s hidden=%v", key, section.Hidden)
		}
	}
}

func TestSettingsCategoryAfterSearchingChoices(t *testing.T) {
	h := newHarness(t, fakeEngine(t, settingsRoutes()))
	h.shell.Show("overview")
	h.painted()
	searchClockFormat(h, envOf(h.shell))
	defer openSettings.dlg.Close()
	openSettings.selectSection("appearance")
	if openSettings.sections["appearance"].StyleFn != nil || openSettings.search.Value != "" {
		t.Fatal("selecting a settings category retained search styling or text")
	}
}

func TestGroupedNavigationUsesCurrentWindow(t *testing.T) {
	first := newHarness(t, fakeEngine(t, overviewRoutes()))
	second := newHarness(t, fakeEngine(t, overviewRoutes()))
	for _, h := range []*harness{first, second} {
		h.shell.Show("overview")
		h.pump(func() bool { h.painted(); return envOf(h.shell).app.State.Loaded() })
	}
	envOf(first.shell).app.State.Set("targetTest", "dns")
	envOf(second.shell).app.State.Set("targetTest", "trace")
	for _, item := range []struct {
		window *harness
		page   string
	}{{first, "dns"}, {second, "trace"}} {
		item.window.shell.OpenNavigation("ping")
		if got := item.window.shell.Active; got != item.page {
			t.Fatalf("group opened %q, want current window's %q", got, item.page)
		}
	}
}

func TestSettingsClockSearchAtSupportedWindowSizes(t *testing.T) {
	for _, size := range []ui.Size{{W: 960, H: 600}, {W: 1920, H: 1080}} {
		h := newHarness(t, fakeEngine(t, settingsRoutes()))
		h.ui.Resize(size)
		h.shell.Show("overview")
		h.painted()
		searchClockFormat(h, envOf(h.shell))
		h.ui.Layout()
		field := openSettings.search.Bounds
		openSettings.dlg.Close()
		if field.W <= 0 || field.H <= 0 || field.X < 0 || field.Y < 0 ||
			field.X+field.W > size.W || field.Y+field.H > size.H {
			t.Fatalf("settings search bounds %+v at %+v", field, size)
		}
	}
}

// Open SFTP preferences from outside an FTP workspace, where the generic
// File Transfer navigation would normally reopen the remembered FTP protocol.
func openSFTPFromSettings(h *harness, e *env) {
	e.navigate("ftp")
	h.shell.Show("overview")
	h.painted()
	e.openAppSettings("transfers")
	var click func()
	ui.Walk(openSettings.sections["transfers"], func(w ui.Widget) bool {
		switch b := w.(type) {
		case *xbtn:
			if b.Text == "Open SFTP preferences" {
				click = b.OnClick
			}
		case *ui.Button:
			if b.Text == "Open SFTP preferences" {
				click = b.OnClick
			}
		}
		return true
	})
	if click == nil {
		h.t.Fatal("Open SFTP preferences button is missing")
	}
	click()
	if h.shell.Active != "sftp" || e.app.State.String("fileTransferProtocol", "") != "sftp" {
		h.t.Fatal("Open SFTP preferences did not replace the previous FTP protocol")
	}
}

func useReportedSubnet(h *harness, e *env) {
	button := findButton(h, "Use local subnet")
	if button == nil {
		h.t.Fatal("Use local subnet button is missing")
	}
	h.pump(func() bool { h.ui.Layout(); return !button.Disabled })
	button.OnClick()
	if got := e.app.State.String("subnetInput", ""); got != "192.0.2.25/24" {
		h.t.Fatalf("Use local subnet selected %q", got)
	}
}

func TestUseLocalSubnetAfterAdapterLoad(t *testing.T) {
	h := newHarness(t, fakeEngine(t, overviewRoutes()))
	h.shell.Show("subnet")
	useReportedSubnet(h, envOf(h.shell))
}

func TestHelpShortcutFocusesClose(t *testing.T) {
	h := newHarness(t, fakeEngine(t, settingsRoutes()))
	h.shell.Show("overview")
	h.painted()
	h.ui.Shortcut = func(x *ui.Ctx, event *ui.Event) bool {
		if event.Key != ui.KeyF1 {
			return false
		}
		h.shell.OnHelp()
		return true
	}
	h.ui.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyF1})
	if openPalette == nil {
		t.Fatal("F1 did not open Help")
	}
	defer openPalette.dlg.Close()
	close := findButton(h, "Close")
	if close == nil || !h.ui.Ctx.FocusVisible(close) {
		t.Fatal("keyboard Help did not visibly focus its Close button")
	}
}

func checkCaptureStartRow(h *harness, e *env) {
	for _, size := range []ui.Size{{W: 960, H: 600}, {W: 1920, H: 1080}, {W: 1280, H: 800}} {
		h.ui.Resize(size)
		var start *ui.Button
		var duration *ui.TextField
		ui.Walk(h.shell, func(w ui.Widget) bool {
			switch v := w.(type) {
			case *ui.Button:
				if v.Text == "Start capture" && v.Height == 36 {
					start = v
				}
			case *ui.TextField:
				if v.Label == "Stop after (seconds)" {
					duration = v
				}
			}
			return true
		})
		if start == nil || duration == nil || start.Bounds.H == 0 || duration.Bounds.H == 0 {
			h.t.Fatalf("capture start controls missing at %+v", size)
		}
		if start.Bounds.Bottom() != duration.Bounds.Bottom() {
			h.t.Fatalf("capture start and duration are misaligned at %+v: %v and %v", size, start.Bounds, duration.Bounds)
		}
	}
}
