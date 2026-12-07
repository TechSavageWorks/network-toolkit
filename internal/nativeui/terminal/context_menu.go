package terminal

import (
	"encoding/json"
	"slices"

	ui "networktoolkit/internal/nativeui"
)

// These IDs, default choices, groups and revision match
// web/assets/terminal-interaction.js. Only a checkbox changes the saved
// menu list, so either interface can continue using the other's settings.
type terminalMenuEntry struct {
	id, text, icon, key, group string
}

var terminalMenuEntries = []terminalMenuEntry{
	{"copy", "Copy selection", "copy", "Ctrl+Shift+C", "clipboard"},
	{"copy-line", "Copy line", "copy", "", "clipboard"},
	{"copy-token", "Copy highlighted value", "copy", "", "clipboard"},
	{"paste", "Paste", "clipboard", "Ctrl+V", "clipboard"},
	{"scroll-top", "Scroll to top", "arrowUp", "", "output"},
	{"scroll-bottom", "Scroll to bottom", "arrowDown", "", "output"},
	{"paste-start", "Jump to batch start", "outputStart", "", "output"},
	{"paste-previous", "Previous batch", "arrowUp", "", "output"},
	{"paste-next", "Next batch", "arrowDown", "", "output"},
	{"select-paste-output", "Select batch output", "terminal", "", "output"},
	{"copy-paste-output", "Copy batch output", "copy", "", "output"},
	{"copy-paste-all", "Copy commands + output", "copy", "", "output"},
	{"send-editor", "Send to Text Editor…", "sendEditor", "", "output"},
	{"select-all", "Select all output", "terminal", "", "clipboard"},
	{"search", "Find in output", "search", "Ctrl+Shift+F", "output"},
	{"clear", "Clear scrollback", "trash", "", "output"},
	{"export", "Export transcript", "download", "", "output"},
	{"zoom-in", "Larger text", "plus", "Ctrl+wheel up", "display"},
	{"zoom-out", "Smaller text", "minus", "Ctrl+wheel down", "display"},
	{"reset-font", "Reset text size", "refresh", "", "display"},
	{"maximize", "Maximize / restore pane", "maximize", "", "display"},
	{"control-c", "Send Ctrl+C", "stop", "", "session"},
	{"pager-toggle", "Toggle auto pager", "play", "", "session"},
	{"reconnect", "Reconnect", "refresh", "", "session"},
	{"disconnect", "Disconnect", "stop", "", "session"},
	{"move", "Detach / reattach", "external", "", "session"},
}

const terminalMenuRevision = 2

var defaultTerminalMenu = []string{"copy", "copy-line", "copy-token", "paste", "scroll-top", "scroll-bottom", "paste-start", "copy-paste-output", "send-editor", "select-all", "search", "export", "zoom-in", "zoom-out", "control-c", "move"}

func terminalMenuChoices(raw map[string]json.RawMessage) []string {
	var saved []string
	if json.Unmarshal(raw["menuItems"], &saved) != nil || saved == nil {
		saved = defaultTerminalMenu
	}
	var revision int
	if json.Unmarshal(raw["menuRevision"], &revision) != nil {
		revision = 1
	}
	if revision < terminalMenuRevision && !slices.Contains(saved, "send-editor") {
		saved = append(slices.Clone(saved), "send-editor")
	}
	return saved
}

func (w *Workspace) contextMenuChoices() []string {
	var raw map[string]json.RawMessage
	w.store().Get("terminalInteraction", &raw)
	return terminalMenuChoices(raw)
}

func (w *Workspace) setContextMenuChoice(id string, checked bool) {
	var raw map[string]json.RawMessage
	w.store().Get("terminalInteraction", &raw)
	if raw == nil {
		raw = map[string]json.RawMessage{}
	}
	saved := slices.Clone(terminalMenuChoices(raw))
	if checked && !slices.Contains(saved, id) {
		saved = append(saved, id)
	}
	if !checked {
		saved = slices.DeleteFunc(saved, func(s string) bool { return s == id })
	}
	if saved == nil {
		saved = []string{}
	}
	raw["menuItems"], _ = json.Marshal(saved)
	raw["menuRevision"], _ = json.Marshal(terminalMenuRevision)
	_ = w.store().Set("terminalInteraction", raw)
}

func (w *Workspace) showConsoleMenu(x *ui.Ctx, s *session, at ui.Point, keyboard bool) {
	if s == nil || x == nil {
		return
	}
	v := s.view
	line, col, ok := v.copyCell(at)
	if keyboard {
		cols, rows := v.Emu.Size()
		cx, cy := v.Emu.Cursor()
		line = clamp(v.Emu.Trimmed()+v.Emu.Lines()-rows+cy, v.top, v.top+rows-1)
		col, ok = clamp(cx, 0, cols-1), true
	}
	row, value := copySnapshot{}, copySnapshot{}
	if ok {
		row = v.copyLine(line)
		value = v.copyToken(line, col, row)
	}
	ui.OpenMenu(x, ui.Rect{X: at.X, Y: at.Y}, w.consoleMenuItems(s, row, value), 242)
}

