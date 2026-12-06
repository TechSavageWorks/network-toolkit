package terminal

import (
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/nativeuitest"
)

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
	shell := app.NewShell(nil, "0.0.0")
	w := NewWorkspace(shell)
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
