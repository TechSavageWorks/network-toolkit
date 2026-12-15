package tools

import (
	"math"
	"math/big"
	"net"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	ui "networktoolkit/internal/nativeui"
)

// ListCol is one column of a data list (typedColumn() in index.html).
type ListCol struct {
	ID, Name string
	// Type is "", "number", "port", "date", "ip" or "endpoint" (sorting).
	Type string
	// Value is the sort and search value; Text the shown text (Value's
	// scalar when nil).
	Value func(row any) any
	Text  func(row any) string
	Mono  bool
	Muted bool
	// Pill shows the cell as a .pill.
	Pill func(row any) (status, text string)
	// Button shows a .btn.small.ghost.
	Button func(row any) (text string, onClick func())
	// Menu adds a second .btn.small.ghost with an icon after Button (the
	// row's entryToolsButton); open gets the button's rectangle.
	Menu   func(row any) (text, icon string, open func(anchor ui.Rect))
	NoSort bool
	// Check shows a checkbox cell; HeadCheck a checkbox as the header.
	Check     func(row any) (checked bool, toggle func())
	HeadCheck func() (checked bool, toggle func())
	// Width fixes the column's width (padding included).
	Width float64
	// Icon draws a small bordered icon tile before the text
	// (.device-kind-icon); a muted tile draws its icon faint.
	Icon func(row any) (name string, muted bool)
	// NoWrap keeps the cell on one line (.nowrap); MinW is a content
	// minimum (min-width).
	NoWrap bool
	MinW   float64
	// Notes are small lines under a Pill (.mac-entry-note); bad colours them.
	Notes func(row any) (lines []string, bad bool)
	// Copy adds a copy icon button after the text (value-copy); "" hides it.
	Copy func(row any) string
	// CopyAtEnd puts that button at the cell's right edge (value-copy.js on
	// a td: 22 px, top 6, right 3, the text 28 px short of the edge).
	CopyAtEnd bool
	// Sub is a text cell's faint second line (.identity-source), "" for none.
	Sub func(row any) string
	// Glyph draws a plain 18 px icon 6 px before the text (.row.gap6 with
	// an icon); Bold shows the text as <strong>.
	Glyph func(row any) string
	Bold  bool
}

const listGlyphW = 18.0 + 6

const listCopyW = 24.0 + 6

const listIconW = 26.0 + 8

func (c ListCol) text(row any) string {
	if c.Text != nil {
		return c.Text(row)
	}
	if c.Value == nil {
		return ""
	}
	return scalar(c.Value(row))
}

// ListConfig is dataList()'s config.
type ListConfig struct {
	ID, View, Name string
	Columns        []ListCol
	Rows           func() []any
	Search         func(row any) string
	DefaultSort    string
	DefaultDesc    bool
	PageSize       int
	// Card draws a row as a card (card mode); CardGap is the cards' gap.
	Card    func(row any) ui.Widget
	CardGap float64
	Empty   string
	// Filtered is the message when rows exist but none match.
	Filtered string
	NoTools  bool
	// Placeholder of the filter field ("Filter <name>..." by default).
	Placeholder string
	// StatusOptions adds the status select; Status is a row's status.
	StatusOptions [][2]string
	Status        func(row any) string
	// CardGrid lays the cards out in a grid (cardClass "grid …").
	CardGrid func(g *Grid, contentW float64)
	// OnRow runs when a row is clicked outside its controls; Selected
	// marks the chosen row (a tinted row with an accent edge).
	OnRow func(row any)
	// Entry is the row's device entry: a right-click opens its Tools menu
	// at the pointer (data-entry-key and the contextmenu listener).
	Entry    func(row any) (entry, bool)
	Selected func(row any) bool
	// Filter replaces the text and status filters (a tool's own filter).
	Filter func(row any, p listPref) bool
	// Tools are extra toolbar controls after the filter field.
	Tools []ui.Widget
	// MaxCellW caps a wrapping cell's content width (td max-width); a
	// table wider than its box then scrolls sideways.
	MaxCellW float64
	// Results is a result table (.auto-fit-results): 6 px cell padding,
	// the sort label right after the heading.
	Results bool
	// Exportable opts a non-diagnostic data list into the shared result
	// copy, selection and export controls. Configuration/credential lists
	// remain unchanged unless their caller explicitly opts in.
	Exportable bool
	// ExportColumns includes additional available fields, such as discovery
	// columns hidden from the current view. Visible columns retain their
	// displayed order and are selected by default in the export dialog.
	ExportColumns []ListCol
	// RowKey identifies a record across refreshed snapshots of this list.
	// ID must identify the run/dataset so selections cannot cross runs.
	RowKey func(row any) string
	// ExportSelected reuses a caller's existing row checkbox selection.
	// When set, the shared controls do not add a second selection column.
	ExportSelected func(row any) bool
	// ExportFilterSummary describes tool-specific filters beside the list's
	// query and status filters. It is captured with the result snapshot.
	ExportFilterSummary func() string
	// OnExport can open a surrounding tool's combined export dialog.
	OnExport func(*DataList)
	// PinHorizontalBar keeps a wide table's bar at the visible results edge.
	PinHorizontalBar bool
	// Graph is the graph workspace's results panel (graph-workspace.css):
	// a one-row toolbar, 3 px cell and 5 px heading padding, cells on one
	// line, the rows scrolling under a fixed heading, a "1-60 of 60" foot.
	Graph bool
	// Tone is a row's result-filter severity ("good", "bad", "warn",
	// "info"): an edge in that colour and a 5% tint (result-filters.css).
	Tone func(row any) string
	// Extra is a further filter beside the text and status filters (the
	// result filters' status and statistic).
	Extra func(row any) bool
	// OnReset runs when Reset is pressed (clearing the result filters).
	OnReset func()
	// CellPadV and HeadPadV override the cells' and heading's top and
	// bottom padding (.network-table td and th: 7 px); MinCellH is the
	// tallest fixed content of a row (the discovery address button, 29 px).
	CellPadV, HeadPadV, MinCellH float64
	// Saved shows the Saved filters button of a job's result list
	// (resultControl); AfterFilter runs after one was loaded.
	Saved       bool
	AfterFilter func()
	// ResetText names the Reset button ("Clear filters" while a graph's
	// result filters are active).
	ResetText func() string
}

// listPref is a saved list preference (normalizeListPreference).
type listPref struct {
	Query         string `json:"query"`
	Sort          string `json:"sort"`
	Direction     string `json:"direction"`
	Status        string `json:"status"`
	RespondedOnly bool   `json:"respondedOnly"`
}

func (e *env) listPref(view, defSort string, desc bool) listPref {
	var all map[string]listPref
	e.app.State.Get("listPreferences", &all)
	p, ok := all[view]
	if !ok {
		p = listPref{Sort: defSort, Direction: "asc", Status: "all"}
		if desc {
			p.Direction = "desc"
		}
	}
	if p.Direction != "desc" {
		p.Direction = "asc"
	}
	if p.Status == "" {
		p.Status = "all"
	}
	if len(p.Query) > 300 && !strings.HasPrefix(view, "network:") {
		p.Query = p.Query[:300]
	}
	return p
}

// saveListPref keeps at most 160 views, the newest last, as saveListPreference.
func (e *env) saveListPref(view string, p listPref) {
	var raw map[string]any
	e.app.State.Get("listPreferences", &raw)
	if raw == nil {
		raw = map[string]any{}
	}
	var order []string
	var keyed map[string]jsonRaw
	_ = keyed
	order = orderedKeys(e.app.State.Raw("listPreferences"))
	delete(raw, view)
	out := orderedMap{}
	for _, k := range order {
		if v, ok := raw[k]; ok && k != view {
			out = append(out, kv{k, v})
		}
	}
	out = append(out, kv{view, p})
	if len(out) > 160 {
		out = out[len(out)-160:]
	}
	_ = e.app.State.Set("listPreferences", out)
}

var (
	emptyValues = map[string]bool{"-": true, "Not recorded": true, "Not reported": true, "Not available": true, "Not measured": true, "Unknown": true, "None reported": true}
	reLeadNum   = regexp.MustCompile(`^[+-]?\d+(?:\.\d+)?`)
)

func valueEmpty(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return x == "" || emptyValues[x]
	case []string:
		return len(x) == 0
	}
	return false
}

func valueString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []string:
		return strings.Join(x, ", ")
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case int:
		return strconv.Itoa(x)
	case bool:
		if x {
			return "true"
		}
		return "false"
	}
	return scalar(v)
}

func valueNumber(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	}
	m := reLeadNum.FindString(strings.ReplaceAll(valueString(v), ",", ""))
	if m == "" {
		return 0, false
	}
	f, err := strconv.ParseFloat(m, 64)
	return f, err == nil
}

