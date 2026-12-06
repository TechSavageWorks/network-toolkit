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

func (v *View) paintCopyFeedback(x *ui.Ctx, c ui.Canvas) {
	const height = 22.0
	if v.copyFeedback == "" || v.Bounds.W <= 22 || v.Bounds.H < height+10 {
		return
	}
	font := x.Theme.SansFont(11, ui.WeightNormal)
	w := math.Min(v.Bounds.W-12, c.MeasureText(font, v.copyFeedback).W+14)
	r := ui.Rect{X: v.Bounds.Right() - 6 - w, Y: v.Bounds.Bottom() - 5 - height, W: w, H: height}
	c.FillRoundRect(r, 5, x.Theme.Panel)
	c.StrokeRoundRect(r, 5, 1, x.Theme.Line)
	c.PushClip(r)
	c.Text(font, x.Theme.Text, r.X+7, r.Y+3, v.copyFeedback)
	c.PopClip()
}
