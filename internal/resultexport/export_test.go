package resultexport

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"crypto/sha256"
	"encoding/base64"
	"encoding/csv"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode/utf16"
)

func selectedReport() Report {
	return Report{Title: "Network discovery", Subtitle: "192.0.2.0/24", Scope: "Selected rows", Generated: "2026-12-14 18:30 EST", Tables: []Table{{
		ID: "internal-table-id-not-for-export", Title: "Devices",
		Columns: []Column{{"address", "IP address", "ip"}, {"hostname", "Hostname", ""}, {"ports", "Open TCP ports", ""}, {"status", "Response", ""}},
		Rows: []Row{
			{ID: "internal-row-id-not-for-export", Values: []string{"192.0.2.2", "Ångström, \"lab\"", "80, 443", "Responded"}, Severity: "good"},
			{Values: []string{"192.0.2.3", "server\nsecond line", "", "No response"}, Severity: "warn"},
			{Values: []string{"192.0.2.3", "server\nsecond line", "", "No response"}, Severity: "warn"},
		},
	}}}
}

func TestDelimitedFilesKeepSelectedRowsAndColumns(t *testing.T) {
	r := selectedReport()
	for _, format := range []string{"txt", "csv"} {
		data, err := Encode(r, format)
		if err != nil {
			t.Fatal(err)
		}
		reader := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(data), "\ufeff")))
		if format == "txt" {
			reader.Comma = '\t'
		}
		rows, err := reader.ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 4 || len(rows[0]) != 4 {
			t.Fatalf("%s: %d rows or unexpected header: %#v", format, len(rows), rows)
		}
		want := []string{"IP address", "Hostname", "Open TCP ports", "Response"}
		if !reflect.DeepEqual(rows[0], want) {
			t.Fatalf("%s: headers changed: %#v", format, rows[0])
		}
		for i, row := range r.Tables[0].Rows {
			if !reflect.DeepEqual(rows[i+1], row.Values) {
				t.Errorf("%s row %d: got %#v, want %#v", format, i, rows[i+1], row.Values)
			}
		}
		if strings.Contains(string(data), "internal-") || strings.Contains(string(data), "192.0.2.254") {
			t.Errorf("%s leaked bookkeeping or excluded data", format)
		}
		if format == "csv" && !bytes.HasPrefix(data, []byte{0xef, 0xbb, 0xbf}) {
			t.Error("CSV needs a UTF-8 BOM for spreadsheet Unicode detection")
		}
	}
}

func TestCSVFormulaCellsAreLiteral(t *testing.T) {
	values := []string{"=1+1", " \t=1+1", "+cmd", "-cmd", "@formula", "\r\n @formula", "ordinary", "α=1"}
	r := Report{Tables: []Table{{Columns: []Column{{Label: "=heading"}}}}}
	for _, value := range values {
		r.Tables[0].Rows = append(r.Tables[0].Rows, Row{Values: []string{value}})
	}
	data, err := Encode(r, "csv")
	if err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(data), "\ufeff"))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if rows[0][0] != "\t=heading" {
		t.Fatal("header was not made literal")
	}
	for i, value := range values {
		want := strings.ReplaceAll(value, "\r\n", "\n")
		if i < 6 {
			want = "\t" + want
		}
		if rows[i+1][0] != want {
			t.Errorf("formula field %d = %q, want %q", i, rows[i+1][0], want)
		}
	}
	// Clipboard text retains the original values; it is not a CSV file.
	clip, err := Encode(r, "txt")
	if err != nil || !bytes.HasPrefix(clip, []byte("=heading\r\n")) {
		t.Fatalf("clipboard data unexpectedly modified: %q %v", clip, err)
	}
}

func TestExportRejectsAnInvalidSnapshot(t *testing.T) {
	for _, r := range []Report{{}, {Tables: []Table{{}}}, {Tables: []Table{{Columns: []Column{{Label: "One"}}, Rows: []Row{{Values: []string{"one", "extra"}}}}}}} {
		if out, err := Encode(r, "csv"); err == nil || len(out) != 0 {
			t.Fatalf("accepted invalid snapshot: %#v", r)
		}
	}
	if _, err := Encode(selectedReport(), "unknown"); err == nil {
		t.Fatal("unknown format silently fell back")
	}
}