// addressKey is addressSortParts: family, value, prefix and port.
func addressKey(v string) (fam int, n *big.Int, prefix, port int, zone string, ok bool) {
	text := strings.TrimSpace(v)
	port, prefix = -1, -1
	if strings.HasPrefix(text, "[") {
		if i := strings.Index(text, "]"); i > 0 {
			rest := text[i+1:]
			text = text[1:i]
			if strings.HasPrefix(rest, ":") {
				port, _ = strconv.Atoi(rest[1:])
			}
		}
	} else if m := regexp.MustCompile(`^(\d+\.\d+\.\d+\.\d+):(\d+)$`).FindStringSubmatch(text); m != nil {
		text = m[1]
		port, _ = strconv.Atoi(m[2])
	}
	if i := strings.Index(text, "/"); i >= 0 {
		p, err := strconv.Atoi(text[i+1:])
		if err != nil {
			return 0, nil, 0, 0, "", false
		}
		prefix, text = p, text[:i]
	}
	if i := strings.Index(text, "%"); i >= 0 {
		zone, text = text[i+1:], text[:i]
	}
	ip := net.ParseIP(text)
	if ip == nil {
		return 0, nil, 0, 0, "", false
	}
	if v4 := ip.To4(); v4 != nil && !strings.Contains(text, ":") {
		return 4, new(big.Int).SetBytes(v4), prefix, port, zone, true
	}
	return 6, new(big.Int).SetBytes(ip.To16()), prefix, port, zone, true
}

// compareValues is compareListValues.
func compareValues(a, b any, typ string) int {
	ea, eb := valueEmpty(a), valueEmpty(b)
	if ea || eb {
		switch {
		case ea == eb:
			return 0
		case ea:
			return 1
		}
		return -1
	}
	switch typ {
	case "number", "port":
		an, ok1 := valueNumber(a)
		bn, ok2 := valueNumber(b)
		if ok1 && ok2 {
			return sign(an - bn)
		}
	case "date":
		at, ok1 := parseTime(valueString(a))
		bt, ok2 := parseTime(valueString(b))
		if ok1 && ok2 {
			return at.Compare(bt)
		}
		if !ok1 || !ok2 {
			switch {
			case ok1:
				return -1
			case ok2:
				return 1
			}
			return 0
		}
	case "ip", "endpoint":
		fa, na, pa, qa, za, ok1 := addressKey(valueString(a))
		fb, nb, pb, qb, zb, ok2 := addressKey(valueString(b))
		if ok1 && ok2 {
			if fa != fb {
				return fa - fb
			}
			if c := na.Cmp(nb); c != 0 {
				return c
			}
			if pa != pb {
				return pa - pb
			}
			if qa != qb {
				return qa - qb
			}
			return naturalCompare(za, zb)
		}
	}
	return naturalCompare(valueString(a), valueString(b))
}

func sign(f float64) int {
	switch {
	case f < 0:
		return -1
	case f > 0:
		return 1
	}
	return 0
}

// naturalCompare is localeCompare with numeric:true, sensitivity:"base".
func naturalCompare(a, b string) int {
	ar, br := []rune(strings.ToLower(a)), []rune(strings.ToLower(b))
	i, j := 0, 0
	for i < len(ar) && j < len(br) {
		if unicode.IsDigit(ar[i]) && unicode.IsDigit(br[j]) {
			si, sj := i, j
			for i < len(ar) && unicode.IsDigit(ar[i]) {
				i++
			}
			for j < len(br) && unicode.IsDigit(br[j]) {
				j++
			}
			x := strings.TrimLeft(string(ar[si:i]), "0")
			y := strings.TrimLeft(string(br[sj:j]), "0")
			if len(x) != len(y) {
				return len(x) - len(y)
			}
			if x != y {
				if x < y {
					return -1
				}
				return 1
			}
			continue
		}
		ca, cb := ar[i], br[j]
		pa, pb := punctFirst(ca), punctFirst(cb)
		if pa != pb {
			return pa - pb
		}
		if ca != cb {
			if ca < cb {
				return -1
			}
			return 1
		}
		i++
		j++
	}
	return (len(ar) - i) - (len(br) - j)
}

// punctFirst orders punctuation and spaces before digits before letters, as ICU does.
func punctFirst(r rune) int {
	switch {
	case unicode.IsLetter(r):
		return 2
	case unicode.IsDigit(r):
		return 1
	}
	return 0
}

// listRows filters and sorts as dataListRows does.
type listRowRef struct {
	row   any
	index int
}

func listRows(cfg *ListConfig, p listPref) []any {
	refs := listRowRefs(cfg, p)
	rows := make([]any, len(refs))
	for i, ref := range refs {
		rows[i] = ref.row
	}
	return rows
}

// listRowRefs retains the source index through filtering and sorting.
// Identical records remain individually selectable without using their
// displayed position as an identity.
func listRowRefs(cfg *ListConfig, p listPref) []listRowRef {
	q := strings.ToLower(strings.TrimSpace(p.Query))
	var rows []listRowRef
	for index, r := range cfg.Rows() {
		if cfg.Extra != nil && !cfg.Extra(r) {
			continue
		}
		if cfg.Filter != nil {
			if cfg.Filter(r, p) {
				rows = append(rows, listRowRef{r, index})
			}
			continue
		}
		if cfg.Status != nil && p.Status != "" && p.Status != "all" && cfg.Status(r) != p.Status {
			continue
		}
		if q != "" {
			var hay string
			if cfg.Search != nil {
				hay = cfg.Search(r)
			} else {
				parts := make([]string, len(cfg.Columns))
				for i, c := range cfg.Columns {
					if c.Value != nil {
						parts[i] = valueString(c.Value(r))
					}
				}
				hay = strings.Join(parts, " ")
			}
			if !strings.Contains(strings.ToLower(hay), q) {
				continue
			}
		}
		rows = append(rows, listRowRef{r, index})
	}
	var col *ListCol
	for i := range cfg.Columns {
		if cfg.Columns[i].ID == p.Sort && !cfg.Columns[i].NoSort && cfg.Columns[i].Value != nil {
			col = &cfg.Columns[i]
		}
	}
	if col == nil {
		return rows
	}
	type entry struct {
		ref   listRowRef
		idx   int
		val   any
		empty bool
	}
	es := make([]entry, len(rows))
	for i, ref := range rows {
		v := col.Value(ref.row)
		em := valueEmpty(v)
		if col.Type == "date" {
			if _, ok := parseTime(valueString(v)); !ok {
				em = true
			}
		}
		es[i] = entry{ref, i, v, em}
	}
	desc := p.Direction == "desc"
	sort.SliceStable(es, func(i, j int) bool {
		a, b := es[i], es[j]
		if a.empty || b.empty {
			if a.empty == b.empty {
				return a.idx < b.idx
			}
			return !a.empty
		}
		c := compareValues(a.val, b.val, col.Type)
		if desc {
			c = -c
		}
		if c != 0 {
			return c < 0
		}
		return a.idx < b.idx
	})
	out := make([]listRowRef, len(es))
	for i, e := range es {
		out[i] = e.ref
	}
	return out
}

// DataList is dataList(): filter field, sort, count, a table or cards, and
// the page footer with Previous and Next.
type DataList struct {
	ui.Box
	e       *env
	cfg     *ListConfig
	page    int
	query   *ui.TextField
	sortSel *ui.Select
	// statusSel is the status filter (StatusOptions).
	statusSel *ui.Select
	count     *ui.Label
	content   *ui.Box
	foot      *ui.Box
	table     *listTable
	// scroll holds the rows of a Graph list.
	scroll *ui.Scroll
	reset  *ui.Button
	// stick is the results area the list scrolls in (#toolResultsScroll):
	// its tools row and table heading stay at the area's top while the rows
	// scroll under them (position:sticky).
	stick   *ui.Scroll
	tools   ui.Widget
	natural []ui.Widget
	pinned  bool
	// These controls use the full filtered model, never the current page.
	copyResults, exportResults *ui.Button
	resultSelection            *resultSelection
	renderCols                 []ListCol
	resultAllChecked           bool
}

