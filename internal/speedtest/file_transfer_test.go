package speedtest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestRegionalDownloads(t *testing.T) {
	for _, site := range DownloadSites() {
		t.Run(site.ID, func(t *testing.T) {
			var calls int
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				calls++
				if req.Method != "GET" || req.URL.Path != "/100MB.bin" || req.Header.Get("Range") != "bytes=0-33554431" || req.Header.Get("Authorization") != "" || req.Header.Get("Cookie") != "" {
					t.Error("unexpected download request")
				}
				w.Header().Set("Content-Range", "bytes 0-33554431/100000000")
				w.WriteHeader(206)
				for range 32 {
					w.Write(payload)
				}
			}))
			defer srv.Close()
			client := srv.Client()
			got, err := siteDownload(context.Background(), DownloadSite{Host: strings.TrimPrefix(srv.URL, "https://")}, client, Result{}, nil)
			if err != nil || calls != 1 || got.DownloadBytes != transferLimit || got.UploadBytes != 0 || got.LatencySamples != 0 {
				t.Fatalf("download %v %d, calls %d", err, got.DownloadBytes, calls)
			}
		})
	}
	if _, err := SiteDownload(context.Background(), "https://unlisted.invalid", nil); err == nil {
		t.Fatal("unlisted server accepted")
	}
	var probes int
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) { probes++; http.Redirect(w, req, "/other", 302) }))
	defer srv.Close()
	client := (&Cloudflare{}).client()
	client.Transport = srv.Client().Transport
	if _, err := siteDownload(context.Background(), DownloadSite{Host: strings.TrimPrefix(srv.URL, "https://")}, client, Result{}, nil); err == nil || probes != 1 {
		t.Fatal("followed redirect or reported it as a result")
	}
}

func TestShareOwnedTransfer(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows delete-on-close fixture")
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "original.dat")
	const original = "synthetic read-only contents"
	if err := os.WriteFile(file, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	if confirmShareCleanup(file) == nil {
		t.Fatal("existing pathname reported as cleaned up")
	}
	locked, err := newShareFile(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, denied := shareTransfer(context.Background(), locked.Name(), false, nil)
	closeErr := locked.Close()
	if denied == nil || closeErr != nil {
		t.Fatal("exclusive file denial or cleanup failed")
	}
	read, err := shareTransfer(context.Background(), file, false, nil)
	if err != nil || read.DownloadBytes != int64(len(original)) || read.UploadBytes != 0 {
		t.Fatalf("read %v, %d", err, read.DownloadBytes)
	}
	for range 2 {
		write, err := shareTransfer(context.Background(), dir, true, nil)
		if err != nil || write.UploadBytes != transferLimit {
			t.Fatalf("write %v, %d", err, write.UploadBytes)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	partial, err := shareTransfer(ctx, dir, true, func(p Progress) {
		if p.Partial.UploadBytes > 0 {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) || partial.UploadBytes <= 0 || partial.UploadBytes >= transferLimit {
		t.Fatalf("cancel %v, %d", err, partial.UploadBytes)
	}
	if _, err = shareTransfer(context.Background(), file, true, nil); err == nil {
		t.Fatal("accepted file as writable directory")
	}
	if _, err = shareTransfer(context.Background(), filepath.Join(dir, "missing"), false, nil); err == nil {
		t.Fatal("unavailable file accepted")
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 || files[0].Name() != "original.dat" {
		t.Fatalf("cleanup %v %v", files, err)
	}
	bytes, err := os.ReadFile(file)
	if err != nil || string(bytes) != original {
		t.Fatal("existing file modified")
	}
}

func TestHostedShareThroughput(t *testing.T) {
	if os.Getenv("NTK_HOSTED_SHARE_FIXTURE") != "1" || runtime.GOOS != "windows" {
		t.Skip("hosted Windows loopback only")
	}
	dir := t.TempDir()
	vol := filepath.VolumeName(dir)
	if len(vol) != 2 {
		t.Skip("fixture has no drive-backed directory")
	}
	unc := fmt.Sprintf(`\\localhost\%s$%s`, vol[:1], dir[len(vol):])
	if _, err := os.Stat(unc); err != nil {
		t.Skipf("Existing loopback admin share unavailable: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "read.bin"), payload, 0600); err != nil {
		t.Fatal(err)
	}
	if r, err := Share(context.Background(), filepath.Join(unc, "read.bin"), false, nil); err != nil || r.DownloadBytes != int64(len(payload)) {
		t.Fatalf("loopback read %v", err)
	}
	if r, err := Share(context.Background(), unc, true, nil); err != nil || r.UploadBytes != transferLimit {
		t.Fatalf("loopback write %v", err)
	}
}

func TestShortFileIsPartial(t *testing.T) {
	var r Result
	err := transfer(context.Background(), &r, 100, false, strings.NewReader("abc"), io.Discard, nil)
	if err != io.ErrUnexpectedEOF || r.DownloadBytes != 3 {
		t.Fatal("short file treated as complete")
	}
}