func TestEmptySelectionNeverInventsRows(t *testing.T) {
	r := selectedReport()
	r.Tables[0].Rows = nil
	for _, format := range []string{"txt", "csv", "html", "docx", "pdf"} {
		data, err := Encode(r, format)
		if err != nil || len(data) == 0 {
			t.Fatalf("%s: empty-result report failed: %v", format, err)
		}
		if strings.Contains(string(data), "192.0.2.2") {
			t.Errorf("%s restored an excluded row", format)
		}
	}
}

func TestHTMLIsOfflineEscapedAndInteractive(t *testing.T) {
	r := selectedReport()
	attack := `</script><img src="https://example.invalid" onerror="alert(1)">`
	r.Title = attack
	r.Tables[0].Rows[0].Values[1] = attack
	r.Tables[0].Rows[0].Severity = `good" onclick="bad()`
	data, err := Encode(r, "html")
	if err != nil {
		t.Fatal(err)
	}
	s := string(data)
	if strings.Contains(s, attack) || strings.Contains(s, "<img") || strings.Contains(s, "onclick=") {
		t.Fatal("result data became active markup")
	}
	if strings.Contains(s, "internal-table-id") || strings.Contains(s, "internal-row-id") {
		t.Fatal("internal selection keys leaked")
	}
	if strings.Count(s, "<tr class=") != 3 || strings.Count(s, `<th scope="col"`) != 4 {
		t.Fatal("HTML did not keep the selected table dimensions")
	}
	start, end := strings.Index(s, "<script>"), strings.LastIndex(s, "</script>")
	if start < 0 || end <= start {
		t.Fatal("missing offline interaction script")
	}
	script := s[start+len("<script>") : end]
	hash := sha256.Sum256([]byte(script))
	if !strings.Contains(s, "'sha256-"+base64.StdEncoding.EncodeToString(hash[:])+"'") {
		t.Fatal("CSP does not authorize the actual script bytes")
	}
	for _, required := range []string{"default-src 'none'", "base-uri 'none'", "form-action 'none'", "aria-sort", "Search results", "Visible columns", "Reset view", "print-report"} {
		if !strings.Contains(s, required) {
			t.Errorf("missing HTML behavior or framing: %s", required)
		}
	}
	for _, forbidden := range []string{"fetch(", "XMLHttpRequest", "innerHTML", "eval(", "document.write", "src=\"http"} {
		if strings.Contains(script, forbidden) {
			t.Errorf("offline report script contains %q", forbidden)
		}
	}
}

func wordParts(t *testing.T, data []byte) map[string]string {
	t.Helper()
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("Word output is not an OOXML ZIP: %v", err)
	}
	out := map[string]string{}
	for _, f := range r.File {
		stream, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(stream)
		_ = stream.Close()
		if err != nil {
			t.Fatal(err)
		}
		parser := xml.NewDecoder(bytes.NewReader(b))
		for {
			_, err = parser.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatalf("invalid XML in %s: %v", f.Name, err)
			}
		}
		out[f.Name] = string(b)
	}
	return out
}

func TestWordIsARealDocumentWithSelectedData(t *testing.T) {
	r := selectedReport()
	r.Tables[0].Rows[0].Values[1] = "<switch> & 中文\tÅngström\nsecond line"
	data, err := Encode(r, "docx")
	if err != nil {
		t.Fatal(err)
	}
	parts := wordParts(t, data)
	for _, name := range []string{"[Content_Types].xml", "_rels/.rels", "word/document.xml", "word/styles.xml", "word/footer1.xml", "word/_rels/document.xml.rels"} {
		if parts[name] == "" {
			t.Errorf("missing OOXML part %s", name)
		}
	}
	doc := parts["word/document.xml"]
	if strings.Count(doc, "<w:tr>") != 4 || strings.Count(doc, "<w:tc>") != 16 {
		t.Fatal("Word table dimensions changed")
	}
	for _, text := range []string{"&lt;switch&gt; &amp; 中文", "Ångström", "<w:br/>", "<w:tab/>", "<w:tblHeader/>", "<w:tblLayout w:type=\"fixed\"/>"} {
		if !strings.Contains(doc, text) {
			t.Errorf("missing Word field or page layout: %s", text)
		}
	}
	if strings.Contains(doc, "internal-row-id") || strings.Contains(doc, "internal-table-id") {
		t.Fatal("Word leaked hidden bookkeeping")
	}
	if !strings.Contains(parts["word/styles.xml"], `w:ascii="Calibri"`) {
		t.Fatal("Word does not use the project document font")
	}
	for _, part := range parts {
		if strings.Contains(part, "TargetMode=\"External\"") || strings.Contains(part, "vbaProject") {
			t.Fatal("unexpected external content or macro in Word report")
		}
	}
}

