package terminal

import (
	"context"
	"errors"
	"strings"
	"time"

	"networktoolkit/internal/macros"
	"networktoolkit/internal/nativeui/engine"
	core "networktoolkit/internal/terminal"
)

type liveTabRequest = core.LiveTabRequest

// Command bar Tab uses the terminal's own Tab completion at an idle prompt:
// device CLIs over SSH, Telnet and serial, Bash, PowerShell and Command
// Prompt. The draft line is typed with Tab (never Enter), the completed line
// is read back from the screen, and Backspace clears it again.

// livePromptOK accepts a visible command prompt (ending in # > $ % or ]) and
// never a sign-in or password question.
func livePromptOK(prompt string) bool {
	t := strings.TrimRight(prompt, " ")
	if t == "" || !strings.ContainsRune("#>$%]", rune(t[len(t)-1])) {
		return false
	}
	low := strings.ToLower(t)
	return !strings.Contains(low, "password") && !strings.Contains(low, "passphrase")
}

type liveTabFrame struct {
	text       string
	row, col   int
	cols, rows int
	top, lines int
	bracketed  bool
}

type liveTabAttempt struct {
	s              *session
	rev, gen, seq  uint64
	before         liveTabFrame
	draft, prefix  string
	start, caret   int
	tabs           int
	accepted       bool
	cancel, settle func()
}

// A returned draft and the cleanup of its live line are separate steps.
// Keep the send guard until the same prompt is seen empty again.
type liveTabCleanup struct {
	gen, after, written uint64
	prompt              string
	accepted            bool
	cancel              func()
}

func (s *session) liveTabBlocked() bool {
	return s != nil && (s.liveTabLocal || s.info.LiveTabPending)
}

func (m *macroUI) liveTabBlocks(ts []macros.Target) bool {
	for _, t := range ts {
		if m.w.sessions[t.ID].liveTabBlocked() {
			return true
		}
	}
	return false
}

// livePromptFrame reads the cursor row up to the cursor. The row must not
// be a wrapped continuation, and nothing may follow the cursor.
func livePromptFrame(s *session) (liveTabFrame, bool) {
	return liveFrame(s, false)
}

// liveFrame with trailing allowed ignores text after the cursor, such as a
// shell's grey inline suggestion, when reading back a completion.
func liveFrame(s *session, trailing bool) (liveTabFrame, bool) {
	if s == nil || s.view == nil || s.view.Emu == nil {
		return liveTabFrame{}, false
	}
	e := s.view.Emu
	if e.AltScreen() {
		return liveTabFrame{}, false
	}
	col, row := e.Cursor()
	line := e.ScreenLine(row)
	cols, rows := e.Size()
	if col < 1 || col >= cols-1 || line == nil || line.Wrapped || !trailing && line.Length() > col {
		return liveTabFrame{}, false
	}
	text := line.Text(0, col)
	if len(text) != col {
		return liveTabFrame{}, false
	}
	return liveTabFrame{text: text, row: row, col: col, cols: cols, rows: rows, top: e.Trimmed(), lines: e.Lines(), bracketed: e.BracketedPaste}, true
}

func (m *macroUI) liveTabNotice(text string) {
	m.w.shell.Toast(text, "")
}

func (m *macroUI) liveTarget(s *session) bool {
	w := m.w
	if s == nil || w.current() != s || w.sessions[s.info.ID] != s ||
		!core.LiveTabType(s.info.Type) || s.info.State != "connected" || s.info.Prompt != nil || s.prompt != nil ||
		s.busy || s.reconnectBusy || !w.shown(s) || !w.canMutate(s) ||
		s.input == nil || s.input.Queued() != 0 || s.input.sending || s.input.Err != nil ||
		s.view == nil || !s.view.InputEnabled || w.macroOwnsPager(s.info.ID) {
		return false
	}
	return s.info.LastOutputSeq != 0 && s.info.LastOutputSeq == s.lastSeq
}

