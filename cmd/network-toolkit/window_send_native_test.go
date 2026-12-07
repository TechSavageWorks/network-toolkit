package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/editor"
	"networktoolkit/internal/nativeui/engine"
	"networktoolkit/internal/nativeui/terminal"
)

// Use the actual Native Home receiver, detached sender, disk-backed editor
// and a synthetic SSH/SFTP server. A test process represents the windows so
// their process-lifetime GUI timers stop when the fixture closes.
func TestNativeWindowRemoteEditLoopback(t *testing.T) {
	f := newTerminalSFTP123Fixture(t, true)
	a := f.app
	server := httptest.NewServer(a)
	defer server.Close()
	a.host = strings.TrimPrefix(server.URL, "http://")
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestNativeRemoteEditWindowsProcess$")
	child.Env = append(os.Environ(), "NTK_FIXTURE_REMOTE_URL="+server.URL, "NTK_FIXTURE_REMOTE_HOME="+a.token,
		"NTK_FIXTURE_REMOTE_VIEW="+f.launch.ViewToken, "NTK_FIXTURE_REMOTE_ID="+f.launch.ViewID, "NTK_FIXTURE_REMOTE_SESSION="+f.session.ID)
	var log bytes.Buffer
	child.Stderr, child.Stdout = &log, &log
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cancel()
		_ = child.Wait()
		if t.Failed() {
			t.Log(log.String())
		}
	}()
	var document string
	for document == "" {
		a.windowSend.mu.Lock()
		for _, g := range a.windowSend.grants {
			if g.confirmed && g.session == f.session.ID && g.path == "startup.cfg" {
				document = g.document
			}
		}
		for _, r := range a.windowSend.requests {
			if r.kind == "remote" && r.state == peerFailed {
				message := r.message
				a.windowSend.mu.Unlock()
				t.Fatal("Native Home refused the file:", message)
			}
		}
		a.windowSend.mu.Unlock()
		select {
		case <-ctx.Done():
			t.Fatal("the Native editor did not confirm an opened tab")
		case <-time.After(50 * time.Millisecond):
		}
	}
	a.editorViews.mu.Lock()
	opened := a.editorViews.documents[document]
	a.editorViews.mu.Unlock()
	if opened == nil || opened.fixedPath != "startup.cfg" || opened.buffer == nil || !opened.valid() {
		t.Fatal("the acknowledged tab has no live exact-file buffer")
	}
	other := map[string]any{"protocol": "ssh", "sessionId": f.session.ID, "path": "other.cfg", "action": "read-text"}
	if r := viewTestRequest(a, a.token, "POST", "/api/remote-browser", other, nil); r.Code != http.StatusConflict {
		t.Fatal("Home gained access to another remote file", r.Code)
	}
	a.windowSendHomeClosed()
	if opened.valid() {
		t.Fatal("the promoted disk buffer outlived Home")
	}
}

func TestNativeRemoteEditWindowsProcess(t *testing.T) {
	base := os.Getenv("NTK_FIXTURE_REMOTE_URL")
	if base == "" {
		t.Skip("started by TestNativeWindowRemoteEditLoopback")
	}
	queue := make(chan func(), 2048)
	post := func(fn func()) { queue <- fn }
	home := app.NewShell(engine.New(base, os.Getenv("NTK_FIXTURE_REMOTE_HOME")), "fixture")
	home.SetPost(post)
	editor.StartRemoteEdits(t.Context(), home, nil)
	view := app.NewViewShell(engine.New(base, os.Getenv("NTK_FIXTURE_REMOTE_VIEW")), "fixture", app.ViewInfo{Kind: app.ViewTerminal, ID: os.Getenv("NTK_FIXTURE_REMOTE_ID")})
	view.SetPost(post)
	if err := terminal.EditRemoteFile(view, terminal.RemoteFile{SessionID: os.Getenv("NTK_FIXTURE_REMOTE_SESSION"), Path: "startup.cfg", Name: "startup.cfg"}); err != nil {
		t.Fatal(err)
	}
	for fn := range queue {
		fn()
	}
}
