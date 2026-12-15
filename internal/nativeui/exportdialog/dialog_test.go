package exportdialog

import (
	"fmt"
	"strings"
	"testing"

	ui "networktoolkit/internal/nativeui"
	"networktoolkit/internal/nativeui/nativeuitest"
	"networktoolkit/internal/resultexport"
)

func TestResultExportProjectionKeepsScopeAndColumns(t *testing.T) {
	table := resultexport.Table{ID: "scan", Title: "Scan results", Columns: []resultexport.Column{{ID: "address", Label: "IP address"}, {ID: "name", Label: "Hostname"}, {ID: "secret", Label: "Excluded field"}}}
	for i := 0; i < 254; i++ {
		table.Rows = append(table.Rows, resultexport.Row{ID: fmt.Sprint(i), Values: []string{fmt.Sprintf("192.0.2.%d", i), fmt.Sprintf("switch-%d", i), "DO-NOT-EXPORT"}})
	}
	filtered := table
	filtered.Rows = table.Rows[10:30]
	selected := table
	selected.Rows = []resultexport.Row{table.Rows[12], table.Rows[19], table.Rows[27]}
	s := Snapshot{Title: "Network discovery", Tables: []TableSnapshot{{All: table, Filtered: filtered, Selected: selected, VisibleColumns: []string{"address", "name"}}}}
	for _, tc := range []struct {
		scope string
		want  int
	}{{"filtered", 20}, {"selected", 3}, {"all", 254}} {
		r := Project(s, tc.scope, DefaultColumns(s))
		if len(r.Tables) != 1 || len(r.Tables[0].Rows) != tc.want || len(r.Tables[0].Columns) != 2 {
			t.Fatalf("%s projection mismatch: %#v", tc.scope, r)
		}
		for _, format := range []string{"txt", "csv", "html", "docx", "pdf"} {
			data, err := resultexport.Encode(r, format)
			if err != nil {
				t.Fatalf("%s: %v", format, err)
			}
			if strings.Contains(string(data), "DO-NOT-EXPORT") {
				t.Fatalf("%s exported an excluded field", format)
			}
		}
	}
	// Reordered column choices apply identically to every row.
	r := Project(s, "selected", map[string][]string{"scan": {"name", "address"}})
	if r.Tables[0].Rows[0].Values[0] != "switch-12" || r.Tables[0].Columns[0].ID != "name" {
		t.Fatal("column order changed")
	}
	// Projection owns its values; later changes cannot alter an open report.
	table.Rows[12].Values[1] = "changed"
	if r.Tables[0].Rows[0].Values[0] != "switch-12" {
		t.Fatal("projection shares row values")
	}
}

func TestResultExportEmptyNeverFallsBackToAll(t *testing.T) {
	table := resultexport.Table{ID: "rows", Columns: []resultexport.Column{{ID: "value", Label: "Value"}}, Rows: []resultexport.Row{{ID: "1", Values: []string{"excluded"}}}}
	empty := table
	empty.Rows = nil
	s := Snapshot{Tables: []TableSnapshot{{All: table, Filtered: empty, Selected: empty, VisibleColumns: []string{"value"}}}}
	for _, scope := range []string{"filtered", "selected"} {
		if rows, _ := counts(Project(s, scope, DefaultColumns(s))); rows != 0 {
			t.Fatalf("%s included excluded data", scope)
		}
	}
	r := Project(s, "all", map[string][]string{"rows": {}})
	if rows, cols := counts(r); rows != 0 || cols != 0 {
		t.Fatal("cleared columns restored automatically")
	}
}

func TestResultExportDialogKeepsItsOwnSnapshot(t *testing.T) {
	table := resultexport.Table{ID: "scan", Columns: []resultexport.Column{{ID: "address", Label: "IP address"}, {ID: "name", Label: "Hostname"}}, Rows: []resultexport.Row{
		{ID: "first", Values: []string{"192.0.2.1", "original"}},
		{ID: "outside-filter", Values: []string{"192.0.2.2", "outside"}},
	}}
	filtered, selected := table, table
	filtered.Rows = table.Rows[:1]
	selected.Rows = table.Rows[1:]
	s := Snapshot{Title: "Network discovery", Tables: []TableSnapshot{{All: table, Filtered: filtered, Selected: selected, VisibleColumns: []string{"address", "name"}}}}
	u := ui.NewUI(ui.Dark, nativeuitest.NewHost(), ui.VBox(0))
	u.Resize(ui.Size{W: 960, H: 600})
	var copied string
	var saved resultexport.Report
	Show(&u.Ctx, s, func(text string) { copied = text }, func(_ string, report resultexport.Report) { saved = report })
	if got := s.Tables[0].Selected.Rows; len(got) != 1 || got[0].ID != "outside-filter" {
		t.Fatal("opening the dialog mutated the caller's selection")
	}
	// The source is still live. An open dialog must keep its captured values,
	// column labels, row IDs, visible columns and selected scope independently.
	table.Rows[0].Values[1] = "changed after opening"
	table.Rows[0].ID = "changed-id"
	table.Columns[0].Label = "changed label"
	s.Tables[0].VisibleColumns[0] = "name"
	dialog := resultDialog(t, u)
	resultButton(t, dialog, "Copy").OnClick()
	if !strings.Contains(copied, "IP address\tHostname") || !strings.Contains(copied, "192.0.2.1\toriginal") || strings.Contains(copied, "changed") || strings.Contains(copied, "outside") {
		t.Fatalf("copy did not preserve the captured filtered snapshot: %q", copied)
	}
	resultButton(t, dialog, "Choose rows").OnClick()
	resultButton(t, dialog, "Select filtered rows").OnClick()
	resultButton(t, dialog, "Export").OnClick()
	if saved.Scope != "Selected rows" || len(saved.Tables) != 1 || len(saved.Tables[0].Rows) != 1 || saved.Tables[0].Rows[0].ID != "first" || saved.Tables[0].Rows[0].Values[1] != "original" {
		t.Fatalf("row selection did not use the frozen filtered rows: %#v", saved)
	}
	if got := s.Tables[0].Selected.Rows; len(got) != 1 || got[0].ID != "outside-filter" {
		t.Fatal("choosing rows mutated the caller's selection")
	}
}