func (e *env) dataList(cfg *ListConfig) *DataList {
	if cfg.PageSize == 0 {
		cfg.PageSize = 100
	}
	d := &DataList{e: e, cfg: cfg}
	if d.resultActions() && cfg.ExportSelected == nil {
		d.resultSelection = e.resultSelectionFor(cfg.ID, cfg.View)
	}
	d.Axis, d.Align = ui.AxisColumn, ui.AlignStretch
	p := e.listPref(cfg.View, cfg.DefaultSort, cfg.DefaultDesc)
	ph := cfg.Placeholder
	if ph == "" {
		name := cfg.Name
		if name == "" {
			name = "entries"
		}
		ph = "Filter " + name + "..."
	}
	d.query = ui.NewTextField(ph, func(v string) {
		if len(v) > 300 {
			v = v[:300]
		}
		pr := e.listPref(cfg.View, cfg.DefaultSort, cfg.DefaultDesc)
		pr.Query = v
		e.saveListPref(cfg.View, pr)
		d.page = 0
		d.Refresh()
	})
	d.query.SetValue(p.Query)
	d.query.FontSize, d.query.Height = 11, 31
	d.query.Clear = true
	q := &ui.Box{Node: ui.Node{Children: []ui.Widget{d.query}, Grow: 1, MinW: 160}, Axis: ui.AxisColumn, Align: ui.AlignStretch}
	tools := ui.HBox(8, q)
	tools.Wrap = true
	if cfg.StatusOptions != nil {
		var opts []ui.Option
		for _, o := range cfg.StatusOptions {
			opts = append(opts, ui.Option{Value: o[0], Text: o[1]})
		}
		st := p.Status
		if st == "" {
			st = "all"
		}
		d.statusSel = ui.NewSelect(opts, st, func(v string) {
			pr := e.listPref(cfg.View, cfg.DefaultSort, cfg.DefaultDesc)
			pr.Status = v
			e.saveListPref(cfg.View, pr)
			d.page = 0
			d.Refresh()
		})
		d.statusSel.Small = true
		d.statusSel.Label = "Filter " + cfg.Name + " by status"
		tools.Children = append(tools.Children, d.statusSel)
	}
	if cfg.Card != nil {
		var opts []ui.Option
		for _, c := range cfg.Columns {
			if c.NoSort {
				continue
			}
			opts = append(opts, ui.Option{Value: c.ID + "|asc", Text: c.Name + " · ascending"}, ui.Option{Value: c.ID + "|desc", Text: c.Name + " · descending"})
		}
		d.sortSel = ui.NewSelect(opts, p.Sort+"|"+p.Direction, func(v string) {
			i := strings.LastIndex(v, "|")
			pr := e.listPref(cfg.View, cfg.DefaultSort, cfg.DefaultDesc)
			pr.Sort, pr.Direction = v[:i], v[i+1:]
			e.saveListPref(cfg.View, pr)
			d.Refresh()
		})
		d.sortSel.Small = true
		d.sortSel.MaxW = 230
		tools.Children = append(tools.Children, d.sortSel)
	}
	reset := ui.NewButton("Reset", "", ui.BtnGhost, func() {
		pr := listPref{Sort: cfg.DefaultSort, Direction: "asc", Status: "all"}
		if cfg.DefaultDesc {
			pr.Direction = "desc"
		}
		e.saveListPref(cfg.View, pr)
		d.query.SetValue("")
		if d.sortSel != nil {
			d.sortSel.Value = pr.Sort + "|" + pr.Direction
		}
		if d.statusSel != nil {
			d.statusSel.Value = "all"
		}
		if cfg.OnReset != nil {
			cfg.OnReset()
		}
		d.page = 0
		d.Refresh()
	})
	reset.Small = true
	d.reset = reset
	d.count = ui.Text("", 10, ui.WeightNormal, ui.ToneFaint)
	tools.Children = append(tools.Children, reset)
	if b := e.listSavedButton(d); b != nil {
		tools.Children = append(tools.Children, b)
	}
	if !cfg.Graph {
		tools.Children = append(tools.Children, d.count)
	}
	tools.Children = append(tools.Children, cfg.Tools...)
	if d.resultActions() {
		d.copyResults = ui.NewButton("Copy filtered", "copy", ui.BtnGhost, d.CopyFiltered)
		d.copyResults.Small = true
		d.copyResults.Tooltip = "Copy every matching result, including other pages"
		d.exportResults = ui.NewButton("Export", "download", ui.BtnGhost, func() {
			if cfg.OnExport != nil {
				cfg.OnExport(d)
			} else {
				d.e.openResultsExport(d.ResultSnapshot())
			}
		})
		d.exportResults.Small = true
		d.exportResults.Tooltip = "Choose result rows, columns and export format"
		tools.Children = append(tools.Children, d.copyResults, d.exportResults)
	}
	if fixedView(cfg) && cfg.Card == nil {
		// .table-width-reset: 9 px, an 11 px icon, padding 4px 6px.
		rw := ui.NewButton("Reset widths", "refresh", ui.BtnGhost, func() {
			e.resetTableWidths(cfg.View)
			d.Refresh()
		})
		rw.Small, rw.FontSize, rw.IconSize, rw.Gap, rw.PadX = true, 9, 11, 4, 6
		rw.Tooltip = "Restore responsive column widths for this table"
		tools.Children = append(tools.Children, rw)
	}
	tools.Style.Padding = ui.Sym(10, 0)
	d.content = &ui.Box{Axis: ui.AxisColumn, Align: ui.AlignStretch}
	d.foot = &ui.Box{Axis: ui.AxisRow, Align: ui.AlignCenter, Justify: ui.AlignBetween, Gap: 12, Wrap: true}
	d.foot.Style.Padding = ui.Sym(10, 0)
	if cfg.Graph {
		// .graph-workspace-results: the toolbar on one row, the rows
		// scrolling between it and the foot.
		tools.Wrap, tools.Gap, tools.Align = false, 5, ui.AlignCenter
		tools.Style.Padding = ui.Sym(3, 8)
		d.query.Height = 27
		q.MinW = 0
		d.scroll = ui.NewScroll(d.content)
		d.scroll.Grow = 1
		d.Grow = 1
		d.foot.Wrap = false
		d.foot.StyleFn = func(x *ui.Ctx) ui.Style {
			return ui.Style{Padding: ui.Sym(4, 8), Border: x.Theme.Line, BorderW: 1, BorderSides: ui.Sides(true, false, false, false)}
		}
	}
	if !cfg.NoTools {
		if cfg.Graph {
			d.Children = append(d.Children, tools)
		} else {
			d.tools = &listToolsRow{Box: tools, query: q}
			d.Children = append(d.Children, d.tools)
		}
	}
	if d.scroll != nil {
		d.Children = append(d.Children, d.scroll, d.foot)
	} else {
		d.Children = append(d.Children, d.content, d.foot)
	}
	d.natural = d.Children
	d.Refresh()
	return d
}

// Layout lays the list out in order, then keeps a tools row that scrolled
// above the results area at the area's top, within the list, and puts it
// last so it paints and takes the pointer over the rows under it.
func (d *DataList) Layout(x *ui.Ctx, r ui.Rect) {
	if d.natural != nil {
		d.Children = d.natural
	}
	d.Box.Layout(x, r)
	d.pinned = false
	if d.stick == nil || d.tools == nil || !ui.Visible(d.tools) {
		return
	}
	tb := d.tools.Base().Bounds
	if y := math.Min(d.stick.Bounds.Y, r.Bottom()-tb.H); y > tb.Y {
		d.tools.Layout(x, ui.Rect{X: tb.X, Y: y, W: tb.W, H: tb.H})
		d.pinned = true
	}
	kids := make([]ui.Widget, 0, len(d.natural))
	for _, c := range d.natural {
		if c != d.tools {
			kids = append(kids, c)
		}
	}
	d.Children = append(kids, d.tools)
}

func (d *DataList) Paint(x *ui.Ctx, c ui.Canvas) {
	if !d.pinned {
		d.Box.Paint(x, c)
		return
	}
	// .data-list-tools{background:var(--panel);border-bottom:1px solid var(--line)}
	st := d.Style
	st.Paint(c, d.Bounds)
	c.PushClip(d.Bounds)
	for _, k := range d.Children {
		if k == d.tools || !ui.Visible(k) {
			continue
		}
		k.Paint(x, c)
	}
	tb := d.tools.Base().Bounds
	c.FillRect(ui.Rect{X: d.Bounds.X, Y: tb.Y, W: d.Bounds.W, H: tb.H}, x.Theme.Panel)
	c.FillRect(ui.Rect{X: d.Bounds.X, Y: tb.Bottom() - 1, W: d.Bounds.W, H: 1}, x.Theme.Line)
	d.tools.Paint(x, c)
	c.PopClip()
}

// stickTo makes every results list in ws keep its tools row and heading at
// the top of s while its rows scroll.
func stickTo(s *ui.Scroll, ws []ui.Widget) {
	for _, w := range ws {
		ui.Walk(w, func(v ui.Widget) bool {
			if d, ok := v.(*DataList); ok && d.scroll == nil {
				d.stick = s
			}
			return true
		})
	}
}

