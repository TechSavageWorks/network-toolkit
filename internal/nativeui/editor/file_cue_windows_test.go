//go:build windows

package editor

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/engine"
	"networktoolkit/internal/nativeui/nativeuitest"
	"networktoolkit/internal/nativeui/win32"
)

type fileCueBackend struct {
	*fakeBackend
	source string
}

func (b *fileCueBackend) Open(ctx context.Context, id Identity, mode string, remote map[string]any) (uint64, error) {
	if id.Path == "/one.txt" {
		id.Path = b.source
	}
	return b.fakeBackend.Open(ctx, id, mode, remote)
}

type fileCuePaint struct {
	ui.Canvas
	source, hint         ui.Point
	seenSource, seenHint bool
}

func (c *fileCuePaint) Text(f ui.Font, color ui.Color, x, y float64, text string) {
	c.Canvas.Text(f, color, x, y, text)
	if text == "one.txt" {
		c.source, c.seenSource = ui.Point{X: x + 5, Y: y + 6}, true
	}
	if strings.HasPrefix(text, "Copy files · Drop") {
		c.hint, c.seenHint = ui.Point{X: x, Y: y}, true
	}
}

// Full production Editor/Files widgets in a real HWND, driven by Win32 input.
// Listing answers and disk buffers are synthetic; this is not an SFTP transport test.
func TestEditorFilesHeldCueWindows(t *testing.T) {
	if os.Getenv("NTK_EDITOR_FILE_CUE_WINDOWS") != "1" {
		t.Skip("explicit hosted file cue fixture")
	}
	for _, side := range []string{"local", "remote"} {
		t.Run(side, func(t *testing.T) {
			nativeuitest.LoadIcons(t)
			win32.EnableDPIAwareness()
			out := filepath.Join(os.Getenv("TOOLKIT_NATIVE_TEST_OUTPUT"), "native-editor-"+side)
			if err := os.MkdirAll(out, 0700); err != nil {
				t.Fatal(err)
			}
			source := filepath.Join(t.TempDir(), "one.txt")
			if err := os.WriteFile(source, []byte("SYNTHETIC CUE\n"), 0600); err != nil {
				t.Fatal(err)
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				answer := any(map[string]any{})
				switch r.URL.Path {
				case "/api/transfer/local":
					answer = map[string]any{"path": filepath.Dir(source), "separator": "\\", "entries": []any{map[string]any{"name": "one.txt", "path": source, "size": 14}}}
				case "/api/remote-browser":
					if r.Method == "GET" {
						answer = map[string]any{"sessions": []any{map[string]any{"id": "fixture", "host": "192.0.2.12", "port": 22, "username": "operator", "label": "Synthetic SFTP"}}}
					} else {
						var body map[string]any
						_ = json.NewDecoder(r.Body).Decode(&body)
						if body["action"] != "list" && body["action"] != "stat" {
							t.Errorf("unexpected remote mutation: %v", body["action"])
							http.Error(w, "read-only fixture", 403)
							return
						}
						answer = map[string]any{"ok": true, "path": "/", "entries": []any{map[string]any{"name": "one.txt", "path": "/one.txt", "size": 14}}}
					}
				}
				_ = json.NewEncoder(w).Encode(answer)
			}))
			defer srv.Close()
			sh := app.NewShell(engine.New(srv.URL, "fixture"), "fixture")
			backend := &fileCueBackend{fakeBackend: newFake(), source: source}
			ed := NewEditor(backend, sh.Post)
			ed.attachFiles(sh, false)
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
			defer cancel()
			done := make(chan error, 1)
			started, used, finished := false, false, false
			var first ui.Point
			phases := map[string]bool{}
			theme := ui.Dark
			if side == "remote" {
				theme = ui.Light
			}
			err := win32.Run(win32.Options{Title: "Network Toolkit synthetic Editor Files cue", Width: 960, Height: 700, Ready: func(w *win32.Window) {
				sh.SetPost(w.Post)
				if side == "remote" {
					ed.sidebar.show("connections")
					ed.sidebar.files.PreferSource("terminal:fixture")
				}
				var check func()
				check = func() {
					if ctx.Err() != nil {
						t.Errorf("held Editor cue timed out: side=%s started=%v used=%v phases=%v", side, started, used, phases)
						w.Close()
						return
					}
					if side == "remote" && !used {
						ui.Walk(ed.sidebar.files.Connections(), func(widget ui.Widget) bool {
							if b, ok := widget.(*ui.Button); ok && b.Text == "Use" && !b.Disabled {
								used = true
								b.OnClick()
							}
							return true
						})
					}
					w.UI.Layout()
					bitmap, err := win32.NewBitmap(960, 700, 1)
					if err != nil {
						t.Error(err)
						w.Close()
						return
					}
					paint := &fileCuePaint{Canvas: bitmap.Canvas()}
					bitmap.Paint(func(ui.Canvas) { w.UI.Paint(paint) })
					bitmap.Close()
					if !started && paint.seenSource && (side == "local" || used && ed.sidebar.files.Side() == "remote") {
						started = true
						b := ed.body.Bounds
						first = ui.Point{X: b.X + 60, Y: b.Y + 100}
						second := ui.Point{X: first.X + 60, Y: first.Y + 60}
						if !ed.acceptsFileDrop(&w.UI.Ctx, first) {
							t.Error("document target not hit-testable")
							w.Close()
							return
						}
						point := func(p ui.Point) map[string]int {
							return map[string]int{"x": int(p.X * w.Scale()), "y": int(p.Y * w.Scale())}
						}
						plan := map[string]any{"hwnd": w.HWND(), "source": point(paint.source), "first": point(first), "second": point(second)}
						raw, _ := json.Marshal(plan)
						planFile := filepath.Join(out, "plan.json")
						_ = os.WriteFile(planFile, raw, 0600)
						executable, _ := os.Executable()
						script, _ := filepath.Abs(filepath.Join("..", "..", "..", "scripts", "native-editor-file-cue.ps1"))
						go func() {
							cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-File", script, "-OwnerProcessID", strconv.Itoa(os.Getpid()), "-ExecutablePath", executable, "-PlanFile", planFile, "-Evidence", out)
							log, err := cmd.CombinedOutput()
							if err != nil {
								err = fmt.Errorf("physical Editor gesture: %w: %s", err, log)
							}
							done <- err
						}()
					}
					if raw, err := os.ReadFile(filepath.Join(out, "phase")); err == nil {
						phase := string(raw)
						if phase != "" && !phases[phase] {
							want := strings.HasPrefix(phase, "held-")
							opened := phase == "released" && len(ed.docs) == 1
							if paint.seenHint == want && (phase != "released" || opened) {
								if phase != "released" && len(ed.docs) != 0 {
									t.Error("held or cancelled drag opened a document")
									w.Close()
									return
								}
								if want && !ed.acceptsFileDrop(&w.UI.Ctx, first) {
									t.Error("cue intercepted document target")
									w.Close()
									return
								}
								phases[phase] = true
								_ = os.WriteFile(filepath.Join(out, phase+".observed"), []byte("observed"), 0600)
							}
						}
					}
					select {
					case err := <-done:
						if err != nil {
							t.Error(err)
						} else {
							finished = true
						}
						w.Close()
						return
					default:
					}
					w.After(40*time.Millisecond, check)
				}
				w.After(80*time.Millisecond, check)
			}}, theme, ed)
			if err != nil || !finished || len(phases) != 7 {
				t.Fatalf("physical Editor fixture finished=%v phases=%v: %v", finished, phases, err)
			}
			if data, err := os.ReadFile(source); err != nil || string(data) != "SYNTHETIC CUE\n" {
				t.Fatal("source changed")
			}
		})
	}
}
