package terminal

import (
	"math"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/app"
)

const commandBarInset = 12

// commandStage layers the composer over the terminal panel above its footer. The base keeps
// its full rectangle: opening, expanding or hiding the composer never changes
// a terminal pane's dimensions or causes a PTY resize.
type commandStage struct {
	ui.Node
	base     *ui.Box
	footer   *ui.Box
	composer *ui.Box
	macro    *macroUI
}

func newCommandStage(base, footer, composer *ui.Box, macro *macroUI) *commandStage {
	return &commandStage{
		Node: ui.Node{Children: []ui.Widget{base, composer}, Grow: 1, Shrink: true},
		base: base, footer: footer, composer: composer, macro: macro,
	}
}

func (s *commandStage) Measure(x *ui.Ctx, avail ui.Size) ui.Size {
	return s.base.Measure(x, avail)
}

func (s *commandStage) Layout(x *ui.Ctx, r ui.Rect) {
	s.Bounds = r
	s.base.Layout(x, r)
	if !ui.Visible(s.composer) {
		return
	}
	// Grow the text area only into room left after wrapping its controls.
	// Compact windows keep at least one editable line and a working scrollbar.
	width := math.Max(0, r.W-2*commandBarInset)
	bottom := s.footer.Bounds.Y - commandBarInset
	available := math.Max(0, bottom-r.Y-commandBarInset)
	input := s.macro.input
	desired := 62.
	if s.macro.expanded {
		desired = 108
	}
	input.FixedH = 30
	minimum := ui.MeasureOf(x, s.composer, ui.Size{W: width, H: available}).H
	input.FixedH = math.Min(desired, 30+math.Max(0, available-minimum))
	height := math.Min(available, minimum+input.FixedH-30)
	s.composer.Layout(x, ui.Rect{X: r.X + commandBarInset, Y: bottom - height, W: width, H: height})
}

func (s *commandStage) Paint(x *ui.Ctx, c ui.Canvas) {
	ui.PaintChildren(x, c, &s.Node)
}

func (s *commandStage) Event(*ui.Ctx, *ui.Event) bool { return false }

func (w *Workspace) toggleCommandBar() {
	if w.x == nil || w.x.UI == nil || w.composer == nil {
		return
	}
	u := w.x.UI
	opening := w.composer.Hidden
	if opening {
		w.composerFocus = u.Focus()
	}
	w.composer.Hidden = !opening
	w.mac.renderComposer()
	u.Layout()
	if opening {
		u.SetFocus(w.mac.input)
	} else {
		// Focus can have belonged to a pane that was closed or moved while
		// drafting. Only restore a control still visible in this workspace.
		target := w.composerT
		if last := w.composerFocus; last != nil && !last.Base().Disabled && withinVisible(w, last) {
			u.SetFocus(last)
		} else {
			u.SetFocus(target)
		}
		w.composerFocus = nil
	}
	w.x.Invalidate()
}

func withinVisible(root, target ui.Widget) bool {
	found := false
	ui.Walk(root, func(v ui.Widget) bool {
		found = v == target
		return !found
	})
	return found
}

// ReservedShortcut runs before a focused button can treat Space as Send.
func (w *Workspace) ReservedShortcut(x *ui.Ctx, e *ui.Event) bool {
	if e.Kind != ui.KeyDown || w.composer == nil || x.UI == nil {
		return false
	}
	if focus := x.UI.Focus(); focus != nil && !withinVisible(w, focus) {
		return false
	}
	toggle := e.Key == ui.KeySpace && e.Mods == ui.ModCtrl|ui.ModShift
	dismiss := e.Key == ui.KeyEscape && e.Mods == 0 && !w.composer.Hidden &&
		(withinVisible(w.composer, x.UI.Focus()) || x.Focused(w.composerT))
	if toggle || dismiss {
		w.toggleCommandBar()
		return true
	}
	return false
}

func init() {
	app.RegisterHelp(app.HelpRow{Group: "Terminal", Keys: "Ctrl+Shift+Space", Text: "Show or hide the command bar without sending the draft"})
}
