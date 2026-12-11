package terminal

import (
	"encoding/json"
	"net/http"
	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/appstate"
	"strings"
	"sync"
	"testing"
)

// TestConnectWithSavedCredential: the form links a saved credential, the
// connection carries only its ID, and a Telnet password typed to save never
// reaches the connect request.
func TestConnectWithSavedCredential(t *testing.T) {
	var mu sync.Mutex
	var connects []map[string]any
	var saves []map[string]any
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		out := json.NewEncoder(w)
		switch {
		case r.URL.Path == "/api/credentials" && r.Method == "GET":
			out.Encode(map[string]any{"vault": map[string]any{"available": true, "state": "unlocked"}, "entries": []map[string]any{
				{"id": "c1", "name": "Core", "username": "admin", "kind": "password", "bindings": []map[string]any{{"protocol": "ssh", "host": "192.0.2.5", "port": 22, "username": "admin"}, {"protocol": "telnet", "host": "192.0.2.5", "port": 23, "username": "admin"}}},
				{"id": "k1", "name": "Key", "username": "ops", "kind": "ssh-key"},
			}})
		case r.URL.Path == "/api/credentials" && r.Method == "POST":
			saves = append(saves, body)
			out.Encode(map[string]any{"entry": map[string]any{"id": "c2", "name": body["name"], "username": body["username"], "kind": body["kind"], "bindings": body["bindings"]}})
		case r.URL.Path == "/api/terminals" && r.Method == "POST":
			connects = append(connects, body)
			out.Encode(map[string]any{"session": map[string]any{"id": "n1", "type": body["type"], "host": "192.0.2.5", "state": "connecting"}})
		default:
			out.Encode(map[string]any{})
		}
	})
	w, _, settle := engineWorkspace(t, h)
	settle()
	w.openConnect("ssh", &Config{Type: "ssh", Host: "192.0.2.5", Port: 22, AuthMethod: "password", TimeoutMs: 10000})
	f := w.cform
	if f == nil || f.credSel == nil {
		t.Fatal("no Saved credential field")
	}
	settle()
	if len(f.credSel.Options) != 3 {
		t.Fatalf("options %+v", f.credSel.Options)
	}
	f.applyCredential("c1")
	if f.draft.Username != "admin" || f.draft.AuthMethod != "password" || !strings.Contains(f.credStatus.Text, "linked") {
		t.Fatalf("draft %+v status %q", f.draft, f.credStatus.Text)
	}
	f.password.SetValue("typed-but-unused")
	f.submit()
	settle()
	mu.Lock()
	if len(connects) != 1 || connects[0]["credentialId"] != "c1" || connects[0]["password"] != nil {
		t.Fatalf("connect %+v", connects)
	}
	mu.Unlock()

	// Telnet: only password credentials are offered; a typed password is for saving.
	w.openConnect("telnet", &Config{Type: "telnet", Host: "192.0.2.5", Port: 23, TimeoutMs: 10000})
	f = w.cform
	if len(f.credSel.Options) != 2 {
		t.Fatalf("telnet options %+v", f.credSel.Options)
	}
	f.draft.Username = "netops"
	f.password.SetValue("fixture-telnet")
	f.saveCredential()
	settle()
	mu.Lock()
	if len(saves) != 1 || saves[0]["secret"] != "fixture-telnet" || saves[0]["kind"] != "password" {
		t.Fatalf("save %+v", saves)
	}
	mu.Unlock()
	if f.draft.CredentialID != "c2" || f.password.Value != "" {
		t.Fatalf("after save: %q %q", f.draft.CredentialID, f.password.Value)
	}
	// An unapproved destination stops the connection with the page's message.
	f.draft.CredentialID = "c1"
	f.draft.Host = "192.0.2.77"
	f.submit()
	if !strings.Contains(f.errLbl.Text, "not approved") {
		t.Fatalf("error %q", f.errLbl.Text)
	}
}

