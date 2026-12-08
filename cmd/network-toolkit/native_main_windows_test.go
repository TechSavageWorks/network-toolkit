//go:build windows

package main

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"networktoolkit/internal/desktop"
)

// TestClassicMainWindow starts the actual app with a saved Classic choice.
func TestClassicMainWindow(t *testing.T) {
	if os.Getenv("NETWORK_TOOLKIT_NATIVE_MAIN_TEST") != "1" {
		t.Skip("set NETWORK_TOOLKIT_NATIVE_MAIN_TEST=1 to start the Windows app")
	}
	// Same installed-runtime probe as the app. Server images with no
	// usable Runtime should open Classic in an isolated Edge app window.
	if !desktop.WebViewRuntimeAvailable() {
		t.Log("WebView2 Runtime unavailable; checking the saved Classic browser launch")
		testWindowsBrowserWindow(t, "", "classic")
		return
	}
	t.Log("WebView2 Runtime available; checking the saved embedded Classic launch")
	t.Run("saved Classic", func(t *testing.T) {
		startWindowsInterface(t, "Network Toolkit", "", "classic", false)
	})
	t.Run("explicit WebView2 control", func(t *testing.T) {
		startWindowsInterface(t, "Network Toolkit", "webview2", "", false)
	})
}

// TestNativeMainWindow verifies the Native default and launch override.
func TestNativeMainWindow(t *testing.T) {
	t.Run("default", func(t *testing.T) {
		startWindowsInterface(t, "Network Toolkit", "", "", true)
	})
	t.Run("override", func(t *testing.T) {
		startWindowsInterface(t, "Network Toolkit", "native", "classic", true)
	})
}

func TestNativeMainWindowKeepsSavedChoice(t *testing.T) {
	startWindowsInterface(t, "Network Toolkit", "", "native", true)
}

// TestNativeStandaloneEditorWindow starts the standalone Text Editor
// (--editor-standalone) the same way: its window is the native editor.
func TestNativeStandaloneEditorWindow(t *testing.T) {
	startNativeWindow(t, "Network Toolkit Text Editor", "--editor-standalone")
}

// TestNativeStandaloneTerminal starts the standalone Terminal (`--terminal`)
// the same way: its window must be the native interface too.
func TestNativeStandaloneTerminal(t *testing.T) {
	startNativeWindow(t, "Network Toolkit Terminal", "--terminal")
}

// TestNativeMainWindowCloses closes the native main window as the user does
// (WM_CLOSE, the title bar's X): the app must end. Until the window told the
// engine (/api/shutdown) it reopened at once instead.
func TestNativeMainWindowCloses(t *testing.T) {
	w := startWindowsInterface(t, "Network Toolkit", "native", "", true)
	w.closeAndWait(t)
}

