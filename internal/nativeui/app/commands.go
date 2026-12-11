package app

import "networktoolkit/internal/nativeui"

// Command is a row of Search tools and commands (ux-command-palette.js).
// Commands are a view over existing controls: they never store data.
type Command struct {
	Label, Group, Shortcut, Keywords string
	Run                              func()
}

// HelpRow is a row of Keyboard shortcuts and help: group, keys, what it does.
type HelpRow struct{ Group, Keys, Text string }

var (
	commandSources []func(s *Shell) []Command
	helpRows       []HelpRow
)

// RegisterCommands adds commands to the palette (Terminal and Text Editor
// add theirs while their page shows). Call from init.
func RegisterCommands(fn func(s *Shell) []Command) { commandSources = append(commandSources, fn) }

// Commands are the registered commands for this window now.
func (s *Shell) Commands() []Command {
	var out []Command
	for _, fn := range commandSources {
		out = append(out, fn(s)...)
	}
	return out
}

// RegisterHelp adds rows to the help sheet, in order. Call from init.
func RegisterHelp(rows ...HelpRow) { helpRows = append(helpRows, rows...) }

// HelpRows are the registered help rows.
func HelpRows() []HelpRow { return helpRows }

// PageContent is the shown page's area (the palette lists its buttons).
func (s *Shell) PageContent() nativeui.Widget { return s.content }

// Shortcut runs the active page's reserved shortcuts before controls can
// interpret them, and handles F1 and Ctrl+Shift+P when nothing has the focus.
func (s *Shell) Shortcut(x *nativeui.Ctx, e *nativeui.Event) bool {
	if page, ok := s.built[s.Active].(interface {
		ReservedShortcut(*nativeui.Ctx, *nativeui.Event) bool
	}); ok && !s.drawer && page.ReservedShortcut(x, e) {
		return true
	}
	if !x.Focused(nil) {
		return false
	}
	if page, ok := s.built[s.Active].(interface {
		UnfocusedShortcut(*nativeui.Ctx, *nativeui.Event) bool
	}); ok && !s.drawer && page.UnfocusedShortcut(x, e) {
		return true
	}
	return s.Event(x, e)
}
