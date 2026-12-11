package terminal

import (
	"testing"
	"time"

	"networktoolkit/internal/macros"
	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/nativeuitest"
)

func TestVisibleLiveTabDraftAndSubmitGuard(t *testing.T) {
	for _, host := range []string{"main", "standalone"} {
		t.Run(host, func(t *testing.T) {
			nativeuitest.LoadIcons(t)
			var shell *app.Shell
			if host == "main" {
				shell = app.NewShell(nil, "0")
			} else {
				shell = app.NewStandaloneShell(nil, "0", "terminal")
			}
			post := &queuedPoster{}
			shell.SetPost(post.post)
			t.Cleanup(post.drain)
			u := ui.NewUI(ui.Dark, nativeuitest.NewHost(), shell)
			u.Shortcut = shell.Shortcut
			size := ui.Size{W: 960, H: 600}
			if host == "standalone" {
				size = ui.Size{W: 640, H: 400}
			}
			u.Resize(size)
			shell.Show("terminal")
			u.Layout()
			var w *Workspace
			ui.Walk(shell, func(v ui.Widget) bool { w, _ = v.(*Workspace); return w == nil })
			if w == nil {
				t.Fatal("missing terminal")
			}
			info := SessionInfo{ID: "ssh1", Type: "ssh", State: "connected", Cols: 120, Rows: 30}
			var seq uint64
			output := func(text string) {
				seq++
				info.LastOutputSeq = seq
				w.apply(&Batch{Next: seq, Sessions: []SessionInfo{info}, Events: []Event{{SessionID: info.ID, Seq: seq, Type: "output", Data: []byte(text)}}})
				u.Layout()
			}
			output("\x1b[?2004hfixture@bash:~$ ")
			w.activate("ssh1")
			s, m := w.current(), w.mac
			m.targets = []macros.Target{{ID: s.info.ID, Type: "ssh", Generation: 9}}
			m.renderTargets()
			var requests []liveTabRequest
			m.liveWrite = func(id string, req liveTabRequest, done func(error)) {
				if id != "ssh1" {
					t.Fatalf("wrong recipient: %s", id)
				}
				requests = append(requests, req)
				done(nil)
			}
			var settle func()
			m.liveAfter = func(delay time.Duration, f func()) func() {
				if delay < time.Second {
					settle = f
				}
				return func() {}
			}
			w.toggleCommandBar()
			u.Layout()
			key := func(k ui.Key, mods ui.Mods) { u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: k, Mods: mods}) }
			setDraft := func(d string, caret int) { m.input.SetValue(d); m.input.Select(caret, caret) }
			draft := "printf before\nsha256su\nprintf after"
			ix := len("printf before\nsha256su")
			setDraft(draft, ix)
			key(ui.KeyTab, 0)
			if len(requests) != 0 {
				t.Fatal("Live Tab sent without opt-in")
			}
			if b, box := m.liveTabB.Bounds, m.composer.Bounds; m.liveTabB.Hidden || m.liveTabB.Disabled ||
				b.Empty() || b.X < box.X-0.1 || b.Y < box.Y-0.1 || b.Right() > box.Right()+0.1 || b.Bottom() > box.Bottom()+0.1 {
				t.Fatal("Live Tab is not reachable at the SSH prompt")
			}
			nativeuitest.Render(t, u, size, "live-tab-"+host)
			u.SetFocus(m.liveTabB)
			key(ui.KeyEnter, 0)
			if !m.liveTabB.Selected || !u.Ctx.Focused(m.input) || len(requests) != 0 {
				t.Fatal("opting in sent input or lost the draft focus")
			}
			key(ui.KeyTab, 0)
			if len(requests) != 1 || requests[0].Prefix != "sha256su" || requests[0].Generation != 9 ||
				requests[0].OutputSeq != 1 || requests[0].Clear || requests[0].Erase {
				t.Fatalf("bad request: %+v", requests)
			}
			key(ui.KeyEnter, ui.ModCtrl)
			if !m.sendB.Disabled || !m.insertB.Disabled || m.review != nil || s.input.Queued() != 0 {
				t.Fatal("a submission path was reachable while staging")
			}
			info.LiveTabPending, info.BytesSent = true, uint64(len("\x1b[200~sha256su\x1b[201~\t"))
			output("sha256sum ")
			if m.liveTabHint.Hidden || m.liveTabHint.Text != "At live prompt (not submitted): sha256sum " {
				t.Fatalf("the live line was not visible from the overlay: %q", m.liveTabHint.Text)
			}
			if settle == nil {
				t.Fatal("no observed completion")
			}
			settle()
			if m.input.Value != "printf before\nsha256sum \nprintf after" || m.liveTab != nil || !s.liveTabBlocked() {
				t.Fatalf("unexpected returned draft %q", m.input.Value)
			}
			if len(requests) != 2 || !requests[1].Erase || requests[1].Clear || requests[1].Prefix != "" ||
				requests[1].OutputSeq != info.LastOutputSeq || requests[1].BytesSent != info.BytesSent {
				t.Fatalf("missing bounded cleanup request: %+v", requests)
			}
			key(ui.KeyTab, 0)
			key(ui.KeyEnter, ui.ModCtrl)
			if len(requests) != 2 || !m.sendB.Disabled || !m.insertB.Disabled || m.review != nil {
				t.Fatal("could send or stage another attempt before the prompt was clear")
			}
			// Use the same single-row erase sequence emitted by Bash/Readline.
			output("\b\b\b\b\b\b\b\b\b\b\x1b[K")
			if len(requests) != 2 || !s.liveTabBlocked() {
				t.Fatal("an echo alone released the send guard")
			}
			info.BytesSent++
			w.apply(&Batch{Next: seq, Sessions: []SessionInfo{info}})
			if len(requests) != 3 || !requests[2].Clear || requests[2].Erase || requests[2].Prefix != "" ||
				s.liveTabBlocked() || !u.Ctx.Focused(m.input) || m.input.Value != "printf before\nsha256sum \nprintf after" {
				t.Fatalf("did not preserve the draft and rearm on the empty prompt: %+v", requests)
			}
			info.LiveTabPending = false
			setDraft("sha256su", len("sha256su"))
			output("\r\x1b[2KPassword: ")
			key(ui.KeyTab, 0)
			if len(requests) != 3 {
				t.Fatal("wrote to a password-looking prompt")
			}
			output("\r\x1b[2Kfixture@bash:~$ ")
			setDraft("one;two", len("one;two"))
			key(ui.KeyTab, 0)
			if len(requests) != 3 {
				t.Fatal("wrote a line with unsupported shell punctuation")
			}
			setDraft("alpha", len("alpha"))
			key(ui.KeyTab, 0)
			if len(requests) != 4 || requests[3].Prefix != "alpha" {
				t.Fatal("new observed prompt did not accept another request")
			}
			// Unrelated output is never pasted into the draft.
			info.LiveTabPending = true
			output("\r\nDisplay all 50 possibilities? ")
			if settle != nil {
				settle()
			}
			if m.input.Value != "alpha" || len(requests) != 4 || !s.liveTabBlocked() {
				t.Fatalf("ambiguous output was used: %q", m.input.Value)
			}
			// The app must not clear an unrecognized prompt. Manual recovery
			// is still supported and must not send any extra editing key.
			m.noteLiveTabManual(s)
			output("\r\x1b[2Kfixture@bash:~$ ")
			if len(requests) != 5 || !requests[4].Clear || requests[4].Erase || s.liveTabBlocked() {
				t.Fatalf("manual recovery failed: %+v", requests)
			}
		})
	}
}