func TestSerialFormProfilePasswordLink(t *testing.T) {
	var locked bool
	var recordName string
	var writes int
	var mu sync.Mutex
	var requests []map[string]any
	h := http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		out := json.NewEncoder(rw)
		switch r.URL.Path {
		case "/api/credentials":
			if r.Method == "POST" {
				var row map[string]any
				json.NewDecoder(r.Body).Decode(&row)
				if locked || (writes == 0 && row["secret"] != "synthetic-create") || (writes == 1 && (row["id"] != "ref1" || row["secret"] != "synthetic-edit")) {
					t.Error("unexpected vault operation")
				}
				writes++
				recordName, _ = row["name"].(string)
				out.Encode(map[string]any{"entry": map[string]any{"id": "ref1", "name": recordName, "kind": "password"}})
				return
			}
			if locked {
				out.Encode(map[string]any{"vault": map[string]any{"available": true, "state": "locked"}})
				return
			}
			entries := []map[string]any{{"id": "key1", "kind": "ssh-key"}}
			if recordName != "" {
				entries = append(entries, map[string]any{"id": "ref1", "kind": "password", "name": recordName})
			}
			out.Encode(map[string]any{"vault": map[string]any{"available": true, "state": "unlocked"}, "entries": entries})
		case "/api/terminals/serial-ports":
			out.Encode(map[string]any{"ports": []map[string]any{{"name": "COM5", "description": "Synthetic adapter"}, {"name": "COM9"}}})
		case "/api/terminals":
			if r.Method == "POST" {
				var body map[string]any
				json.NewDecoder(r.Body).Decode(&body)
				requests = append(requests, body)
				out.Encode(map[string]any{"session": map[string]any{"id": "serial1", "type": "serial", "state": "connected"}})
				return
			}
			out.Encode(map[string]any{})
		default:
			if strings.Contains(r.URL.Path, "/input") || strings.Contains(r.URL.Path, "/resolve") {
				t.Error("unexpected credential or terminal input request")
			}
			out.Encode(map[string]any{})
		}
	})
	w, u, settle := engineWorkspace(t, h)
	state := *w.app
	state.State = appstate.New(nil, w.shell.Post)
	w.app = &state
	w.openConnect("serial", nil)
	settle()
	f := w.cform
	var port *ui.TextField
	var manager *ui.Button
	ui.Walk(f.fields, func(widget ui.Widget) bool {
		if b, ok := widget.(*ui.Button); ok && b.Text == "Password manager" {
			manager = b
		}
		if tf, ok := widget.(*ui.TextField); ok && tf.Label == "Serial port" {
			port = tf
		}
		return true
	})
	if port == nil || manager == nil || len(port.Choices) != 2 || len(f.credSel.Options) != 1 {
		t.Fatal("missing serial controls")
	}
	p := ui.Point{X: port.Bounds.Right() - 10, Y: port.Bounds.Y + port.Bounds.H/2}
	u.Dispatch(&ui.Event{Kind: ui.MouseDown, Button: ui.ButtonLeft, Pos: p})
	u.Dispatch(&ui.Event{Kind: ui.MouseUp, Button: ui.ButtonLeft, Pos: p})
	u.Layout()
	ov := u.Overlays()
	menu, ok := ov[len(ov)-1].Widget.(*ui.Menu)
	if !ok {
		t.Fatal("port arrow did not open choices")
	}
	p = ui.Point{X: menu.Bounds.X + 20, Y: menu.Bounds.Y + 15}
	u.Dispatch(&ui.Event{Kind: ui.MouseDown, Button: ui.ButtonLeft, Pos: p})
	u.Dispatch(&ui.Event{Kind: ui.MouseUp, Button: ui.ButtonLeft, Pos: p})
	if f.draft.SerialPort != "COM5" {
		t.Fatal("mouse selection did not update port")
	}
	manager.OnClick()
	settle()
	ov = u.Overlays()
	if len(ov) < 2 {
		t.Fatal("Password manager did not open from Serial")
	}
	managerWidget := ov[len(ov)-1].Widget
	managerControl := func(button string, name, secret string) {
		t.Helper()
		var action *ui.Button
		ui.Walk(managerWidget, func(widget ui.Widget) bool {
			if field, ok := widget.(*ui.TextField); ok && name != "" {
				if field.Placeholder == "Core switch admin" {
					field.SetValue(name)
				}
				if field.Password {
					if field.Value != "" {
						t.Fatal("vault returned existing secret")
					}
					field.SetValue(secret)
				}
			}
			if b, ok := widget.(*ui.Button); ok && b.Text == button {
				action = b
			}
			return true
		})
		if action == nil {
			t.Fatalf("missing manager action %s", button)
		}
		action.OnClick()
		settle()
	}
	managerControl("Save credential", "Synthetic console", "synthetic-create")
	managerControl("Edit", "", "")
	managerControl("Save credential", "Updated console", "synthetic-edit")
	managerControl("Done", "", "")
	if len(f.credSel.Options) != 2 || !strings.Contains(f.credSel.Options[1].Text, "Updated console") {
		t.Fatal("edited password unavailable in Serial")
	}

	f.credSel.OnChange("ref1")
	f.name.SetValue("Synthetic console profile")
	f.saveProfile()
	profiles := w.profiles()
	if len(profiles) != 1 || profiles[0].Config.CredentialID != "ref1" {
		t.Fatal("password link missing from saved profile")
	}
	if strings.Contains(string(w.store().Raw("terminalProfiles")), "synthetic-") {
		t.Fatal("profile stored secret material")
	}
	f.d.Close()
	row := libRow{s: w.sidebar, p: profiles[0], kind: "saved"}
	row.openIt()
	settle()
	f = w.cform
	if f == nil || f.credSel.Value != "ref1" {
		t.Fatal("missing saved link after reopen")
	}
	f.credSel.OnChange("")
	f.d.Close()
	row.openIt()
	settle()
	f = w.cform
	if f.credSel.Value != "ref1" {
		t.Fatal("cancel modified profile")
	}
	mu.Lock()
	locked = true
	mu.Unlock()
	w.creds().Refresh(nil)
	settle()
	if !f.credSel.Disabled || f.draft.CredentialID != "ref1" {
		t.Fatal("locked vault lost the link")
	}
	mu.Lock()
	n := len(requests)
	mu.Unlock()
	if n != 0 {
		t.Fatal("preparing serial profile opened a connection")
	}
	f.submit()
	settle()
	mu.Lock()
	defer mu.Unlock()
	if len(requests) != 1 || requests[0]["type"] != "serial" || requests[0]["serialPort"] != "COM5" {
		t.Fatal("manual Serial connection missing")
	}
	for _, k := range []string{"password", "username", "credentialId", "privateKey", "passphrase"} {
		if _, ok := requests[0][k]; ok {
			t.Fatalf("serial connection included %s", k)
		}
	}
}
