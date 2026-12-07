package terminal

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/engine"
	"networktoolkit/internal/nativeui/nativeuitest"
)

// A device that addresses its prompt at the PTY's last row must receive the
// actual pane size in the connect request, before its first output. Resizing an
// 80x24 screen afterwards leaves that prompt stranded on row 24.
func TestFirstConnectionPromptUsesBottomRow(t *testing.T) {
	for _, tc := range []struct {
		name  string
		size  ui.Size
		font  int
		split bool
		prior string
	}{
		{"first", ui.Size{W: 1280, H: 800}, 13, false, ""},
		{"larger-font", ui.Size{W: 1920, H: 1080}, 18, false, ""},
		{"unequal-column", ui.Size{W: 1280, H: 800}, 13, true, "ssh"},
		{"empty-split-pane", ui.Size{W: 1280, H: 1000}, 13, true, "ssh"},
		{"serial-to-ssh", ui.Size{W: 1280, H: 800}, 13, false, "serial"},
		{"serial-to-ssh-split", ui.Size{W: 1280, H: 1000}, 13, true, "serial"},
		{"error-to-ssh", ui.Size{W: 1280, H: 800}, 13, false, "error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, u := testWorkspace(t)
			_ = w.store().Set("terminalFontSize", tc.font)
			u.Resize(tc.size)
			if tc.split {
				layout := Layout{Kind: "rows", RowRatio: .3, ColumnRatio: .5}
				if tc.name == "unequal-column" {
					layout = Layout{Kind: "columns", RowRatio: .5, ColumnRatio: .35}
				}
				w.setLayout(layout)
				w.connectPane = 1
			}
			if tc.prior != "" {
				info := SessionInfo{ID: "other", Type: tc.prior, State: "connected", Host: "192.0.2.9", SerialPort: "COM99"}
				if tc.prior == "error" {
					info.Type, info.State, info.Error = "ssh", "error", "The previous device connection closed."
					w.feedErr = "The output feed is reconnecting."
				}
				w.apply(&Batch{Sessions: []SessionInfo{info}})
			}
			u.Layout()
			// Open the real connection form, then attach only a loopback API.
			w.openConnect("ssh", &Config{Type: "ssh", Host: "192.0.2.5", Port: 22, Username: "operator", AuthMethod: "keyboard"})
			f := w.cform
			wire, pump := promptSizeAPI(t, w, u)
			var before [2]int
			if other := w.sessions["other"]; other != nil {
				before[0], before[1] = other.view.Emu.Size()
			}
			f.submit()
			if other := w.sessions["other"]; other != nil {
				c, r := other.view.Emu.Size()
				if before != [2]int{c, r} {
					t.Fatal("measuring a new connection resized another live terminal")
				}
			}
			pump(func() bool { return !f.busy })
			s := w.current()
			if s == nil || s.info.ID != "fixture" {
				t.Fatalf("connection did not open in its pane: %+v", s)
			}
			cols, rows := s.view.Emu.Size()
			got := wire.last()
			if os.Getenv("NTK_GRID_PARITY") == "1" {
				if host := u.Ctx.Host.(*nativeuitest.Host); host.M == nil {
					t.Fatal("the grid comparison requires the Windows GDI measurer")
				}
				v := s.view
				if out := os.Getenv("TOOLKIT_TEST_OUTPUT"); out != "" {
					if err := os.MkdirAll(out, 0755); err != nil {
						t.Fatal(err)
					}
					data, err := json.Marshal(map[string]interface{}{
						"cols": cols, "rows": rows, "cellWidth": v.cellW, "cellHeight": v.cellH,
						"consoleWidth": v.Bounds.W, "consoleHeight": v.Bounds.H,
					})
					if err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(filepath.Join(out, "native-"+tc.name+".json"), data, 0644); err != nil {
						t.Fatal(err)
					}
				}
				t.Logf("Native %s: %.0fx%.0f viewport, %s %.0f px, line height %.2f, scrollbar %t, %.1fx%.1f console, %.3fx%.3f cell, %dx%d visible, %dx%d first PTY",
					tc.name, tc.size.W, tc.size.H, v.font.Family, v.font.Size, v.look.LineHeight, v.look.Scrollbar, v.Bounds.W, v.Bounds.H, v.cellW, v.cellH, cols, rows, got.cols, got.rows)
			}
			if tc.split && w.paneFocus != 1 {
				t.Fatal("connection opened in the other pane")
			}
			prompt := "fixture-sw# "
			output := fmt.Sprintf("\x1b[2J\x1b[%d;1H%s\x1b[%d;1H", got.rows, prompt, got.rows)
			w.apply(&Batch{Next: 1, Events: []Event{{Seq: 1, SessionID: s.info.ID, Type: "output", Data: []byte(output)}}})
			u.Layout()
			if tc.name == "first" {
				nativeuitest.Render(t, u, tc.size, "terminal-prompt-bottom-dark")
			}
			if got.cols != cols || got.rows != rows {
				t.Fatalf("device opened %dx%d but its visible pane is %dx%d", got.cols, got.rows, cols, rows)
			}
			assertPromptAtBottom(t, s.view, prompt)
			// The same visible row is selected and copied, with no added rows
			// or cursor movements in the emulator or the device input stream.
			v := s.view
			y := v.inner.Y + (float64(rows)-.5)*v.cellH
			v.Event(w.x, &ui.Event{Kind: ui.MouseDown, Button: ui.ButtonLeft, Pos: ui.Point{X: v.inner.X, Y: y}})
			v.Event(w.x, &ui.Event{Kind: ui.MouseMove, Pos: ui.Point{X: v.inner.X + float64(len(prompt))*v.cellW, Y: y}})
			v.Event(w.x, &ui.Event{Kind: ui.MouseUp, Button: ui.ButtonLeft, Pos: ui.Point{X: v.inner.X + float64(len(prompt))*v.cellW, Y: y}})
			if got := v.SelectionText(); strings.TrimSpace(got) != strings.TrimSpace(prompt) {
				t.Fatalf("selected the wrong screen row: %q", got)
			}
			w.clearScrollback()
			assertPromptAtBottom(t, v, prompt)
			v.Write(w.x, []byte("\x1b[?1049h\x1b[Hfull-screen top"))
			if !v.Emu.AltScreen() || v.Emu.ScreenLine(0).String() != "full-screen top" {
				t.Fatal("full-screen cursor addressing changed")
			}
			v.Write(w.x, []byte("\x1b[?1049l"))
			assertPromptAtBottom(t, v, prompt)
			v.Write(w.x, []byte(strings.Repeat("\r\noutput", rows+8)))
			v.ScrollBy(-5)
			top := v.top
			v.Write(w.x, []byte("\r\nmore output"))
			if v.top != top {
				t.Fatal("output moved a deliberately scrolled-up view")
			}
			wire.mu.Lock()
			defer wire.mu.Unlock()
			if len(wire.unexpected) != 0 {
				t.Fatalf("unexpected network actions: %v", wire.unexpected)
			}
		})
	}
}

