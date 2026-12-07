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
	"testing"
	"time"
)

// The app-package fixture opens the production File Transfer page and its HWND.
// This process owns the loopback SFTP server and checks what really arrived.
func TestExplorerToNativeSFTP(t *testing.T) {
	driver := os.Getenv("NTK_NATIVE_TRANSFER_TEST_EXE")
	if driver == "" {
		t.Skip("hosted Explorer gesture fixture")
	}
	f := newPersistentBrowserFixture(t)
	dir := t.TempDir()
	name := "synthetic-drop107.txt"
	want := []byte{0, 255, 128, 0, 'N', 'T', 'K', '\r', '\n'}
	if err := os.WriteFile(filepath.Join(dir, name), want, 0600); err != nil {
		t.Fatal(err)
	}
	token := rand.Text()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Session-Token") != token {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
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
	script, err := filepath.Abs(filepath.Join("..", "..", "scripts", "native-explorer-drop.ps1"))
	if err != nil {
		t.Fatal(err)
	}
	args := map[string]any{"URL": srv.URL, "Token": token, "Source": dir, "Destination": filepath.Join(f.root, name),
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
	cmd := exec.CommandContext(ctx, driver, "-test.run=^TestHostedExplorerToTransferWindow$", "-test.v", "-test.timeout=90s")
	cmd.Dir = work
	cmd.Env = append(os.Environ(), "NTK_EXPLORER_TRANSFER_FIXTURE="+string(config))
	if log, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("native fixture: %v\n%s", err, log)
	}
	got, err := os.ReadFile(filepath.Join(f.root, name))
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("SFTP destination bytes %x, want %x: %v", got, want, err)
	}
}
