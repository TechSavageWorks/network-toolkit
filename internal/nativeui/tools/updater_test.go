package tools

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"networktoolkit/internal/nativeui/engine"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	ui "networktoolkit/internal/nativeui"
)

// posCanvas records where each text and filled shape is painted.
type posCanvas struct {
	textCanvas
	at    map[string]float64
	fills []ui.Rect
}

func (c *posCanvas) Text(f ui.Font, col ui.Color, x, y float64, s string) {
	if c.at == nil {
		c.at = map[string]float64{}
	}
	if _, ok := c.at[s]; !ok {
		c.at[s] = x
	}
	c.textCanvas.Text(f, col, x, y, s)
}
func (c *posCanvas) FillRoundRect(r ui.Rect, _ float64, _ ui.Color) { c.fills = append(c.fills, r) }

func findBtnIn(w ui.Widget, text string) *xbtn {
	if b, ok := w.(*xbtn); ok && b.Text == text {
		return b
	}
	for _, c := range w.Base().Children {
		if b := findBtnIn(c, text); b != nil {
			return b
		}
	}
	return nil
}

// The notice's buttons sit at its far right, as .notice.row's flex:1
// message puts them in Classic (owner report on 1.21.129).
func TestUpdateNoticeButtonsSitAtTheRight(t *testing.T) {
	h := newHarness(t, fakeEngine(t, settingsRoutes()))
	e := envOf(h.shell)
	defer delete(updaters, e)
	h.shell.Show("overview")
	h.pump(func() bool { h.painted(); return lastCtx != nil && e.app.State.Loaded() && e.app.Jobs.Online() })
	u := e.updater()
	u.load(false)
	h.pump(func() bool { return strings.Contains(h.painted(), "is available.") })
	later := findBtnIn(h.shell, "Remind me tomorrow")
	if later == nil {
		t.Fatal("no Remind me tomorrow button")
	}
	main := findBtnIn(h.shell, "See what's new")
	var box ui.Widget
	var walk func(w ui.Widget) bool
	walk = func(w ui.Widget) bool {
		for _, c := range w.Base().Children {
			if c == ui.Widget(later) {
				return true
			}
			if walk(c) {
				if box == nil {
					box = w
				}
				return true
			}
		}
		return false
	}
	walk(h.shell)
	if box == nil {
		t.Fatal("button not found in the tree")
	}
	// box is the row that holds the message and both buttons.
	row := box.Base()
	right := later.Bounds.X + later.Bounds.W
	if gap := row.Bounds.X + row.Bounds.W - right; gap > 1 {
		t.Fatalf("Remind me tomorrow ends %.0f px before the row's end", gap)
	}
	if main.Bounds.X < row.Bounds.X+row.Bounds.W/2 {
		t.Fatalf("See what's new starts at %.0f, in the left half of a row %.0f..%.0f", main.Bounds.X, row.Bounds.X, row.Bounds.X+row.Bounds.W)
	}
}

