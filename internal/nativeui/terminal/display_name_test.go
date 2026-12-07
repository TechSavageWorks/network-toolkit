package terminal

import (
	"encoding/json"
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/appstate"
	"networktoolkit/internal/nativeui/nativeuitest"
)

// Engine-less fixtures normally share the nil engine's settings. These tests
// change Saved, Recent, layout and prompt caches, so isolate their store.
func labelTestWorkspace() *Workspace {
	shell := app.NewShell(nil, "0.0.0")
	w := NewWorkspace(shell)
	state := *w.app
	state.State = appstate.New(nil, shell.Post)
	w.app = &state
	return w
}

func TestClassicDisplayPromptNames(t *testing.T) {
	for _, tc := range []struct{ line, previous, want string }{
		{"7300#", "", "7300"},
		{"EDGE-01(config-if)#", "", "EDGE-01"},
		{"operator@EDGE-01>", "", "EDGE-01"},
		{"operator@LINUX-01:~/work$", "", "LINUX-01"},
		{"operator@LINUX-01 ~ %", "", "LINUX-01"},
		{"[operator@EDGE-01] /ip/route<SAFE>", "", "EDGE-01"},
		{"[Expert@FW-01:0]#", "", "FW-01"},
		{`[SERVER-01]: PS C:\tools>`, "", "SERVER-01"},
		{"RP/0/RP0/CPU0:EDGE-01(config)#", "", "EDGE-01"},
		{"*A:EDGE-01>config>router#", "", "EDGE-01"},
		{"cluster1::*>", "", "cluster1"},
		{"(EDGE-01) [mynode] (config) #", "", "EDGE-01"},
		{"FW-01 (global) #", "", "FW-01"},
		{"config(FW-01)#", "", "FW-01"},
		{"operator@BIGIP-01(Active)(/Common)(tmos.net)#", "", "BIGIP-01"},
		{"* Slot-1 Stack.3 #", "", "Stack"},
		{"X440G2-24t-10G4.4 #", "", "X440G2-24t-10G4"},
		{"<EDGE-01>", "", "EDGE-01"},
		{"[EDGE-01-vlan100]", "EDGE-01", "EDGE-01"},
		{"EDGE-01/admin/pri/act(config)#", "EDGE-01", "EDGE-01"},
		{"[EDGE-01-vlan100]", "", ""},
		{"EDGE-01/admin/pri/act(config)#", "", ""},
		{"console>", "", ""},
		{"auditor>", "", ""},
		{"LOADER-A>", "", ""},
		{"switch(boot)#", "", ""},
		{"bash-5.2$", "", ""},
		{"192.0.2.9#", "", ""},
		{"EDGE-01# show interfaces", "", ""},
		{"Password:", "", ""},
		{"EDGE-01\x1b#", "", ""},
	} {
		if got := parseDisplayPrompt(tc.line, tc.previous); got != tc.want {
			t.Errorf("%q (previous %q): got %q, want %q", tc.line, tc.previous, got, tc.want)
		}
	}
}

func TestNativeDisplayNameReadsStablePromptAndKeepsManualName(t *testing.T) {
	w := labelTestWorkspace()
	h := nativeuitest.NewHost()
	h.Timers = true
	u := ui.NewUI(ui.Dark, h, w)
	u.Resize(ui.Size{W: 1100, H: 660})
	info := SessionInfo{ID: "a", Type: "ssh", Host: "192.0.2.27", Port: 22, State: "connected", Label: "SSH 192.0.2.27:22", LabelSource: "default"}
	w.apply(&Batch{Sessions: []SessionInfo{info}, Events: []Event{{Seq: 1, SessionID: "a", Type: "output", Data: []byte("SW-TEST-01# ")}}})
	s := w.current()
	if name, _ := w.sessionLabels(s); name == "SW-TEST-01" {
		t.Fatal("prompt was not debounced")
	}
	h.Fire()
	if name, sub := w.sessionLabels(s); name != "SW-TEST-01" || sub != info.Host {
		t.Fatalf("wrong display: %q / %q", name, sub)
	}
	if got := w.rememberedDisplay(info); got != "SW-TEST-01" {
		t.Fatalf("shared cache returned %q", got)
	}
	different := info
	different.Port = 2222
	if w.rememberedDisplay(different) != "" {
		t.Fatal("cache crossed a connection boundary")
	}
	info.ManualName, info.Label, info.NameExplicit, info.LabelSource = "My test switch", "My test switch", true, "manual"
	w.upsert(info)
	if name, sub := w.sessionLabels(s); name != "My test switch" || sub != info.Host {
		t.Fatalf("manual name lost: %q / %q", name, sub)
	}
	info.ManualName, info.Label, info.NameExplicit, info.LabelSource = "", "SSH 192.0.2.27:22", false, "default"
	w.upsert(info)
	w.apply(&Batch{Events: []Event{{Seq: 2, SessionID: "a", Type: "output", Data: []byte("\r\x1b[2K\x1b[8mHIDDEN#\x1b[0m ")}}})
	h.Fire()
	if name, _ := w.sessionLabels(s); name != "SW-TEST-01" {
		t.Fatalf("a hidden prompt displaced the known name: %q", name)
	}
}