// TestNativeStandaloneEditorCloses does the same with a file open: the
// engine kept the closed window's documents as recovered documents and
// opened the window again (owner report: the X "just flashes the screen and
// causes it to reposition").
func TestNativeStandaloneEditorCloses(t *testing.T) {
	file := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(file, []byte("synthetic notes\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	w := startNativeWindow(t, "Network Toolkit Text Editor", "--editor-standalone", "--open-file", file)
	w.closeAndWait(t)
}

type nativeWindowRun struct {
	hwnd   uintptr
	pid    int
	exited chan struct{}
	log    func() string
}

func (w nativeWindowRun) closeAndWait(t *testing.T) {
	t.Helper()
	user32 := syscall.NewLazyDLL("user32.dll")
	user32.NewProc("PostMessageW").Call(w.hwnd, 0x0010, 0, 0) // WM_CLOSE
	select {
	case <-w.exited:
	case <-time.After(45 * time.Second):
		t.Fatalf("the app was still running 45 s after its window was closed\n%s", w.log())
	}
}

func startNativeWindow(t *testing.T, want string, args ...string) nativeWindowRun {
	t.Helper()
	return startWindowsInterface(t, want, "", "", true, args...)
}

func startWindowsInterface(t *testing.T, want, override, savedMode string, native bool, args ...string) nativeWindowRun {
	t.Helper()
	if os.Getenv("NETWORK_TOOLKIT_NATIVE_MAIN_TEST") != "1" {
		t.Skip("set NETWORK_TOOLKIT_NATIVE_MAIN_TEST=1 to start the Windows app")
	}
	work := webViewTempDir(t)
	app := filepath.Join(work, "Network_Toolkit.exe")
	if out, err := exec.Command("go", "build", "-mod=vendor", "-o", app, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	dataDir := filepath.Join(work, "data")
	settingsPath := filepath.Join(dataDir, "Network_Toolkit.settings.json")
	if savedMode != "" {
		if err := os.MkdirAll(dataDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(settingsPath, []byte(`{"interfaceMode":"`+savedMode+`"}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(app, append([]string{"--data-dir", dataDir}, args...)...)
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(kv), "NETWORK_TOOLKIT_WINDOW=") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	if override != "" {
		cmd.Env = append(cmd.Env, "NETWORK_TOOLKIT_WINDOW="+override)
	}
	logFile, err := os.Create(filepath.Join(work, "app.log"))
	if err != nil {
		t.Fatal(err)
	}
	defer logFile.Close()
	cmd.Stdout, cmd.Stderr = logFile, logFile
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan struct{})
	go func() { _ = cmd.Wait(); close(exited) }()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		select {
		case <-exited:
		case <-time.After(10 * time.Second):
			t.Errorf("the app did not end after it was killed")
		}
	})
	appLog := func() string { data, _ := os.ReadFile(filepath.Join(work, "app.log")); return string(data) }

	user32 := syscall.NewLazyDLL("user32.dll")
	findWindow := user32.NewProc("FindWindowW")
	findChild := user32.NewProc("FindWindowExW")
	threadProcess := user32.NewProc("GetWindowThreadProcessId")
	visible := user32.NewProc("IsWindowVisible")
	title, _ := syscall.UTF16PtrFromString(want)
	fatalClass, _ := syscall.UTF16PtrFromString("#32770")
	wantClass := "NetworkToolkit.WebView2.Window"
	if native {
		wantClass = "NetworkToolkitNativeWindow"
	}
	classPtr, _ := syscall.UTF16PtrFromString(wantClass)
	var hwnd uintptr
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-exited:
			t.Fatalf("the app ended before its window opened\n%s", appLog())
		default:
		}
		nextOwned := func(class, caption *uint16) uintptr {
			h, _, _ := findWindow.Call(uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(caption)))
			for h != 0 {
				var pid uint32
				threadProcess.Call(h, uintptr(unsafe.Pointer(&pid)))
				if int(pid) == cmd.Process.Pid {
					return h
				}
				h, _, _ = findChild.Call(0, h, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(caption)))
			}
			return 0
		}
		if fatal := nextOwned(fatalClass, title); fatal != 0 {
			t.Fatalf("app reported an early native launch error: %s\n%s", startupWindowDetails(cmd.Process.Pid), appLog())
		}
		if h := nextOwned(classPtr, nil); h != 0 {
			if v, _, _ := visible.Call(h); v != 0 {
				hwnd = h
				break
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
	if hwnd == 0 {
		t.Fatalf("no visible %q window of the app's process within 60 s: %s\n%s", want, startupWindowDetails(cmd.Process.Pid), appLog())
	}
	var class [128]uint16
	user32.NewProc("GetClassNameW").Call(hwnd, uintptr(unsafe.Pointer(&class[0])), uintptr(len(class)))
	if got := syscall.UTF16ToString(class[:]); got != wantClass {
		t.Fatalf("window class = %q, want %q\n%s", got, wantClass, appLog())
	}
	var caption [128]uint16
	user32.NewProc("GetWindowTextW").Call(hwnd, uintptr(unsafe.Pointer(&caption[0])), uintptr(len(caption)))
	if got := syscall.UTF16ToString(caption[:]); got != want {
		t.Fatalf("visible app caption = %q, want %q: %s", got, want, startupWindowDetails(cmd.Process.Pid))
	}
	childClass := user32.NewProc("GetClassNameW")
	hasChromiumChild := false
	inspectChild := syscall.NewCallback(func(child, _ uintptr) uintptr {
		var name [128]uint16
		childClass.Call(child, uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)))
		switch syscall.UTF16ToString(name[:]) {
		case "Chrome_WidgetWin_0", "Chrome_RenderWidgetHostHWND":
			hasChromiumChild = true
			return 0
		}
		return 1
	})
	deadline = time.Now().Add(30 * time.Second)
	for {
		hasChromiumChild = false
		user32.NewProc("EnumChildWindows").Call(hwnd, inspectChild, 0)
		hydrated := strings.Contains(appLog(), "Classic WebView2 workspace ready")
		if native && !hasChromiumChild || !native && hasChromiumChild && hydrated {
			if !native {
				addr := regexp.MustCompile(`(?m)^http://(127\.0\.0\.1:[0-9]+)/\r?$`).FindStringSubmatch(appLog())
				if len(addr) != 2 {
					t.Fatalf("hydrated Classic did not report the isolated loopback listener\n%s", appLog())
				}
				conn, err := net.DialTimeout("tcp", addr[1], 2*time.Second)
				if err != nil {
					t.Fatalf("hydrated Classic lost its loopback listener: %v", err)
				}
				_ = conn.Close()
				t.Log("Visible titled Classic host, live Chromium descendant, completed document startup probe and responsive loopback listener")
			}
			break
		}
		if native || time.Now().After(deadline) {
			t.Fatalf("window class %q: Chromium descendant=%v, Classic document hydrated=%v\n%s", wantClass, hasChromiumChild, hydrated, appLog())
		}
		select {
		case <-exited:
			t.Fatalf("the app ended before WebView2 initialized\n%s", appLog())
		case <-time.After(100 * time.Millisecond):
		}
	}
	select {
	case <-exited:
		t.Fatalf("the app ended after its window opened\n%s", appLog())
	case <-time.After(5 * time.Second):
	}
	settings, err := readRootSettings(settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	value, present := settings.state("interfaceMode")["interfaceMode"]
	if present != (savedMode != "") || (present && value != savedMode) {
		t.Fatalf("launch changed saved choice to %v (present=%v); want %q", value, present, savedMode)
	}
	t.Logf("%s started as %q; saved preference %q left intact", want, wantClass, savedMode)
	return nativeWindowRun{hwnd: hwnd, pid: cmd.Process.Pid, exited: exited, log: appLog}
}

// webViewTempDir is t.TempDir for a run that starts WebView2. The app's
// msedgewebview2.exe processes are not its children and can keep the profile
// files in the data folder open for a few seconds after the app ended, so
// t.TempDir's one RemoveAll fails ("being used by another process", "Access
// is denied") although the app behaved. Removal is retried for 30 s, then
// only logged: a leftover temporary folder is not a launch failure.
func webViewTempDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "ntk-window-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		deadline := time.Now().Add(30 * time.Second)
		for {
			err := os.RemoveAll(dir)
			if err == nil {
				return
			}
			if time.Now().After(deadline) {
				t.Logf("temporary folder left behind (WebView2 still holds it): %v", err)
				return
			}
			time.Sleep(500 * time.Millisecond)
		}
	})
	return dir
}

// Report only the isolated app's windows. If desktop.Run aborts before the
// Classic host shows, its error is on an owned native dialog, not stdout.
func startupWindowDetails(ownerPID int) string {
	dll := syscall.NewLazyDLL("user32.dll")
	procPID := dll.NewProc("GetWindowThreadProcessId")
	visible := dll.NewProc("IsWindowVisible")
	className := dll.NewProc("GetClassNameW")
	windowText := dll.NewProc("GetWindowTextW")
	timedMessage := dll.NewProc("SendMessageTimeoutW")
	var details []string
	readClass := func(hwnd uintptr) string {
		var v [128]uint16
		className.Call(hwnd, uintptr(unsafe.Pointer(&v[0])), uintptr(len(v)))
		return syscall.UTF16ToString(v[:])
	}
	describePopup := syscall.NewCallback(func(child, _ uintptr) uintptr {
		if readClass(child) == "Static" {
			var msg [512]uint16
			var copied uintptr
			timedMessage.Call(child, 0x000D, uintptr(len(msg)), uintptr(unsafe.Pointer(&msg[0])), 2, 200, uintptr(unsafe.Pointer(&copied)))
			if line := syscall.UTF16ToString(msg[:]); line != "" {
				details = append(details, line)
			}
		}
		return 1
	})
	top := syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
		var pid uint32
		procPID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if int(pid) != ownerPID {
			return 1
		}
		var caption [128]uint16
		windowText.Call(hwnd, uintptr(unsafe.Pointer(&caption[0])), uintptr(len(caption)))
		show, _, _ := visible.Call(hwnd)
		class := readClass(hwnd)
		details = append(details, fmt.Sprintf("class=%q title=%q visible=%v", class, syscall.UTF16ToString(caption[:]), show != 0))
		if class == "#32770" {
			dll.NewProc("EnumChildWindows").Call(hwnd, describePopup, 0)
		}
		return 1
	})
	dll.NewProc("EnumWindows").Call(top, 0)
	return strings.Join(details, "; ")
}
