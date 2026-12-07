//go:build windows

package app

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"networktoolkit/internal/desktop"
	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/engine"
	"networktoolkit/internal/nativeui/nativeuitest"
	"networktoolkit/internal/nativeui/win32"
)

type explorerWindowFixture struct {
	URL, Token, Source, Destination, Script string
	Username, Password, Fingerprint         string
	Filename, Trace, Finished               string
	Port                                    int
	Cue                                     bool
	Evidence                                string
}

func readExplorerWindowFixture(t *testing.T) explorerWindowFixture {
	t.Helper()
	raw := os.Getenv("NTK_EXPLORER_TRANSFER_FIXTURE")
	if raw == "" {
		t.Skip("started by hosted Explorer transfer test")
	}
	var f explorerWindowFixture
	if err := json.Unmarshal([]byte(raw), &f); err != nil {
		t.Fatal(err)
	}
	return f
}

// The parent test owns the SFTP endpoint, paths and synthetic credentials.
func TestHostedExplorerToTransferWindow(t *testing.T) {
	f := readExplorerWindowFixture(t)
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
	hoverDir := filepath.Join(f.Trace, "incoming-hover")
	if err := os.Mkdir(hoverDir, 0700); err != nil {
		t.Fatal(err)
	}
	hoverStages := []struct {
		name    string
		present bool
	}{{"enter", true}, {"leave", false}, {"reenter", true}, {"cancel", false}, {"drop-enter", true}}
	hoverIndex := 0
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
				// Classic's visible path control is part of the pane's destination.
				// The same physical Explorer gesture must hit outside the Native list.
				pane := client.view.panes.remote
				b := pane.path.Bounds
				scroll := client.view.mainScroll
				top := b.Y - scroll.Bounds.Y + scroll.Offset
				scroll.ScrollTo(page.x, top, top+b.H)
				b = pane.path.Bounds
				drop := ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2}
				if !page.x.PointerWithin(pane, drop) || page.x.PointerTarget(drop) == client.remote.lists[0] {
					t.Errorf("remote address drop target is covered or hit the list at %+v: address=%+v scroll=%+v", drop, b, scroll.Bounds)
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
						"-NativeTransfer", "-ClientX", x, "-ClientY", y, "-HoverDirectory", hoverDir)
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
			if hoverIndex < len(hoverStages) {
				want := hoverStages[hoverIndex]
				if phase, readErr := os.ReadFile(filepath.Join(hoverDir, "phase")); readErr == nil && string(phase) == want.name {
					var modal bool
					for _, overlay := range w.UI.Overlays() {
						modal = modal || overlay.Modal
					}
					target := w.UI.FileDropTarget()
					valid := target == nil && !want.present || target == client.view.panes.remote && want.present
					if valid && !modal && !client.busy {
						if _, err := os.Stat(f.Destination); !os.IsNotExist(err) {
							t.Error("hover or cancel wrote the destination")
							w.Close()
							return
						}
						if err := os.WriteFile(filepath.Join(hoverDir, want.name), []byte("observed"), 0600); err != nil {
							t.Error(err)
							w.Close()
							return
						}
						hoverIndex++
					}
				}
			}
			if delivered && hoverIndex != len(hoverStages) {
				t.Errorf("only %d of %d actual Explorer hover phases were observed", hoverIndex, len(hoverStages))
				w.Close()
				return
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
		t.Fatalf("native window copy completed=%v, hover phases=%d: %v", copied, hoverIndex, err)
	}
}

func TestHostedTransferWindowToExplorer(t *testing.T) {
	f := readExplorerWindowFixture(t)
	nativeuitest.LoadIcons(t)
	win32.EnableDPIAwareness()
	ctx, cancel := context.WithTimeout(context.Background(), 70*time.Second)
	defer cancel()
	shell := NewShell(engine.New(f.URL, f.Token), "fixture")
	shell.Show("sftp")
	page := shell.built["sftp"].(*transferPage)
	page.setMode("client")
	client := page.views["ssh"].c
	client.cfg.Host, client.cfg.Port = "127.0.0.1", f.Port
	client.cfg.Username, client.cfg.password, client.cfg.Fingerprint = f.Username, f.Password, f.Fingerprint
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	var started, copied bool
	err = win32.Run(win32.Options{Title: "Network Toolkit synthetic SFTP export", Width: 960, Height: 700, Ready: func(w *win32.Window) {
		shell.SetPost(w.Post)
		shell.SetExplorerDrag(func() (string, error) {
			if f.Cue {
				defer nativeuitest.ShowHostedPointer()()
			}
			outcome, err := desktop.RunExplorerDrag(ctx, w.HWND(), f.URL, f.Token, w.ReleasePointer)
			if outcome != "" {
				w.EndPointer()
				if writeErr := os.WriteFile(f.Finished, []byte(outcome), 0600); writeErr != nil {
					return outcome, writeErr
				}
			}
			return outcome, err
		})
		client.connect()
		var check func()
		check = func() {
			if ctx.Err() != nil {
				t.Errorf("export timed out: connected=%v started=%v note=%s", client.connected, started, client.note)
				w.Close()
				return
			}
			w.UI.Layout()
			if !started && client.connected && client.remote.loaded {
				list := client.remote.lists[0]
				row := -1
				for i, e := range list.rows() {
					if e.Name == f.Filename {
						row = i
						break
					}
				}
				if row < 0 {
					t.Error("remote SFTP fixture file is missing")
					w.Close()
					return
				}
				scroll := client.view.mainScroll
				y := list.Bounds.Y + fileHeadH + (float64(row)+0.5)*fileRowH - list.offset
				top := y - scroll.Bounds.Y + scroll.Offset
				scroll.ScrollTo(page.x, top-fileRowH/2, top+fileRowH/2)
				at := ui.Point{X: list.Bounds.X + 45, Y: list.Bounds.Y + fileHeadH + (float64(row)+0.5)*fileRowH - list.offset}
				if page.x.PointerTarget(at) != list || list.rowAt(at) != row {
					t.Errorf("the remote filename is covered at %+v, bounds=%+v", at, list.Bounds)
					w.Close()
					return
				}
				started = true
				number := func(v float64) string { return strconv.FormatFloat(v, 'f', 3, 64) }
				args := []string{"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", f.Script,
					"-NativeTransfer", "-OwnerProcessID", strconv.Itoa(os.Getpid()), "-ExecutablePath", executable,
					"-DestinationDirectory", filepath.Dir(f.Destination), "-ExpectedPath", f.Destination,
					"-TraceDirectory", f.Trace, "-FinishedFile", f.Finished, "-FromX", number(at.X), "-FromY", number(at.Y),
					"-FromWidth", number(shell.Bounds.W), "-FromHeight", number(shell.Bounds.H)}
				if f.Cue {
					args = append(args, "-Mode", "CancelBefore", "-CueDirectory", f.Evidence)
				}
				go func() {
					log, err := exec.CommandContext(ctx, "powershell.exe", args...).CombinedOutput()
					if err != nil {
						err = fmt.Errorf("Explorer export driver: %w: %s", err, log)
					}
					done <- err
				}()
			}
			select {
			case err := <-done:
				if err != nil {
					t.Error(err)
				} else {
					copied = true
				}
				w.Close()
				return
			default:
			}
			w.After(80*time.Millisecond, check)
		}
		w.After(80*time.Millisecond, check)
	}}, ui.Dark, shell)
	if err != nil || !copied {
		t.Fatalf("native Explorer export completed=%v: %v", copied, err)
	}
}
