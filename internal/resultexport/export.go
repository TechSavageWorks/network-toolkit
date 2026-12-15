// Package resultexport writes a frozen, already-selected set of result data.
// It does not query a tool, restore hidden fields, or change the caller's rows.
package resultexport

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"strings"
	"unicode"
)

// Column describes one included column. Type is an optional sort hint such as
// number, date or ip; it does not change the exported text.
type Column struct {
	ID, Label, Type string
}

// Row holds displayed values in the same order as Table.Columns. ID is for the
// caller's selection bookkeeping and is deliberately not written to a report.
type Row struct {
	ID       string
	Values   []string
	Severity string
}

type Table struct {
	ID, Title string
	Columns   []Column
	Rows      []Row
}

type Report struct {
	Title, Subtitle, Scope, Generated string
	Tables                            []Table
}

// Encode writes only the supplied rows and columns. A malformed snapshot is
// refused instead of silently dropping or misaligning values. txt and copy use
// aligned columns for a fixed-width font; tsv preserves tab-delimited records
// and csv includes an Excel-friendly UTF-8 BOM.
func Encode(report Report, format string) ([]byte, error) {
	if err := validate(report); err != nil {
		return nil, err
	}
	if report.Title == "" {
		report.Title = "Network Toolkit results"
	}
	switch strings.ToLower(format) {
	case "txt", "copy":
		return textReport(report), nil
	case "tsv":
		return delimited(report, '\t', false)
	case "csv":
		return delimited(report, ',', true)
	case "html":
		return htmlReport(report), nil
	case "docx":
		return wordReport(report)
	case "pdf":
		return pdfReport(report)
	default:
		return nil, fmt.Errorf("Unsupported report format: %s", format)
	}
}

func validate(r Report) error {
	if len(r.Tables) == 0 {
		return errors.New("There are no result tables to export.")
	}
	for _, t := range r.Tables {
		if len(t.Columns) == 0 {
			return errors.New("Select at least one column to export.")
		}
		for _, row := range t.Rows {
			if len(row.Values) != len(t.Columns) {
				return errors.New("The result snapshot has mismatched columns. Reopen Export results and try again.")
			}
		}
	}
	return nil
}

func rowCount(r Report) int {
	n := 0
	for _, t := range r.Tables {
		n += len(t.Rows)
	}
	return n
}

func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}

func reportCounts(r Report) string {
	n := rowCount(r)
	return fmt.Sprintf("%d %s | %d %s", n, plural(n, "result"), len(r.Tables), plural(len(r.Tables), "result set"))
}

func tableTitle(t Table) string {
	if t.Title != "" {
		return t.Title
	}
	return "Results"
}

// spreadsheetCell keeps formula-like values literal. Look past whitespace
// because a CSV consumer may trim it before deciding whether a cell is a
// formula. The tab is inside the quoted CSV field, not an extra column.
func spreadsheetCell(s string) string {
	t := strings.TrimLeftFunc(s, unicode.IsSpace)
	if t != "" && strings.ContainsRune("=+-@", rune(t[0])) {
		return "\t" + s
	}
	return s
}

func delimited(r Report, separator rune, safe bool) ([]byte, error) {
	var b bytes.Buffer
	if safe {
		b.WriteString("\ufeff")
	}
	w := csv.NewWriter(&b)
	w.Comma = separator
	w.UseCRLF = true
	write := func(values []string) error {
		cells := make([]string, len(values))
		for i, s := range values {
			if safe {
				s = spreadsheetCell(s)
			}
			cells[i] = s
		}
		return w.Write(cells)
	}
	for i, t := range r.Tables {
		// Multiple schemas remain distinct blocks. A single table has only
		// its requested headers and data, with no extra report columns.
		if len(r.Tables) > 1 {
			if i > 0 {
				if err := w.Write(nil); err != nil {
					return nil, err
				}
			}
			if err := write([]string{tableTitle(t)}); err != nil {
				return nil, err
			}
		}
		head := make([]string, len(t.Columns))
		for j, c := range t.Columns {
			head[j] = c.Label
		}
		if err := write(head); err != nil {
			return nil, err
		}
		for _, row := range t.Rows {
			if err := write(row.Values); err != nil {
				return nil, err
			}
		}
	}
	w.Flush()
	return b.Bytes(), w.Error()
}

func severity(s string) string {
	switch s {
	case "good", "bad", "warn", "info":
		return s
	}
	return "info"
}

// columnBands keeps documents readable at ordinary page sizes. Later bands
// repeat the first selected column as a row reference, never an excluded ID.
func columnBands(n, maximum int) [][]int {
	if n <= maximum {
		band := make([]int, n)
		for i := range band {
			band[i] = i
		}
		return [][]int{band}
	}
	var out [][]int
	for start := 1; start < n; start += maximum - 1 {
		band := []int{0}
		for i := start; i < n && len(band) < maximum; i++ {
			band = append(band, i)
		}
		out = append(out, band)
	}
	return out
}

func bandTitle(t Table, band, total int) string {
	title := tableTitle(t)
	if total > 1 {
		title += fmt.Sprintf(" - column group %d of %d", band+1, total)
	}
	return title
}