func (m *macroUI) refreshLiveTabControls() {
	if m.liveTabHint == nil {
		return
	}
	s := m.w.current()
	m.liveTabHint.Hidden = true
	if s != nil && s.liveTabBlocked() {
		m.liveTabHint.Text = "Not submitted. Clear the line at the terminal prompt before sending."
		if f, ok := livePromptFrame(s); ok && s.liveTabPrompt != "" && strings.HasPrefix(f.text, s.liveTabPrompt) {
			if line := strings.TrimPrefix(f.text, s.liveTabPrompt); core.ValidLiveTabPrefix(line) {
				m.liveTabHint.Text = "At terminal prompt (not submitted): " + line
			}
		}
		m.liveTabHint.Tooltip = m.liveTabHint.Text + " Clear the terminal line before sending."
		if s.liveTabCleanup != nil {
			m.liveTabHint.Text = "Completion added. Clearing the temporary terminal line…"
			m.liveTabHint.Tooltip = m.liveTabHint.Text
		}
		m.liveTabHint.Hidden = false
	}
	ts := m.chosen()
	blocked := m.liveTabBlocks(ts)
	m.sendB.Disabled, m.insertB.Disabled = len(ts) == 0 || blocked, len(ts) == 0 || blocked
}

func (m *macroUI) afterLiveTab(d time.Duration, fn func()) func() {
	if m.liveAfter != nil {
		return m.liveAfter(d, fn)
	}
	if x := m.w.x; x != nil && x.Host != nil {
		return x.Host.After(d, fn)
	}
	return func() {}
}

func (m *macroUI) sendLiveTab(ctx context.Context, id string, req liveTabRequest, done func(error)) {
	if m.liveWrite != nil {
		m.liveWrite(id, req, done)
		return
	}
	if m.w.api.E == nil {
		done(errors.New("Terminal engine unavailable."))
		return
	}
	go func() {
		err := m.w.api.LiveTab(ctx, id, req)
		m.w.shell.Post(func() { done(err) })
	}()
}

// liveTabReady says whether Tab can use this terminal's own completion now.
func (m *macroUI) liveTabReady(s *session) bool {
	if m.mode != "current" || !m.liveTarget(s) || m.w.targetGen(s.info.ID) == 0 {
		return false
	}
	f, ok := livePromptFrame(s)
	return ok && livePromptOK(f.text)
}

func (m *macroUI) startLiveTab(s *session) {
	if m.liveTab != nil || s.liveTabBlocked() {
		m.liveTabNotice("Clear the unfinished line at the terminal prompt before pressing Tab again.")
		return
	}
	w := m.w
	if !m.liveTabReady(s) || w.x == nil || !w.x.Focused(m.input) {
		m.liveTabNotice("Tab completion needs the terminal at an idle prompt. No text was sent.")
		return
	}
	s.liveTabGen = w.targetGen(s.info.ID)
	f, _ := livePromptFrame(s)
	a, b := m.input.SelectionRange()
	draft := m.input.Value
	r := []rune(draft)
	if a != b {
		m.liveTabNotice("Place the caret in the command to complete it. No text was sent.")
		return
	}
	start := b
	for start > 0 && r[start-1] != '\n' {
		start--
	}
	prefix := string(r[start:b])
	if strings.TrimSpace(prefix) == "" {
		m.liveTabNotice("Type the start of a command, then press Tab.")
		return
	}
	if !core.ValidLiveTabPrefix(prefix) || f.col+len(prefix) >= f.cols-1 {
		m.liveTabNotice("Tab completion works on one line of plain text that fits at the prompt (no ?). No text was sent.")
		return
	}
	tabs := 1
	// A second Tab with nothing new asks Bash-style shells to list choices.
	if m.liveRepeat == s.info.ID+"\x00"+f.text+"\x00"+prefix {
		tabs = 2
	}
	m.liveRepeat = ""
	p := &liveTabAttempt{s: s, rev: w.revision(s.info.ID), gen: s.liveTabGen, seq: s.lastSeq,
		before: f, draft: draft, prefix: prefix, start: start, caret: b, tabs: tabs}
	m.liveTab = p
	s.liveTabLocal, s.liveTabAfter, s.liveTabManual, s.liveTabPrompt = true, s.lastSeq, false, f.text
	s.view.ScrollToBottom()
	m.refreshLiveTabControls()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	timer := m.afterLiveTab(3500*time.Millisecond, func() {
		m.finishLiveTab(p, "No completion came back. Check the terminal and clear the line there; the draft is unchanged.")
	})
	p.cancel = func() { cancel(); timer() }
	req := liveTabRequest{Generation: p.gen, OutputSeq: p.seq, BytesSent: s.info.BytesSent, Prefix: prefix, Bracketed: f.bracketed, Tabs: tabs}
	m.sendLiveTab(ctx, s.info.ID, req, func(err error) {
		if err != nil {
			var refused *engine.Error
			if errors.As(err, &refused) && refused.Status >= 400 && refused.Status < 500 && refused.Status != 408 {
				s.liveTabLocal = false
			}
			m.finishLiveTab(p, "Tab completion could not be sent. Check the terminal; the draft is unchanged.")
			return
		}
		if m.liveTab == p {
			p.accepted = true
			m.observeLiveTab()
		}
	})
}

