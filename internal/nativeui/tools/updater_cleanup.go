package tools

import (
	"context"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
)

func (u *updater) cleanupAction(action, id string) {
	if u.busy || u.data == nil || u.data.Cleanup == nil || !u.data.Cleanup.Pending || u.data.Cleanup.Busy {
		return
	}
	u.busy, u.err, u.message = true, "", ""
	u.render()
	app.Go(u.e.shell, func() (*updateStatus, error) {
		if action == "retry" {
			return u.call("POST", "/api/updates/cleanup-retry", map[string]any{}, 0)
		}
		return nil, u.e.app.Engine.Post(context.Background(), "/api/updates/cleanup-show", map[string]any{"id": id}, nil)
	}, func(st *updateStatus, err error) {
		u.busy = false
		if err != nil {
			u.err = "Cleanup action could not complete: " + err.Error()
		} else if st != nil {
			u.data = st
		} else {
			u.message = "The preserved file is selected in its folder."
		}
		u.render()
	})
}

func (u *updater) cleanupWidgets(disabled bool) []ui.Widget {
	if u.data == nil || u.data.Cleanup == nil || u.data.Cleanup.Message == "" {
		return nil
	}
	c := u.data.Cleanup
	kids := []ui.Widget{helpLine(c.Message)}
	if !c.Pending {
		return kids
	}
	text := "The current app and required rollback copy are kept. You can retry cleanup when the file becomes available."
	if c.NextRetry != 0 {
		text = "The current app and required rollback copy are kept. Cleanup will retry automatically a few times."
	}
	retry := smallBtn("Retry cleanup", "", "default", func() { u.cleanupAction("retry", "") })
	retry.Disabled = disabled || c.Busy
	kids = append(kids, helpLine(text), ui.HBox(0, retry))
	for _, file := range c.Files {
		show := smallBtn("Show file in folder", "", "ghost", func() { u.cleanupAction("show", file.ID) })
		show.Disabled = disabled || c.Busy
		row := ui.HBox(6, helpLine(file.Path), show)
		row.Wrap = true
		kids = append(kids, row)
	}
	return kids
}