func wideReport(columns, rows int) Report {
	table := Table{Title: "Wide synthetic results"}
	for i := 0; i < columns; i++ {
		table.Columns = append(table.Columns, Column{ID: strconv.Itoa(i), Label: fmt.Sprintf("Field %02d", i)})
	}
	for ri := 0; ri < rows; ri++ {
		row := Row{}
		for ci := 0; ci < columns; ci++ {
			row.Values = append(row.Values, fmt.Sprintf("row%03d-column%02d", ri, ci))
		}
		table.Rows = append(table.Rows, row)
	}
	return Report{Title: "Selected wide results", Scope: "Filtered results", Tables: []Table{table}}
}

func TestWordWideColumnsRemainReadableAndComplete(t *testing.T) {
	r := wideReport(18, 2)
	data, err := Encode(r, "docx")
	if err != nil {
		t.Fatal(err)
	}
	doc := wordParts(t, data)["word/document.xml"]
	if strings.Count(doc, "<w:tbl>") != 3 || strings.Count(doc, "<w:tblHeader/>") != 3 || !strings.Contains(doc, `w:orient="landscape"`) {
		t.Fatal("wide Word table did not split into landscape column groups")
	}
	for _, row := range r.Tables[0].Rows {
		for ci, value := range row.Values {
			n := strings.Count(doc, ">"+value+"</w:t>")
			want := 1
			if ci == 0 {
				want = 3
			}
			if n != want {
				t.Errorf("column group value %s occurs %d times, want %d", value, n, want)
			}
		}
	}
}

var pdfStreamPattern = regexp.MustCompile(`(?s)<< /Length ([0-9]+) /Filter /FlateDecode [^>]*>>\nstream\n`)

func pdfStreams(t *testing.T, data []byte) [][]byte {
	t.Helper()
	var out [][]byte
	for _, match := range pdfStreamPattern.FindAllSubmatchIndex(data, -1) {
		n, _ := strconv.Atoi(string(data[match[2]:match[3]]))
		if match[1]+n > len(data) {
			t.Fatal("PDF stream extends past file end")
		}
		r, err := zlib.NewReader(bytes.NewReader(data[match[1] : match[1]+n]))
		if err != nil {
			t.Fatal(err)
		}
		decoded, err := io.ReadAll(r)
		_ = r.Close()
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, decoded)
	}
	return out
}

func fromUTF16Hex(s string) string {
	b, _ := hex.DecodeString(s)
	var units []uint16
	for len(b) >= 2 {
		units = append(units, uint16(b[0])<<8|uint16(b[1]))
		b = b[2:]
	}
	return strings.TrimPrefix(string(utf16.Decode(units)), "\ufeff")
}

// This small independent decoder verifies the content-to-Unicode mapping;
// actual reader/rendering verification is also performed on generated fixtures.
func pdfText(t *testing.T, data []byte) string {
	t.Helper()
	streams := pdfStreams(t, data)
	mapping := map[string]string{}
	pairs := regexp.MustCompile(`<([0-9A-F]{4})> <([0-9A-F]{4,8})>`)
	for _, stream := range streams {
		if bytes.Contains(stream, []byte("begincmap")) {
			for _, m := range pairs.FindAllStringSubmatch(string(stream), -1) {
				mapping[m[1]] = fromUTF16Hex(m[2])
			}
		}
	}
	text := regexp.MustCompile(`<([0-9A-F]*)> Tj`)
	actual := regexp.MustCompile(`/ActualText <([0-9A-F]*)>`)
	var out strings.Builder
	for _, stream := range streams {
		if !bytes.Contains(stream, []byte("BT /F1")) {
			continue
		}
		pending := ""
		for _, line := range strings.Split(string(stream), "\n") {
			if m := actual.FindStringSubmatch(line); m != nil {
				pending = fromUTF16Hex(m[1])
			}
			if m := text.FindStringSubmatch(line); m != nil {
				if pending != "" {
					out.WriteString(pending)
					pending = ""
				} else {
					for i := 0; i+4 <= len(m[1]); i += 4 {
						out.WriteString(mapping[m[1][i:i+4]])
					}
				}
				out.WriteByte('\n')
			}
		}
	}
	return out.String()
}

