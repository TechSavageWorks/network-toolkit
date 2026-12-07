//go:build windows

package app

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"strconv"
	"testing"
	"time"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/engine"
	"networktoolkit/internal/nativeui/nativeuitest"
	"networktoolkit/internal/nativeui/win32"
)

// The parent test owns the SFTP endpoint, paths and synthetic credentials.
func TestHostedExplorerToTransferWindow(t *testing.T) {
	raw := os.Getenv("NTK_EXPLORER_TRANSFER_FIXTURE")
	if raw == "" {
		t.Skip("started by TestExplorerToNativeSFTP")
	}
	var f struct {
		URL, Token, Source, Destination, Script string
		Username, Password, Fingerprint         string
		Port                                    int
	}
	if err := json.Unmarshal([]byte(raw), &f); err != nil {
		t.Fatal(err)
	}
	nativeuitest.LoadIcons(t)
	win32.EnableDPIAwareness()
	shell := NewShell(engine.New(f.URL, f.Token), "fixture")
	shell.Show("sftp")
	page := shell.built["sftp"].(*transferPage)
	page.setMode("client")
	client := page.views["ssh"].c
	client.cfg.Host, client.cfg.Port = "127.0.0.1", f.Port
	client.cfg.Username, client.cfg.password, client.cfg.Fingerprint = f.Username, f.Password, f.Fingerprint
	ctx, cancel := context.WithTimeout(context.Background(), 70*time.Second)
	defer cancel()
	dragDone := make(chan error, 1)
	var started, delivered, approved, copied bool
	err := win32.Run(win32.Options{Title: "Network Toolkit synthetic SFTP drop", Width: 1280, Height: 800, Ready: func(w *win32.Window) {
		shell.SetPost(w.Post)
		client.connect()
		var check func()
		check = func() {
			if ctx.Err() != nil {
				t.Errorf("timed out: connected=%v drag=%v confirmed=%v note=%s", client.connected, delivered, approved, client.note)
				w.Close()
				return
			}
			w.UI.Layout()
			if !started && client.connected && client.local.loaded && client.remote.loaded {
				b := client.remote.lists[0].Bounds
				if b.W < 30 || b.H < 30 {
					t.Errorf("remote file list has no drop area: %+v", b)
					w.Close()
					return
				}
				// The client may scroll at a small work area; bring the first
				// file row into view just as a user can, then require a real hit.
				scroll := client.view.mainScroll
				top := b.Y - scroll.Bounds.Y + scroll.Offset
				scroll.ScrollTo(page.x, top, top+30)
				b = client.remote.lists[0].Bounds
				drop := ui.Point{X: b.X + b.W/2, Y: b.Y + 24}
				if page.x.PointerTarget(drop) != client.remote.lists[0] {
					t.Errorf("remote pane is covered at %+v: list=%+v scroll=%+v", drop, b, scroll.Bounds)
					w.Close()
					return
				}
				started = true
				point := func(v float64) string { return strconv.Itoa(int(math.Round(v * w.Scale()))) }
				x, y := point(drop.X), point(drop.Y)
				handle := strconv.FormatUint(uint64(w.HWND()), 10)
				go func() {
					cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", f.Script,
						"-SourceDirectory", f.Source, "-WindowHandle", handle, "-OwnerProcessID", strconv.Itoa(os.Getpid()),
						"-NativeTransfer", "-ClientX", x, "-ClientY", y)
					if log, err := cmd.CombinedOutput(); err != nil {
						dragDone <- fmt.Errorf("Explorer driver: %w: %s", err, log)
					} else {
						dragDone <- nil
					}
				}()
			}
			select {
			case err := <-dragDone:
				if err != nil {
					t.Error(err)
					w.Close()
					return
				}
				delivered = true
			default:
			}
			if delivered && !approved {
				for _, overlay := range w.UI.Overlays() {
					if !overlay.Modal {
						continue
					}
					var upload *ui.Button
					ui.Walk(overlay.Widget, func(widget ui.Widget) bool {
						if b, ok := widget.(*ui.Button); ok && b.Text == "Upload" {
							upload = b
						}
						return true
					})
					if upload != nil {
						if _, err := os.Stat(f.Destination); !os.IsNotExist(err) {
							t.Error("destination already present or inaccessible before confirmation")
							w.Close()
							return
						}
						approved = true
						upload.OnClick()
						break
					}
				}
			}
			if approved && !client.busy {
				if _, err := os.Stat(f.Destination); err == nil {
					copied = true
					w.Close()
					return
				}
			}
			w.After(80*time.Millisecond, check)
		}
		w.After(80*time.Millisecond, check)
	}}, ui.Dark, shell)
	if err != nil || !copied {
		t.Fatalf("native window copy completed=%v: %v", copied, err)
	}
}
