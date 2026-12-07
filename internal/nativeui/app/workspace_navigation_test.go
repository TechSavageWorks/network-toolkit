package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"networktoolkit/internal/nativeui/appstate"
	"networktoolkit/internal/nativeui/engine"
)

func TestWorkspaceNavigationRoundTrip(t *testing.T) {
	for _, page := range []string{"editor", "terminal", "local", "subnet", "dns", "reports"} {
		old, existed := pages[page]
		pages[page] = Page{Title: page}
		t.Cleanup(func() {
			if existed {
				pages[page] = old
			} else {
				delete(pages, page)
			}
		})
	}
	for _, tc := range []struct {
		name, seed, page, saved, local string
		enter                          string
	}{
		{"Classic editor", `{"activePage":"editor"}`, "editor", "editor", "", ""},
		{"Classic FTP client", `{"activePage":"ftp","fileTransferProtocol":"sftp","transferModes":{"ftp":"client"}}`, "sftp", "ftp", "", ""},
		{"Classic legacy SSH browser", `{"activePage":"sshbrowser"}`, "sftp", "sftp", "", ""},
		{"Classic TFTP", `{"activePage":"tftp"}`, "sftp", "tftp", "", ""},
		{"Classic packet capture", `{"activePage":"capture"}`, "capture", "capture", "", ""},
		{"Classic local selection", `{"activePage":"local","localTab":"wifi"}`, "local", "local", "wifi", ""},
		{"Legacy local page", `{"activePage":"routes"}`, "local", "local", "routes", ""},
		{"Native selection serializes", `{"activePage":"dns","utilityTab":"mac","listPreferences":{"reports":{"search":"fixture"}}}`, "dns", "subnet", "", "subnet"},
		{"Explicit early file wins", `{"activePage":"terminal"}`, "editor", "editor", "", "early-editor"},
		{"Obsolete page", `{"activePage":"toString"}`, "overview", "overview", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var saved map[string]json.RawMessage
			if err := json.Unmarshal([]byte(tc.seed), &saved); err != nil {
				t.Fatal(err)
			}
			requests := make(chan string, 10)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.URL.Path != "/api/state" {
					if req.Method != http.MethodGet && req.URL.Path != "/api/packet-captures/interfaces" {
						requests <- req.Method + " " + req.URL.Path
					}
					w.WriteHeader(http.StatusNotFound)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(saved)
			}))
			defer srv.Close()
			post := make(chan func(), 64)
			client := engine.New(srv.URL, "fixture")
			store := appstate.New(client, func(fn func()) { post <- fn })
			s := NewShell(nil, "test")
			s.Engine = client
			s.connectWorkspaceNavigation(store)
			if tc.enter == "early-editor" {
				s.Show("editor")
			}
			defer store.Stop()
			store.Load(nil)
			select {
			case fn := <-post:
				fn()
			case <-time.After(3 * time.Second):
				t.Fatal("workspace state was not delivered")
			}
			if s.Active != tc.page {
				t.Fatalf("active %q, want %q", s.Active, tc.page)
			}
			if tc.enter == "subnet" {
				s.Show(tc.enter)
				if store.String("utilityTab", "") != "mac" || string(store.Raw("listPreferences")) != `{"reports":{"search":"fixture"}}` {
					t.Fatal("navigation changed saved tool selection or filter")
				}
			}
			if tc.local != "" && store.String("localTab", "") != tc.local {
				t.Fatal("local tool selection changed")
			}
			if s.Active == "sftp" {
				v := s.built["sftp"].(*transferPage)
				if v.proto != tc.saved || store.String("fileTransferProtocol", "") != tc.saved {
					t.Fatalf("restored protocol %q, want %q", v.proto, tc.saved)
				}
				if tc.saved == "ftp" || tc.name == "Classic legacy SSH browser" {
					if got := v.mode(tc.saved); got != "client" {
						t.Fatalf("restored transfer mode %q, want client", got)
					}
				}
			}
			if tc.name == "Native selection serializes" || tc.name == "Explicit early file wins" {
				if got := store.String(workspacePageKey, ""); got != tc.saved {
					t.Errorf("saved route %q, want %q", got, tc.saved)
				}
			}
			select {
			case req := <-requests:
				t.Fatalf("restoring navigation unexpectedly requested %s", req)
			default:
			}
		})
	}
}
