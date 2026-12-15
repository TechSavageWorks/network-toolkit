package tools

import (
	"math"
	"regexp"
	"strings"
	"unicode/utf16"

	ui "networktoolkit/internal/nativeui"
)

// Resizable columns (discovery-workspace.js prepareTables): every table
// that is not a scan or result table (network:, result:, .auto-fit-results)
// has fixed column widths, a resize handle at each heading's right edge and
// a Reset widths button. A column is as wide as the user made it
// (tableWidths[view][id], shared with the Classic page), otherwise as wide
// as the page's estimate from its heading and first rows.

var (
	reWideColumn = regexp.MustCompile(`(?i)value|detail|description|hostname|name|path|server|error|info`)
	reToolsCol   = regexp.MustCompile(`^(tools|actions)$`)
)

const (
	colMinW, colMaxW = 64.0, 1200.0
	// handleW is .column-resize-handle: 9 px from 3 px left of the edge.
	handleW = 9.0
)

// fixedView reports whether a list's table gets the page's fixed widths.
func fixedView(cfg *ListConfig) bool {
	return !cfg.Results && !cfg.Graph && !strings.HasPrefix(cfg.View, "network:") && !strings.HasPrefix(cfg.View, "result:")
}

func (t *listTable) fixed() bool { return fixedView(t.list.cfg) }

// colID is the heading's data-column-id (the list's sort key).
func (t *listTable) colID(i int) string {
	c := t.cols()[i]
	if c.ID != "" {
		return c.ID
	}
	s := strings.Trim(regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(strings.ToLower(c.Name), "-"), "")
	if s == "" {
		s = "column-" + itoa(i)
	}
	return s
}

func jsLen(s string) int { return len(utf16.Encode([]rune(s))) }

// tableWidths reads the saved widths of every table.
func (e *env) tableWidths() map[string]map[string]float64 {
	var all map[string]map[string]float64
	e.app.State.Get("tableWidths", &all)
	return all
}

func (e *env) setTableWidth(view, id string, w float64) {
	all := e.tableWidths()
	if all == nil {
		all = map[string]map[string]float64{}
	}
	if all[view] == nil {
		all[view] = map[string]float64{}
	}
	all[view][id] = math.Round(math.Max(colMinW, math.Min(colMaxW, w)))
	_ = e.app.State.Set("tableWidths", all)
}

func (e *env) resetTableWidths(view string) {
	all := e.tableWidths()
	if _, ok := all[view]; !ok {
		return
	}
	delete(all, view)
	_ = e.app.State.Set("tableWidths", all)
}

// classicDefaultWidth is defaultWidth (Home on a handle).
func classicDefaultWidth(id, name string) float64 {
	low := strings.ToLower(id)
	switch {
	case reToolsCol.MatchString(id):
		return 90
	case regexp.MustCompile(`^(?:address|ip|ip-address|ipv4-address)$`).MatchString(id):
		return 166
	case strings.Contains(low, "mac"):
		return 165
	case regexp.MustCompile(`hostname|adapter|interface|vendor|manufacturer`).MatchString(low):
		return 180
	case regexp.MustCompile(`error|detail|description|note|subject|issuer|endpoint|path|command|destination`).MatchString(low):
		return 240
	case regexp.MustCompile(`^ports?$`).MatchString(id):
		if id == "port" {
			return 76
		}
		return 140
	case regexp.MustCompile(`latency|elapsed|rtt|ttl|count|sequence|metric|loss|size|process|pid|prefix`).MatchString(low):
		return 100
	}
	return math.Min(220, math.Max(112, float64(jsLen(name))*7+40))
}

// estimate is widthsForRow: the heading's length and the first 36 rows'.
func (t *listTable) estimate(i int) float64 {
	c, id := t.cols()[i], t.colID(i)
	tools := reToolsCol.MatchString(id)
	best := math.Max(70, float64(jsLen(c.Name))*7+30)
	if tools {
		best = 110
	}
	if t.headerCopyable(i) {
		best += resultHeaderCopySpace
	}
	for j, row := range t.rows {
		if j >= 36 {
			break
		}
		if c.Button != nil {
			tx, _ := c.Button(row)
			best = math.Max(best, math.Min(330, float64(jsLen(strings.TrimSpace(tx)))*7+54))
			continue
		}
		text := c.text(row)
		if c.Pill != nil {
			st, tx := c.Pill(row)
			if tx == "" {
				tx = label(st)
			}
			text = tx
			if c.Notes != nil {
				lines, _ := c.Notes(row)
				text = strings.Join(append([]string{text}, lines...), " ")
			}
		}
		if c.Check != nil {
			text = ""
		}
		text = strings.Join(strings.Fields(text), " ")
		// The copy control is added after the widths are taken.
		extra := 20.0
		cap := 230.0
		if reWideColumn.MatchString(id) {
			cap = 440
		}
		best = math.Max(best, math.Min(float64(jsLen(text))*6.6+extra, cap))
	}
	lo := 72.0
	if tools {
		lo = 108
	}
	return math.Ceil(math.Max(lo, math.Min(500, best)))
}