func TestResultExportMissingValueIsReported(t *testing.T) {
	table := resultexport.Table{ID: "scan", Columns: []resultexport.Column{{ID: "address", Label: "IP address"}, {ID: "name", Label: "Hostname"}}, Rows: []resultexport.Row{{ID: "1", Values: []string{"192.0.2.1"}}}}
	s := Snapshot{Tables: []TableSnapshot{{All: table, Filtered: table}}}
	r := Project(s, "filtered", nil)
	if len(r.Tables) != 1 || len(r.Tables[0].Columns) != 2 {
		t.Fatal("unspecified columns did not use the default column set")
	}
	for _, format := range []string{"txt", "csv", "docx", "pdf", "html"} {
		if _, err := resultexport.Encode(r, format); err == nil {
			t.Fatalf("%s silently turned a missing value into a blank cell", format)
		}
	}
	u := ui.NewUI(ui.Dark, nativeuitest.NewHost(), ui.VBox(0))
	u.Resize(ui.Size{W: 960, H: 600})
	copied := false
	Show(&u.Ctx, s, func(string) { copied = true }, nil)
	dialog := resultDialog(t, u)
	resultButton(t, dialog, "Copy").OnClick()
	visibleError := false
	ui.Walk(dialog, func(w ui.Widget) bool {
		if label, ok := w.(*ui.Label); ok && label.Tone == ui.ToneBad && strings.Contains(label.Text, "mismatched columns") {
			visibleError = true
		}
		return true
	})
	if copied || !visibleError {
		t.Fatalf("copy failure did not leave the clipboard unchanged and show its reason: copied=%v, error=%v", copied, visibleError)
	}
}

func TestResultExportRowPickerOnlyTogglesHitRows(t *testing.T) {
	rows := 2
	table := ui.NewTable([]ui.Column{{Title: "Result"}}, func() int { return rows }, func(int, int) string { return "result" })
	picker := &rowPicker{Table: table}
	var toggled []int
	picker.toggle = func(row int) { toggled = append(toggled, row) }
	x := &ui.Ctx{}
	table.Layout(x, ui.Rect{X: 10, Y: 20, W: 400, H: 200})
	click := func(x, y float64, button, clicks int) {
		picker.Event(nil, &ui.Event{Kind: ui.MouseDown, Button: button, Pos: ui.Point{X: x, Y: y}, Clicks: clicks})
	}
	click(30, 70, ui.ButtonLeft, 1)
	click(30, 70, ui.ButtonLeft, 1)
	click(30, 180, ui.ButtonLeft, 1) // Blank space keeps the old focused row.
	click(30, 30, ui.ButtonLeft, 1)  // Header.
	click(0, 70, ui.ButtonLeft, 1)   // Outside the table.
	click(405, 70, ui.ButtonLeft, 1) // Scrollbar gutter.
	click(30, 105, ui.ButtonRight, 1)
	click(30, 105, ui.ButtonLeft, 2)
	if fmt.Sprint(toggled) != "[0 0]" {
		t.Fatalf("non-row input changed inclusion: %v", toggled)
	}
	picker.Event(x, &ui.Event{Kind: ui.KeyDown, Key: ui.KeyHome})
	if len(toggled) != 2 {
		t.Fatal("arrow navigation changed inclusion")
	}
	picker.Event(x, &ui.Event{Kind: ui.KeyDown, Key: ui.KeySpace})
	picker.Event(x, &ui.Event{Kind: ui.KeyDown, Key: ui.KeyArrowDown})
	picker.Event(x, &ui.Event{Kind: ui.KeyDown, Key: ui.KeyEnter})
	if fmt.Sprint(toggled) != "[0 0 0 1]" {
		t.Fatalf("keyboard inclusion did not follow focus: %v", toggled)
	}
	rows = 20
	table.Offset = table.RowH * 6
	click(30, 70, ui.ButtonLeft, 1)
	if toggled[len(toggled)-1] != 6 {
		t.Fatal("a scrolled row selected the wrong result")
	}
}

func resultDialog(t *testing.T, u *ui.UI) *ui.Dialog {
	t.Helper()
	for _, overlay := range u.Overlays() {
		if dialog, ok := overlay.Widget.(*ui.Dialog); ok {
			return dialog
		}
	}
	t.Fatal("export dialog did not open")
	return nil
}

func resultButton(t *testing.T, dialog *ui.Dialog, text string) *ui.Button {
	t.Helper()
	var found *ui.Button
	ui.Walk(dialog, func(w ui.Widget) bool {
		if button, ok := w.(*ui.Button); ok && button.Text == text {
			found = button
		}
		return true
	})
	if found == nil {
		t.Fatalf("dialog button %q is missing", text)
	}
	return found
}
