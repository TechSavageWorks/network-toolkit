package app

import (
	"strings"
	"testing"

	ui "networktoolkit/internal/nativeui"
)

func TestNativeFileClipboardCopiesAcrossPanesAndRejectsStaleRemote(t *testing.T) {
	for _, tc := range []struct {
		name, from, to, action string
		stale                  bool
	}{
		{name: "local to remote", from: "local", to: "remote", action: "upload"},
		{name: "remote to local", from: "remote", to: "local", action: "download"},
		{name: "stale remote source", from: "remote", to: "local", stale: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newTransferHarness(t, ui.Dark)
			h.page.setMode("client")
			c := h.page.views["ssh"].c
			c.cfg.Host, c.cfg.Username, c.cfg.Fingerprint = "192.0.2.12", "operator", "SHA256:exampleexampleexample"
			c.cfg.password = "fictional"
			c.connect()
			h.settle("connection", func() bool { return c.connected && c.remote.loaded && c.local.loaded })
			row := func(side string) ui.Point {
				b := c.pane(side).lists[0].Bounds
				return ui.Point{X: b.X + 22, Y: b.Y + fileHeadH + 1.5*fileRowH}
			}
			focus := func(side string) {
				p := row(side)
				h.ui.Dispatch(&ui.Event{Kind: ui.MouseDown, Pos: p, Button: ui.ButtonLeft})
				h.ui.Dispatch(&ui.Event{Kind: ui.MouseUp, Pos: p, Button: ui.ButtonLeft})
			}
			focus(tc.from)
			h.ui.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyC, Mods: ui.ModCtrl})
			if h.page.clip == nil || h.page.clip.side != tc.from {
				t.Fatal("Ctrl+C did not copy the selected file")
			}
			if tc.stale {
				c.epoch++
			}
			focus(tc.to)
			h.ui.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyV, Mods: ui.ModCtrl})
			var confirm *ui.Button
			for _, o := range h.ui.Overlays() {
				ui.Walk(o.Widget, func(w ui.Widget) bool {
					if button, ok := w.(*ui.Button); ok && strings.EqualFold(button.Text, tc.action) {
						confirm = button
					}
					return true
				})
			}
			if tc.stale {
				if len(h.ui.Overlays()) != 0 || c.busy {
					t.Fatal("paste would use a disconnected clipboard source")
				}
				return
			}
			if confirm == nil || c.busy {
				t.Fatal("Ctrl+V should show the transfer review")
			}
			confirm.OnClick()
			h.settle("paste", func() bool { return !c.busy })
			for _, p := range h.posts() {
				if p["action"] == tc.action && p["connectionId"] == "conn1" && p["overwrite"] == false {
					return
				}
			}
			t.Fatal("the confirmed file copy was not sent")
		})
	}
}
