package speedtest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const transferLimit int64 = 32 << 20

type DownloadSite struct{ ID, Host, City string }

func DownloadSites() []DownloadSite {
	return []DownloadSite{
		{"hetzner-ash", "ash-speed.hetzner.com", "Ashburn, US"},
		{"hetzner-fsn", "fsn1-speed.hetzner.com", "Falkenstein, DE"},
		{"hetzner-hel", "hel1-speed.hetzner.com", "Helsinki, FI"},
	}
}

func SiteByID(id string) (DownloadSite, bool) {
	for _, s := range DownloadSites() {
		if s.ID == id {
			return s, true
		}
	}
	return DownloadSite{}, false
}

// SiteDownload requests a single documented test file. Site IDs, not supplied URLs, select the destination.
func SiteDownload(ctx context.Context, id string, report func(Progress)) (Result, error) {
	site, ok := SiteByID(id)
	if !ok {
		return Result{}, errors.New("Unknown Internet test server.")
	}
	r := Result{Kind: "internet", Started: time.Now().UTC().Format(time.RFC3339), Info: Info{Server: "Hetzner · " + site.Host, Location: site.City}, Notes: []string{"Single HTTPS download, up to 32 MiB. Upload, latency and jitter are unmeasured."}}
	if report != nil {
		report(Progress{Phase: "connecting", Partial: r})
	}
	client := (&Cloudflare{}).client()
	defer client.CloseIdleConnections()
	return siteDownload(ctx, site, client, r, report)
}

func siteDownload(ctx context.Context, site DownloadSite, client *http.Client, r Result, report func(Progress)) (Result, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+site.Host+"/100MB.bin", nil)
	if err != nil {
		return finish(r), err
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=0-%d", transferLimit-1))
	req.Header.Set("Accept-Encoding", "identity")
	req.Header.Set("User-Agent", userAgent)
	resp, err := client.Do(req)
	if err != nil {
		return finish(r), err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return finish(r), fmt.Errorf("Test file returned HTTP %d.", resp.StatusCode)
	}
	if resp.StatusCode == http.StatusPartialContent && !strings.HasPrefix(resp.Header.Get("Content-Range"), fmt.Sprintf("bytes 0-%d/", transferLimit-1)) {
		return finish(r), errors.New("Unexpected test-file range.")
	}
	err = transfer(ctx, &r, transferLimit, false, resp.Body, io.Discard, report)
	return finish(r), err
}

func ValidateShare(path string) error {
	if runtime.GOOS != "windows" {
		return errors.New("File Share testing requires Windows.")
	}
	if !strings.HasPrefix(path, `\\`) || strings.ContainsAny(path, "/:@?*\x00\r\n") {
		return errors.New("Choose a Windows SMB path beginning with two backslashes.")
	}
	parts := strings.Split(strings.TrimRight(path[2:], `\`), `\`)
	if len(parts) < 2 || strings.EqualFold(parts[1], "IPC$") || strings.EqualFold(parts[1], "pipe") || strings.EqualFold(parts[1], "mailslot") || strings.EqualFold(parts[1], "DavWWWRoot") {
		return errors.New("Choose a disk share.")
	}
	for _, part := range parts {
		if part == "" || !filepath.IsLocal(part) || part == "." || strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") {
			return errors.New("Choose a plain SMB file or folder path.")
		}
	}
	return nil
}

func Share(ctx context.Context, path string, write bool, report func(Progress)) (Result, error) {
	if err := ValidateShare(path); err != nil {
		return Result{}, err
	}
	return shareTransfer(ctx, path, write, report)
}

func shareTransfer(ctx context.Context, path string, write bool, report func(Progress)) (Result, error) {
	r := Result{Kind: "share", Started: time.Now().UTC().Format(time.RFC3339), Info: Info{Server: path}, Notes: []string{"SMB file-transfer throughput includes storage and cache effects."}}
	if err := ctx.Err(); err != nil {
		return finish(r), err
	}
	if report != nil {
		report(Progress{Phase: "connecting", Partial: r})
	}
	var f *os.File
	var err error
	if write {
		f, err = newShareFile(path)
	} else {
		f, err = os.Open(path)
	}
	if err != nil {
		return finish(r), err
	}
	if write {
		err = transfer(ctx, &r, transferLimit, true, nil, f, report)
		if err == nil {
			start := time.Now()
			err = f.Sync()
			if r.UploadMbps > 0 && r.UploadBytes > 0 {
				seconds := r.DurationSeconds + time.Since(start).Seconds()
				r.DurationSeconds = seconds
				r.UploadMbps = round2(float64(r.UploadBytes) * 8 / seconds / 1e6)
			}
		}
	} else {
		var stat os.FileInfo
		stat, err = f.Stat()
		if err == nil && (!stat.Mode().IsRegular() || stat.Size() == 0) {
			err = errors.New("Choose an existing nonempty regular file.")
		}
		if err == nil {
			err = transfer(ctx, &r, min(transferLimit, stat.Size()), false, f, io.Discard, report)
		}
	}
	if closeErr := f.Close(); closeErr != nil {
		if write {
			r.Notes = append(r.Notes, "Could not confirm cleanup of "+f.Name()+": "+closeErr.Error())
		}
		err = errors.Join(err, closeErr)
	}
	if write {
		if cleanup := confirmShareCleanup(f.Name()); cleanup != nil {
			r.Notes = append(r.Notes, cleanup.Error())
			err = errors.Join(err, cleanup)
		}
	}
	if err == nil {
		err = ctx.Err()
	}
	return finish(r), err
}

func confirmShareCleanup(path string) error {
	_, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("Could not confirm cleanup of %s: %w", path, err)
	}
	return fmt.Errorf("A file remains at %s. Cleanup could not be confirmed.", path)
}

func transfer(ctx context.Context, r *Result, limit int64, write bool, src io.Reader, dst io.Writer, report func(Progress)) error {
	buf := make([]byte, 128<<10)
	phase := "download"
	if write {
		phase = "upload"
	}
	start := time.Now()
	var last time.Time
	var moved int64
	for moved < limit {
		if err := ctx.Err(); err != nil {
			return err
		}
		size := min(int64(len(buf)), limit-moved)
		var n int
		var err error
		if write {
			offset := moved % int64(len(payload))
			size = min(size, int64(len(payload))-offset)
			n, err = dst.Write(payload[offset : offset+size])
			if err == nil && int64(n) != size {
				err = io.ErrShortWrite
			}
		} else {
			n, err = src.Read(buf[:size])
		}
		moved += int64(n)
		elapsed := time.Since(start).Seconds()
		r.DurationSeconds = elapsed
		rate := round2(float64(moved) * 8 / elapsed / 1e6)
		if write {
			r.UploadBytes, r.UploadMbps = moved, rate
		} else {
			r.DownloadBytes, r.DownloadMbps = moved, rate
		}
		if report != nil && (time.Since(last) > sampleEvery || moved == limit) {
			report(Progress{Phase: phase, Fraction: float64(moved) / float64(limit), CurrentMbps: rate, Partial: *r})
			last = time.Now()
		}
		if err != nil && !(err == io.EOF && moved == limit) {
			if err == io.EOF {
				return io.ErrUnexpectedEOF
			}
			return err
		}
		if n == 0 {
			return io.ErrNoProgress
		}
	}
	return ctx.Err()
}
