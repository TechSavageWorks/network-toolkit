package terminal

import (
	"math"
	"strings"
	"time"
	"unicode"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/term"
	"networktoolkit/internal/nativeui/terminal/highlight"
)

const valueDragThreshold = 5
const maxCopyLine = 1024 * 1024

var copyLabels = map[string]string{
	"address": "IP / CIDR", "mac": "MAC address", "interface": "Interface label",
	"hostname": "Hostname", "system-name": "System name", "vlan-name": "VLAN name", "vlan-id": "VLAN ID", "port-value": "Port",
	"warning": "Warning", "error": "Error", "success": "Status",
}

type copySnapshot struct {
	row, first, last    int
	alternate           bool
	text, source, label string
}

type copyGesture struct {
	at                    ui.Point
	anchorLine, anchorCol int
	value                 copySnapshot
}

// copyCell uses the hit cell, not the nearest selection boundary.
func (v *View) copyCell(p ui.Point) (line, col int, ok bool) {
	if v.cellW <= 0 || v.cellH <= 0 || !v.inner.Contains(p) {
		return 0, 0, false
	}
	col = int(math.Floor((p.X - v.inner.X) / v.cellW))
	row := int(math.Floor((p.Y - v.inner.Y) / v.cellH))
	cols, rows := v.Emu.Size()
	if col < 0 || col >= cols || row < 0 || row >= rows || v.line(v.top+row) == nil {
		return 0, 0, false
	}
	return v.top + row, col, true
}

func (v *View) copyHoverRow(x *ui.Ctx) int {
	if v.CopyOnClick && v.selDrag == 0 && !v.barDrag && v.copyPress == nil && x.Hovered(v) && !x.Pressed(v) {
		if line, _, ok := v.copyCell(x.Pointer()); ok {
			return line + 1
		}
	}
	return 0
}

// copyLine reads display cells, not terminal input or the raw escape stream.
func (v *View) copyLine(row int) copySnapshot {
	if v.line(row) == nil {
		return copySnapshot{}
	}
	first, last := row, row
	steps, cells := 0, 0
	for first > v.Emu.Trimmed() {
		line := v.line(first)
		if line == nil || !line.Wrapped {
			break
		}
		steps++
		if steps > maxCopyLine {
			return copySnapshot{}
		}
		first--
	}
	for {
		line := v.line(last + 1)
		if line == nil || !line.Wrapped {
			break
		}
		steps++
		if steps > maxCopyLine {
			return copySnapshot{}
		}
		last++
	}
	cols, _ := v.Emu.Size()
	var out strings.Builder
	for row := first; row <= last; row++ {
		line := v.line(row)
		if line == nil {
			return copySnapshot{}
		}
		n := min(cols, len(line.Cells))
		for n > 0 && line.Cells[n-1].Ch == 0 {
			n--
		}
		cells += n
		if cells > maxCopyLine {
			return copySnapshot{}
		}
		for i := 0; i < n; i++ {
			cell := line.Cells[i]
			if cell.Width == 0 {
				continue
			}
			if cell.Attr.Flags&term.AttrInvisible != 0 {
				out.WriteString(strings.Repeat(" ", int(max(cell.Width, 1))))
			} else if cell.Ch == 0 {
				out.WriteByte(' ')
			} else {
				if !unicode.IsControl(cell.Ch) {
					out.WriteRune(cell.Ch)
				}
				for _, r := range line.Combining(i) {
					if !unicode.IsControl(r) {
						out.WriteRune(r)
					}
				}
			}
			if out.Len() > maxCopyLine {
				return copySnapshot{}
			}
		}
	}
	text := out.String()
	return copySnapshot{row: row, first: first, last: last, alternate: v.Emu.AltScreen(), text: text, source: text, label: "Line"}
}

func (v *View) copyStillCurrent(s copySnapshot) bool {
	if s.text == "" || s.alternate != v.Emu.AltScreen() {
		return false
	}
	row := v.copyLine(s.row)
	return row.source == s.source && row.first == s.first && row.last == s.last
}

