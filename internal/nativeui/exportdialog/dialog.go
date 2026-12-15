// Package exportdialog provides the shared result selection and export dialog.
// Its input is a frozen snapshot. Filtering never recovers excluded data.
package exportdialog

import (
	"fmt"
	"slices"
	"strings"
	"time"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/resultexport"
)

type TableSnapshot struct {
	All, Filtered, Selected resultexport.Table
	VisibleColumns          []string
	FilterSummary           string
}

type Snapshot struct {
	Title, Subtitle string
	Tables          []TableSnapshot
}

// Project includes only the requested scope and columns, preserving their
// displayed order. An empty selection stays empty, never becoming all rows.
func Project(s Snapshot, scope string, columns map[string][]string) resultexport.Report {
	r := resultexport.Report{Title: s.Title, Subtitle: s.Subtitle, Scope: scopeLabel(scope)}
	for _, source := range s.Tables {
		t := source.Filtered
		if scope == "all" {
			t = source.All
		}
		if scope == "selected" {
			t = source.Selected
		}
		ids, ok := columns[source.All.ID]
		if !ok {
			ids = source.VisibleColumns
			if ids == nil {
				for _, c := range source.All.Columns {
					ids = append(ids, c.ID)
				}
			}
		}
		out := resultexport.Table{ID: t.ID, Title: t.Title}
		var indexes []int
		for _, id := range ids {
			for i, c := range t.Columns {
				if c.ID == id {
					out.Columns = append(out.Columns, c)
					indexes = append(indexes, i)
					break
				}
			}
		}
		if len(indexes) == 0 {
			continue
		}
		for _, row := range t.Rows {
			x := resultexport.Row{ID: row.ID, Severity: row.Severity}
			for _, i := range indexes {
				if i < len(row.Values) {
					x.Values = append(x.Values, row.Values[i])
				}
			}
			// Keep a malformed selection malformed so Encode can report it.
			// A missing source value must not silently become a blank cell.
			out.Rows = append(out.Rows, x)
		}
		r.Tables = append(r.Tables, out)
	}
	return r
}

func scopeLabel(scope string) string {
	switch scope {
	case "all":
		return "All results"
	case "selected":
		return "Selected rows"
	}
	return "Filtered results"
}

func DefaultColumns(s Snapshot) map[string][]string {
	m := make(map[string][]string)
	for _, t := range s.Tables {
		m[t.All.ID] = append([]string{}, t.VisibleColumns...)
		if t.VisibleColumns == nil {
			for _, c := range t.All.Columns {
				m[t.All.ID] = append(m[t.All.ID], c.ID)
			}
		}
	}
	return m
}

func counts(r resultexport.Report) (rows, columns int) {
	for _, t := range r.Tables {
		rows += len(t.Rows)
		columns += len(t.Columns)
	}
	return
}

// freeze owns every slice used by the dialog. A caller may retain or refresh
// its source tables while the user is choosing rows and columns.
func freeze(s Snapshot) Snapshot {
	cloneTable := func(t resultexport.Table) resultexport.Table {
		t.Columns = slices.Clone(t.Columns)
		t.Rows = slices.Clone(t.Rows)
		for i := range t.Rows {
			t.Rows[i].Values = slices.Clone(t.Rows[i].Values)
		}
		return t
	}
	s.Tables = slices.Clone(s.Tables)
	for i := range s.Tables {
		t := &s.Tables[i]
		t.All = cloneTable(t.All)
		t.Filtered = cloneTable(t.Filtered)
		t.Selected = cloneTable(t.Selected)
		t.VisibleColumns = slices.Clone(t.VisibleColumns)
	}
	return s
}

