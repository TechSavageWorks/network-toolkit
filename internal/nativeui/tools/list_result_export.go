package tools

import (
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/exportdialog"
	"networktoolkit/internal/resultexport"
)

// ResultListSnapshot holds only text captured from the result model. It
// carries no live callbacks, page widgets or references to mutable jobs.
type ResultListSnapshot = exportdialog.TableSnapshot

type resultSelection struct {
	rows map[string]bool
}

const (
	resultSelectColumnID  = "_result_select"
	resultCopyColumnID    = "_result_copy"
	resultHeaderCopySpace = 26.0
)

func (d *DataList) resultActions() bool {
	return d != nil && d.cfg != nil && (d.cfg.Results || d.cfg.Exportable)
}

// Selections are transient, scoped to one window and one dataset/run. A
// bounded history survives a streaming result widget being reconstructed
// without saving record contents or selection IDs in the settings file.
func (e *env) resultSelectionFor(id, view string) *resultSelection {
	if id == "" {
		id = "view:" + view
	}
	if e.resultSelections == nil {
		e.resultSelections = map[string]*resultSelection{}
	}
	if s := e.resultSelections[id]; s != nil {
		return s
	}
	s := &resultSelection{rows: map[string]bool{}}
	e.resultSelections[id] = s
	e.resultSelectionOrder = append(e.resultSelectionOrder, id)
	for len(e.resultSelectionOrder) > 160 {
		delete(e.resultSelections, e.resultSelectionOrder[0])
		e.resultSelectionOrder = e.resultSelectionOrder[1:]
	}
	return s
}

func (d *DataList) resultKeys(rows []any) []string {
	keys := make([]string, len(rows))
	seen := map[string]int{}
	for i, row := range rows {
		key := ""
		if d.cfg.RowKey != nil {
			key = d.cfg.RowKey(row)
		}
		if key == "" {
			b, err := json.Marshal(row)
			if err != nil {
				// Results normally contain JSON records. A custom list can
				// still use its displayed data when its row is not encodable.
				var values []string
				for _, col := range d.cfg.Columns {
					if resultDataColumn(col) {
						values = append(values, resultCellText(col, row))
					}
				}
				b, _ = json.Marshal(values)
			}
			sum := sha256.Sum256(b)
			key = hex.EncodeToString(sum[:])
		}
		seen[key]++
		// Source-order occurrence, never sorted/displayed position, keeps
		// duplicate values as separate rows through filtering and paging.
		keys[i] = fmt.Sprintf("%d:%s:%d", len(key), key, seen[key])
	}
	return keys
}

func (d *DataList) pruneResultSelection(keys []string) {
	if d.cfg.ExportSelected != nil {
		return
	}
	if d.resultSelection == nil {
		d.resultSelection = d.e.resultSelectionFor(d.cfg.ID, d.cfg.View)
	}
	if len(d.resultSelection.rows) == 0 {
		return
	}
	present := make(map[string]bool, len(keys))
	for _, key := range keys {
		present[key] = true
	}
	for key := range d.resultSelection.rows {
		if !present[key] {
			delete(d.resultSelection.rows, key)
		}
	}
}

func resultDataColumn(c ListCol) bool {
	return c.ID != resultSelectColumnID && c.ID != resultCopyColumnID && c.ID != "actions" && c.ID != "tools" && c.Name != "" && c.Check == nil && c.HeadCheck == nil && (c.Value != nil || c.Text != nil || c.Pill != nil)
}

func resultCellText(c ListCol, row any) string {
	if c.Pill != nil {
		status, text := c.Pill(row)
		if text == "" {
			text = label(status)
		}
		return text
	}
	return c.text(row)
}

func resultColumnID(c ListCol, i int) string {
	if c.ID != "" {
		return c.ID
	}
	return "column-" + itoa(i)
}

// resultColumns keeps visible fields first and adds the other available
// fields in their source order. Controls are never result data.
func (d *DataList) resultColumns() (cols []ListCol, visible []string) {
	seen := map[string]bool{}
	add := func(c ListCol, i int, shown bool) {
		if !resultDataColumn(c) {
			return
		}
		c.ID = resultColumnID(c, i)
		if shown {
			visible = append(visible, c.ID)
		}
		if seen[c.ID] {
			return
		}
		seen[c.ID] = true
		cols = append(cols, c)
	}
	for i, col := range d.cfg.Columns {
		add(col, i, true)
	}
	for i, col := range d.cfg.ExportColumns {
		add(col, i, false)
	}
	return
}

