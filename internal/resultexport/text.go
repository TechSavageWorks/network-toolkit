package resultexport

import (
	"strconv"
	"strings"
	"unicode"

	"github.com/dlclark/regexp2/v2/syntax"
)

type textLine struct {
	value string
	width int
}

type textCell []textLine

var textLineBreaks = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\u0085", "\n", "\u2028", "\n", "\u2029", "\n")

// textReport uses spaces rather than viewer-dependent tab stops. Widths come
// from every included value, including lines in multiline cells. The output
// is intended for a fixed-width font; CSV and TSV remain the structured field
// formats when a receiving application needs to parse the original values.
func textReport(report Report) []byte {
	var b strings.Builder
	for i, table := range report.Tables {
		if len(report.Tables) > 1 {
			if i > 0 {
				b.WriteString("\r\n")
			}
			for _, line := range makeTextCell(tableTitle(table)) {
				b.WriteString(line.value)
				b.WriteString("\r\n")
			}
		}
		headers := make([]string, len(table.Columns))
		for j, column := range table.Columns {
			headers[j] = column.Label
		}
		widths := make([]int, len(headers))
		rows := make([][]textCell, 0, len(table.Rows)+1)
		rows = append(rows, makeTextRow(headers, widths))
		for _, row := range table.Rows {
			rows = append(rows, makeTextRow(row.Values, widths))
		}
		writeTextRow(&b, rows[0], widths)
		for j, width := range widths {
			if j > 0 {
				b.WriteString("  ")
			}
			b.WriteString(strings.Repeat("-", width))
		}
		b.WriteString("\r\n")
		for _, row := range rows[1:] {
			writeTextRow(&b, row, widths)
		}
	}
	return []byte(b.String())
}

// EncodeRow formats one header-free row with the same spacing and multiline
// handling as a text report. Column Copy deliberately remains a plain list.
func EncodeRow(values []string) []byte {
	if len(values) == 0 {
		return nil
	}
	widths := make([]int, len(values))
	row := makeTextRow(values, widths)
	var b strings.Builder
	writeTextRow(&b, row, widths)
	return []byte(b.String())
}

func makeTextRow(values []string, widths []int) []textCell {
	row := make([]textCell, len(values))
	for i, value := range values {
		row[i] = makeTextCell(value)
		widths[i] = max(widths[i], 1)
		for _, line := range row[i] {
			widths[i] = max(widths[i], line.width)
		}
	}
	return row
}

func makeTextCell(value string) textCell {
	lines := strings.Split(textLineBreaks.Replace(value), "\n")
	cell := make(textCell, len(lines))
	for i, line := range lines {
		cell[i] = makeTextLine(line)
	}
	return cell
}

func writeTextRow(b *strings.Builder, row []textCell, widths []int) {
	height := 1
	for _, cell := range row {
		height = max(height, len(cell))
	}
	for line := 0; line < height; line++ {
		// Omit only generated padding after the last occupied cell. Spaces
		// that belong to a value, and wholly empty rows, are retained.
		last := -1
		for col, cell := range row {
			if line < len(cell) && cell[line].value != "" {
				last = col
			}
		}
		for col := 0; col <= last; col++ {
			value := textLine{}
			if line < len(row[col]) {
				value = row[col][line]
			}
			b.WriteString(value.value)
			if col < last {
				b.WriteString(strings.Repeat(" ", widths[col]-value.width+2))
			}
		}
		b.WriteString("\r\n")
	}
}

func makeTextLine(value string) textLine {
	// IPs, MACs, timestamps and most result cells need no Unicode work.
	ascii := true
	for i := 0; i < len(value); i++ {
		if value[i] < ' ' || value[i] > '~' {
			ascii = false
			break
		}
	}
	if ascii {
		return textLine{value, len(value)}
	}
	var b strings.Builder
	width := 0
	runes := []rune(value)
	for start := 0; start < len(runes); {
		end := syntax.NextGraphemeClusterBoundary(runes, start)
		cluster := runes[start:end]
		switch {
		case cluster[0] == '\t':
			spaces := 4 - width%4
			b.WriteString(strings.Repeat(" ", spaces))
			width += spaces
		case unicode.IsControl(cluster[0]) || unicode.Is(unicode.Bidi_Control, cluster[0]):
			// Controls must not move the cursor or erase adjacent columns.
			// Show their literal escape rather than silently discarding them.
			escaped := strconv.QuoteRuneToASCII(cluster[0])
			escaped = escaped[1 : len(escaped)-1]
			b.WriteString(escaped)
			width += len(escaped)
		default:
			b.WriteString(string(cluster))
			width += textClusterWidth(cluster)
		}
		start = end
	}
	return textLine{b.String(), width}
}

// Measure common graphemes as one or two cells in fixed-width renderers.
// Combining accents, joiners and emoji modifiers do not create extra cells.
// East Asian ambiguous characters keep their usual Western width of one;
// font-specific shaping can still differ between receiving applications.
func textClusterWidth(cluster []rune) int {
	width := 0
	emojiPresentation := false
	for _, r := range cluster {
		if r == 0xfe0f || r == 0x20e3 {
			emojiPresentation = true
		}
		if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) || unicode.Is(unicode.Cf, r) || r >= 0x1f3fb && r <= 0x1f3ff {
			continue
		}
		w := 1
		if textWideRune(r) {
			w = 2
		}
		width = max(width, w)
	}
	if width > 0 && emojiPresentation {
		return 2
	}
	return width
}

func textWideRune(r rune) bool {
	return r >= 0x1100 && (r <= 0x115f || r == 0x2329 || r == 0x232a ||
		r >= 0x2e80 && r <= 0xa4cf && r != 0x303f ||
		r >= 0xac00 && r <= 0xd7a3 || r >= 0xf900 && r <= 0xfaff ||
		r >= 0xfe10 && r <= 0xfe19 || r >= 0xfe30 && r <= 0xfe6f ||
		r >= 0xff00 && r <= 0xff60 || r >= 0xffe0 && r <= 0xffe6 ||
		r >= 0x1f1e6 && r <= 0x1f1ff || r >= 0x1f300 && r <= 0x1faff ||
		r >= 0x20000 && r <= 0x3fffd)
}