// Show opens a native dialog with a fixed footer. Copy and Save receive only
// projected data; callers own clipboard and file I/O and their error messages.
func Show(x *ui.Ctx, snapshot Snapshot, copyText func(string), save func(string, resultexport.Report)) {
	if x == nil || x.UI == nil {
		return
	}
	snapshot = freeze(snapshot)
	columns := DefaultColumns(snapshot)
	scope, format := "filtered", "html"
	generated := time.Now().Format(time.RFC3339)
	selected := map[string]map[string]bool{}
	for _, t := range snapshot.Tables {
		selected[t.All.ID] = map[string]bool{}
		for _, r := range t.Selected.Rows {
			selected[t.All.ID][r.ID] = true
		}
	}
	var dlg *ui.Dialog
	var refresh func()
	var copyBtn, saveBtn *ui.Button
	summary := ui.Text("", 12, ui.WeightSemibold, ui.ToneText)
	preview := ui.VBox(8)
	preview.Align = ui.AlignStretch
	build := func() resultexport.Report {
		for i := range snapshot.Tables {
			t := &snapshot.Tables[i]
			t.Selected = resultexport.Table{ID: t.Filtered.ID, Title: t.Filtered.Title, Columns: t.Filtered.Columns}
			// Selection is always the filtered intersection. Changing to All
			// is an explicit separate scope, not a hidden selection expansion.
			for _, row := range t.Filtered.Rows {
				if selected[t.All.ID][row.ID] {
					t.Selected.Rows = append(t.Selected.Rows, row)
				}
			}
		}
		r := Project(snapshot, scope, columns)
		r.Generated = generated
		return r
	}
	scopeSelect := ui.NewSelect([]ui.Option{{Value: "filtered", Text: "Filtered results"}, {Value: "selected", Text: "Selected rows"}, {Value: "all", Text: "All results"}}, scope, func(v string) { scope = v; refresh() })
	scopeSelect.Label = "Results to include"
	formatSelect := ui.NewSelect([]ui.Option{{Value: "html", Text: "Interactive HTML"}, {Value: "csv", Text: "CSV spreadsheet"}, {Value: "docx", Text: "Word document (.docx)"}, {Value: "pdf", Text: "PDF document"}, {Value: "txt", Text: "Text table (.txt)"}}, format, func(v string) { format = v })
	formatSelect.Label = "Export format"
	choices := ui.HBox(10, ui.VBox(5, ui.Text("Results to include", 11, ui.WeightMedium, ui.ToneMuted), scopeSelect), ui.VBox(5, ui.Text("Export format", 11, ui.WeightMedium, ui.ToneMuted), formatSelect))
	choices.Wrap = true
	body := ui.VBox(14,
		&ui.Label{Text: snapshot.Title, Size: 13, Weight: ui.WeightSemibold, Tone: ui.ToneText, Wrap: true},
		&ui.Label{Text: "Choose rows and columns before copying or saving. This snapshot stays unchanged while a test continues.", Size: 11, Tone: ui.ToneMuted, Wrap: true},
		choices, summary)
	body.Align = ui.AlignStretch
	for ti, t := range snapshot.Tables {
		ti, t := ti, t
		section := ui.VBox(8)
		section.Align = ui.AlignStretch
		title := t.All.Title
		if title == "" {
			title = snapshot.Title
		}
		section.Children = append(section.Children, ui.Text(title, 12, ui.WeightSemibold, ui.ToneText))
		if t.FilterSummary != "" {
			section.Children = append(section.Children, &ui.Label{Text: t.FilterSummary, Size: 10, Tone: ui.ToneMuted, Wrap: true})
		}
		row := ui.HBox(12)
		row.Wrap = true
		var localChecks []*ui.Checkbox
		for _, col := range t.All.Columns {
			col := col
			has := func() bool {
				for _, id := range columns[t.All.ID] {
					if id == col.ID {
						return true
					}
				}
				return false
			}
			cb := ui.NewCheckbox(col.Label, has(), func(on bool) {
				wanted := map[string]bool{}
				for _, id := range columns[t.All.ID] {
					wanted[id] = true
				}
				wanted[col.ID] = on
				columns[t.All.ID] = []string{}
				for _, c := range t.All.Columns {
					if wanted[c.ID] {
						columns[t.All.ID] = append(columns[t.All.ID], c.ID)
					}
				}
				refresh()
			})
			row.Children = append(row.Children, cb)
			localChecks = append(localChecks, cb)
		}
		setColumns := func(on bool) {
			columns[t.All.ID] = []string{}
			for i, c := range t.All.Columns {
				localChecks[i].Checked = on
				if on {
					columns[t.All.ID] = append(columns[t.All.ID], c.ID)
				}
			}
			refresh()
		}
		all := ui.NewButton("Select all columns", "", ui.BtnGhost, func() { setColumns(true) })
		none := ui.NewButton("Clear columns", "", ui.BtnGhost, func() { setColumns(false) })
		all.Small, none.Small = true, true
		section.Children = append(section.Children, ui.HBox(6, all, none), row)
		pickerBox := ui.VBox(6)
		pickerBox.Align, pickerBox.Hidden = ui.AlignStretch, true
		rows := t.Filtered.Rows
		table := ui.NewTable([]ui.Column{{Title: "Included", Width: 80}, {Title: "Result", Flex: 1}}, func() int { return len(rows) }, func(r, c int) string {
			if c == 0 {
				if selected[t.All.ID][rows[r].ID] {
					return "Yes"
				}
				return "No"
			}
			return strings.Join(rows[r].Values, "  |  ")
		})
		table.FixedH, table.RowH = 210, 30
		pick := &rowPicker{Table: table}
		pick.toggle = func(index int) {
			if index < 0 || index >= len(rows) {
				return
			}
			id := rows[index].ID
			selected[t.All.ID][id] = !selected[t.All.ID][id]
			scope, scopeSelect.Value = "selected", "selected"
			refresh()
		}
		selectRows := ui.NewButton("Select filtered rows", "", ui.BtnGhost, func() {
			for _, r := range snapshot.Tables[ti].Filtered.Rows {
				selected[t.All.ID][r.ID] = true
			}
			scope, scopeSelect.Value = "selected", "selected"
			refresh()
		})
		clearRows := ui.NewButton("Clear selection", "", ui.BtnGhost, func() { selected[t.All.ID] = map[string]bool{}; refresh() })
		selectRows.Small, clearRows.Small = true, true
		pickerBox.Children = []ui.Widget{ui.Text("Click a row or press Space to select it. Only filtered rows are listed.", 10, ui.WeightNormal, ui.ToneMuted), pick, ui.HBox(6, selectRows, clearRows)}
		var choose *ui.Button
		choose = ui.NewButton("Choose rows", "", ui.BtnGhost, func() { pickerBox.Hidden = !pickerBox.Hidden; choose.Selected = !pickerBox.Hidden; x.UI.Layout() })
		choose.Small = true
		section.Children = append(section.Children, choose, pickerBox)
		body.Children = append(body.Children, section)
	}
	body.Children = append(body.Children, preview)
	copyBtn = ui.NewButton("Copy", "copy", ui.BtnDefault, func() {
		b, err := resultexport.Encode(build(), "txt")
		if err != nil {
			preview.Children = []ui.Widget{&ui.Label{Text: "Could not copy results: " + err.Error(), Size: 11, Tone: ui.ToneBad, Wrap: true}}
			x.UI.Layout()
			return
		}
		if copyText != nil {
			copyText(string(b))
		}
	})
	saveBtn = ui.NewButton("Export", "download", ui.BtnPrimary, func() {
		if save != nil {
			save(format, build())
		}
	})
	cancel := ui.NewButton("Cancel", "", ui.BtnGhost, func() { dlg.Close() })
	refresh = func() {
		r := build()
		nr, nc := counts(r)
		summary.Text = fmt.Sprintf("%d rows, %d columns included", nr, nc)
		copyBtn.Disabled, saveBtn.Disabled = nr == 0 || nc == 0, nr == 0 || nc == 0
		preview.Children = nil
		if nr == 0 || nc == 0 {
			preview.Children = []ui.Widget{ui.Text("Choose at least one result and one column.", 11, ui.WeightNormal, ui.ToneMuted)}
		}
		x.UI.Layout()
	}
	dlg = ui.NewDialog("Export results", body, cancel, copyBtn, saveBtn)
	dlg.Wide = true
	dlg.Show(x)
	refresh()
}

// rowPicker uses the virtual table for navigation and selection. Arrow keys
// move focus; only clicking, Enter or Space changes the export selection.
type rowPicker struct {
	*ui.Table
	toggle func(int)
}

func (p *rowPicker) Event(x *ui.Ctx, e *ui.Event) bool {
	if e.Kind == ui.KeyDown && (e.Key == ui.KeySpace || e.Key == ui.KeyEnter) {
		p.toggle(p.Selected)
		return true
	}
	if e.Kind == ui.MouseDown && e.Button == ui.ButtonLeft && e.Pos.X < p.Bounds.Right()-10 && e.Clicks < 2 {
		// Let Table perform its own hit testing, including the header,
		// scrolling and blank space below the final row. Selected alone is
		// insufficient because clicking blank space leaves it unchanged.
		picked, previous := -1, p.OnSelect
		p.OnSelect = func(row int) {
			picked = row
			if previous != nil {
				previous(row)
			}
		}
		handled := p.Table.Event(x, e)
		p.OnSelect = previous
		if picked >= 0 {
			p.toggle(picked)
		}
		return handled
	}
	return p.Table.Event(x, e)
}
