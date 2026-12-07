package editor

import (
	"strings"

	ui "networktoolkit/internal/nativeui"
)

type editorColorInput struct {
	swatch *ui.ColorButton
	hex    *ui.TextField
}

func (e *Editor) buildColorPanel() {
	e.colorInputs = make(map[string]editorColorInput)
	grid := &ui.Box{Axis: ui.AxisRow, Align: ui.AlignCenter, Wrap: true, Gap: 6}
	for _, role := range []struct{ key, label string }{
		{"bg", "Background"}, {"fg", "Normal text"}, {"comment", "Comments"},
		{"string", "Strings"}, {"keyword", "Keywords"}, {"number", "Numbers"}, {"property", "Properties"},
	} {
		apply := func(value string) { e.setCustomColor(role.key, value) }
		swatch := ui.NewColorButton(editorColorDefaults[role.key], role.label, apply)
		swatch.SwatchOnly = true
		swatch.Options.Title = "Choose " + role.label
		field := ui.NewTextField("", apply)
		field.Label = role.label + " hex color"
		field.Mono, field.Compact = true, true
		field.FixedW, field.Height, field.FontSize = 79, 25, 10
		field.SetValue(editorColorDefaults[role.key])
		field.OnEnter = func() {
			if field.Invalid {
				e.setMessage("Use #RRGGBB for the color.", true)
			}
		}
		e.colorInputs[role.key] = editorColorInput{swatch, field}
		label := ui.Text(role.label, 10, ui.WeightNormal, ui.ToneText)
		label.Grow, label.Shrink, label.Wrap = 1, true, true
		row := &ui.Box{Node: ui.Node{Children: []ui.Widget{label, swatch, field}}, Axis: ui.AxisRow, Gap: 6, Align: ui.AlignCenter}
		row.FixedW = 186
		grid.Children = append(grid.Children, row)
	}
	closeButton := ui.NewButton("Close", "", ui.BtnGhost, e.toggleColorPanel)
	closeButton.Small = true
	header := &ui.Box{Node: ui.Node{Children: []ui.Widget{
		ui.Text("Custom editor colors", 11, ui.WeightBold, ui.ToneText), ui.Spacer(), closeButton,
	}}, Axis: ui.AxisRow, Align: ui.AlignCenter}
	panel := &ui.Box{Node: ui.Node{Children: []ui.Widget{header, grid}}, Axis: ui.AxisColumn, Align: ui.AlignStretch, Gap: 5}
	panel.StyleFn = func(x *ui.Ctx) ui.Style {
		return ui.Style{Background: x.Theme.Panel2, Padding: ui.Sym(6, 11), Border: x.Theme.Border, BorderW: 1, BorderSides: ui.Sides(false, false, true, false)}
	}
	e.colorPanel = ui.NewScroll(panel)
	e.colorPanel.Grow = 0
	e.colorPanel.MaxH = 160
	e.colorPanel.Hidden = true
}

func (e *Editor) toggleColorPanel() {
	e.colorPanel.Hidden = !e.colorPanel.Hidden
	if !e.colorPanel.Hidden {
		e.syncColorPanel()
	}
	e.relayout()
}

func (e *Editor) setCustomColor(key, value string) {
	input := e.colorInputs[key]
	value = strings.ToLower(strings.TrimSpace(value))
	input.hex.Invalid = !goodColor.MatchString(value)
	if input.hex.Invalid {
		e.invalidate()
		return
	}
	e.customColors[key] = value
	e.paletteName, e.palette.Value = "custom", "custom"
	input.swatch.SetValue(value)
	if input.hex.Value != value {
		input.hex.SetValue(value)
	}
	e.keepPreferences()
	e.invalidate()
}

func (e *Editor) syncColorPanel() {
	for key, input := range e.colorInputs {
		value := e.customColors[key]
		if value == "" {
			value = editorColorDefaults[key]
		}
		input.swatch.SetValue(value)
		if input.hex.Value != value {
			input.hex.SetValue(value)
		}
		input.hex.Invalid = false
	}
}