// Refresh draws the rows again (after the data or a preference changed).
func (d *DataList) Refresh() {
	cfg := d.cfg
	p := d.e.listPref(cfg.View, cfg.DefaultSort, cfg.DefaultDesc)
	// Capture the backing collection once. Streaming updates cannot make
	// the page counts and row identities disagree within a refresh.
	all := append([]any(nil), cfg.Rows()...)
	view := *cfg
	view.Rows = func() []any { return all }
	refs := listRowRefs(&view, p)
	rows := make([]any, len(refs))
	for i, ref := range refs {
		rows[i] = ref.row
	}
	var keys []string
	if d.resultActions() {
		keys = d.resultKeys(all)
		d.pruneResultSelection(keys)
		d.buildResultColumns()
	}
	if cfg.ResetText != nil {
		d.reset.Text = cfg.ResetText()
	}
	d.count.Text = num(float64(len(rows)), 0) + " matching"
	if d.resultActions() {
		selected := 0
		for _, ref := range refs {
			if (cfg.ExportSelected != nil && cfg.ExportSelected(ref.row)) || (cfg.ExportSelected == nil && d.resultSelection.rows[keys[ref.index]]) {
				selected++
			}
		}
		if selected > 0 {
			d.count.Text += " · " + itoa(selected) + " selected"
		}
		d.resultAllChecked = len(rows) > 0 && selected == len(rows)
		if d.copyResults != nil {
			d.copyResults.Disabled = len(rows) == 0
		}
		if d.exportResults != nil {
			d.exportResults.Disabled = len(all) == 0
		}
	}
	size := cfg.PageSize
	pages := (len(rows) + size - 1) / size
	if d.page > pages-1 {
		d.page = pages - 1
	}
	if d.page < 0 {
		d.page = 0
	}
	start := d.page * size
	end := start + size
	if end > len(rows) {
		end = len(rows)
	}
	shown := rows[start:end]
	empty := cfg.Empty
	if empty == "" {
		empty = "No results have been recorded."
	}
	if len(all) > 0 {
		empty = orText(cfg.Filtered, "No results match the current filters.")
	}
	if cfg.Card != nil {
		if len(shown) == 0 {
			d.content.Children = []ui.Widget{listEmpty(empty)}
		} else {
			var kids []ui.Widget
			for i, r := range shown {
				item := cfg.Card(r)
				if d.resultActions() {
					item = d.resultCard(item, r, keys[refs[start+i].index])
				}
				kids = append(kids, item)
			}
			if cfg.CardGrid != nil {
				g := &Grid{Gap: 16, Responsive: cfg.CardGrid}
				g.Children = kids
				d.content.Children = []ui.Widget{g}
			} else {
				g := &ui.Box{Axis: ui.AxisColumn, Gap: cfg.CardGap, Align: ui.AlignStretch}
				g.Children = kids
				d.content.Children = []ui.Widget{g}
			}
		}
	} else {
		if d.table == nil {
			d.table = &listTable{list: d, focusRow: -1, press: [2]int{-2, -2}}
		}
		d.table.rows, d.table.empty, d.table.pref = shown, empty, p
		d.table.Focusable = d.resultActions()
		if d.resultActions() {
			d.table.Label = "Results. Arrow keys choose a row or column. Space selects a row. Control+C copies a row or column."
			d.table.rowKeys = d.table.rowKeys[:0]
			for _, ref := range refs[start:end] {
				d.table.rowKeys = append(d.table.rowKeys, keys[ref.index])
			}
		}
		d.content.Children = []ui.Widget{d.table}
	}
	text := "0 matching"
	if len(rows) > 0 {
		text = num(float64(start+1), 0) + " to " + num(float64(end), 0) + " of " + num(float64(len(rows)), 0) + " matching"
	}
	text += " · " + num(float64(len(all)), 0) + " total"
	if cfg.Graph {
		text = "0 of " + num(float64(len(all)), 0)
		if len(rows) > 0 {
			text = num(float64(start+1), 0) + "-" + num(float64(end), 0) + " of " + num(float64(len(rows)), 0)
		}
	}
	d.foot.Children = []ui.Widget{ui.Text(text, 10, ui.WeightNormal, ui.ToneMuted)}
	if cfg.Card != nil && d.resultActions() && cfg.ExportSelected == nil {
		selectAll := ui.NewCheckbox("Select all filtered", d.resultAllChecked, func(bool) { d.toggleAllFiltered() })
		selectAll.Compact, selectAll.Disabled = true, len(rows) == 0
		selectAll.Tooltip = "Select matching results on every page"
		d.foot.Children = append(d.foot.Children, selectAll)
	}
	if len(rows) > size {
		prev := ui.NewButton("Previous", "", ui.BtnGhost, func() { d.page--; d.Refresh() })
		next := ui.NewButton("Next", "", ui.BtnGhost, func() { d.page++; d.Refresh() })
		prev.Small, next.Small = true, true
		prev.Disabled = d.page == 0
		next.Disabled = end >= len(rows)
		d.foot.Children = append(d.foot.Children, ui.HBox(6, prev, next))
	}
	if d.e != nil && lastCtx != nil {
		lastCtx.Invalidate()
	}
}

func listEmpty(text string) ui.Widget {
	l := &ui.Label{Text: text, Size: 11, Tone: ui.ToneMuted, Wrap: true}
	b := &ui.Box{Node: ui.Node{Children: []ui.Widget{centred(l)}}, Axis: ui.AxisColumn, Align: ui.AlignStretch}
	b.Style.Padding = ui.Sym(26, 15)
	return b
}

// listTable is .table-wrap > table.data-table: sortable headings, rows with
// text, pills and small ghost buttons, hover and keyboard focus.
type listTable struct {
	ui.Node
	list               *DataList
	rows               []any
	empty              string
	pref               listPref
	widths             []float64
	rowY               []float64
	rowH               []float64
	hotBtn             [2]int
	press              [2]int
	pressHeadCopy      bool
	rowKeys            []string
	focusRow, focusCol int
	// sx is the sideways scroll of a table wider than its box.
	sx, contentW float64
	thumbDrag    *float64
	// headH is a fixed-width table's heading height (its names wrap);
	// drag and liveW a column being resized.
	headH float64
	drag  *colDrag
	liveW map[string]float64
}

const (
	cellPad = 12.0
	// The sort button's 29 px minimum makes a sortable heading row 48 px;
	// a heading without one is 9 + 16.8 (12 px × 1.4) + 9 + 1.
	thSortH = 48.0
	thTextH = 35.8
)

// headFont is result-typography.css: 12 px at 650.
func headFont(x *ui.Ctx) ui.Font { return x.Theme.SansFont(12, ui.WeightSemibold) }

// sortFont is .sort-indicator: 10 px at 700.
func sortFont(x *ui.Ctx) ui.Font { return x.Theme.SansFont(10, ui.WeightBold) }

// cellFont is a cell's font: 11 px text, 12 px .mono.
func cellFont(x *ui.Ctx, c ListCol) ui.Font {
	if c.Mono {
		return x.Theme.MonoFont(12, ui.WeightNormal)
	}
	if c.Bold {
		return x.Theme.SansFont(11, ui.WeightBold)
	}
	return x.Theme.SansFont(11, ui.WeightNormal)
}

// lineH is a cell line's height: 16.5 (11 px × 1.5), 18 for .mono.
func lineH(c ListCol) float64 {
	if c.Mono {
		return 18
	}
	return 16.5
}

func (t *listTable) thH() float64 {
	if t.fixed() && t.headH > 0 {
		return t.headH
	}
	v := 2 * (9 - t.headV())
	for _, c := range t.cols() {
		if !c.NoSort && c.Name != "" && c.HeadCheck == nil {
			return thSortH - v
		}
	}
	return thTextH - v
}

// pad is a cell's side padding; headPad the heading's left and right.
func (t *listTable) pad() float64 {
	if t.list.cfg.Results {
		return 6
	}
	return cellPad
}

// vpad is a cell's top and bottom padding; headV the heading's.
func (t *listTable) vpad() float64 {
	if v := t.list.cfg.CellPadV; v > 0 {
		return v
	}
	if t.list.cfg.Graph {
		return 3
	}
	return 10
}

func (t *listTable) headV() float64 {
	if v := t.list.cfg.HeadPadV; v > 0 {
		return v
	}
	if t.list.cfg.Graph {
		return 5
	}
	return 9
}

// headY is where the heading row is drawn: a Graph list keeps it at the
// top of its scrolling rows.
func (t *listTable) headY() float64 {
	if s := t.list.scroll; s != nil {
		return t.Bounds.Y + s.Offset
	}
	if s := t.list.stick; s != nil {
		// thead th{position:sticky;top:<toolbar height>}: below a tools row
		// pinned at the area's top, never past the table's last row.
		top := s.Bounds.Y
		if tl := t.list.tools; tl != nil && ui.Visible(tl) {
			top = math.Max(top, tl.Base().Bounds.Bottom())
		}
		return math.Max(t.Bounds.Y, math.Min(top, t.Bounds.Bottom()-t.thH()))
	}
	return t.Bounds.Y
}

func (t *listTable) headPad() (float64, float64) {
	if t.list.cfg.Results {
		return 6, 6
	}
	return 12, 15
}

// copyW is what a cell's copy button takes from its text.
func (t *listTable) copyW(c ListCol) float64 {
	if c.CopyAtEnd {
		// Copy controls replace the cell's regular right padding. Result
		// tables use the .auto-fit-results override in discovery-workspace.css.
		if t.list.cfg.Results {
			return 30 - t.pad()
		}
		return 28 - t.pad()
	}
	return listCopyW
}

func (t *listTable) cols() []ListCol {
	if t.list.resultActions() && t.list.renderCols != nil {
		return t.list.renderCols
	}
	return t.list.cfg.Columns
}