func (w *Workspace) consoleMenuItems(s *session, row, value copySnapshot) []ui.MenuItem {
	v := s.view
	rev, pane := w.revision(s.info.ID), w.paneFocus
	valid := func() bool {
		return w.paneFocus == pane && w.current() == s && w.sessions[s.info.ID] == s && w.shown(s) && w.revision(s.info.ID) == rev
	}
	copyFrom := func(snapshot copySnapshot) func() {
		return func() {
			if !v.copyStillCurrent(snapshot) {
				w.toast("The terminal output changed. Choose the line or value again.")
				return
			}
			w.copyConsoleValue(v, snapshot.text, snapshot.label)
		}
	}

	type action struct {
		run      func()
		disabled bool
	}
	acceptsInput := func() bool {
		return s.info.State == "connected" && w.canMutate(s) && !s.busy && !w.dv.moving && !w.dv.returning
	}
	connected := acceptsInput()
	liveNow := w.canMutate(s) && !s.busy && live(s.info.State) && s.info.State != "disconnecting"
	font := w.store().Int("terminalFontSize", 13)
	actions := map[string]action{
		"copy":                {w.copySelection, !v.HasSelection()},
		"copy-line":           {copyFrom(row), row.text == ""},
		"copy-token":          {copyFrom(value), value.text == ""},
		"paste":               {w.pasteClipboard, !connected},
		"scroll-top":          {func() { w.scrollConsole(false) }, false},
		"scroll-bottom":       {func() { w.scrollConsole(true) }, false},
		"paste-start":         {func() { w.jumpOutputBlock(s, menuPasteBlock(s), "start") }, false},
		"paste-previous":      {func() { w.stepBatch(-1) }, false},
		"paste-next":          {func() { w.stepBatch(1) }, false},
		"select-paste-output": {func() { w.selectOutputBlock(s, menuPasteBlock(s)) }, false},
		"copy-paste-output":   {func() { w.copyOutputBlock(s, menuPasteBlock(s), w.prefs(s).include) }, false},
		"copy-paste-all":      {func() { w.copyOutputBlock(s, menuPasteBlock(s), true) }, false},
		"send-editor":         {w.sendToEditor, !v.HasSelection() && s.out.current() == nil},
		"select-all": {func() {
			v.SelectAll()
			if w.interaction().CopyOnSelect {
				w.copyConsoleValue(v, v.SelectionText(), "Selection")
			}
			w.syncConsole()
		}, false},
		"search":     {func() { w.toggleFind(true) }, false},
		"clear":      {w.clearScrollback, false},
		"export":     {w.exportTranscript, false},
		"zoom-in":    {func() { w.setFontSize(contextFontStep(font, 1)) }, font >= 36},
		"zoom-out":   {func() { w.setFontSize(contextFontStep(font, -1)) }, font <= 8},
		"reset-font": {func() { w.setFontSize(13) }, false},
		"maximize": {func() {
			if w.paneMax == w.paneFocus {
				w.paneMax = -1
			} else {
				w.paneMax = w.paneFocus
			}
			w.sync()
		}, w.paneCount() < 2},
		"control-c": {func() { w.sendKey("\x03") }, !connected},
		"pager-toggle": {func() {
			if !acceptsInput() {
				return
			}
			s.out.prefs.autoPager = boolp(!w.prefs(s).autoPager)
			w.syncConsole()
			w.schedulePager(s)
			msg := "Auto pager disabled."
			if w.prefs(s).autoPager {
				msg = "Auto pager enabled."
			}
			w.shell.Toast(msg, "")
		}, !connected},
		"reconnect":  {func() { w.reconnect(s) }, !w.canMutate(s) || s.busy || live(s.info.State)},
		"disconnect": {func() { w.disconnect(s) }, !liveNow},
		"move":       {w.moveWindow, w.detach == nil || w.detach.Disabled},
	}
	name, _ := tabLabels(s.info)
	items := []ui.MenuItem{{Text: name, Header: true}}
	group := ""
	choices := w.contextMenuChoices()
	for _, spec := range terminalMenuEntries {
		if !slices.Contains(choices, spec.id) {
			continue
		}
		a, ok := actions[spec.id]
		if !ok {
			continue
		}
		if group != "" && spec.group != group {
			items = append(items, ui.MenuItem{Divider: true})
		}
		group = spec.group
		items = append(items, ui.MenuItem{Text: spec.text, Icon: spec.icon, Hint: spec.key, Disabled: a.disabled, Action: func() {
			if valid() {
				a.run()
			}
		}})
	}
	if group != "" {
		items = append(items, ui.MenuItem{Divider: true})
	}
	items = append(items, ui.MenuItem{Text: "Mouse and keyboard settings", Icon: "settings", Action: w.openConsoleInputSettings})
	return items
}

// menuPasteBlock matches Classic pasteChoice without changing the current
// output selection just to copy or inspect a batch.
func menuPasteBlock(s *session) *outBlock {
	if b := s.out.current(); b != nil && b.kind == "paste" {
		return b
	}
	for i := len(s.out.hist) - 1; i >= 0; i-- {
		if b := s.out.hist[i]; b.kind == "paste" {
			return b
		}
	}
	return nil
}

func contextFontStep(size, dir int) int {
	steps := [...]int{8, 9, 10, 11, 12, 13, 14, 16, 18, 20, 22, 24, 28, 32, 36}
	if dir > 0 {
		for _, v := range steps {
			if v > size {
				return v
			}
		}
	} else {
		for i := len(steps) - 1; i >= 0; i-- {
			if steps[i] < size {
				return steps[i]
			}
		}
	}
	return size
}

func (w *Workspace) openConsoleInputSettings() {
	if w.x == nil {
		return
	}
	if w.settings == nil || w.settings.ov == nil {
		w.toggleSettings()
	}
	if p := w.settings; p != nil && p.ov != nil {
		p.tabs.Active = "input"
		p.tabs.OnSelect("input")
		w.x.UI.Layout()
		w.x.Focus(p.tabs)
	}
}
