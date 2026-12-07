package tools

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/engine"
	"networktoolkit/internal/nativeui/nativeuitest"
)

func TestUpdateCleanupControls(t *testing.T) {
	var shows, retries atomic.Int32
	routes := settingsRoutes()
	status := routes["/api/updates/status"].(map[string]any)
	status["cleanup"] = map[string]any{"pending": true, "message": "Cleanup pending", "files": []any{map[string]any{"id": "only-server-file", "path": `C:\synthetic folder\preserved.exe`}}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/updates/cleanup-show":
			var body map[string]string
			if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&body) != nil || len(body) != 1 || body["id"] != "only-server-file" {
				t.Error("reveal did not use just the server file ID")
			}
			shows.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
		case "/api/updates/cleanup-retry":
			var body map[string]any
			if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&body) != nil || len(body) != 0 {
				t.Error("retry supplied deletion authority")
			}
			retries.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"supported": true, "cleanup": map[string]any{"pending": false, "message": "Update cleanup completed. The current app and rollback copy were kept."}})
		default:
			_ = json.NewEncoder(w).Encode(routes[r.URL.Path])
		}
	}))
	defer server.Close()
	nativeuitest.LoadIcons(t)
	h := newSVGHarness(t, engine.New(server.URL, "tok"))
	e := envOf(h.shell)
	defer delete(updaters, e)
	h.shell.Show("overview")
	h.pump(func() bool { h.painted(); return lastCtx != nil && e.app.State.Loaded() && e.app.Jobs.Online() })
	e.openAppSettings("updates")
	defer openSettings.dlg.Close()
	h.pump(func() bool { return findBtnIn(openSettings.dlg, "Show file in folder") != nil })
	for _, theme := range []ui.Theme{ui.Dark, ui.Light} {
		h.ui.SetTheme(theme)
		h.painted()
		nativeuitest.Render(t, h.ui, ui.Size{W: 1280, H: 800}, "update-cleanup-"+theme.Name)
	}
	show := findBtnIn(openSettings.dlg, "Show file in folder")
	if show.Disabled {
		t.Fatal("reveal disabled for pending file")
	}
	show.OnClick()
	h.pump(func() bool { return !e.updater().busy && shows.Load() == 1 })
	retry := findBtnIn(openSettings.dlg, "Retry cleanup")
	if retry == nil || retry.Disabled {
		t.Fatal("retry unavailable")
	}
	retry.OnClick()
	h.pump(func() bool { return !e.updater().busy && retries.Load() == 1 })
	if findBtnIn(openSettings.dlg, "Retry cleanup") != nil || !strings.Contains(h.painted(), "Update cleanup completed.") {
		t.Fatal("cleanup result did not replace pending controls")
	}
}