func checkPDFOffsets(t *testing.T, data []byte) {
	t.Helper()
	if !bytes.HasPrefix(data, []byte("%PDF-1.7\n")) || !bytes.HasSuffix(data, []byte("%%EOF\n")) {
		t.Fatal("invalid PDF framing")
	}
	ix := bytes.LastIndex(data, []byte("\nstartxref\n"))
	if ix < 0 {
		t.Fatal("missing PDF startxref")
	}
	xref, err := strconv.Atoi(strings.Split(string(data[ix+11:]), "\n")[0])
	if err != nil || xref >= len(data) || !bytes.HasPrefix(data[xref:], []byte("xref\n")) {
		t.Fatalf("invalid startxref %d: %v", xref, err)
	}
	lines := strings.Split(string(data[xref:]), "\n")
	for id, line := range lines[3:] {
		if line == "trailer" {
			break
		}
		if len(line) < 10 {
			t.Fatal("short xref entry")
		}
		offset, err := strconv.Atoi(line[:10])
		if err != nil || offset >= len(data) || !bytes.HasPrefix(data[offset:], []byte(fmt.Sprintf("%d 0 obj\n", id+1))) {
			t.Fatalf("xref object %d has wrong offset %d", id+1, offset)
		}
	}
}

func TestPDFHasEmbeddedFontAndExtractableUnicode(t *testing.T) {
	r := selectedReport()
	r.Tables[0].Rows[0].Values[1] = "Ångström Ελληνικά 中文 😀"
	data, err := Encode(r, "pdf")
	if err != nil {
		t.Fatal(err)
	}
	checkPDFOffsets(t, data)
	for _, required := range []string{"/FontFile2", "/ToUnicode", "/CIDToGIDMap", "/FontLicense"} {
		if !bytes.Contains(data, []byte(required)) {
			t.Errorf("missing PDF font or Unicode component %s", required)
		}
	}
	text := pdfText(t, data)
	for _, want := range []string{"192.0.2.2", "Ångström", "Ελληνικά", "中文", "😀", "Responded", "characters", "[U+code]"} {
		if !strings.Contains(strings.ToLower(text), strings.ToLower(want)) {
			t.Errorf("PDF text lost %q: %s", want, text)
		}
	}
	if strings.Contains(text, "internal-") || strings.Contains(text, "192.0.2.254") {
		t.Fatal("PDF included excluded data")
	}
}

func TestPDFWideAndLongTablesKeepEveryValue(t *testing.T) {
	r := wideReport(18, 70)
	r.Tables[0].Rows[0].Values[1] = strings.Repeat("long-value ", 1000) + "END-OF-LONG-VALUE"
	data, err := Encode(r, "pdf")
	if err != nil {
		t.Fatal(err)
	}
	checkPDFOffsets(t, data)
	if pages := bytes.Count(data, []byte("/Type /Page /")); pages < 6 {
		t.Fatalf("expected wrapped rows, repeated table headings, and column bands, got %d pages", pages)
	}
	if !bytes.Contains(data, []byte("/MediaBox [0 0 792 612]")) {
		t.Fatal("wide PDF is not landscape")
	}
	text := pdfText(t, data)
	// Line wrapping may divide a long token but must never remove its runes.
	joined := strings.ReplaceAll(text, "\n", "")
	for _, want := range []string{"END-OF-LONG-VALUE", "row069-column17", "row069-column00", "Field 17", "column group 3 of 3"} {
		if !strings.Contains(joined, want) {
			t.Errorf("PDF lost a late row/column or long-cell tail: %s", want)
		}
	}
	if strings.Count(text, "Field 00") < 6 {
		t.Fatal("PDF did not repeat the column headers on continuation pages")
	}
}

func TestEncodingDoesNotModifyTheSnapshot(t *testing.T) {
	r := selectedReport()
	before := fmt.Sprintf("%#v", r)
	for _, format := range []string{"txt", "csv", "html", "docx", "pdf"} {
		if _, err := Encode(r, format); err != nil {
			t.Fatal(err)
		}
		if after := fmt.Sprintf("%#v", r); before != after {
			t.Fatalf("%s modified the caller's snapshot", format)
		}
	}
}

func TestBundledFontRejectsBrokenTables(t *testing.T) {
	for _, data := range [][]byte{nil, []byte("not a font"), make([]byte, 24), pdfFontData[:30]} {
		if _, err := readReportFont(data); err == nil {
			t.Fatal("invalid font accepted")
		}
	}
	font, err := readReportFont(pdfFontData)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range "AÅαЖ" {
		if font.glyph(r) == 0 || font.width(r, 10) <= 0 {
			t.Errorf("bundled font has no expected Unicode glyph %U", r)
		}
	}
}