// fixedCols sets the widths and the heading's height.
func (t *listTable) fixedCols(x *ui.Ctx) {
	saved := t.list.e.tableWidths()[t.list.cfg.View]
	t.widths = make([]float64, len(t.cols()))
	for i := range t.cols() {
		id := t.colID(i)
		if id == resultSelectColumnID || id == resultCopyColumnID {
			t.widths[i] = t.cols()[i].Width
			continue
		}
		if w, ok := t.liveW[id]; ok {
			t.widths[i] = w
		} else if w, ok := saved[id]; ok && w > 0 {
			t.widths[i] = math.Round(math.Max(colMinW, math.Min(colMaxW, w)))
		} else {
			t.widths[i] = math.Max(72, t.estimate(i))
		}
	}
	h := 29.0
	for i := range t.cols() {
		h = math.Max(h, float64(len(t.headLines(x, i)))*16.8)
	}
	t.headH = 9 + h + 9 + 1
}

// indicator is the heading's sort label and its width.
func (t *listTable) indicator(x *ui.Ctx, i int) (string, float64) {
	col := t.cols()[i]
	if col.NoSort || col.Name == "" || col.HeadCheck != nil {
		return "", 0
	}
	ind := "Sort"
	if t.pref.Sort == col.ID {
		ind = "Asc"
		if t.pref.Direction == "desc" {
			ind = "Desc"
		}
	}
	return ind, x.Measure(fixedSortFont(x), ind).W
}

// fixedSortFont is .sort-indicator in a resizable table: 10 px at 500.
func fixedSortFont(x *ui.Ctx) ui.Font { return x.Theme.SansFont(10, ui.WeightMedium) }

// headLines wraps a heading in its column (.table-sort white-space:normal,
// space-between with the sort label).
func (t *listTable) headLines(x *ui.Ctx, i int) []string {
	col := t.cols()[i]
	if col.HeadCheck != nil || col.Name == "" {
		return nil
	}
	room := t.widths[i] - 12 - 15
	if t.headerCopyable(i) {
		room -= resultHeaderCopySpace
	}
	if _, w := t.indicator(x, i); w > 0 {
		room -= 6 + w
	}
	return wrapAnywhere(x, headFont(x), col.Name, math.Max(1, room)+0.5)
}

// handleAt is the resize handle under p, or -1.
func (t *listTable) handleAt(p ui.Point) int {
	if !t.fixed() || !t.viewportBounds().Contains(p) || p.Y < t.headY() || p.Y >= t.headY()+t.thH() {
		return -1
	}
	for i := range t.cols() {
		if id := t.colID(i); id == resultSelectColumnID || id == resultCopyColumnID {
			continue
		}
		edge := t.colX(i) + t.widths[i]
		if p.X >= edge-3 && p.X < edge-3+handleW {
			return i
		}
	}
	return -1
}

// paintHandles draws each heading's resize line.
func (t *listTable) paintHandles(x *ui.Ctx, c ui.Canvas, head ui.Rect) {
	th := x.Theme
	hot := -1
	if x.Hovered(t) {
		hot = t.handleAt(x.Pointer())
	}
	if t.drag != nil {
		hot = t.drag.col
	}
	for i := range t.cols() {
		if id := t.colID(i); id == resultSelectColumnID || id == resultCopyColumnID {
			continue
		}
		edge := t.colX(i) + t.widths[i] - 3
		if i == hot {
			c.FillRoundRect(ui.Rect{X: edge + 3, Y: head.Y + head.H*0.09, W: 3, H: head.H * 0.82}, 1.5, th.Accent)
			continue
		}
		c.FillRect(ui.Rect{X: edge + 4, Y: head.Y + head.H*0.22, W: 1, H: head.H * 0.56}, th.Border)
	}
}

type colDrag struct {
	col            int
	start, initial float64
}

