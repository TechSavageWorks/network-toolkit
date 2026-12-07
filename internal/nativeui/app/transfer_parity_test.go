package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/nativeuitest"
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
				for _, overlay := range h.ui.Overlays() {
					if overlay.Modal {
						t.Fatal("stale clipboard opened transfer confirmation")
					}
				}
				if c.busy || !strings.Contains(c.note, "different connection") {
					t.Fatalf("stale paste was not rejected: busy %v, status %q", c.busy, c.note)
				}
				for _, posted := range h.posts() {
					switch posted["action"] {
					case "upload", "download", "copy":
						t.Fatal("stale clipboard reached a file operation")
					}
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

func TestNativePreparedExplorerHandleNeedsRealPointerDrag(t *testing.T) {
	hits := 0
	handle := &preparedCopyHandle{Button: ui.NewButton("Drag to Windows Explorer to copy", "copy", ui.BtnPrimary, nil), drag: func() { hits++ }}
	root := ui.VBox(0, handle)
	root.Align = ui.AlignStretch
	u := ui.NewUI(ui.Dark, nativeuitest.NewHost(), root)
	u.Resize(ui.Size{W: 450, H: 130})
	b := handle.Bounds
	p := ui.Point{X: b.X + 12, Y: b.Y + 9}
	move := func(dx float64) { u.Dispatch(&ui.Event{Kind: ui.MouseMove, Pos: ui.Point{X: p.X + dx, Y: p.Y}}) }
	press := func() { u.Dispatch(&ui.Event{Kind: ui.MouseDown, Pos: p, Button: ui.ButtonLeft}) }
	release := func() { u.Dispatch(&ui.Event{Kind: ui.MouseUp, Pos: p, Button: ui.ButtonLeft}) }
	move(12)
	press()
	move(3)
	release()
	u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyEnter})
	if hits != 0 {
		t.Fatal("a hover, click or Enter should not start a native drag")
	}
	press()
	move(9)
	move(15)
	release()
	if hits != 1 {
		t.Fatalf("expected exactly one native drag gesture, got %d", hits)
	}
}

func TestNativeEditorFilesDropChecksSourceAndForwardsBindings(t *testing.T) {
	t.Run("mounted Editor Files shows the cue before local and SFTP drops", testEditorFilesPointerCue)
	h := newTransferHarness(t, ui.Dark)
	h.page.setMode("client")
	c := h.page.views["ssh"].c
	c.cfg.Host, c.cfg.Username, c.cfg.Fingerprint = "192.0.2.12", "operator", "SHA256:exampleexampleexample"
	c.cfg.password = "fictional"
	c.connect()
	h.settle("connection", func() bool { return c.connected && c.remote.loaded && c.local.loaded })

	f := NewEditorFiles(h.page.shell, "ssh", "local")
	var refs []EditorFileRef
	var reason string
	f.OnDropDocuments = func(_ *ui.Ctx, _ ui.Point, files []EditorFileRef, why string) bool {
		refs, reason = files, why
		return true
	}
	for _, side := range []string{"local", "remote"} {
		f.SetSide(side)
		pane := c.pane(side)
		for _, e := range pane.entries {
			if !e.Directory {
				pane.selected = map[string]bool{e.Path: true}
				break
			}
		}
		v := f.view("ssh")
		list := v.panes.local.list
		if side == "remote" {
			list = v.panes.remote.list
		}
		drop := list.DragAcross()
		if drop == nil || !drop(h.page.x, ui.Point{}) || len(refs) != 1 || refs[0].Side != side || reason != "" {
			t.Fatalf("%s did not forward one live reference: %v %q", side, refs, reason)
		}
		if side == "remote" && refs[0].Binding()["connectionId"] != "conn1" {
			t.Fatal("a remote drop must keep its server binding")
		}
		drop = list.DragAcross()
		pane.request++
		if !drop(h.page.x, ui.Point{}) || reason == "" || len(refs) != 0 {
			t.Fatal("a refreshed folder must not open stale selections")
		}
	}
}