func (t *listTable) cellWidth(x *ui.Ctx, c ListCol, row any) float64 {
	switch {
	case c.Pill != nil:
		st, tx := c.Pill(row)
		if tx == "" {
			tx = label(st)
		}
		w := pillWidth(x, st, tx)
		if c.Copy != nil && c.CopyAtEnd && c.Copy(row) != "" {
			w += t.copyW(c)
		}
		return w
	case c.Button != nil:
		tx, _ := c.Button(row)
		w := x.Measure(x.Theme.SansFont(11, ui.WeightSemibold), tx).W + 18 + 2
		if c.Menu != nil {
			if mt, _, _ := c.Menu(row); mt != "" {
				w += 6 + menuBtnW(x, mt)
			}
		}
		return w
	}
	w := x.Measure(cellFont(x, c), c.text(row)).W
	if c.Sub != nil {
		if sub := c.Sub(row); sub != "" {
			w = math.Max(w, math.Min(180, x.Measure(x.Theme.SansFont(9, ui.WeightNormal), sub).W))
		}
	}
	if c.Icon != nil {
		w += listIconW
	}
	if c.Glyph != nil {
		w += listGlyphW
	}
	if c.Copy != nil && c.Copy(row) != "" {
		w += t.copyW(c)
	}
	return w
}

// layoutCols is the browser's automatic table layout for cells with
// overflow-wrap:anywhere: a column's minimum is its header (th is nowrap) or
// its pill or button, its maximum its widest content. Extra width is shared
// by maximum; a narrower table gives each column its minimum plus the same
// share of what it wants beyond it, and the text wraps.
func (t *listTable) layoutCols(x *ui.Ctx, w float64) {
	if t.fixed() {
		t.fixedCols(x)
		return
	}
	cols := t.cols()
	want := make([]float64, len(cols))
	least := make([]float64, len(cols))
	hf := headFont(x)
	hl, hr := t.headPad()
	pad := t.pad()
	for i, c := range cols {
		if c.Width > 0 {
			want[i], least[i] = c.Width, c.Width
			continue
		}
		head := x.Measure(hf, c.Name).W
		if t.headerCopyable(i) {
			head += resultHeaderCopySpace
		}
		if !c.NoSort && c.Name != "" {
			gap := 6.0
			if t.list.cfg.Results {
				gap = 5
			}
			head += gap + x.Measure(sortFont(x), "Desc").W
		}
		// The heading's own padding, beyond the cells'.
		head += hl + hr - 2*pad
		want[i], least[i] = head, math.Max(head, c.MinW)
		for _, r := range t.rows {
			cw := t.cellWidth(x, c, r)
			if m := t.list.cfg.MaxCellW; m > 0 && !c.NoWrap && c.Pill == nil && c.Button == nil {
				cw = math.Min(cw, m)
			}
			want[i] = math.Max(want[i], cw)
			if c.Notes != nil {
				lines, _ := c.Notes(r)
				nf := x.Theme.SansFont(10, ui.WeightNormal)
				for _, l := range lines {
					want[i] = math.Max(want[i], x.Measure(nf, l).W)
					// A note breaks only between words (min-content).
					for _, w := range strings.Fields(l) {
						least[i] = math.Max(least[i], x.Measure(nf, w).W)
					}
				}
			}
			if c.Pill != nil || c.Button != nil || c.NoWrap {
				least[i] = math.Max(least[i], cw)
			}
		}
		want[i] = math.Max(want[i], least[i])
		want[i] += 2 * pad
		least[i] += 2 * pad
	}
	total, minTotal := 0.0, 0.0
	for i := range want {
		total += want[i]
		minTotal += least[i]
	}
	t.widths = make([]float64, len(cols))
	if t.list.cfg.Results {
		// .auto-fit-results: the table is max-content wide and scrolls
		// sideways when its box is narrower.
		copy(t.widths, want)
		return
	}
	switch {
	case total <= w:
		for i := range want {
			t.widths[i] = want[i] + (w-total)*want[i]/total
		}
	case minTotal >= w:
		copy(t.widths, least)
		if t.list.cfg.MaxCellW > 0 {
			// The scrolling table (.table-wrap overflow:auto) keeps each
			// column at its full width.
			copy(t.widths, want)
		}
	default:
		ratio := (w - minTotal) / (total - minTotal)
		for i := range want {
			t.widths[i] = least[i] + (want[i]-least[i])*ratio
		}
	}
}

// cellLines wraps a text cell to its column (overflow-wrap:anywhere).
func (t *listTable) cellLines(x *ui.Ctx, ci int, row any) []string {
	c := t.cols()[ci]
	f := cellFont(x, c)
	w := t.widths[ci] - 2*t.pad()
	if c.Icon != nil {
		w -= listIconW
	}
	if c.Glyph != nil {
		w -= listGlyphW
	}
	if c.Copy != nil && c.Copy(row) != "" {
		w -= t.copyW(c)
	}
	if c.NoWrap || t.list.cfg.Graph {
		return []string{c.text(row)}
	}
	// The column was sized from the same measure; rounding never wraps it.
	return wrapAnywhere(x, f, c.text(row), w+0.5)
}

// subLines are a text cell's second line (.identity-source: 9 px, faint,
// 3 px below the value, at most 180 px wide) wrapped to its column.
func (t *listTable) subLines(x *ui.Ctx, ci int, row any) []string {
	c := t.cols()[ci]
	if c.Sub == nil {
		return nil
	}
	s := c.Sub(row)
	if s == "" {
		return nil
	}
	w := t.widths[ci] - 2*t.pad()
	if c.Copy != nil && c.Copy(row) != "" {
		w -= t.copyW(c)
	}
	return wrapAnywhere(x, x.Theme.SansFont(9, ui.WeightNormal), s, math.Min(w, 180)+0.5)
}

const subLineH = 13.5

func (t *listTable) subH(x *ui.Ctx, ci int, row any) float64 {
	if n := len(t.subLines(x, ci, row)); n > 0 {
		return 3 + float64(n)*subLineH
	}
	return 0
}

// noteLines are a Pill cell's notes wrapped to its column.
func (t *listTable) noteLines(x *ui.Ctx, ci int, row any) []string {
	c := t.cols()[ci]
	lines, _ := c.Notes(row)
	var out []string
	f := x.Theme.SansFont(10, ui.WeightNormal)
	for _, l := range lines {
		if l != "" {
			out = append(out, wrapAnywhere(x, f, l, t.widths[ci]-2*t.pad())...)
		}
	}
	return out
}

// paintEndCopy is .value-copy-control at a cell's right edge: muted at
// 65%, accent on hover.
func (t *listTable) paintEndCopy(x *ui.Ctx, c ui.Canvas, ri, i int, rr ui.Rect, ptr ui.Point) {
	th := x.Theme
	br := t.copyRect(x, ri, i)
	hot := t.hotBtn == [2]int{ri + 1, i} && x.Hovered(t)
	ic := th.Muted.WithAlpha(0.65)
	if hot {
		c.FillRoundRect(br, 4, th.AccentBg)
		c.StrokeRoundRect(br, 4, 1, th.Accent)
		ic = th.Accent
	} else if x.Hovered(t) && (ui.Rect{X: t.colX(i), Y: rr.Y, W: t.widths[i], H: rr.H}).Contains(ptr) {
		ic = th.Muted
	}
	drawIcon(c, "copy", ui.Rect{X: br.X + 4.5, Y: br.Y + 4.5, W: 13, H: 13}, ic)
}

// copyRect is the copy button of a Copy cell.
func (t *listTable) copyRect(x *ui.Ctx, ri, ci int) ui.Rect {
	col := t.cols()[ci]
	if col.CopyAtEnd {
		return ui.Rect{X: t.colX(ci) + t.widths[ci] - 3 - 22, Y: t.rowY[ri] + 6, W: 22, H: 22}
	}
	lines := t.cellLines(x, ci, t.rows[ri])
	f := cellFont(x, col)
	w := 0.0
	for _, l := range lines {
		w = math.Max(w, x.Measure(f, l).W)
	}
	return ui.Rect{X: t.colX(ci) + t.pad() + w + 6, Y: t.rowY[ri] + t.vpad() + (lineH(col)-24)/2 + 2, W: 24, H: 24}
}

// wrapAnywhere breaks at spaces, and inside a word only when the word alone
// is wider than w.
func wrapAnywhere(x *ui.Ctx, f ui.Font, s string, w float64) []string {
	if w <= 0 || x.Measure(f, s).W <= w {
		return []string{s}
	}
	var out []string
	for _, line := range wrapLines(x, f, s, w) {
		for x.Measure(f, line).W > w {
			r := []rune(line)
			n := 1
			for n < len(r) && x.Measure(f, string(r[:n+1])).W <= w {
				n++
			}
			out = append(out, string(r[:n]))
			line = string(r[n:])
		}
		out = append(out, line)
	}
	return out
}

func (t *listTable) rowHeight(c []ListCol) float64 {
	v := 2 * t.vpad()
	h := math.Max(16.5, t.list.cfg.MinCellH) + v
	for _, col := range c {
		if col.ID == resultCopyColumnID && t.list.resultActions() {
			h = math.Max(h, 22+v)
		} else if col.Button != nil {
			h = math.Max(h, 29+v)
		} else if col.Pill != nil {
			h = math.Max(h, 24.5+v)
		} else if col.Icon != nil {
			h = math.Max(h, 26+v)
		}
	}
	return h
}

