package app

import (
	"strconv"

	"networktoolkit/internal/capture"
	ui "networktoolkit/internal/nativeui"
)

// Packet actions use a fixed leading column, separate from the packet
// inspector's focused row. Copy and checkboxes never change the sort or
// open packet details, and release must match the original pressed target.
type packetResultAction struct {
	kind, column string
	number       uint64
	packet       capture.Packet
}

func (a packetResultAction) same(b packetResultAction) bool {
	return a.kind != "" && a.kind == b.kind && a.column == b.column && a.number == b.number
}

func packetCheckboxRect(row ui.Rect) ui.Rect {
	return ui.Rect{X: row.X + 7, Y: row.Y + (row.H-14)/2, W: 14, H: 14}
}

func packetRowCopyRect(row ui.Rect) ui.Rect {
	return ui.Rect{X: row.X + 29, Y: row.Y + 1, W: 43, H: row.H - 2}
}

func packetHeaderCopyRect(cell ui.Rect) ui.Rect {
	return ui.Rect{X: cell.Right() - 23, Y: cell.Y + 2, W: 21, H: cell.H - 4}
}

func paintPacketCheckbox(x *ui.Ctx, c ui.Canvas, r ui.Rect, checked, partial, hover bool) {
	fill, edge := x.Theme.Input, x.Theme.Border
	if hover {
		edge = x.Theme.Accent
	}
	if checked || partial {
		fill, edge = x.Theme.Accent, x.Theme.Accent
	}
	c.FillRoundRect(r, 3, fill)
	c.StrokeRoundRect(r, 3, 1, edge)
	if checked {
		ui.Icon(c, "check", r.Inset(ui.Uniform(2)), contrastText(fill))
	} else if partial {
		c.FillRect(ui.Rect{X: r.X + 3, Y: r.Y + 6, W: 8, H: 2}, contrastText(fill))
	}
}

func (t *packetTable) paintColumnCopy(x *ui.Ctx, c ui.Canvas, cell ui.Rect) {
	r := packetHeaderCopyRect(cell)
	color := x.Theme.Muted
	if x.Hovered(t) && r.Contains(x.Pointer()) {
		c.FillRoundRect(r, 4, x.Theme.Hover)
		color = x.Theme.Accent
	}
	if t.v.p.reportBusy {
		color = x.Theme.Faint
	}
	ui.Icon(c, "copy", r.Inset(ui.Uniform(4)), color)
}

func (t *packetTable) paintHeaderActions(x *ui.Ctx, c ui.Canvas) {
	r := ui.Rect{X: t.Bounds.X, Y: t.Bounds.Y, W: packetActionsW, H: packetHeadH}
	count := len(t.v.p.reportSelected["packets"])
	if t.v.selectionKnown {
		count = t.v.filteredSelected
	}
	checked := t.v.selectionKnown && count > 0 && count == t.v.total
	paintPacketCheckbox(x, c, packetCheckboxRect(r), checked, count > 0 && !checked, x.Hovered(t) && packetCheckboxRect(r).Contains(x.Pointer()))
	ui.TextCentered(c, x.Theme.SansFont(10, ui.WeightSemibold), x.Theme.Muted, r.X+31, r, "Copy")
	c.FillRect(ui.Rect{X: r.Right() - 1, Y: r.Y, W: 1, H: r.H}, x.Theme.Line)
}

func (t *packetTable) paintRowActions(x *ui.Ctx, c ui.Canvas, row ui.Rect, pk capture.Packet) {
	id := strconv.FormatUint(pk.Number, 10)
	checkbox := packetCheckboxRect(row)
	paintPacketCheckbox(x, c, checkbox, t.v.p.marked("packets", id), false, x.Hovered(t) && checkbox.Contains(x.Pointer()))
	r := packetRowCopyRect(row)
	c.FillRoundRect(r, 3, x.Theme.Panel)
	color := x.Theme.Muted
	if x.Hovered(t) && r.Contains(x.Pointer()) {
		c.FillRoundRect(r, 3, x.Theme.Hover)
		color = x.Theme.Accent
	}
	c.StrokeRoundRect(r, 3, 1, x.Theme.Line)
	ui.TextCentered(c, x.Theme.SansFont(10, ui.WeightMedium), color, r.X+8, r, "Copy")
	c.FillRect(ui.Rect{X: row.X + packetActionsW - 1, Y: row.Y, W: 1, H: row.H}, x.Theme.Line)
}

func (t *packetTable) resultActionAt(pt ui.Point) packetResultAction {
	if !t.Bounds.Contains(pt) || pt.X >= t.Bounds.Right()-8 {
		return packetResultAction{}
	}
	if pt.Y < t.Bounds.Y+packetHeadH {
		header := ui.Rect{X: t.Bounds.X, Y: t.Bounds.Y, W: packetActionsW, H: packetHeadH}
		if packetCheckboxRect(header).Contains(pt) {
			return packetResultAction{kind: "select-filtered"}
		}
		if pt.X < header.Right() {
			return packetResultAction{}
		}
		left := t.Bounds.X + packetActionsW - t.hx
		cols := t.columns()
		for i, width := range t.widths() {
			r := ui.Rect{X: left, Y: t.Bounds.Y, W: width, H: packetHeadH}
			if packetHeaderCopyRect(r).Contains(pt) {
				return packetResultAction{kind: "column-copy", column: cols[i].key}
			}
			left += width
		}
		return packetResultAction{}
	}
	i := t.rowAt(pt)
	if pk, ok := t.v.rows[i]; ok && i >= 0 {
		row := ui.Rect{X: t.Bounds.X, Y: t.Bounds.Y + packetHeadH + float64(i)*packetRowH - t.offset, W: packetActionsW, H: packetRowH}
		if packetCheckboxRect(row).Contains(pt) {
			return packetResultAction{kind: "row-select", number: pk.Number}
		}
		if packetRowCopyRect(row).Contains(pt) {
			return packetResultAction{kind: "row-copy", number: pk.Number, packet: pk}
		}
	}
	return packetResultAction{}
}

func (t *packetTable) runResultAction(action packetResultAction) {
	switch action.kind {
	case "row-select":
		id := strconv.FormatUint(action.number, 10)
		t.v.p.markResult("packets", id, !t.v.p.marked("packets", id))
	case "row-copy":
		t.v.p.copyResultRow(captureRowVisible(capturePacketRow(action.packet), len(packetVisibleColumns)))
	case "column-copy":
		t.v.copyColumn(action.column)
	case "select-filtered":
		t.v.changeFilteredSelection("toggle")
	}
}

func (t *packetTable) updateActionHover(pt ui.Point) {
	action := t.resultActionAt(pt)
	t.Cursor, t.Tooltip = ui.CursorArrow, ""
	switch action.kind {
	case "row-select":
		t.Tooltip = "Select this packet for export"
	case "row-copy":
		t.Tooltip = "Copy the displayed fields for this packet"
	case "column-copy":
		t.Tooltip = "Copy this column for every filtered packet in the current sort order"
	case "select-filtered":
		t.Tooltip = "Select or clear all filtered packets, including packets outside the current window"
	}
	if action.kind != "" {
		t.Cursor = ui.CursorHand
	}
}