func (d *DataList) resultFilterSummary(p listPref) string {
	var parts []string
	if q := strings.TrimSpace(p.Query); q != "" {
		parts = append(parts, "Search: "+q)
	}
	if p.Status != "" && p.Status != "all" {
		parts = append(parts, "Status: "+statusLabel(p.Status))
	}
	if p.RespondedOnly {
		parts = append(parts, "Responded only")
	}
	if d.cfg.ExportFilterSummary != nil {
		if text := strings.TrimSpace(d.cfg.ExportFilterSummary()); text != "" {
			parts = append(parts, text)
		}
	} else if strings.HasPrefix(d.cfg.View, "result:") {
		rf := d.e.resultFilter(d.cfg.View)
		if rf.Status != "" && rf.Status != "all" {
			parts = append(parts, "Outcome: "+statusLabel(rf.Status))
		}
		if rf.Type != "" && rf.Type != "all" {
			parts = append(parts, "Type: "+statusLabel(rf.Type))
		}
		if rf.Statistic != "" {
			parts = append(parts, "Statistic: "+statusLabel(rf.Statistic))
		}
	}
	return strings.Join(parts, "; ")
}

// ResultSnapshot captures the full data set once, then derives the all,
// filtered and selected views using the same sort and column values. It
// deliberately does not read listTable.rows, which contains one page only.
func (d *DataList) ResultSnapshot() ResultListSnapshot {
	if d == nil || d.cfg == nil || d.cfg.Rows == nil {
		return ResultListSnapshot{}
	}
	cfg := *d.cfg
	rows := append([]any(nil), cfg.Rows()...)
	cfg.Rows = func() []any { return rows }
	keys := d.resultKeys(rows)
	cols, visible := d.resultColumns()
	columns := make([]resultexport.Column, len(cols))
	for i, col := range cols {
		columns[i] = resultexport.Column{ID: col.ID, Label: col.Name, Type: col.Type}
	}
	values := make([][]string, len(rows))
	tones := make([]string, len(rows))
	for i, row := range rows {
		values[i] = make([]string, len(cols))
		for j, col := range cols {
			values[i][j] = resultCellText(col, row)
		}
		if cfg.Tone != nil {
			tones[i] = cfg.Tone(row)
		}
	}
	pref := d.e.listPref(cfg.View, cfg.DefaultSort, cfg.DefaultDesc)
	filtered := listRowRefs(&cfg, pref)
	allConfig, allPref := cfg, pref
	allConfig.Filter, allConfig.Extra, allConfig.Status = nil, nil, nil
	allPref.Query, allPref.Status, allPref.RespondedOnly = "", "all", false
	all := listRowRefs(&allConfig, allPref)
	makeTable := func(refs []listRowRef, selected bool) resultexport.Table {
		table := resultexport.Table{ID: cfg.ID, Title: orText(cfg.Name, "Results"), Columns: append([]resultexport.Column(nil), columns...)}
		for _, ref := range refs {
			if selected {
				on := d.resultSelection != nil && d.resultSelection.rows[keys[ref.index]]
				if cfg.ExportSelected != nil {
					on = cfg.ExportSelected(ref.row)
				}
				if !on {
					continue
				}
			}
			table.Rows = append(table.Rows, resultexport.Row{ID: keys[ref.index], Values: append([]string(nil), values[ref.index]...), Severity: tones[ref.index]})
		}
		return table
	}
	return ResultListSnapshot{All: makeTable(all, false), Filtered: makeTable(filtered, false), Selected: makeTable(filtered, true), VisibleColumns: visible, FilterSummary: d.resultFilterSummary(pref)}
}

// VisibleResultTable projects a snapshot onto the currently displayed
// fields. A caller may choose a different projection in the export dialog.
func VisibleResultTable(table resultexport.Table, ids []string) resultexport.Table {
	out := resultexport.Table{ID: table.ID, Title: table.Title}
	var indices []int
	for _, id := range ids {
		for i, col := range table.Columns {
			if col.ID == id {
				out.Columns = append(out.Columns, col)
				indices = append(indices, i)
				break
			}
		}
	}
	for _, row := range table.Rows {
		copy := resultexport.Row{ID: row.ID, Severity: row.Severity, Values: make([]string, len(indices))}
		for i, index := range indices {
			if index < len(row.Values) {
				copy.Values[i] = row.Values[index]
			}
		}
		out.Rows = append(out.Rows, copy)
	}
	return out
}

