package app

import (
	"context"
	"math"
	"net/url"
	"time"

	ui "networktoolkit/internal/nativeui"
)

// preparedCopyHandle only starts OLE after a real left-button drag.
type preparedCopyHandle struct {
	*ui.Button
	from    ui.Point
	started bool
	drag    func()
}

func (b *preparedCopyHandle) Event(x *ui.Ctx, e *ui.Event) bool {
	switch e.Kind {
	case ui.MouseDown:
		if e.Button != ui.ButtonLeft || e.Mods != 0 || b.Disabled {
			return false
		}
		b.from, b.started = e.Pos, false
		x.Capture(b)
		return true
	case ui.MouseMove:
		if x.Pressed(b) && !b.Disabled && !b.started && math.Hypot(e.Pos.X-b.from.X, e.Pos.Y-b.from.Y) >= 5 {
			b.started = true
			b.drag()
		}
		return true
	case ui.MouseUp:
		return true
	}
	return false
}

type preparedCopyStatus struct {
	ID      string `json:"id"`
	State   string `json:"state"`
	Message string `json:"message"`
}

func (v *rbView) prepareExplorerCopy(side string, selected []rbEntry) {
	c, sh := v.c, v.c.page.shell
	binding := c.explorerBinding(side)
	if c.page.x == nil || !sh.CanDragToExplorer() || binding == nil || len(selected) == 0 || c.busy {
		return
	}
	identity, req, folder := c.identity(), c.pane(side).request, c.pane(side).path
	valid := func() bool {
		return !c.busy && c.pane(side).request == req && c.pane(side).path == folder &&
			(side == "local" || c.connected && c.identity() == identity)
	}
	paths := make([]string, 0, len(selected))
	for _, e := range selected {
		paths = append(paths, e.Path)
	}
	request := func(method, path string, body, out any) error {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		return sh.Engine.Do(ctx, method, path, body, out)
	}
	var id string
	closed, completed, nativePending := false, false, false
	cancelJob := func(job string) {
		if job != "" {
			go func() { _ = request("POST", "/api/explorer-transfer", map[string]any{"action": "cancel", "id": job}, nil) }()
		}
	}
	status := para("Preparing a private copy…", 12, ui.ToneMuted)
	handle := &preparedCopyHandle{Button: ui.NewButton("Drag to Windows Explorer to copy", "copy", ui.BtnPrimary, nil)}
	handle.Disabled = true
	handle.Tooltip = "Drag to Windows Explorer. A click will not copy files."
	var d *ui.Dialog
	cancel := ui.NewButton("Cancel", "", ui.BtnGhost, func() { d.Close() })
	d = ui.NewDialog("Copy to Windows Explorer",
		ui.VBox(10, para("Drag the prepared copy into a Windows Explorer folder. Originals stay unchanged.", 12, ui.ToneText), status, handle), cancel)
	d.OnClose = func() {
		closed = true
		if !completed {
			cancelJob(id)
		}
	}
	d.Show(c.page.x)
	show := func(text string, ready bool) {
		if !closed {
			status.Text, handle.Disabled = text, !ready
			c.page.x.Invalidate()
		}
	}

	var poll func()
	poll = func() {
		if closed || completed || nativePending {
			return
		}
		job := id
		Go(sh, func() (preparedCopyStatus, error) {
			var s preparedCopyStatus
			err := request("GET", "/api/explorer-transfer?id="+url.QueryEscape(job), nil, &s)
			return s, err
		}, func(s preparedCopyStatus, err error) {
			if closed || completed || nativePending {
				return
			}
			switch {
			case err != nil:
				show(err.Error(), false)
			case !valid():
				show("The source folder changed. Close this and select the files again.", false)
				cancelJob(id)
			case s.State == "ready":
				show("The copy is ready. Drop it in a Windows Explorer folder.", true)
			case s.State == "failed" || s.State == "cancelled":
				show(s.Message, false)
			default:
				show(s.Message, false)
				time.AfterFunc(250*time.Millisecond, func() { sh.Post(poll) })
			}
		})
	}
	handle.drag = func() {
		if closed || nativePending || completed || id == "" {
			return
		}
		if !valid() {
			show("The source folder changed. Close this and select the files again.", false)
			cancelJob(id)
			return
		}
		nativePending = true
		show("Drop in Explorer, or press Escape to end the drag.", false)
		sh.DragToExplorer(id, func(outcome string, err error) {
			nativePending = false
			if outcome == "copied" {
				completed = true
				show("Copy dropped in Windows Explorer.", false)
				cancel.Text = "Close"
				c.watchExplorerCopy(id)
				return
			}
			if closed {
				cancelJob(id)
				return
			}
			if err != nil {
				show(err.Error(), false)
				cancelJob(id)
				return
			}
			if outcome == "cancelled" {
				show("The drag was cancelled. Close and prepare the copy again.", false)
				return
			}
			show("Drag the prepared copy into Windows Explorer.", true)
		})
	}
	Go(sh, func() (preparedCopyStatus, error) {
		var s preparedCopyStatus
		err := request("POST", "/api/explorer-transfer", map[string]any{"action": "prepare", "binding": binding, "paths": paths}, &s)
		return s, err
	}, func(s preparedCopyStatus, err error) {
		id = s.ID
		switch {
		case closed:
			cancelJob(id)
		case err != nil:
			show(err.Error(), false)
		case id == "":
			show("Windows Explorer copy preparation was not confirmed.", false)
		default:
			poll()
		}
	})
}
