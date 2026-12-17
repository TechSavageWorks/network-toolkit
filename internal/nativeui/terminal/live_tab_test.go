package terminal

import (
	"strings"
	"testing"
	"time"

	"networktoolkit/internal/macros"
	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
	"networktoolkit/internal/nativeui/nativeuitest"
)

type liveTabFixture struct {
	t        *testing.T
	u        *ui.UI
	size     ui.Size
	w        *Workspace
	s        *session
	m        *macroUI
	info     SessionInfo
	seq      uint64
	requests []liveTabRequest
	settle   func()
}

func newLiveTabFixture(t *testing.T, host, kind, prompt string) *liveTabFixture {
	t.Helper()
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
	f := &liveTabFixture{t: t, u: u, size: size, info: SessionInfo{ID: "t1", Type: kind, State: "connected", Cols: 120, Rows: 30}}
	ui.Walk(shell, func(v ui.Widget) bool { f.w, _ = v.(*Workspace); return f.w == nil })
	if f.w == nil {
		t.Fatal("missing terminal")
	}
	f.w.setLayout(Layout{Kind: "single", ColumnRatio: .5, RowRatio: .5}) // the app store is shared between tests
	u.Layout()
	f.output(prompt)
	f.w.activate("t1")
	f.s, f.m = f.w.current(), f.w.mac
	f.m.targets = []macros.Target{{ID: "t1", Type: kind, Generation: 9}}
	f.m.renderTargets()
	f.m.liveWrite = func(id string, req liveTabRequest, done func(error)) {
		if id != "t1" {
			t.Fatalf("wrong recipient: %s", id)
		}
		f.requests = append(f.requests, req)
		done(nil)
	}
	f.m.liveAfter = func(delay time.Duration, fn func()) func() {
		if delay < time.Second {
			f.settle = fn
		}
		return func() {}
	}
	f.w.toggleCommandBar()
	u.Layout()
	return f
}

func (f *liveTabFixture) output(text string) {
	f.seq++
	f.info.LastOutputSeq = f.seq
	f.w.apply(&Batch{Next: f.seq, Sessions: []SessionInfo{f.info}, Events: []Event{{SessionID: f.info.ID, Seq: f.seq, Type: "output", Data: []byte(text)}}})
	f.u.Layout()
}

func (f *liveTabFixture) key(k ui.Key, mods ui.Mods) {
	f.u.Dispatch(&ui.Event{Kind: ui.KeyDown, Key: k, Mods: mods})
}

func (f *liveTabFixture) draft(d string, caret int) {
	f.m.input.SetValue(d)
	f.m.input.Select(caret, caret)
}

// sent records the engine accepting the last staged packet.
func (f *liveTabFixture) sent(n int) {
	f.info.LiveTabPending = true
	f.info.BytesSent += uint64(n)
}

func (f *liveTabFixture) runSettle() {
	f.t.Helper()
	if f.settle == nil {
		f.t.Fatal("no observed completion")
	}
	s := f.settle
	f.settle = nil
	s()
}

// erased plays the terminal clearing the line and the engine releasing it.
func (f *liveTabFixture) erased(n int, prompt string) {
	f.t.Helper()
	f.output(strings.Repeat("\b \b", n))
	f.info.BytesSent += uint64(n)
	f.output("\r" + prompt + "\x1b[K")
	last := f.requests[len(f.requests)-1]
	if !last.Clear || last.Erase || last.Prefix != "" || f.s.liveTabBlocked() {
		f.t.Fatalf("guard not released on the empty prompt: %+v", f.requests)
	}
	f.info.LiveTabPending = false
}

