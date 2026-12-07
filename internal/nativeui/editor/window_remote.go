package editor

import (
	"context"
	"errors"
	"net/url"
	"time"

	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/engine"
	"networktoolkit/internal/nativeui/terminal"
)

func sendRemoteEdit(client *engine.Client, file terminal.RemoteFile) error {
	ctx, cancel := context.WithTimeout(context.Background(), 75*time.Second)
	defer cancel()
	var queued struct{ RequestID string }
	body := map[string]string{"kind": "remote", "window": "main", "session": file.SessionID, "path": file.Path}
	if err := client.Post(ctx, "/api/window-send/send", body, &queued); err != nil {
		return err
	}
	if queued.RequestID == "" {
		return errors.New("The main window did not confirm the edit request.")
	}
	tick := time.NewTicker(300 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return errors.New("The main window did not confirm the file. Check its Text Editor.")
		case <-tick.C:
		}
		var result struct{ State, Outcome, Message string }
		if err := client.Get(ctx, "/api/window-send/result?requestId="+url.QueryEscape(queued.RequestID), &result); err != nil {
			return err
		}
		switch result.State {
		case "queued", "taken":
			continue
		case "done":
			if result.Outcome == "opened" {
				return nil
			}
		}
		if result.Message != "" {
			return errors.New(result.Message)
		}
		return errors.New("The main window did not open the file.")
	}
}

type remoteEditRequest struct{ RequestID, Session, Path string }

type remoteReceipt struct {
	RequestID string `json:"requestId"`
	OK        bool   `json:"ok"`
	Outcome   string `json:"outcome,omitempty"`
	Document  string `json:"document,omitempty"`
	Error     string `json:"error,omitempty"`
}

// StartRemoteEdits runs for the lifetime of a Native main window. All editor
// operations run on its window thread. The worker handles only loopback I/O.
func StartRemoteEdits(ctx context.Context, sh *app.Shell, modal func() bool) {
	if sh == nil || sh.Engine == nil || sh.View() != nil || sh.App() != "" || sh.Standalone() != "" {
		return
	}
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
			list := make(chan []string, 1)
			sh.Post(func() {
				ids := []string{}
				if e := editors[sh]; e != nil {
					for _, d := range e.docs {
						ids = append(ids, d.UID)
					}
				}
				list <- ids
			})
			var ids []string
			select {
			case <-ctx.Done():
				return
			case ids = <-list:
			}
			var inbox struct{ Request *remoteEditRequest }
			if err := sh.Engine.Post(ctx, "/api/window-send/remote-inbox", map[string]any{"documents": ids}, &inbox); err != nil || inbox.Request == nil {
				continue
			}
			request := *inbox.Request
			result := make(chan remoteReceipt, 1)
			sh.Post(func() {
				reply := remoteReceipt{RequestID: request.RequestID}
				if ctx.Err() != nil || modal != nil && modal() {
					reply.Error = "Finish the open dialog in the main window, then choose Edit again."
					result <- reply
					return
				}
				e := editorOf(sh)
				if e == nil || e.closing || e.dialogOpen() || request.Session == "" || request.Path == "" {
					reply.Error = "The main Text Editor cannot receive the file right now."
					result <- reply
					return
				}
				file := boundFile{id: "terminal:"+request.Session+":"+request.Path, path: request.Path, source: "SSH terminal", kind: "terminal", sessionID: request.Session}
				e.openBoundFor(file, func(d *Document, err error) {
					if err != nil {
						message := []rune(err.Error())
						reply.Error = string(message[:min(len(message), 280)])
					} else {
						reply.OK, reply.Outcome, reply.Document = true, "opened", d.UID
					}
					result <- reply
				})
			})
			select {
			case <-ctx.Done():
				return
			case receipt := <-result:
				_ = sh.Engine.Post(ctx, "/api/window-send/ack", receipt, nil)
			}
		}
	}()
}