func (t *listTable) Measure(x *ui.Ctx, avail ui.Size) ui.Size {
	w := avail.W
	if math.IsInf(w, 1) {
		w = 800
	}
	if t.fixed() {
		t.layoutCols(x, w)
	}
	h := t.thH()
	if len(t.rows) == 0 {
		h += 26*2 + 16.5
	} else {
		t.layoutCols(x, w)
		for _, rh := range t.heights(x) {
			h += rh + 1
		}
		if t.tableW() > w+0.5 {
			h += hbarH
		}
	}
	return ui.Size{W: w, H: h}
}

const hbarH = 10.0

func (t *listTable) tableW() float64 {
	w := 0.0
	for _, c := range t.widths {
		w += c
	}
	return w
}

func (t *listTable) overflow() bool { return t.contentW > t.Bounds.W+0.5 }

func (t *listTable) hbar() (track, thumb ui.Rect) {
	r := t.Bounds
	bottom := r.Bottom()
	if t.list.cfg.PinHorizontalBar && t.list.stick != nil {
		bottom = math.Min(bottom, t.list.stick.Bounds.Bottom())
		if bottom-hbarH < t.headY()+t.thH() {
			return ui.Rect{}, ui.Rect{}
		}
	}
	track = ui.Rect{X: r.X, Y: bottom - hbarH + 2, W: r.W, H: hbarH - 4}
	tw := math.Max(30, r.W*r.W/t.contentW)
	max := t.contentW - r.W
	tx := track.X
	if max > 0 {
		tx += (r.W - tw) * t.sx / max
	}
	thumb = ui.Rect{X: tx, Y: track.Y, W: tw, H: track.H}
	return
}

func (t *listTable) scrollTo(v float64) {
	t.sx = math.Max(0, math.Min(v, t.contentW-t.Bounds.W))
	if lastCtx != nil {
		lastCtx.Invalidate()
	}
}

// heights are the rows' heights at the current column widths.
func (t *listTable) heights(x *ui.Ctx) []float64 {
	base := t.rowHeight(t.cols())
	out := make([]float64, len(t.rows))
	for ri, row := range t.rows {
		h := base
		for ci, c := range t.cols() {
			if c.Pill == nil && c.Button == nil && c.Check == nil {
				h = math.Max(h, float64(len(t.cellLines(x, ci, row)))*lineH(c)+t.subH(x, ci, row)+2*t.vpad())
			}
			if c.Menu != nil && c.Button != nil && t.fixed() {
				bt, _ := c.Button(row)
				if mt, _, open := c.Menu(row); mt != "" && open != nil {
					bw := x.Measure(x.Theme.SansFont(11, ui.WeightSemibold), bt).W + 20
					if bw+6+menuBtnW(x, mt) > t.widths[ci]-2*t.pad()+0.5 {
						h = math.Max(h, 2*t.vpad()+29+6+29)
					}
				}
			}
			if c.Pill != nil && c.Notes != nil {
				if n := len(t.noteLines(x, ci, row)); n > 0 {
					h = math.Max(h, 10+24.5+4+float64(n)*14+10)
				}
			}
		}
		out[ri] = h
	}
	return out
}

func (t *listTable) Layout(x *ui.Ctx, r ui.Rect) {
	t.Bounds = r
	t.layoutCols(x, r.W)
	t.contentW = t.tableW()
	if !t.overflow() {
		t.sx = 0
	} else {
		t.sx = math.Max(0, math.Min(t.sx, t.contentW-r.W))
	}
	t.rowY, t.rowH = t.rowY[:0], t.rowH[:0]
	y := r.Y + t.thH()
	for _, h := range t.heights(x) {
		t.rowY = append(t.rowY, y)
		t.rowH = append(t.rowH, h)
		y += h + 1
	}
}

func (t *listTable) colX(i int) float64 {
	x := t.Bounds.X - t.sx
	for j := 0; j < i; j++ {
		x += t.widths[j]
	}
	return x
}

func (t *listTable) Paint(x *ui.Ctx, c ui.Canvas) {
	th := x.Theme
	r := t.Bounds
	c.PushClip(t.viewportBounds())
	defer c.PopClip()
	defer t.paintHBar(x, c)
	thH := t.thH()
	rowW := r.W
	if t.list.cfg.Results || t.fixed() {
		rowW = math.Min(r.W, t.contentW-t.sx)
	}
	defer t.paintHead(x, c, rowW)
	head := ui.Rect{X: r.X, Y: t.headY(), W: rowW, H: thH}
	ptr := x.Pointer()
	if len(t.rows) == 0 {
		f := th.SansFont(11, ui.WeightNormal)
		body := ui.Rect{X: r.X, Y: head.Bottom(), W: r.W, H: r.Bottom() - head.Bottom()}
		w := c.MeasureText(f, t.empty).W
		ui.TextCentered(c, f, th.Muted, body.X+(body.W-w)/2, body, t.empty)
		return
	}
	f := th.SansFont(11, ui.WeightNormal)
	mf := th.MonoFont(12, ui.WeightNormal)
	for ri, row := range t.rows {
		rr := ui.Rect{X: r.X, Y: t.rowY[ri], W: rowW, H: t.rowH[ri]}
		if hr := (ui.Rect{X: rr.X, Y: rr.Y, W: rr.W, H: rr.H + 1}); x.Hovered(t) && hr.Contains(ptr) {
			c.FillRect(rr, ui.Mix(th.Hover, 0.55, ui.Transparent))
		}
		if tone := t.list.cfg.Tone; tone != nil {
			if col, ok := severityColor(th, tone(row)); ok {
				c.FillRect(rr, ui.Mix(col, 0.05, th.Panel))
				c.FillRect(ui.Rect{X: rr.X, Y: rr.Y, W: 3, H: rr.H}, col)
			}
		}
		if sel := t.list.cfg.Selected; (sel != nil && sel(row)) || t.resultSelected(ri) {
			c.FillRect(rr, ui.Mix(th.Accent, 0.10, th.Panel))
			c.FillRect(ui.Rect{X: rr.X, Y: rr.Y, W: 3, H: rr.H}, th.Accent)
		}
		if ri < len(t.rows)-1 {
			c.FillRect(ui.Rect{X: r.X, Y: rr.Bottom(), W: rowW, H: 1}, th.Line)
		}
		for i, col := range t.cols() {
			cell := ui.Rect{X: t.colX(i) + t.pad(), Y: rr.Y + t.vpad(), W: t.widths[i] - 2*t.pad(), H: rr.H - 2*t.vpad()}
			switch {
			case col.ID == resultSelectColumnID && t.list.resultActions():
				paintCheck(x, c, ui.Rect{X: cell.X, Y: cell.Y + 1.25, W: 14, H: 14}, t.resultSelected(ri))
			case col.Check != nil:
				on, _ := col.Check(row)
				paintCheck(x, c, ui.Rect{X: cell.X, Y: cell.Y + 1.25, W: 14, H: 14}, on)
			case col.Pill != nil:
				st, tx := col.Pill(row)
				if tx == "" {
					tx = label(st)
				}
				paintPill(x, c, ui.Rect{X: cell.X, Y: cell.Y, W: pillWidth(x, st, tx), H: 24.5}, st, tx)
				if col.Copy != nil && col.CopyAtEnd && col.Copy(row) != "" {
					t.paintEndCopy(x, c, ri, i, rr, ptr)
				}
				if col.Notes != nil {
					_, bad := col.Notes(row)
					nf, tone := th.SansFont(10, ui.WeightNormal), th.Muted
					if bad {
						tone = th.Bad
					}
					for li, l := range t.noteLines(x, i, row) {
						c.Text(nf, tone, cell.X, cell.Y+24.5+4+float64(li)*14, l)
					}
				}
			case col.Button != nil:
				tx, _ := col.Button(row)
				br := t.buttonRect(x, ri, i)
				bg, bd := ui.Transparent, th.Border
				if t.hotBtn == [2]int{ri + 1, i} && x.Hovered(t) && br.Contains(ptr) {
					bg, bd = th.Hover, th.Faint
				}
				c.FillRoundRect(br, 7, bg)
				c.StrokeRoundRect(br, 7, 1, bd)
				bf := th.SansFont(11, ui.WeightSemibold)
				ui.TextCentered(c, bf, th.Text, br.X+(br.W-c.MeasureText(bf, tx).W)/2, br, tx)
				if mr, ok := t.menuRect(x, ri, i); ok {
					mt, mi, _ := col.Menu(row)
					bg, bd := ui.Transparent, th.Border
					if x.Hovered(t) && mr.Contains(ptr) {
						bg, bd = th.Hover, th.Faint
					}
					c.FillRoundRect(mr, 7, bg)
					c.StrokeRoundRect(mr, 7, 1, bd)
					drawIcon(c, mi, ui.Rect{X: mr.X + 10, Y: mr.Y + (mr.H-16)/2, W: 16, H: 16}, th.Text)
					ui.TextCentered(c, bf, th.Text, mr.X+10+16+7, mr, mt)
				}
			default:
				font := f
				if col.Mono {
					font = mf
				} else if col.Bold {
					font = cellFont(x, col)
				}
				tone := th.Text
				if col.Muted {
					tone = th.Muted
				}
				tx := cell.X
				lh := lineH(col)
				pad := (lh - c.MeasureText(font, "Ag").H) / 2
				if col.Icon != nil {
					name, muted := col.Icon(row)
					box := ui.Rect{X: cell.X, Y: cell.Y, W: 26, H: 26}
					c.FillRoundRect(box, 6, th.Panel2)
					c.StrokeRoundRect(box, 6, 1, th.Border)
					ic := th.Accent
					if muted {
						ic = th.Faint
					}
					drawIcon(c, name, ui.Rect{X: box.X + 6, Y: box.Y + 6, W: 14, H: 14}, ic)
					tx += listIconW
					pad += (26 - lh) / 2
				}
				if col.Glyph != nil {
					drawIcon(c, col.Glyph(row), ui.Rect{X: cell.X, Y: cell.Y + (lh-18)/2, W: 18, H: 18}, th.Text)
					tx += listGlyphW
				}
				lines := t.cellLines(x, i, row)
				for li, s := range lines {
					c.Text(font, tone, tx, cell.Y+pad+float64(li)*lh, s)
				}
				if subs := t.subLines(x, i, row); len(subs) > 0 {
					sf := th.SansFont(9, ui.WeightNormal)
					sy := cell.Y + float64(len(lines))*lh + 3
					sp := (subLineH - c.MeasureText(sf, "Ag").H) / 2
					for li, s := range subs {
						c.Text(sf, th.Faint, tx, sy+sp+float64(li)*subLineH, s)
					}
				}
				if col.Copy != nil && col.Copy(row) != "" {
					br := t.copyRect(x, ri, i)
					hot := t.hotBtn == [2]int{ri + 1, i} && x.Hovered(t)
					if col.CopyAtEnd {
						t.paintEndCopy(x, c, ri, i, rr, ptr)
						continue
					}
					ic := th.Muted
					if hot {
						c.FillRoundRect(br, 6, th.Hover)
						ic = th.Text
					}
					drawIcon(c, "copy", ui.Rect{X: br.X + 5, Y: br.Y + 5, W: 14, H: 14}, ic)
				}
			}
		}
	}
}