// identityCopyHit resolves only a visible contextual name, using the same
// display-cell mapping and hidden-cell rules as the highlighted copy targets.
func (v *View) identityCopyHit(line, col int, text string, rows []rowEntry) (string, string) {
	if len(rows) == 0 {
		return "", ""
	}
	previous := func(offset int) string {
		prior := v.line(rows[0].line - offset)
		if prior == nil || prior.Wrapped || len(prior.Cells) > 512 {
			return ""
		}
		var b strings.Builder
		for _, cell := range prior.Cells {
			if cell.Width == 0 {
				continue
			}
			if cell.Ch == 0 || cell.Attr.Flags&term.AttrInvisible != 0 {
				b.WriteByte(' ')
			} else {
				b.WriteRune(cell.Ch)
			}
		}
		return strings.TrimRight(b.String(), " ")
	}
	if hit := highlight.CopyIdentity(text, previous); hit != nil {
		if value := visibleCopyHit(line, col, text, rows, *hit); value != "" {
			return value, copyLabels[hit.Kind]
		}
	}
	for _, hit := range append(highlight.CopyVLAN(text, previous), highlight.CopyPorts(text, previous)...) {
		if value := visibleCopyHit(line, col, text, rows, hit); value != "" {
			return value, copyLabels[hit.Kind]
		}
	}
	return "", ""
}

func visibleCopyHit(line, col int, text string, rows []rowEntry, hit highlight.Hit) string {
	pointed := false
	for _, row := range rows {
		start, end := max(hit.Start, row.start), min(hit.End, row.end)
		if end <= start {
			continue
		}
		for j := start; j < end; j++ {
			if row.hidden[j-row.start] {
				return ""
			}
		}
		pointed = pointed || row.line == line && col >= row.starts[start-row.start] && col < row.ends[end-row.start-1]
	}
	if !pointed {
		return ""
	}
	return string([]rune(text)[hit.Start:hit.End])
}

// copyToken reuses Classic's whitelist and the marks actually drawn by the
// native highlighter. Combining and wide cells map through collect's spans.
func (v *View) copyToken(line, col int, snapshot copySnapshot) copySnapshot {
	if snapshot.text == "" || !v.Coloring.On || v.Emu.AltScreen() {
		return copySnapshot{}
	}
	text, rows, ok := v.collect(line)
	if !ok {
		return copySnapshot{}
	}
	if value, label := v.identityCopyHit(line, col, text, rows); value != "" {
		snapshot.text, snapshot.label = value, label
		return snapshot
	}
	rs := []rune(text)
	for _, hit := range highlight.Analyze(text, v.Coloring.Language, v.Coloring.Rules, v.Coloring.Ruleset, v.Coloring.Options) {
		label, copyable := copyLabels[hit.Kind]
		if !copyable {
			continue
		}
		for _, row := range rows {
			start, end := max(hit.Start, row.start), min(hit.End, row.end)
			if row.line != line || end <= start || col < row.starts[start-row.start] || col >= row.ends[end-row.start-1] {
				continue
			}
			for _, m := range v.marks(line) {
				_, _, underlined := v.underline(m.kind)
				color, colored := v.Coloring.Colors[m.kind]
				if m.kind == hit.Kind && col >= m.x && col < m.x+m.w && colored && color.A != 0 && (m.colorable || underlined) {
					snapshot.label = label
					snapshot.text = strings.Map(func(r rune) rune {
						if unicode.IsControl(r) {
							return -1
						}
						return r
					}, string(rs[hit.Start:hit.End]))
					return snapshot
				}
			}
		}
	}
	return copySnapshot{}
}

func (v *View) valueAt(p ui.Point) copySnapshot {
	line, col, ok := v.copyCell(p)
	if !ok {
		return copySnapshot{}
	}
	return v.copyToken(line, col, v.copyLine(line))
}

func (v *View) valuePress(e *ui.Event) *copyGesture {
	if !v.CopyOnClick || v.OnCopyValue == nil || v.Emu.Mouse != term.MouseOff ||
		e.Button != ui.ButtonLeft || e.Mods != 0 || e.Clicks > 1 {
		return nil
	}
	value := v.valueAt(e.Pos)
	if value.text == "" {
		return nil
	}
	line, col := v.cellAt(e.Pos)
	return &copyGesture{at: e.Pos, value: value, anchorLine: line, anchorCol: col}
}

func (v *View) KeepFocusOnMouseDown(e *ui.Event) bool {
	return v.valuePress(e) != nil
}

