//go:build windows

package main

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Run Windows' actual parent-process wait on the two possible inherited
// choices. The replacement must not choose its renderer until the old
// process exits; once it does, the shared choice wins.
func TestInterfaceRestartWaitingChildUsesChosenRenderer(t *testing.T) {
	for _, tc := range []struct{ desired, forced string }{{"classic", "native"}, {"native", "webview2"}} {
		t.Run(tc.desired, func(t *testing.T) {
			data, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			settings := filepath.Join(data, "Network_Toolkit.settings.json")
			if err := os.WriteFile(settings, []byte(`{"interfaceMode":"`+tc.desired+`"}`), 0600); err != nil {
				t.Fatal(err)
			}
			dir, err := os.MkdirTemp(data, adminReopenPrefix)
			if err != nil {
				t.Fatal(err)
			}
			old := exec.Command("powershell.exe", "-NoProfile", "-Command", "[Console]::In.ReadLine() | Out-Null")
			pipe, err := old.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := old.Start(); err != nil {
				t.Fatal(err)
			}
			oldExited := make(chan struct{})
			go func() { _ = old.Wait(); close(oldExited) }()
			defer func() { _ = old.Process.Kill(); <-oldExited }()
			exe, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			marker := filepath.Join(data, "opened")
			child := exec.Command(exe, "-test.run=^TestInterfaceRestartChildFixture$")
			child.Env = append(os.Environ(),
				"NETWORK_TOOLKIT_WINDOW="+tc.forced, "NTK_TEST_INTERFACE_DIR="+dir,
				"NTK_TEST_INTERFACE_PARENT="+strconv.Itoa(old.Process.Pid), "NTK_TEST_INTERFACE_RESULT="+marker,
				"NTK_TEST_INTERFACE_SETTINGS="+settings)
			if err := child.Start(); err != nil {
				t.Fatal(err)
			}
			childExited := make(chan error, 1)
			go func() { childExited <- child.Wait() }()
			defer child.Process.Kill()
			deadline := time.Now().Add(15 * time.Second)
			for {
				if b, _ := os.ReadFile(filepath.Join(dir, "ready")); string(b) == "ready" {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("replacement did not reach the Windows parent wait")
				}
				time.Sleep(20 * time.Millisecond)
			}
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Fatal("replacement opened before the old process exited")
			}
			if _, err := io.WriteString(pipe, "close\n"); err != nil {
				t.Fatal(err)
			}
			_ = pipe.Close()
			select {
			case err := <-childExited:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(20 * time.Second):
				t.Fatal("replacement did not open after the old process exited")
			}
			if b, err := os.ReadFile(marker); err != nil || strings.TrimSpace(string(b)) != tc.desired {
				t.Fatalf("replacement chose %q, want %q (%v)", b, tc.desired, err)
			}
		})
	}
}

func TestInterfaceRestartChildFixture(t *testing.T) {
	dir := os.Getenv("NTK_TEST_INTERFACE_DIR")
	if dir == "" {
		t.Skip("Windows replacement-process fixture")
	}
	args, err := prepareAdminReopen([]string{os.Args[0], adminReopenFlag, os.Getenv("NTK_TEST_INTERFACE_PARENT"), dir, interfaceReopenArg}, waitAdminParent)
	if err != nil {
		t.Fatal(err)
	}
	if args := interfaceReopenArgs(args); len(args) != 1 {
		t.Fatalf("private reopen flag was not removed: %v", args)
	}
	a := &application{dataPath: os.Getenv("NTK_TEST_INTERFACE_SETTINGS")}
	mode := "classic"
	if a.nativeInterfaceChosen() {
		mode = "native"
	}
	if err := os.WriteFile(os.Getenv("NTK_TEST_INTERFACE_RESULT"), []byte(mode), 0600); err != nil {
		t.Fatal(err)
	}
}
