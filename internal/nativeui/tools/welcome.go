package tools

import (
	ui "networktoolkit/internal/nativeui"
)

// Welcome and quick starts (ux-phase5.js, ux-phase5.css): a panel above the
// page heading of the main window. The automatic welcome shows on Overview
// until it is dismissed (firstLaunchWelcomeSeen, shared); F1 help and the
// command search open it again on the page where it was asked for. It is
// presentation only and starts nothing until a choice is pressed.

// startWelcome hooks the welcome into the main window (never a detached or
// standalone window).
func (e *env) startWelcome() {
	s := e.shell
	if s.View() != nil || s.App() != "" || s.Standalone() != "" {
		return
	}
	s.OnWelcome = func() { e.openWelcome(true) }
	check := func() { e.openWelcome(false) }
	e.app.State.Subscribe("firstLaunchWelcomeSeen", check)
	if e.app.State.Loaded() {
		check()
	}
}

func (e *env) welcomeSeen() bool {
	var seen bool
	e.app.State.Get("firstLaunchWelcomeSeen", &seen)
	return seen
}

// openWelcome is open(manual) of ux-phase5.js.
func (e *env) openWelcome(manual bool) {
	s := e.shell
	if !e.app.State.Loaded() || (!manual && e.welcomeSeen()) {
		return
	}
	on := ""
	if manual {
		on = s.Active
	} else if s.WelcomeShown() {
		return
	}
	s.SetWelcome(e.welcomePanel(), on)
}

// dismissWelcome is dismiss(): the panel goes and the first-launch welcome
// is marked seen.
func (e *env) dismissWelcome() {
	e.shell.SetWelcome(nil, "")
	if e.app.State.Loaded() && !e.welcomeSeen() {
		e.app.State.Set("firstLaunchWelcomeSeen", true)
	}
}

func (e *env) welcomePanel() ui.Widget {
	title := &ui.Label{Text: "Welcome to Network Toolkit", Size: 18, Weight: ui.WeightBold, Wrap: true}
	intro := &ui.Label{Text: "Choose a starting point. No connection or network change begins until you select an action.", Size: 12, Tone: ui.ToneMuted, Wrap: true}
	words := ui.VBox(5, title, intro)
	words.Grow, words.Shrink = 1, true
	dismiss := smallBtn("Dismiss", "", "ghost", e.dismissWelcome)
	dismiss.Label = "Dismiss welcome"
	head := &ui.Box{Node: ui.Node{Children: []ui.Widget{words, dismiss}}, Axis: ui.AxisRow, Align: ui.AlignStart, Gap: 20}
	choice := func(text, page string, kind ui.ButtonKind) *ui.Button {
		b := ui.NewButton(text, "", kind, func() {
			e.dismissWelcome()
			e.navigate(page)
		})
		b.Height = 34
		return b
	}
	choices := &ui.Box{Node: ui.Node{Children: []ui.Widget{
		choice("Check a device", "quick", ui.BtnPrimary),
		choice("Open a terminal", "terminal", ui.BtnDefault),
		choice("Transfer files", "sftp", ui.BtnDefault),
	}}, Axis: ui.AxisRow, Align: ui.AlignCenter, Gap: 8, Wrap: true, RowGap: 8,
		Style: ui.Style{Padding: ui.Insets{Top: 15, Bottom: 10}}}
	foot := &ui.Label{Text: "Open this guide again from F1 Help or the command search.", Size: 12, Tone: ui.ToneMuted, Wrap: true}
	card := &ui.Box{Node: ui.Node{Children: []ui.Widget{head, choices, foot}}, Axis: ui.AxisColumn, Align: ui.AlignStretch}
	card.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.Panel, Border: x.Theme.Border, BorderW: 1, Radius: x.Theme.Radius, Padding: ui.Insets{Top: 19, Right: 21, Bottom: 19, Left: 21}}
	}
	// .ux-welcome: margin 12px 20px 4px.
	return &ui.Box{Node: ui.Node{Children: []ui.Widget{card}}, Axis: ui.AxisColumn, Align: ui.AlignStretch, Style: ui.Style{Padding: ui.Insets{Top: 12, Right: 20, Bottom: 4, Left: 20}}}
}