// Feed output may arrive together with its new SessionInfo, before any window
// layout. A cursor address beyond row 24 must not be clamped to the old default.
func TestFirstFeedUsesAdvertisedSizeBeforeLayout(t *testing.T) {
	w, _ := testWorkspace(t)
	w.apply(&Batch{Sessions: []SessionInfo{{ID: "early", Type: "ssh", State: "connected", Cols: 154, Rows: 37}},
		Events: []Event{{Seq: 1, SessionID: "early", Type: "output", Data: []byte("\x1b[37;1Hfixture-sw# ")}}})
	v := w.sessions["early"].view
	if c, r := v.Emu.Size(); c != 154 || r != 37 {
		t.Fatalf("first output decoded at %dx%d", c, r)
	}
	if _, y := v.Emu.Cursor(); y != 36 || v.Emu.ScreenLine(36).String() != "fixture-sw#" {
		t.Fatalf("first cursor address lost: row %d", y)
	}
}

func TestReconnectStartsWithResizedPane(t *testing.T) {
	for _, state := range []string{"closed", "error"} {
		t.Run(state, func(t *testing.T) {
			w, u := testWorkspace(t)
			w.apply(&Batch{Sessions: []SessionInfo{{ID: "fixture", Type: "ssh", State: state, Error: "The previous connection failed.", Cols: 80, Rows: 24}}})
			u.Resize(ui.Size{W: 1600, H: 1000})
			u.Layout()
			s := w.current()
			wire, pump := promptSizeAPI(t, w, u)
			w.reconnect(s)
			pump(func() bool { return s.info.State == "connected" })
			cols, rows := s.view.Emu.Size()
			got := wire.last()
			if got.path != "/api/terminals/fixture/reconnect" || got.cols != cols || got.rows != rows {
				t.Fatalf("reconnect geometry %+v, want %dx%d", got, cols, rows)
			}
			s.view.Write(w.x, []byte(fmt.Sprintf("\x1b[2J\x1b[%d;1Hfixture-sw# ", got.rows)))
			assertPromptAtBottom(t, s.view, "fixture-sw# ")
		})
	}
}