// fileCueCanvas records where the production compositor drew the first
// cue line; the text may wrap, depending on the actual window font metrics.
type fileCueCanvas struct {
	textCanvas
	at   ui.Point
	seen bool
}

func (c *fileCueCanvas) Text(f ui.Font, color ui.Color, x, y float64, text string) {
	c.textCanvas.Text(f, color, x, y, text)
	if strings.HasPrefix(text, "Copy files · Drop") {
		c.at, c.seen = ui.Point{X: x, Y: y}, true
	}
}

func testEditorFilesPointerCue(t *testing.T) {
	for _, tc := range []struct {
		name, side string
		theme      ui.Theme
	}{
		{"local dark", "local", ui.Dark},
		{"SFTP light", "remote", ui.Light},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newTransferHarness(t, tc.theme)
			h.page.setMode("client")
			c := h.page.views["ssh"].c
			c.cfg.Host, c.cfg.Username, c.cfg.Fingerprint = "192.0.2.12", "operator", "SHA256:exampleexampleexample"
			c.cfg.password = "fictional"
			c.connect()
			h.settle("files in both panes", func() bool { return c.connected && c.remote.loaded && c.local.loaded })
			f := NewEditorFiles(h.shell, "ssh", tc.side)
			f.Files().Base().FixedW = 390
			document := ui.NewButton("Editor document target", "", ui.BtnGhost, nil)
			document.Grow = 1
			row := ui.HBox(8, f.Files(), document)
			row.Align = ui.AlignStretch
			window := ui.NewUI(tc.theme, nativeuitest.NewHost(), row)
			window.Resize(ui.Size{W: 1280, H: 800})
			list := f.view("ssh").panes.local.list
			if tc.side == "remote" {
				list = f.view("ssh").panes.remote.list
			}
			entries := list.rows()
			var from ui.Point
			var path string
			for i, e := range entries {
				if !e.Directory {
					from = ui.Point{X: list.Bounds.X + 20, Y: list.Bounds.Y + fileHeadH + (float64(i)+0.5)*fileRowH}
					path = e.Path
					break
				}
			}
			b := document.Bounds
			a := ui.Point{X: b.X + 35, Y: b.Y + 60}
			below := ui.Point{X: a.X + 80, Y: a.Y + 75}
			if path == "" || window.Ctx.PointerTarget(from) != list || window.Ctx.PointerTarget(a) != document {
				t.Fatalf("real Files row and adjacent document target are not independently hittable: %v %v", from, a)
			}
			cue := func() *fileCueCanvas {
				paint := &fileCueCanvas{}
				window.Paint(paint)
				return paint
			}
			var received []EditorFileRef
			f.OnDropDocuments = func(x *ui.Ctx, at ui.Point, files []EditorFileRef, why string) bool {
				if why != "" || x.PointerTarget(at) != document {
					t.Fatalf("unexpected document drop at %v: %s", at, why)
				}
				received = files
				return true
			}
			press := func() { window.Dispatch(&ui.Event{Kind: ui.MouseDown, Pos: from, Button: ui.ButtonLeft}) }
			move := func(p ui.Point) { window.Dispatch(&ui.Event{Kind: ui.MouseMove, Pos: p}) }
			release := func(p ui.Point) { window.Dispatch(&ui.Event{Kind: ui.MouseUp, Pos: p, Button: ui.ButtonLeft}) }
			press()
			if cue().seen {
				t.Fatal("cue must not appear on an ordinary press")
			}
			move(a)
			first := cue()
			move(below)
			second := cue()
			if !first.seen || !second.seen || first.at.X <= a.X || first.at.Y <= a.Y ||
				second.at.X <= first.at.X || second.at.Y <= first.at.Y ||
				window.Ctx.PointerTarget(below) != document || len(received) != 0 ||
				len(list.pane.chosen()) != 1 || list.pane.chosen()[0].Path != path {
				t.Fatal("the hint did not follow the drag over the document while preserving target and selection")
			}
			window.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: ui.KeyEscape})
			release(below)
			if cue().seen || len(received) != 0 {
				t.Fatal("Escape left a cue or opened a document")
			}
			press()
			move(a)
			release(a)
			if cue().seen || len(received) != 1 || received[0].Side != tc.side || received[0].Path != path {
				t.Fatalf("release did not remove the hint and deliver one named source: %+v", received)
			}
			if tc.side == "remote" && received[0].Binding()["connectionId"] != "conn1" {
				t.Fatal("the cue changed the existing SFTP binding")
			}
		})
	}
}