// resizeEvent handles the handles: drag, double-click fits the contents.
func (t *listTable) resizeEvent(x *ui.Ctx, e *ui.Event) bool {
	if !t.fixed() {
		return false
	}
	switch e.Kind {
	case ui.MouseMove:
		if t.drag != nil {
			id := t.colID(t.drag.col)
			if t.liveW == nil {
				t.liveW = map[string]float64{}
			}
			t.liveW[id] = math.Round(math.Max(colMinW, math.Min(colMaxW, t.drag.initial+e.Pos.X-t.drag.start)))
			x.Host.SetCursor(ui.CursorResizeEW)
			x.Invalidate()
			return true
		}
		if t.handleAt(e.Pos) >= 0 {
			x.Host.SetCursor(ui.CursorResizeEW)
			x.Invalidate()
			return true
		}
	case ui.MouseDown:
		i := t.handleAt(e.Pos)
		if i < 0 || e.Button != ui.ButtonLeft {
			return false
		}
		if e.Clicks >= 2 {
			t.autoFit(x, i)
			return true
		}
		t.drag = &colDrag{col: i, start: e.Pos.X, initial: t.widths[i]}
		x.Capture(t)
		return true
	case ui.MouseUp:
		if t.drag != nil {
			id := t.colID(t.drag.col)
			if w, ok := t.liveW[id]; ok {
				t.list.e.setTableWidth(t.list.cfg.View, id, w)
			}
			t.drag, t.liveW = nil, nil
			x.Capture(nil)
			t.list.Refresh()
			return true
		}
	}
	return false
}

// autoFit is autoFit: the widest of the heading and the first 200 rows.
func (t *listTable) autoFit(x *ui.Ctx, i int) {
	c := t.cols()[i]
	w := math.Max(colMinW, math.Ceil(x.Measure(headFont(x), c.Name).W+12+15+42))
	if t.headerCopyable(i) {
		w += resultHeaderCopySpace
	}
	for j, row := range t.rows {
		if j >= 200 {
			break
		}
		pad := 24.0 + 8
		if c.Icon != nil || c.Glyph != nil || c.Copy != nil {
			pad = 24 + 30
		}
		w = math.Max(w, math.Ceil(t.cellWidth(x, c, row)+pad))
	}
	t.list.e.setTableWidth(t.list.cfg.View, t.colID(i), w)
	t.list.Refresh()
}

// paintFixedHead draws a resizable table's headings: the name wraps, the
// sort label sits at the right, centred on the button.
func (t *listTable) paintFixedHead(x *ui.Ctx, c ui.Canvas, head ui.Rect) {
	th := x.Theme
	hf, sf := headFont(x), fixedSortFont(x)
	ptr := x.Pointer()
	for i, col := range t.cols() {
		cell := ui.Rect{X: t.colX(i) + 12, Y: head.Y + 9, W: t.widths[i] - 12 - 15, H: head.H - 1 - 18}
		if t.headerCopyable(i) {
			cell.W -= resultHeaderCopySpace
		}
		if col.HeadCheck != nil {
			on, _ := col.HeadCheck()
			paintCheck(x, c, ui.Rect{X: cell.X, Y: head.Y + (head.H-1-14)/2, W: 14, H: 14}, on)
			continue
		}
		tone := th.Muted
		if !col.NoSort && x.Hovered(t) && t.handleAt(ptr) < 0 && (ui.Rect{X: t.colX(i), Y: head.Y, W: t.widths[i], H: head.H}).Contains(ptr) {
			tone = th.Accent
		}
		lines := t.headLines(x, i)
		lh := 16.8
		bh := math.Max(29, float64(len(lines))*lh)
		// The button is centred in the heading (vertical-align:middle).
		by := head.Y + (head.H-1-bh)/2
		ty := by + (bh-float64(len(lines))*lh)/2
		c.PushClip(ui.Rect{X: cell.X, Y: head.Y, W: math.Max(0, cell.W), H: head.H})
		for k, l := range lines {
			ui.TextCentered(c, hf, tone, cell.X, ui.Rect{X: cell.X, Y: ty + float64(k)*lh, W: cell.W, H: lh}, l)
		}
		if ind, w := t.indicator(x, i); ind != "" {
			ic := th.Faint.WithAlpha(0.65)
			if t.pref.Sort == col.ID {
				ic = th.Accent
			}
			ui.TextCentered(c, sf, ic, cell.Right()-w, ui.Rect{X: cell.Right() - w, Y: by, W: w, H: bh}, ind)
		}
		c.PopClip()
		t.paintHeaderCopy(x, c, i)
	}
	t.paintHandles(x, c, head)
}