// showCopyFeedback is local to the console that actually wrote the clipboard.
// It does not consume rows, change the selection or take keyboard focus.
func (v *View) showCopyFeedback(x *ui.Ctx, label string) {
	if x == nil || x.Host == nil {
		return
	}
	if v.cancelCopyFeedback != nil {
		v.cancelCopyFeedback()
	}
	v.copyFeedback = label + " copied"
	v.cancelCopyFeedback = x.Host.After(1600*time.Millisecond, func() {
		v.copyFeedback = ""
		v.cancelCopyFeedback = nil
		x.Invalidate()
	})
	x.Invalidate()
}

// Use the painted cell marks for hover so pointer motion never reconstructs a
// logical line. The click still validates the full token and clipboard write.
func (v *View) copyHintLabel(line, col int) string {
	if v.OnCopyValue == nil || v.Emu.Mouse != term.MouseOff || !v.Coloring.On || v.Emu.AltScreen() {
		return ""
	}
	for _, m := range v.marks(line) {
		label := copyLabels[m.kind]
		_, _, underlined := v.underline(m.kind)
		if label == "" || col < m.x || col >= m.x+m.w || v.Coloring.Colors[m.kind].A == 0 || !(m.colorable || underlined) {
			continue
		}
		return label
	}
	if text, rows, ok := v.collect(line); ok {
		_, label := v.identityCopyHit(line, col, text, rows)
		return label
	}
	return ""
}

func (v *View) paintCopyHint(x *ui.Ctx, c ui.Canvas) {
	line, col, ok := v.copyCell(x.Pointer())
	if !ok {
		return
	}
	label := v.copyHintLabel(line, col)
	if label == "" {
		return
	}
	const message = "Copy"
	const height = 17.0
	font := x.Theme.SansFont(10, ui.WeightNormal)
	width := c.MeasureText(font, message).W + 10
	if width+4 > v.Bounds.W || v.Bounds.H < height+4 {
		return
	}
	left := x.Pointer().X + 14
	top := x.Pointer().Y + 12
	if top+height > v.Bounds.Bottom() {
		top = x.Pointer().Y - height - 4
	}
	r := ui.Rect{X: math.Min(left, v.Bounds.Right()-width-2), Y: math.Max(v.Bounds.Y+2, top), W: width, H: height}
	c.FillRoundRect(r, 4, x.Theme.Panel)
	c.StrokeRoundRect(r, 4, 1, x.Theme.Border)
	c.Text(font, x.Theme.Text, r.X+5, r.Y+2, message)
}

func (v *View) paintCopyFeedback(x *ui.Ctx, c ui.Canvas) {
	// A compact, theme-aware confirmation in the copying pane, not a banner
	// or a second tooltip. Reserve no terminal cells and don't take focus.
	const height, inset, radius = 30.0, 8.0, 9.0
	if v.copyFeedback == "" || v.Bounds.W < 56 || v.Bounds.H < height+2*inset {
		return
	}
	const icon, textOffset = 16.0, 30.0
	font := x.Theme.SansFont(12, ui.WeightSemibold)
	w := math.Min(v.Bounds.W-2*inset, c.MeasureText(font, v.copyFeedback).W+textOffset+10)
	r := ui.Rect{X: v.Bounds.Right() - inset - w, Y: v.Bounds.Bottom() - inset - height, W: w, H: height}
	shadow := r
	shadow.Y += 2
	c.FillRoundRect(shadow, radius, ui.Hex("#000000").WithAlpha(.12))
	c.FillRoundRect(r, radius, x.Theme.Panel)
	c.StrokeRoundRect(r, radius, 1, x.Theme.Border)
	c.PushClip(r)
	center := ui.Point{X: r.X + 8 + icon/2, Y: r.Y + height/2}
	c.FillRoundRect(ui.Rect{X: center.X - icon/2, Y: center.Y - icon/2, W: icon, H: icon}, icon/2, x.Theme.Good.WithAlpha(.16))
	elbow := ui.Point{X: center.X - 1, Y: center.Y + 2.5}
	c.Line(ui.Point{X: center.X - 4, Y: center.Y - .5}, elbow, 1.6, x.Theme.Good)
	c.Line(elbow, ui.Point{X: center.X + 4, Y: center.Y - 3}, 1.6, x.Theme.Good)
	c.Text(font, x.Theme.Text, r.X+textOffset, r.Y+7, v.copyFeedback)
	c.PopClip()
}