// paintHead draws the heading row, last, so a fixed heading covers the rows
// scrolled under it.
func (t *listTable) paintHead(x *ui.Ctx, c ui.Canvas, rowW float64) {
	defer t.paintResultFocus(x, c)
	th := x.Theme
	r := t.Bounds
	thH := t.thH()
	head := ui.Rect{X: r.X, Y: t.headY(), W: rowW, H: thH}
	c.FillRect(head, th.Panel2)
	c.FillRect(ui.Rect{X: r.X, Y: head.Bottom() - 1, W: rowW, H: 1}, th.Border)
	hf := headFont(x)
	sf := sortFont(x)
	hl, hr := t.headPad()
	ptr := x.Pointer()
	if t.fixed() {
		t.paintFixedHead(x, c, head)
		return
	}
	for i, col := range t.cols() {
		cell := ui.Rect{X: t.colX(i) + hl, Y: head.Y, W: t.widths[i] - hl - hr, H: head.H - 1}
		if t.headerCopyable(i) {
			cell.W -= resultHeaderCopySpace
		}
		tone := th.Muted
		if !col.NoSort && x.Hovered(t) && cell.Contains(ptr) {
			tone = th.Accent
		}
		if col.HeadCheck != nil {
			on, _ := col.HeadCheck()
			paintCheck(x, c, ui.Rect{X: cell.X, Y: head.Y + (thH-1-14)/2, W: 14, H: 14}, on)
			continue
		}
		sortable := !col.NoSort && col.Name != ""
		ind, ic := "Sort", th.Faint.WithAlpha(0.65)
		if t.pref.Sort == col.ID {
			ind, ic = "Asc", th.Accent
			if t.pref.Direction == "desc" {
				ind = "Desc"
			}
		}
		indW, gap := c.MeasureText(sf, ind).W, 6.0
		if t.list.cfg.Results {
			gap = 5
		}
		room := cell.W
		if sortable {
			room -= gap + indW
		}
		s := ui.TextFits(c, hf, col.Name, room)
		ui.TextCentered(c, hf, tone, cell.X, cell, s)
		if sortable {
			at := cell.X + c.MeasureText(hf, s).W + gap
			if !t.list.cfg.Results {
				// .resizable-data-table th .table-sort: space-between.
				at = math.Max(at, cell.Right()-indW)
			}
			ui.TextCentered(c, sf, ic, at, cell, ind)
		}
		t.paintHeaderCopy(x, c, i)
	}
}

func (t *listTable) paintHBar(x *ui.Ctx, c ui.Canvas) {
	if !t.overflow() {
		return
	}
	track, thumb := t.hbar()
	if track.Empty() {
		return
	}
	if t.list.cfg.PinHorizontalBar {
		c.FillRect(ui.Rect{X: track.X, Y: track.Y - 2, W: track.W, H: hbarH}, x.Theme.Panel)
	}
	c.FillRoundRect(track, 3, x.Theme.Panel2)
	col := x.Theme.Faint.WithAlpha(0.55)
	if t.thumbDrag != nil || (x.Hovered(t) && track.Contains(x.Pointer())) {
		col = x.Theme.Faint
	}
	c.FillRoundRect(thumb, 3, col)
}

func (t *listTable) buttonRect(x *ui.Ctx, ri, ci int) ui.Rect {
	col := t.cols()[ci]
	tx, _ := col.Button(t.rows[ri])
	w := x.Measure(x.Theme.SansFont(11, ui.WeightSemibold), tx).W + 20
	if col.ID == resultCopyColumnID && t.list.resultActions() {
		return ui.Rect{X: t.colX(ci) + t.pad(), Y: t.rowY[ri] + (t.rowH[ri]-22)/2, W: w, H: 22}
	}
	return ui.Rect{X: t.colX(ci) + t.pad(), Y: t.rowY[ri] + t.vpad(), W: w, H: 29}
}

// menuBtnW is a small ghost button with a 16 px icon: 1+9 padding, icon,
// gap 7, text, 9+1.
func menuBtnW(x *ui.Ctx, text string) float64 {
	return x.Measure(x.Theme.SansFont(11, ui.WeightSemibold), text).W + 16 + 7 + 20
}

// menuRect is the Menu button 6 px after the row's Button.
func (t *listTable) menuRect(x *ui.Ctx, ri, ci int) (ui.Rect, bool) {
	col := t.cols()[ci]
	if col.Menu == nil || col.Button == nil {
		return ui.Rect{}, false
	}
	mt, _, open := col.Menu(t.rows[ri])
	if mt == "" || open == nil {
		return ui.Rect{}, false
	}
	b := t.buttonRect(x, ri, ci)
	r := ui.Rect{X: b.Right() + 6, Y: b.Y, W: menuBtnW(x, mt), H: b.H}
	if t.fixed() && r.Right() > t.colX(ci)+t.widths[ci]-t.pad()+0.5 {
		// .row.gap6 wraps in a narrow column.
		r.X, r.Y = b.X, b.Bottom()+6
	}
	return r, true
}

// viewportBounds is also used for captured pointer releases: a cell may
// extend beyond the horizontal or vertical scroll viewport, but the
// clipped portion must never activate a result or its copy controls.
func (t *listTable) viewportBounds() ui.Rect {
	r := t.Bounds
	if s := t.list.scroll; s != nil {
		r = r.Intersect(s.Bounds)
	}
	if s := t.list.stick; s != nil {
		r = r.Intersect(s.Bounds)
	}
	return r
}

func (t *listTable) hit(x *ui.Ctx, p ui.Point) (row, col int, head bool) {
	if !t.viewportBounds().Contains(p) {
		return -1, -1, false
	}
	if p.Y < t.headY()+t.thH() {
		for i := range t.cols() {
			if p.X >= t.colX(i) && p.X < t.colX(i)+t.widths[i] {
				return -1, i, true
			}
		}
		return -1, -1, true
	}
	for ri := range t.rows {
		if p.Y >= t.rowY[ri] && p.Y < t.rowY[ri]+t.rowH[ri]+1 {
			for i, c := range t.cols() {
				if c.Button != nil && t.buttonRect(x, ri, i).Contains(p) {
					return ri, i, false
				}
				if mr, ok := t.menuRect(x, ri, i); ok && mr.Contains(p) {
					return ri, i, false
				}
				if c.Copy != nil && c.Copy(t.rows[ri]) != "" && t.copyRect(x, ri, i).Contains(p) {
					return ri, i, false
				}
				if (c.Check != nil || (c.ID == resultSelectColumnID && t.list.resultActions())) && p.X >= t.colX(i) && p.X < t.colX(i)+t.widths[i] {
					return ri, i, false
				}
			}
			return ri, -1, false
		}
	}
	return -1, -1, false
}