// The indeterminate bar keeps one clock while its drawing is rebuilt, and
// its segment stays inside the track.
func TestUpdateProgressSlidesSmoothly(t *testing.T) {
	h := newHarness(t, fakeEngine(t, settingsRoutes()))
	e := envOf(h.shell)
	defer delete(updaters, e)
	u := e.updater()
	u.progress = &updateProgress{Phase: "installing", Version: "1.21.111"}
	paint := func() (ui.Rect, []ui.Rect) {
		w := u.progressWidget()
		x := &ui.Ctx{Theme: ui.Dark, Host: &testHost{}}
		ui.MeasureOf(x, w, ui.Size{W: 500, H: 1e9})
		w.Layout(x, ui.Rect{X: 20, Y: 0, W: 500, H: 60})
		c := &posCanvas{}
		w.Paint(x, c)
		var track ui.Rect
		var bar *ui.Fixed
		var find func(w ui.Widget)
		find = func(w ui.Widget) {
			if f, ok := w.(*ui.Fixed); ok {
				bar = f
			}
			for _, k := range w.Base().Children {
				find(k)
			}
		}
		find(w)
		track = bar.Bounds
		return track, c.fills
	}
	paint()
	start := u.animStart
	time.Sleep(20 * time.Millisecond)
	for i := 0; i < 40; i++ {
		track, fills := paint()
		if u.animStart != start {
			t.Fatal("the bar's clock restarted when its drawing was rebuilt")
		}
		for _, f := range fills {
			if f.X < track.X-0.01 || f.X+f.W > track.X+track.W+0.01 {
				t.Fatalf("segment %+v leaves track %+v", f, track)
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if track, _ := paint(); track.H != 9 {
		t.Fatalf("bar is %.0f px high, Classic's is 9", track.H)
	}
	u.progress = &updateProgress{Phase: "restarting", Version: "1.21.111"}
	paint()
	if u.animStart == start {
		t.Fatal("a new phase should start its own slide")
	}
}

// The install prompt names what the restart would lose instead of a general
// "Save your work", and says nothing when nothing is at risk.
func TestInstallPromptNamesOpenWork(t *testing.T) {
	r := settingsRoutes()
	r["/api/updates/status"].(map[string]any)["staged"] = map[string]any{"version": "1.21.111"}
	h := newHarness(t, fakeEngine(t, r))
	e := envOf(h.shell)
	defer delete(updaters, e)
	h.shell.Show("overview")
	h.pump(func() bool { h.painted(); return lastCtx != nil && e.app.State.Loaded() && e.app.Jobs.Online() })
	u := e.updater()
	u.load(false)
	h.pump(func() bool { return u.data != nil && u.data.Staged != nil })
	lost, kept := []string{"notes.txt (unsaved changes)"}, 0
	h.shell.InstallReview = append(h.shell.InstallReview, func() ([]string, int) { return lost, kept })
	for _, c := range []struct {
		lost []string
		kept int
		want string
	}{
		{[]string{"notes.txt (unsaved changes)"}, 0, "Save or close these Text Editor documents first: notes.txt (unsaved changes)."},
		{nil, 2, "The 2 open Text Editor documents, with any unsaved changes, reopen after the restart."},
		{nil, 0, ""},
	} {
		lost, kept = c.lost, c.kept
		u.confirmInstall("1.21.111")
		p := h.painted()
		if strings.Contains(p, "Save your work before restarting") || c.want != "" && !strings.Contains(p, c.want) {
			t.Fatalf("want %q in %q", c.want, p)
		}
		if c.want == "" && strings.Contains(p, "Text Editor documents") {
			t.Fatal("named documents with none open")
		}
		u.installDlg.Close()
	}
}

// Check the live scheduler path on Terminal before anyone opens Settings.
// The feed moves from no update at startup to a beta while the app is open.
func TestNativeAutomaticBetaBannerOnWindowReturn(t *testing.T) {
	var checks atomic.Int32
	routes := settingsRoutes()
	routes["/api/state"] = map[string]any{"appUpdatePreferences": map[string]any{"enabled": true, "beta": true}}
	routes["/api/updates/status"] = map[string]any{"currentVersion": "1.21.149", "supported": true, "channel": "beta"}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/updates/check" && r.Method == http.MethodPost {
			var req map[string]string
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req["channel"] != "beta" {
				t.Errorf("automatic check ignored the saved beta channel: %v (%v)", req, err)
			}
			ready := checks.Add(1) > 1
			v := map[string]any{"currentVersion": "1.21.149", "supported": true, "channel": "beta", "hasUpdate": ready}
			if ready {
				v["latest"] = map[string]any{"version": "1.21.150", "beta": true}
			}
			_ = json.NewEncoder(w).Encode(v)
			return
		}
		v, ok := routes[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(v)
	}))
	t.Cleanup(server.Close)
	autoUpdates = true
	defer func() { autoUpdates = false }()
	h := newHarness(t, engine.New(server.URL, "tok"))
	e := envOf(h.shell)
	u := e.updater()
	defer func() {
		u.nextGen()
		if u.timer != nil {
			u.timer.Stop()
		}
		delete(updaters, e)
	}()
	h.shell.Show("terminal")
	h.pump(func() bool { return checks.Load() == 1 && u.lastResult == "ok" && !u.running })
	if strings.Contains(h.painted(), "1.21.150 is available") {
		t.Fatal("banner appeared before release")
	}
	if h.shell.OnWindowFocus == nil {
		t.Fatal("native window focus is disconnected")
	}
	h.shell.OnWindowFocus()
	if u.nextAt.Before(time.Now().Add(5 * time.Minute)) {
		t.Fatal("fresh window focus needlessly rescheduled the check")
	}
	u.lastAttempt = time.Now().Add(-updateFreshness - time.Minute)
	h.shell.OnWindowFocus()
	h.pump(func() bool { return checks.Load() == 2 && !u.running && findBtnIn(h.shell, "See what's new") != nil })
	if !strings.Contains(h.painted(), "Network Toolkit 1.21.150 is available") {
		t.Fatal("automatic check did not paint the banner over Terminal")
	}
	if openSettings != nil && openSettings.e == e {
		t.Fatal("banner needed Settings to open")
	}
}

func TestUpdateNamingWarningOpensExactSettings(t *testing.T) {
	r := settingsRoutes()
	status := r["/api/updates/status"].(map[string]any)
	status["executable"].(map[string]any)["warning"] = "A fixture blocks update filename setup."
	h := newHarness(t, fakeEngine(t, r))
	e := envOf(h.shell)
	h.shell.Show("overview")
	h.painted()
	defer func() {
		if openSettings != nil && openSettings.e == e {
			openSettings.dlg.Close()
		}
		delete(updaters, e)
	}()
	u := e.updater()
	u.load(false)
	var button *ui.Button
	h.pump(func() bool {
		if !strings.Contains(h.painted(), "Open Updates") {
			return false
		}
		for _, ov := range h.ui.Overlays() {
			var find func(ui.Widget)
			find = func(w ui.Widget) {
				if b, ok := w.(*ui.Button); ok && b.Text == "Open Updates" {
					button = b
				}
				for _, kid := range w.Base().Children {
					find(kid)
				}
			}
			find(ov.Widget)
		}
		return button != nil
	})
	button.OnClick()
	h.pump(func() bool {
		return openSettings != nil && openSettings.e == e && strings.Contains(h.painted(), "A fixture blocks update filename setup.")
	})
}
