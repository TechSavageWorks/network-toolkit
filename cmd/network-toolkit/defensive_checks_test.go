package main

import (
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestTransferReservationsAreAtomic(t *testing.T) {
	s := &transferHost{}
	var group sync.WaitGroup
	accepted := make(chan net.Addr, 100)
	for i := 0; i < 100; i++ {
		group.Add(1)
		go func(i int) {
			defer group.Done()
			a := &net.TCPAddr{IP: net.IPv4(127, 0, 0, byte(i%4+1)), Port: i}
			if s.reserve(a, false) {
				accepted <- a
			}
		}(i)
	}
	group.Wait()
	close(accepted)
	if s.active != 16 || len(accepted) != 16 {
		t.Fatalf("got %d admissions", s.active)
	}
	for _, n := range s.peers {
		if n > 8 {
			t.Fatal("per-host admission limit exceeded")
		}
	}
	for a := range accepted {
		s.release(a, false)
	}
	if s.active != 0 || len(s.peers) != 0 {
		t.Fatal("leaked slots")
	}
	a := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 3000}
	for i := 0; i < 4; i++ {
		if !s.reserve(a, true) {
			t.Fatal("expected a write reservation")
		}
	}
	if s.reserve(a, true) {
		t.Fatal("too many simultaneous write requests")
	}
	for i := 0; i < 4; i++ {
		s.release(a, true)
	}
	if s.uploads != 0 {
		t.Fatal("write slots leaked")
	}
}

func TestPreviewCannotUseApplication(t *testing.T) {
	a := testApplication(t)
	old := nativeHostBootstrap
	nativeHostBootstrap = false
	t.Cleanup(func() { nativeHostBootstrap = old })
	a.extraHost = "preview.example"
	if w := gateRequest(a, "/", nil); w.Code != 200 || strings.Contains(w.Body.String(), a.token) {
		t.Fatal("preview exposed application authority")
	}
	for _, path := range []string{"/api/state", "/api/jobs", "/launch", "/api/updates/status"} {
		if w := requestApp(a, http.MethodGet, path, "", true); w.Code != 403 {
			t.Fatalf("%s returned %d", path, w.Code)
		}
	}
}

func TestUpdateHelperRejectsChangedFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "plan.json")
	if err := os.WriteFile(path, []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	if f, err := holdUpdateFile(path, updateHash([]byte("old")), 64<<10); err == nil {
		f.Close()
		t.Fatal("accepted stale approval")
	}
	f, err := holdUpdateFile(path, updateHash([]byte("new")), 64<<10)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	if f, err := holdSignedUpdate(path, updateHash([]byte("new"))); err == nil {
		f.Close()
		t.Fatal("accepted unsigned file")
	}
}

func TestFTPRootRelativeOperations(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "files")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	f := &ftpServerSession{server: &transferHost{root: base}, root: root, cwd: "/"}
	name, _, err := f.realPath("files/item", false)
	if err != nil || !filepath.IsLocal(name) {
		t.Fatalf("expected a relative file within the root: %q %v", name, err)
	}
	if err := root.WriteFile(name, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := root.Rename(name, "renamed"); err != nil {
		t.Fatal(err)
	}
	if out, err := f.fileListing("/", "NLST"); err != nil || !strings.Contains(out, "renamed") {
		t.Fatalf("missing entry: %v", err)
	}
}

// A release-validation runner can supply a known signed program. Use a
// private copy to exercise production verification and never execute it.
func TestUpdateSignedReleaseImage(t *testing.T) {
	source := os.Getenv("NETWORK_TOOLKIT_SIGNED_TEST_EXE")
	if !updateInstallSupported() || source == "" {
		t.Skip("requires a signed Windows release fixture")
	}
	data, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "install")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "Network_Toolkit.exe")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	held, err := holdUpdateProgram(path, updateHash(data))
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	if other, err := os.OpenFile(path, os.O_WRONLY, 0); err == nil {
		other.Close()
		t.Fatal("verified image was writable while held")
	}
	if err := os.Rename(dir, dir+"-moved"); err == nil {
		t.Fatal("verified program directory was movable while held")
	}
}