func (d *DataList) CopyFiltered() {
	snapshot := d.ResultSnapshot()
	if len(snapshot.Filtered.Rows) == 0 {
		d.e.toast("No results match the current filters.", "")
		return
	}
	table := VisibleResultTable(snapshot.Filtered, snapshot.VisibleColumns)
	data, err := resultexport.Encode(resultexport.Report{Tables: []resultexport.Table{table}}, "txt")
	if err != nil {
		d.e.toast("Could not copy results: "+err.Error(), "error")
		return
	}
	d.e.copyText(string(data))
}

func (d *DataList) CopyColumn(id string) {
	snapshot := d.ResultSnapshot()
	if len(snapshot.Filtered.Rows) == 0 {
		d.e.toast("No results match the current filters.", "")
		return
	}
	for i, col := range snapshot.Filtered.Columns {
		if col.ID != id {
			continue
		}
		values := make([]string, len(snapshot.Filtered.Rows))
		for j, row := range snapshot.Filtered.Rows {
			values[j] = row.Values[i]
		}
		d.e.copyText(strings.Join(values, "\r\n"))
		return
	}
}

// RowCopyText is a header-free tab-separated row in displayed column order.
// CSV quoting retains embedded tabs/newlines; the clipboard contains no
// hidden fields, row actions or selected records from another row.
func (d *DataList) RowCopyText(row any) string {
	var values []string
	for _, col := range d.cfg.Columns {
		if resultDataColumn(col) {
			values = append(values, resultCellText(col, row))
		}
	}
	var b strings.Builder
	w := csv.NewWriter(&b)
	w.Comma, w.UseCRLF = '\t', true
	_ = w.Write(values)
	w.Flush()
	return strings.TrimSuffix(b.String(), "\r\n")
}

func (d *DataList) CopyRow(row any) { d.e.copyText(d.RowCopyText(row)) }

func (d *DataList) buildResultColumns() {
	selectColumn := ListCol{ID: resultSelectColumnID, NoSort: true, Width: 32,
		HeadCheck: func() (bool, func()) { return d.allFilteredSelected(), d.toggleAllFiltered }}
	copyColumn := ListCol{ID: resultCopyColumnID, Name: "Row", NoSort: true, Width: 62,
		Button: func(row any) (string, func()) { return "Copy", func() { d.CopyRow(row) } }}
	d.renderCols = nil
	if d.cfg.ExportSelected == nil {
		d.renderCols = append(d.renderCols, selectColumn)
	}
	d.renderCols = append(d.renderCols, copyColumn)
	d.renderCols = append(d.renderCols, d.cfg.Columns...)
}

func (d *DataList) resultCard(item ui.Widget, row any, key string) ui.Widget {
	on := d.resultSelection != nil && d.resultSelection.rows[key]
	if d.cfg.ExportSelected != nil {
		on = d.cfg.ExportSelected(row)
	}
	check := ui.NewCheckbox("", on, func(value bool) {
		if d.cfg.ExportSelected != nil {
			for _, col := range d.cfg.Columns {
				if col.Check != nil {
					if checked, toggle := col.Check(row); checked != value && toggle != nil {
						toggle()
					}
					break
				}
			}
		} else if value {
			d.resultSelection.rows[key] = true
		} else {
			delete(d.resultSelection.rows, key)
		}
		d.Refresh()
	})
	check.Label, check.Tooltip = "Select this result for export", "Select this result for export"
	copy := ui.NewButton("Copy", "copy", ui.BtnGhost, func() { d.CopyRow(row) })
	copy.Small, copy.Tooltip = true, "Copy this result's displayed fields"
	item.Base().Grow = 1
	wrapper := ui.HBox(8, check, item, copy)
	wrapper.Align = ui.AlignStart
	return wrapper
}

func (d *DataList) filteredResultKeys() []string {
	all := append([]any(nil), d.cfg.Rows()...)
	keys := d.resultKeys(all)
	cfg := *d.cfg
	cfg.Rows = func() []any { return all }
	refs := listRowRefs(&cfg, d.e.listPref(cfg.View, cfg.DefaultSort, cfg.DefaultDesc))
	filtered := make([]string, len(refs))
	for i, ref := range refs {
		filtered[i] = keys[ref.index]
	}
	return filtered
}