func TestNativePreparedExplorerCopyStagesAndCancelsWithoutArm(t *testing.T) {
	h := newTransferHarness(t, ui.Dark)
	h.page.setMode("client")
	v := h.page.views["ssh"]
	c := v.c
	h.settle("local listing", func() bool { return c.local.loaded })
	h.shell.SetExplorerDrag(func() (string, error) {
		t.Fatal("the OS drag must not run merely from preparing a copy")
		return "", nil
	})
	selection := c.local.entries[:1]
	v.prepareExplorerCopy("local", selection)
	var handle *preparedCopyHandle
	var dialog *ui.Dialog
	for _, o := range h.ui.Overlays() {
		if d, ok := o.Widget.(*ui.Dialog); ok {
			dialog = d
			ui.Walk(d, func(w ui.Widget) bool {
				if b, ok := w.(*preparedCopyHandle); ok {
					handle = b
				}
				return true
			})
		}
	}
	if dialog == nil || handle == nil || !handle.Disabled {
		t.Fatal("preparation should show a disabled drag control")
	}
	h.settle("prepared Explorer copy", func() bool { return !handle.Disabled })
	dialog.Close()
	cancelled := false
	for until := time.Now().Add(3*time.Second); !cancelled && time.Now().Before(until); time.Sleep(10*time.Millisecond) {
		for _, p := range h.posts() {
			if p["action"] == "cancel" && p["id"] == "prepared1" {
				cancelled = true
				break
			}
		}
	}
	if !cancelled {
		t.Fatal("Cancel did not clean up the prepared Explorer copy")
	}
	prepared := false
	for _, p := range h.posts() {
		if p["action"] == "arm" {
			t.Fatal("cancelled preparation armed a drag")
		}
		if p["action"] != "prepare" {
			continue
		}
		paths, _ := p["paths"].([]any)
		binding, _ := p["binding"].(map[string]any)
		prepared = len(paths) == 1 && paths[0] == selection[0].Path && binding["kind"] == "local"
	}
	if !prepared {
		t.Fatal("the prepared copy did not preserve the selected path and binding")
	}
}

func TestNativeExplorerToLocalPaneCopiesAfterReview(t *testing.T) {
	h := newTransferHarness(t, ui.Dark)
	h.page.setMode("client")
	c := h.page.views["ssh"].c
	h.settle("local listing", func() bool { return c.local.loaded })
	source := filepath.Join(t.TempDir(), "explorer fixture.cfg")
	if err := os.WriteFile(source, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	at := c.local.lists[0].Bounds
	h.ui.Dispatch(&ui.Event{Kind: ui.FileDrop, Pos: ui.Point{X: at.X + 20, Y: at.Y + 42}, Files: []string{source}})
	h.settle("local copy review", func() bool { return len(h.ui.Overlays()) > 0 })
	if c.busy {
		t.Fatal("Explorer drop must wait for Copy confirmation")
	}
	var confirm *ui.Button
	ui.Walk(h.ui.Overlays()[0].Widget, func(w ui.Widget) bool {
		if b, ok := w.(*ui.Button); ok && b.Text == "Copy" {
			confirm = b
		}
		return true
	})
	if confirm == nil {
		t.Fatal("the local drop did not present a Copy review")
	}
	confirm.OnClick()
	h.settle("local copy", func() bool { return !c.busy })
	for _, p := range h.posts() {
		if p["action"] == "copy" && p["path"] == source && p["newPath"] == rbJoinLocal(c.local.path, filepath.Base(source)) && p["overwrite"] == false {
			return
		}
	}
	t.Fatal("the local drop did not preserve source, exact destination, and no-overwrite")
}