func (t *listTable) Event(x *ui.Ctx, e *ui.Event) bool {
	if t.resultKeyEvent(x, e) {
		return true
	}
	if t.resizeEvent(x, e) {
		return true
	}
	if t.overflow() {
		track, thumb := t.hbar()
		switch e.Kind {
		case ui.MouseWheel:
			if e.Shift() && !e.Ctrl() {
				t.scrollTo(t.sx - e.Wheel*40)
				return true
			}
		case ui.MouseDown:
			if e.Button == ui.ButtonLeft && track.Contains(e.Pos) {
				if !thumb.Contains(e.Pos) {
					t.scrollTo(t.sx + math.Copysign(t.Bounds.W*0.9, e.Pos.X-thumb.X))
					track, thumb = t.hbar()
				}
				grab := e.Pos.X - thumb.X
				t.thumbDrag = &grab
				x.Capture(t)
				return true
			}
		case ui.MouseMove:
			if t.thumbDrag != nil {
				span := track.W - thumb.W
				if span > 0 {
					t.scrollTo((e.Pos.X - *t.thumbDrag - track.X) / span * (t.contentW - t.Bounds.W))
				}
				return true
			}
		case ui.MouseUp:
			if t.thumbDrag != nil {
				t.thumbDrag = nil
				x.Capture(nil)
				return true
			}
		}
	}
	switch e.Kind {
	case ui.MouseMove:
		r, c, head := t.hit(x, e.Pos)
		t.hotBtn = [2]int{}
		if !head && c >= 0 {
			t.hotBtn = [2]int{r + 1, c}
		}
		t.Tooltip = ""
		if head && c >= 0 && t.headerCopyable(c) && t.headerCopyRect(c).Contains(e.Pos) {
			t.Tooltip = "Copy " + t.cols()[c].Name + " from all filtered results"
		} else if c >= 0 && t.cols()[c].ID == resultSelectColumnID {
			t.Tooltip = "Select this result for export"
			if head {
				t.Tooltip = "Select all filtered results"
			}
		} else if !head && c >= 0 && t.cols()[c].ID == resultCopyColumnID {
			t.Tooltip = "Copy this row's displayed fields"
		}
		if (head && c >= 0 && (!t.cols()[c].NoSort || t.cols()[c].HeadCheck != nil || t.headerCopyable(c))) || (!head && c >= 0) {
			x.Host.SetCursor(ui.CursorHand)
		}
		x.Invalidate()
		return true
	case ui.MouseDown:
		r, c, head := t.hit(x, e.Pos)
		if e.Button == ui.ButtonRight && !head && r >= 0 && t.list.cfg.Entry != nil {
			if en, ok := t.list.cfg.Entry(t.rows[r]); ok {
				t.list.e.openEntryTools(x, ui.Rect{X: e.Pos.X, Y: e.Pos.Y, W: 1, H: 1}, en)
				return true
			}
		}
		t.press = [2]int{r + 1, c}
		t.pressHeadCopy = head && c >= 0 && t.headerCopyable(c) && t.headerCopyRect(c).Contains(e.Pos)
		if e.Button == ui.ButtonLeft && t.list.resultActions() {
			x.Focus(t)
			t.focusRow = r
			if c >= 0 {
				t.focusCol = c
			}
		}
		return e.Button == ui.ButtonLeft
	case ui.MouseUp:
		r, c, head := t.hit(x, e.Pos)
		pressed, pressedHeadCopy := t.press, t.pressHeadCopy
		t.press, t.pressHeadCopy = [2]int{-2, -2}, false
		if e.Button != ui.ButtonLeft || pressed != [2]int{r + 1, c} {
			return true
		}
		if c < 0 {
			if !head && r >= 0 && t.list.cfg.OnRow != nil {
				t.list.cfg.OnRow(t.rows[r])
			}
			return true
		}
		if head {
			col := t.cols()[c]
			onCopy := t.headerCopyable(c) && t.headerCopyRect(c).Contains(e.Pos)
			if onCopy || pressedHeadCopy {
				if onCopy && pressedHeadCopy {
					t.list.CopyColumn(t.resultColumnID(c))
				}
				return true
			}
			if col.HeadCheck != nil {
				if _, toggle := col.HeadCheck(); toggle != nil {
					toggle()
				}
				return true
			}
			if col.NoSort {
				return true
			}
			d := t.list
			p := d.e.listPref(d.cfg.View, d.cfg.DefaultSort, d.cfg.DefaultDesc)
			if p.Sort == col.ID {
				if p.Direction == "asc" {
					p.Direction = "desc"
				} else {
					p.Direction = "asc"
				}
			} else {
				p.Sort, p.Direction = col.ID, "asc"
			}
			d.e.saveListPref(d.cfg.View, p)
			d.Refresh()
			return true
		}
		col := t.cols()[c]
		if col.ID == resultSelectColumnID && t.list.resultActions() {
			t.toggleResultRow(r)
			return true
		}
		if col.Check != nil {
			if _, toggle := col.Check(t.rows[r]); toggle != nil {
				toggle()
			}
			return true
		}
		if mr, ok := t.menuRect(x, r, c); ok && mr.Contains(e.Pos) {
			if _, _, open := col.Menu(t.rows[r]); open != nil {
				open(mr)
			}
			return true
		}
		if col.Button != nil {
			if _, on := col.Button(t.rows[r]); on != nil {
				on()
			}
			return true
		}
		if col.Copy != nil {
			if v := col.Copy(t.rows[r]); v != "" {
				t.list.e.copyText(v)
			}
			return true
		}
		if t.list.cfg.OnRow != nil {
			t.list.cfg.OnRow(t.rows[r])
		}
		return true
	}
	return false
}

// paintCheck draws a 14 px checkbox (the page's native input, accent-color).
func paintCheck(x *ui.Ctx, c ui.Canvas, r ui.Rect, on bool) {
	th := x.Theme
	if on {
		c.FillRoundRect(r, 3, th.Accent)
		c.StrokePath([][]ui.Point{{{X: r.X + 3.2, Y: r.Y + 7.2}, {X: r.X + 5.8, Y: r.Y + 9.8}, {X: r.X + 10.8, Y: r.Y + 4.4}}}, 1.8, th.PrimaryText)
		return
	}
	c.FillRoundRect(r, 3, th.Input)
	c.StrokeRoundRect(r, 3, 1, th.Faint)
}

// severityColor is a result-filter row colour (--diag-good, -bad, -warn, -info).
func severityColor(th ui.Theme, tone string) (ui.Color, bool) {
	switch tone {
	case "good":
		return th.Good, true
	case "bad":
		return th.Bad, true
	case "warn":
		return th.Warn, true
	case "info":
		return th.Accent, true
	}
	return ui.Color{}, false
}

// listToolsRow is .data-list-tools: the query is flex:1 (basis 0) with a
// 160 px minimum, so the query, selects, Reset and the count share one row
// while they fit and wrap only when they do not.
type listToolsRow struct {
	*ui.Box
	query ui.Widget
}

func (r *listToolsRow) oneRow(x *ui.Ctx, w float64) (rest float64, ok bool) {
	kids := 0
	for _, c := range r.Children {
		if c == r.query || c.Base().Hidden {
			continue
		}
		rest += ui.MeasureOf(x, c, ui.Size{W: w, H: math.Inf(1)}).W
		kids++
	}
	rest += float64(kids) * r.Gap
	return rest, w-rest >= 160
}

func (r *listToolsRow) inner(x *ui.Ctx, w float64) float64 {
	pad := r.Style.Padding
	return w - pad.Left - pad.Right
}

func (r *listToolsRow) Measure(x *ui.Ctx, a ui.Size) ui.Size {
	w := r.inner(x, a.W)
	if _, ok := r.oneRow(x, w); !ok || math.IsInf(a.W, 1) {
		return r.Box.Measure(x, a)
	}
	h := 0.0
	for _, c := range r.Children {
		if !c.Base().Hidden {
			h = math.Max(h, ui.MeasureOf(x, c, ui.Size{W: w, H: math.Inf(1)}).H)
		}
	}
	pad := r.Style.Padding
	return ui.Size{W: a.W, H: h + pad.Top + pad.Bottom}
}

func (r *listToolsRow) Layout(x *ui.Ctx, rc ui.Rect) {
	pad := r.Style.Padding
	in := ui.Rect{X: rc.X + pad.Left, Y: rc.Y + pad.Top, W: rc.W - pad.Left - pad.Right, H: rc.H - pad.Top - pad.Bottom}
	rest, ok := r.oneRow(x, in.W)
	if !ok {
		r.Box.Layout(x, rc)
		return
	}
	r.Bounds = rc
	px := in.X
	for _, c := range r.Children {
		if c.Base().Hidden {
			continue
		}
		s := ui.MeasureOf(x, c, ui.Size{W: in.W, H: math.Inf(1)})
		if c == r.query {
			s.W = in.W - rest
		}
		c.Layout(x, ui.Rect{X: px, Y: in.Y + (in.H-s.H)/2, W: s.W, H: s.H})
		px += s.W + r.Gap
	}
}