func TestNativeDisplayNamesAcrossProfilesAndSnapshots(t *testing.T) {
	w := labelTestWorkspace()
	info := SessionInfo{ID: "a", Type: "ssh", Host: "192.0.2.28", Port: 22, Username: "netops", LabelSource: "default", State: "connected"}
	s := w.upsert(info)
	nameIs := func(want string) {
		t.Helper()
		name, sub := w.sessionLabels(s)
		if name != want || (name != info.Host && sub != info.Host) {
			t.Fatalf("label = %q / %q, want %q", name, sub, want)
		}
	}
	set := func(key, raw string) {
		t.Helper()
		if err := w.store().Set(key, json.RawMessage(raw)); err != nil {
			t.Fatal(err)
		}
	}
	nameIs(info.Host)
	s.promptDisplayName = "LEARNED-1"
	set("terminalRecent", `[{"id":"r","type":"ssh","host":"192.0.2.28","port":22,"username":"netops","name":"Rack recent","nameExplicit":true}]`)
	nameIs("Rack recent")
	set("terminalProfiles", `[{"id":"p","type":"ssh","host":"192.0.2.28","port":22,"username":"netops","name":"Rack saved","nameExplicit":true}]`)
	nameIs("Rack saved")
	info.NameRevision, info.ManualName, info.NameExplicit, info.LabelSource = 2, "Renamed in this window", true, "manual"
	w.upsert(info)
	nameIs("Renamed in this window")
	info.NameRevision, info.ManualName, info.NameExplicit, info.LabelSource = 3, "", false, "default"
	w.upsert(info)
	nameIs("LEARNED-1")
	info.ProfileID = "p"
	w.upsert(info)
	set("terminalProfiles", `[{"id":"p","type":"ssh","host":"192.0.2.28","port":22,"username":"netops","name":"192.0.2.28","nameExplicit":false}]`)
	nameIs("LEARNED-1")
	info.State = "disconnected"
	w.upsert(info)
	info.State = "connected"
	w.upsert(info)
	nameIs("LEARNED-1")

	// Reuse the validated promptName field shared with Classic.
	snap, err := w.capture(s)
	if err != nil {
		t.Fatal(err)
	}
	var wire struct {
		PromptName string `json:"promptName"`
	}
	b, err := json.Marshal(snap)
	if err != nil || json.Unmarshal(b, &wire) != nil || wire.PromptName != "LEARNED-1" {
		t.Fatalf("missing wire name: %q", wire.PromptName)
	}
	var view app.ViewInfo
	w.dv.view = &view
	s.promptDisplayName = ""
	if err := w.restore(s, snap); err != nil {
		t.Fatal(err)
	}
	nameIs("LEARNED-1")
	s.promptDisplayName = "IN-DETACHED-2"
	w.saveDisplayName(s)
	if w.rememberedDisplay(info) == "IN-DETACHED-2" {
		t.Fatal("detached window wrote shared cache")
	}
	snap, err = w.capture(s)
	if err != nil {
		t.Fatal(err)
	}
	w.dv.view = nil
	s.promptDisplayName = "LEARNED-1"
	if err := w.restore(s, snap); err != nil {
		t.Fatal(err)
	}
	w.saveDisplayName(s)
	nameIs("IN-DETACHED-2")
	if got := w.rememberedDisplay(info); got != "IN-DETACHED-2" {
		t.Fatalf("returned label was not saved: %q", got)
	}
	snap.PromptName = "bad\nname"
	if err := w.restore(s, snap); err != nil {
		t.Fatal(err)
	}
	nameIs("IN-DETACHED-2")
}

