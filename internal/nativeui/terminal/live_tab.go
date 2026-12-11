package terminal

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"networktoolkit/internal/macros"
	"networktoolkit/internal/nativeui/engine"
	core "networktoolkit/internal/terminal"
)

type liveTabRequest = core.LiveTabRequest

// Opt-in Bash-style SSH prompts only. Do not guess at console, password,
// privileged, multiline, or full-screen application prompts.
var liveBashPrompt = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,31}@[A-Za-z0-9][A-Za-z0-9_.-]{0,62}:(?:~|/)[A-Za-z0-9_./~+ -]{0,95}\$ $`)

type liveTabFrame struct {
	text       string
	row, col   int
	cols, rows int
	top, lines int
}

type liveTabAttempt struct {
	s              *session
	rev, gen, seq  uint64
	before         liveTabFrame
	draft, prefix  string
	caret          int
	accepted       bool
	cancel, settle func()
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

func livePromptFrame(s *session) (liveTabFrame, bool) {
	if s == nil || s.view == nil || s.view.Emu == nil {
		return liveTabFrame{}, false
	}
	e := s.view.Emu
	// Require Bash/Readline's literal paste mode. The engine sends one
	// bracketed, checked text fragment and HT, with no CR or LF.
	if e.AltScreen() || !e.BracketedPaste || !e.CursorVisible {
		return liveTabFrame{}, false
	}
	col, row := e.Cursor()
	line := e.ScreenLine(row)
	cols, rows := e.Size()
	if col < 1 || col >= cols-1 || line == nil || line.Wrapped || line.Length() > col {
		return liveTabFrame{}, false
	}
	text := line.Text(0, col)
	if len(text) != col {
		return liveTabFrame{}, false
	}
	return liveTabFrame{text: text, row: row, col: col, cols: cols, rows: rows, top: e.Trimmed(), lines: e.Lines()}, true
}

func (m *macroUI) liveTabNotice(text string) {
	m.w.shell.Toast(text, "")
}

func (m *macroUI) liveTarget(s *session) bool {
	w := m.w
	if s == nil || w.current() != s || w.sessions[s.info.ID] != s ||
		s.info.Type != "ssh" || s.info.State != "connected" || s.info.Prompt != nil || s.prompt != nil ||
		s.busy || s.reconnectBusy || !w.shown(s) || !w.canMutate(s) ||
		s.input == nil || s.input.Queued() != 0 || s.input.sending || s.input.Err != nil ||
		s.view == nil || !s.view.InputEnabled || w.macroOwnsPager(s.info.ID) {
		return false
	}
	return s.info.LastOutputSeq != 0 && s.info.LastOutputSeq == s.lastSeq
}

func (m *macroUI) toggleLiveTab() {
	s := m.w.current()
	if s == nil {
		return
	}
	if s.liveTabGen != 0 {
		s.liveTabGen = 0
		m.liveTabNotice("Live Tab turned off. Clear any unfinished line in the terminal before sending.")
	} else if gen := m.w.targetGen(s.info.ID); gen != 0 && m.mode == "current" && s.info.Type == "ssh" {
		s.liveTabGen = gen
		m.liveTabNotice("Live Tab: sends one visible draft line and Tab, never Enter.")
	} else {
		m.liveTabNotice("Choose Current terminal and connect to an SSH shell first.")
	}
	m.refreshLiveTabControls()
	if m.w.x != nil {
		m.w.x.Focus(m.input)
	}
}

func (m *macroUI) refreshLiveTabControls() {
	if m.liveTabB == nil {
		return
	}
	s := m.w.current()
	m.liveTabB.Hidden = s == nil || s.info.Type != "ssh"
	m.liveTabB.Disabled = s == nil || m.mode != "current" || s.info.State != "connected"
	m.liveTabB.Selected = s != nil && s.liveTabGen != 0
	m.liveTabHint.Hidden = true
	if s != nil && s.liveTabBlocked() {
		m.liveTabB.Tooltip = "A Live Tab draft may still be at the SSH prompt. Clear it there before sending."
		m.liveTabHint.Text = "Not submitted. Clear the live prompt before sending."
		if f, ok := livePromptFrame(s); ok && s.liveTabPrompt != "" && strings.HasPrefix(f.text, s.liveTabPrompt) {
			if line := strings.TrimPrefix(f.text, s.liveTabPrompt); core.ValidLiveTabPrefix(line) {
				m.liveTabHint.Text = "At live prompt (not submitted): " + line
			}
		}
		m.liveTabHint.Tooltip = m.liveTabHint.Text + " Clear the live prompt before sending."
		m.liveTabHint.Hidden = false
	} else {
		m.liveTabB.Tooltip = "Use Bash's own Tab completion for this SSH session. Types one draft line and Tab, never Enter."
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

func (m *macroUI) startLiveTab(s *session) {
	if m.liveTab != nil || s.liveTabBlocked() {
		m.liveTabNotice("Clear the unfinished line at the live prompt before using Live Tab again.")
		return
	}
	w := m.w
	if m.mode != "current" || !m.liveTarget(s) || s.liveTabGen != w.targetGen(s.info.ID) || w.x == nil || !w.x.Focused(m.input) {
		m.liveTabNotice("Live Tab needs the same connected SSH session and an idle Bash prompt.")
		return
	}
	f, ok := livePromptFrame(s)
	if !ok || !liveBashPrompt.MatchString(f.text) {
		m.liveTabNotice("Live Tab needs an empty, visible Bash prompt. No text was sent.")
		return
	}
	a, b := m.input.SelectionRange()
	draft := m.input.Value
	r := []rune(draft)
	if a != b || b < len(r) && r[b] != '\n' {
		m.liveTabNotice("Place the caret at the end of one draft line. No text was sent.")
		return
	}
	start := b
	for start > 0 && r[start-1] != '\n' {
		start--
	}
	prefix := string(r[start:b])
	if !core.ValidLiveTabPrefix(prefix) || f.col+len(prefix) >= f.cols-1 {
		m.liveTabNotice("Live Tab needs one short line of plain text that fits at the prompt. No text was sent.")
		return
	}
	p := &liveTabAttempt{s: s, rev: w.revision(s.info.ID), gen: s.liveTabGen, seq: s.lastSeq,
		before: f, draft: draft, prefix: prefix, caret: b}
	m.liveTab = p
	s.liveTabLocal, s.liveTabAfter, s.liveTabManual, s.liveTabPrompt = true, s.lastSeq, false, f.text
	s.view.ScrollToBottom()
	m.refreshLiveTabControls()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	timer := m.afterLiveTab(2200*time.Millisecond, func() {
		m.finishLiveTab(p, "No unambiguous Live Tab result. Check the live terminal; the draft is unchanged.")
	})
	p.cancel = func() { cancel(); timer() }
	req := liveTabRequest{Generation: p.gen, OutputSeq: p.seq, BytesSent: s.info.BytesSent, Prefix: prefix}
	m.sendLiveTab(ctx, s.info.ID, req, func(err error) {
		if err != nil {
			var refused *engine.Error
			if errors.As(err, &refused) && refused.Status >= 400 && refused.Status < 500 && refused.Status != 408 {
				s.liveTabLocal = false
			}
			m.finishLiveTab(p, "Live Tab could not confirm the result. Check the live terminal; the draft is unchanged.")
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
	// A human clears the live line with their own normal terminal controls.
	// Releasing the app's guard does not transmit any terminal characters.
	if s != nil && s.liveTabManual && !s.liveTabClearing && m.liveTarget(s) &&
		s.lastSeq > s.liveTabAfter {
		if f, ok := livePromptFrame(s); ok && liveBashPrompt.MatchString(f.text) {
			if !s.info.LiveTabPending {
				s.liveTabLocal, s.liveTabManual, s.liveTabPrompt = false, false, ""
			} else if gen := m.w.targetGen(s.info.ID); gen != 0 {
				s.liveTabClearing = true
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				req := liveTabRequest{Generation: gen, OutputSeq: s.lastSeq, BytesSent: s.info.BytesSent, Clear: true}
				m.sendLiveTab(ctx, s.info.ID, req, func(err error) {
					cancel()
					s.liveTabClearing = false
					if err == nil {
						s.info.LiveTabPending, s.liveTabLocal, s.liveTabManual, s.liveTabPrompt = false, false, false, ""
					}
					m.refreshLiveTabControls()
				})
			}
		}
	}
	m.refreshLiveTabControls()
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
	p.settle = m.afterLiveTab(160*time.Millisecond, func() {
		if m.liveTab != p || !m.stillLiveTab(p) || p.s.lastSeq != seq || p.s.info.LastOutputSeq != seq {
			return
		}
		a, b := m.input.SelectionRange()
		f, ok := livePromptFrame(p.s)
		want := p.before.text + p.prefix
		if !ok || a != p.caret || b != p.caret || f.row != p.before.row || f.cols != p.before.cols ||
			f.rows != p.before.rows || f.top != p.before.top || f.lines != p.before.lines || !strings.HasPrefix(f.text, want) {
			return
		}
		suffix := strings.TrimPrefix(f.text, want)
		token := strings.TrimSuffix(suffix, " ")
		// Accept one append-only completion on the same rendered line, not
		// listings, prompts, rewritten lines, or executable-looking output.
		if suffix != " " && (!core.ValidLiveTabPrefix(token) || strings.Contains(token, " ")) {
			return
		}
		if m.input.InsertAtCaret(m.w.x, suffix) {
			m.finishLiveTab(p, "Live completion added to draft. Clear the unfinished line in the terminal before sending.")
		}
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
