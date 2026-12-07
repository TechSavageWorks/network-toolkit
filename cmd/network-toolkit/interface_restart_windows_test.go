//go:build windows

package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dop251/goja"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/appstate"
	"networktoolkit/internal/nativeui/engine"
)

// Run Windows' actual parent-process wait on the two possible inherited
// choices. The replacement must not choose its renderer until the old
// process exits; once it does, the shared choice wins.
func TestInterfaceRestartWaitingChildUsesChosenRenderer(t *testing.T) {
	for _, tc := range []struct {
		desired, previous, forced, page, detail string
	}{
		{"classic", "native", "native", "capture", "wifi"},
		{"native", "classic", "webview2", "subnet", "wifi"},
	} {
		t.Run(tc.desired, func(t *testing.T) {
			data, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			settings := filepath.Join(data, "Network_Toolkit.settings.json")
			original, err := json.Marshal(map[string]string{"interfaceMode": tc.previous, "activePage": tc.page, "localTab": tc.detail, "utilityTab": "mac"})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(settings, original, 0600); err != nil {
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
			child := exec.Command(exe, "-test.run=^TestInterfaceRestartChildFixture$", "-test.v")
			child.Stdout, child.Stderr = os.Stdout, os.Stderr
			child.Env = append(os.Environ(),
				"NETWORK_TOOLKIT_WINDOW="+tc.forced, "NTK_TEST_INTERFACE_DIR="+dir,
				"NTK_TEST_INTERFACE_PARENT="+strconv.Itoa(old.Process.Pid), "NTK_TEST_INTERFACE_RESULT="+marker,
				"NTK_TEST_INTERFACE_SETTINGS="+settings)
			a := newApplication(context.Background(), settings)
			defer a.stop()
			if err := a.stageInterfaceRestart(tc.desired, child.Start); err != nil {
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
			want := tc.desired + "|" + tc.page + "|" + tc.detail + "|mac"
			if b, err := os.ReadFile(marker); err != nil || string(b) != want {
				t.Fatalf("replacement opened %q, want %q (%v)", b, want, err)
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
	saved, err := os.ReadFile(a.dataPath)
	if err != nil {
		t.Fatal(err)
	}
	const marker = "NTK_TEST_INTERFACE_RESULT"
	if mode == "native" {
		page, local, utility := readNativeRestartWorkspace(t, saved)
		if err := os.WriteFile(os.Getenv(marker), []byte(strings.Join([]string{mode, page, local, utility}, "|")), 0600); err != nil {
			t.Fatal(err)
		}
		return
	}
	page, local, utility := readClassicRestartWorkspace(t, saved)
	if err := os.WriteFile(os.Getenv(marker), []byte(strings.Join([]string{mode, page, local, utility}, "|")), 0600); err != nil {
		t.Fatal(err)
	}
}

func readNativeRestartWorkspace(t *testing.T, settings []byte) (string, string, string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/state" && r.Method == http.MethodGet {
			_, _ = w.Write(settings)
			return
		}
		if r.Method != http.MethodGet {
			t.Errorf("unexpected API action %s %s", r.Method, r.URL.Path)
		}
		_, _ = io.WriteString(w, "{}")
	}))
	defer srv.Close()
	client := engine.New(srv.URL, "restart-workspace-fixture")
	shell := app.NewShell(client, "restart-workspace-fixture")
	store := appstate.Of(client, appstate.Poster(shell.Post)).State
	queue := make(chan func(), 64)
	shell.SetPost(func(fn func()) { queue <- fn })
	defer store.Stop()
	deadline := time.After(4 * time.Second)
	for !store.Loaded() {
		select {
		case fn := <-queue:
			fn()
		case <-deadline:
			t.Fatal("replacement did not load Native workspace")
		}
	}
	return shell.Active, store.String("localTab", ""), store.String("utilityTab", "")
}

func readClassicRestartWorkspace(t *testing.T, settings []byte) (string, string, string) {
	t.Helper()
	src, err := web.ReadFile("web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	html := string(src)
	start := strings.Index(html, "function restoreWorkspaceNavigation(")
	end := strings.Index(html, "function mergeState(")
	if start < 0 || end <= start {
		t.Fatal("embedded Classic workspace restore is missing")
	}
	vm := goja.New()
	if err := vm.Set("savedJSON", string(settings)); err != nil {
		t.Fatal(err)
	}
	script := `const state = JSON.parse(savedJSON), LOCAL_TOOLS = ['ipconfig','routes','arp','connections','wifi'],
TRANSFER_PROTOCOLS = ['sftp','ftp','tftp'], TOOLS = {};` + html[start:end] +
		`restoreWorkspaceNavigation(state); [state.activePage, state.localTab, state.utilityTab]`
	val, err := vm.RunString(script)
	if err != nil {
		t.Fatal(err)
	}
	var route []string
	if err := vm.ExportTo(val, &route); err != nil || len(route) != 3 {
		t.Fatalf("unexpected Classic navigation record: %v (%v)", route, err)
	}
	return route[0], route[1], route[2]
}