type labelPaint struct {
	nullCanvas
	text map[string]struct{ x, y, size float64 }
}

func (c *labelPaint) Text(f ui.Font, _ ui.Color, x, y float64, value string) {
	c.text[value] = struct{ x, y, size float64 }{x, y, f.Size}
}

func TestNativePaintsClassicTerminalLabels(t *testing.T) {
	nativeuitest.LoadIcons(t)
	// Same four identities and cursor lines as terminal-prompt-labels127.browser.cjs.
	for _, theme := range []ui.Theme{ui.Dark, ui.Light} {
		h := nativeuitest.NewHost()
		h.Timers = true
		w := labelTestWorkspace()
		u := ui.NewUI(theme, h, w)
		size := ui.Size{W: 1440, H: 950}
		u.Resize(size)
		infos := []SessionInfo{
			{ID: "one", Type: "ssh", Host: "192.0.2.5", Port: 22, Username: "operator", State: "connected", ProfileID: "profile-one"},
			{ID: "two", Type: "ssh", Host: "192.0.2.6", Port: 22, Username: "operator", State: "connected"},
			{ID: "three", Type: "ssh", Host: "192.0.2.7", Port: 22, Username: "operator", State: "connected"},
			{ID: "four", Type: "ssh", Host: "192.0.2.8", Port: 22, Username: "operator", State: "connected"},
		}
		if err := w.store().Set("terminalProfiles", json.RawMessage(`[{"id":"profile-one","type":"ssh","host":"192.0.2.5","port":22,"username":"operator","name":"Custom West"}]`)); err != nil {
			t.Fatal(err)
		}
		lines := []string{"Ordinary synthetic output\r\n\x1b[32mEDGE-SW01(config-if)#\x1b[0m ", "7300# ", "\x1b[32moperator@LAB-PRINTER:~$\x1b[0m ", "Unrecognized ordinary output\r\n"}
		batch := Batch{Sessions: infos}
		for i, info := range infos {
			batch.Events = append(batch.Events, Event{Seq: uint64(i + 1), SessionID: info.ID, Type: "output", Data: []byte(lines[i])})
		}
		w.apply(&batch)
		h.Fire()
		for _, mode := range []string{"single", "columns", "detached"} {
			if mode == "columns" {
				w.setLayout(Layout{Kind: mode, ColumnRatio: .5, RowRatio: .5})
			}
			if mode == "detached" {
				w.dv.view = &app.ViewInfo{ID: "synthetic-label-workspace"}
				w.dv.workspace, w.dv.ready = true, true
				for _, info := range infos {
					w.setOwner(info.ID, viewOwner{ViewID: w.dv.view.ID, Revision: 1})
				}
				w.applyViewMode()
			}
			u.Layout()
			c := &labelPaint{text: make(map[string]struct{ x, y, size float64 })}
			w.tabs.Paint(w.x, c)
			for i, name := range []string{"Custom West", "7300", "LAB-PRINTER", "192.0.2.8"} {
				label, ok := c.text[name]
				if !ok {
					t.Fatalf("%s %s: tab did not paint %q: %v", theme.Name, mode, name, c.text)
				}
				if name != infos[i].Host {
					addr, ok := c.text[infos[i].Host]
					if !ok || addr.x != label.x || addr.y <= label.y || addr.size >= label.size {
						t.Fatalf("%s %s: address placement %v under %v", theme.Name, mode, addr, label)
					}
				}
			}
			shortWidth := w.tabs.TabRect(w.x, 0).W
			info := infos[3]
			info.NameExplicit, info.ManualName, info.LabelSource = true, "An unusually long manual label for the fourth terminal", "manual"
			w.upsert(info)
			longWidth := w.tabs.TabRect(w.x, 3).W
			if shortWidth != 200 || longWidth <= shortWidth || longWidth > 255 {
				t.Fatalf("%s %s: terminal tab widths short=%v long=%v", theme.Name, mode, shortWidth, longWidth)
			}
			w.upsert(infos[3])
			nativeuitest.Render(t, u, size, "terminal-prompt-labels-"+mode+"-"+theme.Name)
		}
	}
}