func TestCommandBarTabUsesBashCompletion(t *testing.T) {
	for _, host := range []string{"main", "standalone"} {
		t.Run(host, func(t *testing.T) {
			const prompt = "fixture@bash:~$ "
			f := newLiveTabFixture(t, host, "ssh", "\x1b[?2004h"+prompt)
			m, s := f.m, f.s
			f.draft("printf before\nsha256su\nprintf after", len("printf before\nsha256su"))
			f.key(ui.KeyTab, 0)
			if len(f.requests) != 1 || f.requests[0].Prefix != "sha256su" || !f.requests[0].Bracketed || f.requests[0].Tabs != 1 ||
				f.requests[0].Generation != 9 || f.requests[0].OutputSeq != 1 || f.requests[0].Clear || f.requests[0].Erase {
				t.Fatalf("Tab did not ask the terminal: %+v", f.requests)
			}
			nativeuitest.Render(t, f.u, f.size, "live-tab-"+host)
			f.key(ui.KeyEnter, ui.ModCtrl)
			if !m.sendB.Disabled || !m.insertB.Disabled || m.review != nil || s.input.Queued() != 0 {
				t.Fatal("a submission path was reachable while staging")
			}
			f.sent(len("\x1b[200~sha256su\x1b[201~\t"))
			f.output("sha256sum ")
			if m.liveTabHint.Hidden || m.liveTabHint.Text != "At terminal prompt (not submitted): sha256sum " {
				t.Fatalf("the live line was not visible from the overlay: %q", m.liveTabHint.Text)
			}
			f.runSettle()
			if m.input.Value != "printf before\nsha256sum \nprintf after" || m.liveTab != nil || !s.liveTabBlocked() {
				t.Fatalf("unexpected returned draft %q", m.input.Value)
			}
			if a, b := m.input.SelectionRange(); a != b || a != len("printf before\nsha256sum ") {
				t.Fatalf("caret not after the completion: %d,%d", a, b)
			}
			if len(f.requests) != 2 || !f.requests[1].Erase || f.requests[1].EraseCount != len("sha256sum ") ||
				f.requests[1].OutputSeq != f.info.LastOutputSeq || f.requests[1].BytesSent != f.info.BytesSent {
				t.Fatalf("missing bounded cleanup request: %+v", f.requests)
			}
			f.key(ui.KeyTab, 0)
			f.key(ui.KeyEnter, ui.ModCtrl)
			if len(f.requests) != 2 || !m.sendB.Disabled || m.review != nil {
				t.Fatal("could send or stage another attempt before the prompt was clear")
			}
			f.erased(len("sha256sum "), prompt)
			if !f.u.Ctx.Focused(m.input) || m.input.Value != "printf before\nsha256sum \nprintf after" {
				t.Fatal("lost the draft or focus")
			}

			// Ambiguous: nothing new, then a second Tab asks for the list.
			f.draft("ls fo", 5)
			f.key(ui.KeyTab, 0)
			f.sent(len("\x1b[200~ls fo\x1b[201~\t"))
			f.output("ls fo")
			f.runSettle()
			if m.input.Value != "ls fo" || f.requests[len(f.requests)-1].EraseCount != 5 {
				t.Fatalf("no-change result: %q %+v", m.input.Value, f.requests)
			}
			f.erased(5, prompt)
			f.key(ui.KeyTab, 0)
			if r := f.requests[len(f.requests)-1]; r.Prefix != "ls fo" || r.Tabs != 2 {
				t.Fatalf("second Tab did not list: %+v", r)
			}
			f.sent(len("\x1b[200~ls fo\x1b[201~\t\t"))
			f.output("ls fo\r\nfoo/   foobar\r\n" + prompt + "ls foo")
			f.runSettle()
			if m.input.Value != "ls foo" || f.requests[len(f.requests)-1].EraseCount != 6 {
				t.Fatalf("listed result: %q %+v", m.input.Value, f.requests)
			}
			f.erased(6, prompt)

			// Never type into a password question or send '?'.
			n := len(f.requests)
			f.output("\r\x1b[2K[sudo] password for fixture: ")
			f.draft("secret", 6)
			f.key(ui.KeyTab, 0)
			f.output("\r\x1b[2K" + prompt)
			f.draft("show ?", 6)
			f.key(ui.KeyTab, 0)
			if len(f.requests) != n {
				t.Fatalf("wrote to a password prompt or sent '?': %+v", f.requests[n:])
			}

			// Unrelated output is never pasted into the draft; manual
			// recovery releases the guard without another key.
			f.draft("alpha", 5)
			f.key(ui.KeyTab, 0)
			f.sent(len("\x1b[200~alpha\x1b[201~\t"))
			f.output("\r\nDisplay all 50 possibilities? (y or n)")
			if f.settle != nil {
				f.runSettle()
			}
			if m.input.Value != "alpha" || len(f.requests) != n+1 || !s.liveTabBlocked() {
				t.Fatalf("unrelated output was used: %q", m.input.Value)
			}
			m.noteLiveTabManual(s)
			f.output("\r\n" + prompt)
			if r := f.requests[len(f.requests)-1]; len(f.requests) != n+2 || !r.Clear || r.Erase || s.liveTabBlocked() {
				t.Fatalf("manual recovery failed: %+v", f.requests)
			}
		})
	}
}

func TestCommandBarTabUsesDeviceAndShellCompletion(t *testing.T) {
	for _, c := range []struct {
		kind, prompt, draft, screen, want string
	}{
		// Network devices echo and append; no bracketed paste.
		{"telnet", "HP-2920-24G# ", "sh run", "sh running-config ", "sh running-config "},
		{"serial", "Switch(config)# ", "interface gig", "interface gigabitEthernet ", "interface gigabitEthernet "},
		{"ssh", "edge-a> ", "show ver", "show version ", "show version "},
		// PowerShell rewrites the word in place.
		{"powershell", "PS C:\\> ", "get-netad", "Get-NetAdapter", "Get-NetAdapter"},
		{"cmd", "C:\\Users\\fixture> ", "cd Doc", "cd Documents", "cd Documents"},
	} {
		t.Run(c.kind, func(t *testing.T) {
			f := newLiveTabFixture(t, "main", c.kind, c.prompt)
			f.draft(c.draft, len(c.draft))
			f.key(ui.KeyTab, 0)
			if len(f.requests) != 1 || f.requests[0].Prefix != c.draft || f.requests[0].Bracketed {
				t.Fatalf("Tab did not ask the %s terminal: %+v", c.kind, f.requests)
			}
			f.sent(len(c.draft) + 1)
			f.output("\r" + c.prompt + c.screen)
			f.runSettle()
			if f.m.input.Value != c.want {
				t.Fatalf("draft %q, want %q", f.m.input.Value, c.want)
			}
			if r := f.requests[1]; !r.Erase || r.EraseCount != len(c.screen) {
				t.Fatalf("bad erase: %+v", r)
			}
			f.erased(len(c.screen), c.prompt)
		})
	}
}
