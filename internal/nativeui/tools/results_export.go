package tools

import (
	"fmt"
	"strings"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/appstate"
	"networktoolkit/internal/nativeui/exportdialog"
	"networktoolkit/internal/resultexport"
)

func (e *env) openResultsExport(tables ...ResultListSnapshot) {
	title := "Network Toolkit results"
	if len(tables) == 1 && tables[0].All.Title != "" {
		title = tables[0].All.Title
	}
	e.showResultsExport(exportdialog.Snapshot{Title: title, Tables: tables})
}

func (e *env) showResultsExport(snapshot exportdialog.Snapshot) {
	exportdialog.Show(lastCtx, snapshot, e.copyText, func(format string, report resultexport.Report) {
		e.shell.SaveResultReport(report, format)
	})
}

func (e *env) copyResultsSnapshot(snapshot exportdialog.Snapshot) {
	report := exportdialog.Project(snapshot, "filtered", exportdialog.DefaultColumns(snapshot))
	n := 0
	for _, t := range report.Tables {
		n += len(t.Rows)
	}
	if n == 0 {
		e.toast("No results match the current filters.", "")
		return
	}
	data, err := resultexport.Encode(report, "txt")
	if err != nil {
		e.toast("Could not copy results: "+err.Error(), "error")
		return
	}
	e.copyText(string(data))
}

// visitResultWidgets prunes one matched subtree without stopping its siblings.
// A result disclosure's collapsed body remains available for export. Only
// that body's visibility is bypassed; ordinarily hidden controls stay out.
func visitResultWidgets(w ui.Widget, visit func(ui.Widget) bool) {
	var walk func(ui.Widget, bool)
	walk = func(w ui.Widget, collapsedBody bool) {
		if w == nil || (!collapsedBody && !ui.Visible(w)) || !visit(w) {
			return
		}
		if disclosure, ok := w.(*ui.Disclosure); ok {
			walk(disclosure.Body, !disclosure.Open)
			return
		}
		for _, child := range w.Base().Children {
			walk(child, false)
		}
	}
	walk(w, false)
}

// resultTables reads the list models, not painted or paginated rows. A
// discovery workspace's details pane is a separate result, so its rows are
// never mixed into the primary scan's copy or export.
func resultTables(widgets []ui.Widget) []ResultListSnapshot {
	var out []ResultListSnapshot
	seen := map[*DataList]bool{}
	add := func(d *DataList) {
		if d != nil && !seen[d] {
			seen[d] = true
			out = append(out, d.ResultSnapshot())
		}
	}
	for _, root := range widgets {
		visitResultWidgets(root, func(w ui.Widget) bool {
			if discovery, ok := w.(*discoverWorkspace); ok {
				add(discovery.list)
				return false
			}
			if d, ok := w.(*DataList); ok {
				if d.cfg.Results || d.cfg.Exportable {
					add(d)
				}
				return false
			}
			return true
		})
	}
	return out
}

func simpleResultSnapshot(id, title string, cols []resultexport.Column, rows []resultexport.Row) ResultListSnapshot {
	t := resultexport.Table{ID: id, Title: title, Columns: cols, Rows: rows}
	visible := make([]string, len(cols))
	for i, c := range cols {
		visible[i] = c.ID
	}
	return ResultListSnapshot{All: t, Filtered: t, Selected: resultexport.Table{ID: id, Title: title, Columns: cols}, VisibleColumns: visible}
}

func keyValueSnapshot(id, title string, items [][2]string) ResultListSnapshot {
	rows := make([]resultexport.Row, len(items))
	for i, v := range items {
		rows[i] = resultexport.Row{ID: fmt.Sprint(i), Values: []string{v[0], v[1]}}
	}
	return simpleResultSnapshot(id, title, []resultexport.Column{{ID: "field", Label: "Field"}, {ID: "value", Label: "Value"}}, rows)
}

// snapshot uses the currently shown job and filters. Scalar tools expose the
// fields actually displayed on their result card through the same selector.
func (r *diagResults) snapshot() exportdialog.Snapshot {
	widgets := r.body.Children
	if !r.fill.Hidden {
		widgets = r.fill.Children
	}
	return snapshotResultWidgets(r.p.job(), widgets)
}

func snapshotResultWidgets(j *appstate.Job, widgets []ui.Widget) exportdialog.Snapshot {
	s := exportdialog.Snapshot{Title: "Diagnostic results"}
	if j == nil {
		return s
	}
	s.Title = jobTitle(j) + " results"
	s.Subtitle = strings.Join([]string{orText(j.Target, "Local computer"), dateTime(j.Started), statusText(j.Status)}, " | ")
	s.Tables = resultTables(widgets)
	// Discovery's primary result is the filtered address list. Device-pane
	// fields and whole-run totals must not reintroduce an excluded address.
	if j.Tool == "discover" && len(s.Tables) > 0 {
		return s
	}
	var fields [][2]string
	for _, w := range widgets {
		visitResultWidgets(w, func(v ui.Widget) bool {
			switch g := v.(type) {
			case *DataList:
				return false
			case *kvGrid:
				fields = append(fields, g.items...)
				return false
			case *statRow:
				for _, item := range g.items {
					fields = append(fields, [2]string{item[0], item[1]})
				}
				return false
			case *noticeW:
				if g.label != nil && g.label.Text != "" {
					fields = append(fields, [2]string{"Result note", g.label.Text})
				}
				return false
			}
			return true
		})
	}
	// These values are displayed inside expandable result details rather
	// than data grids. Retain them even while the disclosure is collapsed.
	jd := readJobData(j)
	if j.Tool == "http" {
		if body := orText(fieldStr(jd.d, "bodyPreview"), orText(fieldStr(jd.d, "body"), fieldStr(jd.d, "preview"))); body != "" {
			fields = append(fields, [2]string{"Response body preview", body})
		}
	}
	if j.Tool == "wol" {
		if note := fieldStr(jd.d, "note"); note != "" {
			fields = append(fields, [2]string{"Note", note})
		}
	}
	if len(fields) == 0 && len(s.Tables) == 0 {
		if j.SummaryText() != "" {
			fields = append(fields, [2]string{"Summary", j.SummaryText()})
		}
		if j.Error != "" {
			fields = append(fields, [2]string{"Error", j.Error})
		}
		if o, ok := jd.d.(*jobj); ok {
			for _, k := range o.keys {
				value, _ := o.get(k)
				if isPrimitive(value) {
					fields = append(fields, [2]string{exportTitle(k), exportScalar(value, k)})
				}
			}
		}
	}
	if len(fields) > 0 {
		part := keyValueSnapshot(j.ID+":summary", "Summary and details", fields)
		if len(s.Tables) > 0 {
			// Companion details describe the whole run. Keep filtered Copy
			// restricted to matching result rows and make these fields an
			// explicit additional choice in the export dialog.
			part.VisibleColumns = []string{}
			part.FilterSummary = "Whole-run details. Select columns to include these alongside the filtered results."
		}
		s.Tables = append(s.Tables, part)
	}
	return s
}