// Stopping a timer does not remove a callback it already posted. Replaying that
// old callback after reconnect must not send the former pane size to the new
// transport under its new ownership revision.
func TestReconnectInvalidatesAlreadyPostedResize(t *testing.T) {
	w, u := testWorkspace(t)
	w.apply(&Batch{Sessions: []SessionInfo{{ID: "fixture", Type: "ssh", State: "connected", Cols: 100, Rows: 30}}})
	u.Layout()
	s := w.current()
	wire, _ := promptSizeAPI(t, w, u)
	queue := make(chan func(), 64)
	w.shell.SetPost(func(fn func()) { queue <- fn })
	w.resized(s.info.ID, 80, 24)
	var stale func()
	select {
	case stale = <-queue:
	case <-time.After(5 * time.Second):
		t.Fatal("resize timer did not post its callback")
	}
	s.info.State = "closed"
	u.Resize(ui.Size{W: 1600, H: 1000})
	u.Layout()
	// The disconnected pane shows the welcome screen; the retained, hidden
	// console need not resize until reconnect computes the new transport grid.
	grid, ok := w.prospectivePaneSize(0, s.cfg, s)
	if !ok {
		t.Fatal("no prospective pane grid")
	}
	cols, rows := grid[0], grid[1]
	w.reconnect(s)
	select {
	case finished := <-queue:
		finished()
	case <-time.After(5 * time.Second):
		t.Fatal("reconnect did not complete")
	}
	if got := wire.last(); got.cols != cols || got.rows != rows || s.info.State != "connected" {
		t.Fatalf("reconnect failed: %+v, state %s", got, s.info.State)
	}
	stale()
	if s.lastSize != [2]int{cols, rows} {
		t.Fatalf("a queued old resize changed the new transport to %v", s.lastSize)
	}
}

func assertPromptAtBottom(t *testing.T, v *View, prompt string) {
	t.Helper()
	_, rows := v.Emu.Size()
	_, row := v.Emu.Cursor()
	if row != rows-1 || strings.TrimSpace(v.Emu.ScreenLine(row).String()) != strings.TrimSpace(prompt) {
		t.Fatalf("prompt at row %d of %d: %q", row+1, rows, v.Emu.ScreenLine(row).String())
	}
	canvas := &promptPositionCanvas{prefix: strings.TrimSpace(prompt), y: math.NaN()}
	v.Paint(&ui.Ctx{Theme: ui.Dark}, canvas)
	wantY := v.inner.Y + float64(rows-1)*v.cellH + (v.cellH-ui.LineHeight(v.font))/2
	if math.IsNaN(canvas.y) || math.Abs(canvas.y-wantY) > .01 {
		t.Fatalf("prompt painted at %v, want bottom row %v", canvas.y, wantY)
	}
}

type promptPositionCanvas struct {
	nullCanvas
	prefix string
	y      float64
}

func (c *promptPositionCanvas) Text(_ ui.Font, _ ui.Color, _, y float64, s string) {
	if strings.HasPrefix(s, c.prefix) {
		c.y = y
	}
}

type promptSizeRequest struct {
	path       string
	cols, rows int
}

type promptSizeWire struct {
	mu         sync.Mutex
	requests   []promptSizeRequest
	unexpected []string
}

func (w *promptSizeWire) last() promptSizeRequest {
	w.mu.Lock()
	defer w.mu.Unlock()
	for i := len(w.requests) - 1; i >= 0; i-- {
		if !strings.HasSuffix(w.requests[i].path, "/resize") {
			return w.requests[i]
		}
	}
	return promptSizeRequest{}
}

func promptSizeAPI(t *testing.T, w *Workspace, u *ui.UI) (*promptSizeWire, func(func() bool)) {
	t.Helper()
	wire := &promptSizeWire{}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		wire.mu.Lock()
		defer wire.mu.Unlock()
		if r.Method != "POST" || r.URL.Path != "/api/terminals" && r.URL.Path != "/api/terminals/fixture/reconnect" && !strings.HasSuffix(r.URL.Path, "/resize") {
			wire.unexpected = append(wire.unexpected, r.Method+" "+r.URL.Path)
			http.Error(rw, "unexpected request", http.StatusBadRequest)
			return
		}
		var size struct {
			Cols int `json:"cols"`
			Rows int `json:"rows"`
		}
		if err := json.NewDecoder(r.Body).Decode(&size); err != nil {
			http.Error(rw, err.Error(), http.StatusBadRequest)
			return
		}
		wire.requests = append(wire.requests, promptSizeRequest{r.URL.Path, size.Cols, size.Rows})
		_ = json.NewEncoder(rw).Encode(map[string]any{"session": SessionInfo{ID: "fixture", Type: "ssh", Host: "192.0.2.5", Port: 22, State: "connected", Cols: size.Cols, Rows: size.Rows}})
	}))
	t.Cleanup(srv.Close)
	w.api.E = engine.New(srv.URL, "token")
	w.shell.Engine = w.api.E
	queue := make(chan func(), 64)
	w.shell.SetPost(func(fn func()) { queue <- fn })
	t.Cleanup(func() {
		for _, s := range w.sessions {
			if s.resize != nil {
				s.resize.Stop()
			}
		}
	})
	return wire, func(done func() bool) {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for !done() {
			select {
			case fn := <-queue:
				fn()
				u.Layout()
			case <-deadline:
				t.Fatal("connection did not finish")
			}
		}
	}
}
