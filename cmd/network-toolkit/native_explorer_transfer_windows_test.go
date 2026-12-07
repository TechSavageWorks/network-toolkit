//go:build windows

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// The app-package fixture opens the production File Transfer page and its HWND.
// This process owns the loopback SFTP server and checks what really arrived.
func TestExplorerToNativeSFTP(t *testing.T) { exerciseNativeExplorerTransfer(t, false) }
func TestNativeSFTPToExplorer(t *testing.T) { exerciseNativeExplorerTransfer(t, true) }

func TestNativeSFTPDragCueCancellationWindows(t *testing.T) {
	t.Setenv("NTK_NATIVE_CUE_CANCEL", "1")
	exerciseNativeExplorerTransfer(t, true)
}

func exerciseNativeExplorerTransfer(t *testing.T, outgoing bool) {
	driver := os.Getenv("NTK_NATIVE_TRANSFER_TEST_EXE")
	if driver == "" {
		t.Skip("hosted Explorer gesture fixture")
	}
	f := newPersistentBrowserFixture(t)
	dir := t.TempDir()
	name := "synthetic-drop107.txt"
	want := []byte{0, 255, 128, 0, 'N', 'T', 'K', '\r', '\n'}
	source, destination := filepath.Join(dir, name), filepath.Join(f.root, name)
	if outgoing {
		source, destination = destination, source
	}
	control := t.TempDir()
	cue := os.Getenv("NTK_NATIVE_CUE_CANCEL") == "1"
	evidence := ""
	if cue {
		evidence = filepath.Join(os.Getenv("TOOLKIT_NATIVE_TEST_OUTPUT"), "native-outbound")
		if err := os.MkdirAll(evidence, 0700); err != nil {
			t.Fatal(err)
		}
	}
	finish := filepath.Join(control, "finished")
	if err := os.WriteFile(source, want, 0600); err != nil {
		t.Fatal(err)
	}
	token := rand.Text()
	var materialized atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Session-Token") != token {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if outgoing && (r.URL.Path == "/api/explorer-transfer" || r.URL.Path == "/api/explorer-transfer/native") {
			if cue && r.Method == "POST" {
				body, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
				if err != nil {
					http.Error(w, "fixture request", 400)
					return
				}
				var request struct {
					Action string `json:"action"`
				}
				if json.Unmarshal(body, &request) != nil {
					http.Error(w, "fixture request", 400)
					return
				}
				if request.Action == "materialize" {
					materialized.Add(1)
				}
				r.Body = io.NopCloser(bytes.NewReader(body))
			}
			f.app.handleExplorerTransfer(w, r)
			return
		}
		switch r.URL.Path {
		case "/api/remote-browser":
			body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
			if err != nil {
				http.Error(w, "invalid fixture request", http.StatusBadRequest)
				return
			}
			// Exercise the same authentication and window ownership checks as
			// the existing loopback browser integration fixtures.
			result := requestApp(f.app, r.Method, r.URL.Path, string(body), true)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(result.Code)
			_, _ = w.Write(result.Body.Bytes())
		case "/api/transfer/local":
			_ = json.NewEncoder(w).Encode(map[string]any{"path": dir, "separator": string(os.PathSeparator), "entries": []any{}, "roots": []string{dir}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	scriptName, child := "native-explorer-drop.ps1", "TestHostedExplorerToTransferWindow"
	if outgoing {
		scriptName, child = "native-terminal-sftp123.ps1", "TestHostedTransferWindowToExplorer"
	}
	script, err := filepath.Abs(filepath.Join("..", "..", "scripts", scriptName))
	if err != nil {
		t.Fatal(err)
	}
	args := map[string]any{"URL": srv.URL, "Token": token, "Source": dir, "Destination": destination, "Filename": name, "Trace": control, "Finished": finish,
		"Cue": cue, "Evidence": evidence,
		"Script": script, "Port": f.credentials["port"], "Username": f.credentials["username"], "Password": f.credentials["password"], "Fingerprint": f.credentials["fingerprint"]}
	config, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	work, err := filepath.Abs(filepath.Join("..", "..", "internal", "nativeui", "app"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, driver, "-test.run=^"+child+"$", "-test.v", "-test.timeout=90s")
	cmd.Dir = work
	cmd.Env = append(os.Environ(), "NTK_EXPLORER_TRANSFER_FIXTURE="+string(config))
	if outgoing {
		cmd.Env = append(cmd.Env, "NETWORK_TOOLKIT_NATIVE_SFTP122_TEST=1", "NETWORK_TOOLKIT_NATIVE_DRAG_TRACE122="+control)
	}
	if log, err := cmd.CombinedOutput(); err != nil {
		if outgoing {
			// The tagged fixture emits only bounded, typed OLE observations.
			// Keep the last gesture's observations even when Windows terminates
			// the child before PowerShell can report its own timeline.
			if traces, _ := filepath.Glob(filepath.Join(control, "native-drag122-*.jsonl")); len(traces) == 1 {
				if file, openErr := os.Open(traces[0]); openErr == nil {
					trace, _ := io.ReadAll(io.LimitReader(file, 32<<10))
					file.Close()
					t.Logf("native Explorer gesture observations:\n%s", trace)
				}
			}
		}
		if !cue {
			t.Fatalf("native fixture: %v\n%s", err, log)
		}
		t.Errorf("native fixture: %v\n%s", err, log)
	}
	if cue {
		if materialized.Load() != 0 {
			t.Fatal("cancelled held gesture materialized source bytes")
		}
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 0 {
			t.Fatalf("cancelled destination is not empty: %v", err)
		}
		original, err := os.ReadFile(source)
		if err != nil || !bytes.Equal(original, want) {
			t.Fatal("cancel changed the original")
		}
		if raw, err := os.ReadFile(finish + ".input.json"); err == nil {
			if err := os.WriteFile(filepath.Join(evidence, "input.json"), raw, 0600); err != nil {
				t.Fatal(err)
			}
		} else {
			t.Fatal(err)
		}
		t.Log("Verified cancellation: zero materializations, empty destination, unchanged source")
		return
	}
	got, err := os.ReadFile(destination)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("Explorer/SFTP destination bytes %x, want %x: %v", got, want, err)
	}
	if outgoing {
		original, err := os.ReadFile(source)
		if err != nil || !bytes.Equal(original, want) {
			t.Fatalf("remote source changed: %v", err)
		}
	}
}