func (d *DataList) allFilteredSelected() bool {
	return d.resultAllChecked
}

func (d *DataList) toggleAllFiltered() {
	keys := d.filteredResultKeys()
	on := len(keys) > 0
	for _, key := range keys {
		if !d.resultSelection.rows[key] {
			on = false
			break
		}
	}
	for _, key := range keys {
		if on {
			delete(d.resultSelection.rows, key)
		} else {
			d.resultSelection.rows[key] = true
		}
	}
	d.Refresh()
}

func (t *listTable) resultSelected(row int) bool {
	if row >= 0 && row < len(t.rows) && t.list.cfg.ExportSelected != nil {
		return t.list.cfg.ExportSelected(t.rows[row])
	}
	return row >= 0 && row < len(t.rowKeys) && t.list.resultSelection != nil && t.list.resultSelection.rows[t.rowKeys[row]]
}

func (t *listTable) toggleResultRow(row int) {
	if row >= 0 && row < len(t.rows) && t.list.cfg.ExportSelected != nil {
		for _, col := range t.list.cfg.Columns {
			if col.Check != nil {
				if _, toggle := col.Check(t.rows[row]); toggle != nil {
					toggle()
				}
				break
			}
		}
		return
	}
	if row < 0 || row >= len(t.rowKeys) || t.list.resultSelection == nil {
		return
	}
	key := t.rowKeys[row]
	if t.list.resultSelection.rows[key] {
		delete(t.list.resultSelection.rows, key)
	} else {
		t.list.resultSelection.rows[key] = true
	}
	t.list.Refresh()
}

func (t *listTable) headerCopyable(i int) bool {
	return t.list.resultActions() && i >= 0 && i < len(t.cols()) && resultDataColumn(t.cols()[i])
}

func (t *listTable) resultColumnID(i int) string {
	return resultColumnID(t.cols()[i], i-(len(t.cols())-len(t.list.cfg.Columns)))
}

func (t *listTable) headerCopyRect(i int) ui.Rect {
	_, right := t.headPad()
	return ui.Rect{X: t.colX(i) + t.widths[i] - right - 22, Y: t.headY() + (t.thH()-1-22)/2, W: 22, H: 22}
}

func (t *listTable) paintHeaderCopy(x *ui.Ctx, c ui.Canvas, i int) {
	if !t.headerCopyable(i) {
		return
	}
	r := t.headerCopyRect(i)
	tone := x.Theme.Muted
	if x.Hovered(t) && r.Contains(x.Pointer()) {
		c.FillRoundRect(r, 4, x.Theme.AccentBg)
		c.StrokeRoundRect(r, 4, 1, x.Theme.Accent)
		tone = x.Theme.Accent
	}
	drawIcon(c, "copy", ui.Rect{X: r.X + 4.5, Y: r.Y + 4.5, W: 13, H: 13}, tone)
}

