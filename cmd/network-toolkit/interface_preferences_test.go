package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"networktoolkit/internal/nativeui/appstate"
	"networktoolkit/internal/nativeui/engine"
)

// Each renderer uses the production state protocol against the same
// temporary settings file. Discard the app and its in-memory caches between
// renderers so this cannot pass by handing the original state back verbatim.
func TestInterfacePreferencesSurviveCrossInterfaceReopen(t *testing.T) {
	classic := testApplication(t)
	saved := requestApp(classic, "PUT", "/api/state", `{"theme":"light","uiScale":"125","terminalFontSize":18,"terminalConfirmClose":false,"terminalConfirmReconnectAll":false}`, true)
	if saved.Code != http.StatusOK {
		t.Fatalf("Classic state write: %d %s", saved.Code, saved.Body)
	}
	classic.stop()

	nativeEngine := newApplication(context.Background(), classic.dataPath)
	server := httptest.NewServer(nativeEngine)
	nativeEngine.host = server.Listener.Addr().String()
	post := make(chan func(), 16)
	native := appstate.New(engine.New(server.URL, nativeEngine.token), func(fn func()) { post <- fn })
	t.Cleanup(func() {
		native.Stop()
		server.Close()
		nativeEngine.stop()
	})
	wait := func(start func(func(error))) {
		t.Helper()
		done := make(chan error, 1)
		start(func(err error) { done <- err })
		timer := time.NewTimer(5 * time.Second)
		defer timer.Stop()
		for {
			select {
			case fn := <-post:
				fn()
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
				return
			case <-timer.C:
				t.Fatal("native state operation timed out")
			}
		}
	}
	wait(native.Load)
	if native.String("theme", "") != "light" || native.String("uiScale", "") != "125" ||
		native.Int("terminalFontSize", 0) != 18 || native.Bool("terminalConfirmClose", true) || native.Bool("terminalConfirmReconnectAll", true) {
		t.Fatal("reopening Native failed to load Classic's appearance and terminal preferences")
	}

	for key, value := range map[string]any{"theme": "dark", "uiScale": "100", "terminalFontSize": 16, "terminalConfirmClose": true} {
		if err := native.Set(key, value); err != nil {
			t.Fatal(err)
		}
	}
	wait(native.Flush)
	native.Stop()
	server.Close()
	nativeEngine.stop()

	reopened := newApplication(context.Background(), classic.dataPath)
	defer reopened.stop()
	reopened.host = classic.host
	loaded := requestApp(reopened, "GET", "/api/state", "", true)
	if loaded.Code != http.StatusOK {
		t.Fatalf("Classic state read: %d %s", loaded.Code, loaded.Body)
	}
	var got struct {
		Theme                       string `json:"theme"`
		UIScale                     string `json:"uiScale"`
		TerminalFontSize            int    `json:"terminalFontSize"`
		TerminalConfirmClose        *bool  `json:"terminalConfirmClose"`
		TerminalConfirmReconnectAll *bool  `json:"terminalConfirmReconnectAll"`
	}
	if err := json.Unmarshal(loaded.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Theme != "dark" || got.UIScale != "100" || got.TerminalFontSize != 16 ||
		got.TerminalConfirmClose == nil || !*got.TerminalConfirmClose || got.TerminalConfirmReconnectAll == nil || *got.TerminalConfirmReconnectAll {
		t.Fatalf("reopening Classic lost Native updates or a previously saved false value: %s", loaded.Body)
	}
}