func (m *macroUI) noteLiveTabManual(s *session) {
	if !s.liveTabBlocked() {
		return
	}
	m.stopLiveTabCleanup(s, "")
	s.liveTabManual = true
	if p := m.liveTab; p != nil && p.s == s {
		m.finishLiveTab(p, "")
	}
}

func (m *macroUI) reconcileLiveTab() {
	for _, s := range m.w.sessions {
		if s.info.LiveTabPending {
			s.liveTabLocal = false // the engine now owns the guard
		}
	}
	m.observeLiveTab()
	s := m.w.current()
	if s != nil {
		m.reconcileLiveTabCleanup(s)
		// Manual recovery also releases the guard without another key.
		if s.liveTabManual && !s.liveTabClearing && m.liveTarget(s) && s.lastSeq > s.liveTabAfter {
			if f, ok := livePromptFrame(s); ok && s.liveTabPrompt != "" && f.text == s.liveTabPrompt {
				if !s.info.LiveTabPending {
					s.liveTabLocal, s.liveTabManual, s.liveTabPrompt = false, false, ""
				} else if gen := m.w.targetGen(s.info.ID); gen != 0 {
					m.releaseLiveTab(s, gen, nil)
				}
			}
		}
	}
	m.refreshLiveTabControls()
}

func (m *macroUI) releaseLiveTab(s *session, gen uint64, c *liveTabCleanup) {
	s.liveTabClearing = true
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	req := liveTabRequest{Generation: gen, OutputSeq: s.lastSeq, BytesSent: s.info.BytesSent, Clear: true}
	m.sendLiveTab(ctx, s.info.ID, req, func(err error) {
		cancel()
		if m.w.sessions[s.info.ID] != s || m.w.targetGen(s.info.ID) != gen || s.info.State != "connected" {
			return
		}
		s.liveTabClearing = false
		if err == nil {
			s.info.LiveTabPending, s.liveTabLocal, s.liveTabManual, s.liveTabPrompt = false, false, false, ""
			if c != nil && s.liveTabCleanup == c {
				m.stopLiveTabCleanup(s, "")
			}
		} else if c != nil && s.liveTabCleanup == c {
			m.stopLiveTabCleanup(s, "Completion added. Check the terminal line is clear before trying again.")
		}
		m.refreshLiveTabControls()
	})
}

// startLiveTabCleanup erases the staged line with one Backspace per
// character that the terminal shows after its prompt.
func (m *macroUI) startLiveTabCleanup(p *liveTabAttempt, count int) {
	s := p.s
	if !m.liveTarget(s) || !s.info.LiveTabPending || s.liveTabManual {
		m.liveTabNotice("Completion added. Clear the unfinished line in the terminal before sending.")
		return
	}
	if count <= 0 {
		m.releaseLiveTab(s, p.gen, nil)
		return
	}
	c := &liveTabCleanup{gen: p.gen, after: s.lastSeq, written: s.info.BytesSent + uint64(count), prompt: p.before.text}
	s.liveTabCleanup = c
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	timer := m.afterLiveTab(3500*time.Millisecond, func() {
		if s.liveTabCleanup == c {
			m.stopLiveTabCleanup(s, "Completion added. Check and clear the temporary line if it is still at the prompt.")
		}
	})
	c.cancel = func() { cancel(); timer() }
	req := liveTabRequest{Generation: c.gen, OutputSeq: c.after, BytesSent: s.info.BytesSent, Erase: true, EraseCount: count}
	m.sendLiveTab(ctx, s.info.ID, req, func(err error) {
		if s.liveTabCleanup != c {
			return
		}
		if err != nil {
			m.stopLiveTabCleanup(s, "Completion added. Couldn't confirm that the terminal line was cleared.")
			return
		}
		c.accepted = true
		m.reconcileLiveTabCleanup(s)
	})
	m.refreshLiveTabControls()
}