// The painted table is one keyboard stop. Arrows move a visible cell focus;
// the first two columns provide selection and row Copy. Control+C copies
// the focused row, or the focused column when the header is selected.
func (t *listTable) resultKeyEvent(x *ui.Ctx, event *ui.Event) bool {
	if !t.list.resultActions() || event.Kind != ui.KeyDown || event.Alt() || len(t.cols()) == 0 {
		return false
	}
	t.focusCol = max(0, min(t.focusCol, len(t.cols())-1))
	t.focusRow = max(-1, min(t.focusRow, len(t.rows)-1))
	if event.Ctrl() {
		switch event.Key {
		case ui.KeyC:
			if t.focusRow < 0 || event.Shift() {
				if t.headerCopyable(t.focusCol) {
					t.list.CopyColumn(t.resultColumnID(t.focusCol))
				} else if t.focusRow < 0 {
					t.list.CopyFiltered()
				}
			} else {
				t.list.CopyRow(t.rows[t.focusRow])
			}
			return true
		case ui.KeyA:
			if t.list.cfg.ExportSelected != nil {
				for _, col := range t.list.cfg.Columns {
					if col.HeadCheck != nil {
						if _, toggle := col.HeadCheck(); toggle != nil {
							toggle()
						}
						break
					}
				}
			} else {
				t.list.toggleAllFiltered()
			}
			return true
		}
	}
	switch event.Key {
	case ui.KeyArrowLeft:
		t.focusCol = max(0, t.focusCol-1)
	case ui.KeyArrowRight:
		t.focusCol = min(len(t.cols())-1, t.focusCol+1)
	case ui.KeyArrowUp:
		t.focusRow = max(-1, t.focusRow-1)
	case ui.KeyArrowDown:
		t.focusRow = min(len(t.rows)-1, t.focusRow+1)
	case ui.KeyHome:
		t.focusCol = 0
		if event.Ctrl() {
			t.focusRow = -1
		}
	case ui.KeyEnd:
		t.focusCol = len(t.cols()) - 1
		if event.Ctrl() {
			t.focusRow = len(t.rows) - 1
		}
	case ui.KeyPageUp:
		t.focusRow = max(-1, t.focusRow-10)
	case ui.KeyPageDown:
		t.focusRow = min(len(t.rows)-1, t.focusRow+10)
	case ui.KeySpace:
		if t.focusRow >= 0 {
			t.toggleResultRow(t.focusRow)
		} else if col := t.cols()[t.focusCol]; col.HeadCheck != nil {
			if _, toggle := col.HeadCheck(); toggle != nil {
				toggle()
			}
		}
	case ui.KeyEnter:
		col := t.cols()[t.focusCol]
		if t.focusRow < 0 {
			if col.HeadCheck != nil {
				if _, toggle := col.HeadCheck(); toggle != nil {
					toggle()
				}
			} else if !col.NoSort && col.Value != nil {
				p := t.list.e.listPref(t.list.cfg.View, t.list.cfg.DefaultSort, t.list.cfg.DefaultDesc)
				if p.Sort == col.ID && p.Direction == "asc" {
					p.Direction = "desc"
				} else {
					p.Sort, p.Direction = col.ID, "asc"
				}
				t.list.e.saveListPref(t.list.cfg.View, p)
				t.list.Refresh()
			}
		} else {
			switch {
			case col.ID == resultSelectColumnID || col.Check != nil:
				t.toggleResultRow(t.focusRow)
			case col.Button != nil:
				if _, click := col.Button(t.rows[t.focusRow]); click != nil {
					click()
				}
			case t.list.cfg.OnRow != nil:
				t.list.cfg.OnRow(t.rows[t.focusRow])
			}
		}
	default:
		return false
	}
	t.showResultFocus(x)
	x.Invalidate()
	return true
}

func (t *listTable) showResultFocus(x *ui.Ctx) {
	if t.focusCol < 0 || t.focusCol >= len(t.widths) {
		return
	}
	left := t.colX(t.focusCol)
	right := left + t.widths[t.focusCol]
	if left < t.Bounds.X {
		t.scrollTo(t.sx + left - t.Bounds.X)
	} else if right > t.Bounds.Right() {
		t.scrollTo(t.sx + right - t.Bounds.Right())
	}
	scroll := t.list.scroll
	if scroll == nil {
		scroll = t.list.stick
	}
	if scroll != nil && t.focusRow >= 0 && t.focusRow < len(t.rowY) {
		top := t.rowY[t.focusRow] - scroll.Bounds.Y + scroll.Offset
		bottom := top + t.rowH[t.focusRow]
		// Leave the sticky heading visible above the focused row.
		scroll.ScrollTo(x, max(0, top-t.thH()), bottom)
	}
}

func (t *listTable) paintResultFocus(x *ui.Ctx, c ui.Canvas) {
	if !t.list.resultActions() || !x.FocusVisible(t) || t.focusCol < 0 || t.focusCol >= len(t.widths) {
		return
	}
	y, h := t.headY(), t.thH()
	if t.focusRow >= 0 {
		if t.focusRow >= len(t.rowY) {
			return
		}
		y, h = t.rowY[t.focusRow], t.rowH[t.focusRow]
		if y < t.headY()+t.thH() {
			return
		}
	}
	r := ui.Rect{X: t.colX(t.focusCol) + 1, Y: y + 1, W: max(0, t.widths[t.focusCol]-2), H: max(0, h-2)}
	c.StrokeRoundRect(r, 3, 1.5, x.Theme.Accent)
}