func (m *macroUI) stopLiveTabCleanup(s *session, notice string) {
	if c := s.liveTabCleanup; c != nil {
		s.liveTabCleanup = nil
		if c.cancel != nil {
			c.cancel()
		}
		if notice != "" && m.w.current() == s {
			m.liveTabNotice(notice)
		}
		m.refreshLiveTabControls()
	}
}

func (m *macroUI) reconcileLiveTabCleanup(s *session) {
	c := s.liveTabCleanup
	if c == nil || !c.accepted || s.liveTabClearing || !s.info.LiveTabPending ||
		!m.liveTarget(s) || m.w.targetGen(s.info.ID) != c.gen ||
		s.lastSeq <= c.after || s.info.BytesSent != c.written {
		return
	}
	if f, ok := livePromptFrame(s); ok && f.text == c.prompt {
		m.releaseLiveTab(s, c.gen, c)
	}
}

func (m *macroUI) stillLiveTab(p *liveTabAttempt) bool {
	s, w := p.s, m.w
	return w.current() == s && w.sessions[s.info.ID] == s && w.revision(s.info.ID) == p.rev &&
		w.targetGen(s.info.ID) == p.gen && s.liveTabGen == p.gen && s.info.State == "connected" &&
		s.info.Prompt == nil && s.prompt == nil && !s.busy && !s.reconnectBusy &&
		w.shown(s) && w.canMutate(s) && m.mode == "current" && !m.composer.Hidden &&
		w.x != nil && w.x.Focused(m.input) && m.input.Value == p.draft
}

func (m *macroUI) observeLiveTab() {
	p := m.liveTab
	if p == nil {
		return
	}
	if !m.stillLiveTab(p) {
		m.finishLiveTab(p, "")
		return
	}
	if !p.accepted || p.s.lastSeq <= p.seq || p.s.lastSeq != p.s.info.LastOutputSeq {
		return
	}
	if p.settle != nil {
		p.settle()
	}
	seq := p.s.lastSeq
	p.settle = m.afterLiveTab(250*time.Millisecond, func() {
		if m.liveTab != p || !m.stillLiveTab(p) || p.s.lastSeq != seq || p.s.info.LastOutputSeq != seq {
			return
		}
		a, b := m.input.SelectionRange()
		f, ok := liveFrame(p.s, true)
		if !ok || a != p.caret || b != p.caret || f.cols != p.before.cols || !strings.HasPrefix(f.text, p.before.text) {
			return
		}
		// The terminal's line after its prompt is the completed command:
		// appended (Bash, devices), rewritten (PowerShell), or reprinted
		// below a list of choices.
		line := strings.TrimPrefix(f.text, p.before.text)
		for _, c := range line {
			if c < 0x20 || c == 0x7f {
				return
			}
		}
		listed := f.row != p.before.row || f.lines != p.before.lines || f.top != p.before.top
		if line != "" && line != p.prefix && !m.input.ReplaceRange(m.w.x, p.start, p.caret, line) {
			return
		}
		key := p.s.info.ID + "\x00" + p.before.text + "\x00" + p.prefix
		m.finishLiveTab(p, "")
		switch {
		case listed:
			m.liveTabNotice("The terminal listed the choices above. Type more and press Tab again.")
		case line == "":
			m.liveTabNotice("The terminal cleared the line. The draft is unchanged.")
		case line == p.prefix:
			m.liveRepeat = key
			m.liveTabNotice("No single completion. Press Tab again to list choices, or type more.")
		}
		m.startLiveTabCleanup(p, f.col-p.before.col)
	})
}

func (m *macroUI) finishLiveTab(p *liveTabAttempt, notice string) {
	if m.liveTab != p {
		return
	}
	m.liveTab = nil
	if p.cancel != nil {
		p.cancel()
	}
	if p.settle != nil {
		p.settle()
	}
	if notice != "" {
		m.liveTabNotice(notice)
	}
	m.refreshLiveTabControls()
}
