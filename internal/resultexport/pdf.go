package resultexport

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode/utf16"
)

type pdfPainter struct {
	font          *reportFont
	pages         []*strings.Builder
	width, height float64
	y             float64
	cids          map[rune]uint16
	runes         []rune
	missing       bool
	err           error
}

func pdfReport(r Report) ([]byte, error) {
	f, err := reportFontOnce()
	if err != nil {
		return nil, err
	}
	p := &pdfPainter{font: f, width: 612, height: 792, cids: map[rune]uint16{}}
	for _, t := range r.Tables {
		if len(t.Columns) > 4 {
			p.width, p.height = 792, 612
		}
	}
	p.newPage()
	p.paragraph("NETWORK TOOLKIT", 9, "0.15 0.36 0.64", 5)
	p.paragraph(r.Title, 22, "0.10 0.20 0.34", 7)
	if r.Subtitle != "" {
		p.paragraph(r.Subtitle, 10, "0.33 0.39 0.48", 7)
	}
	meta := reportCounts(r)
	if r.Scope != "" {
		meta += " | " + r.Scope
	}
	p.paragraph(meta, 9, "0.36 0.42 0.51", 4)
	if r.Generated != "" {
		p.paragraph("Exported "+r.Generated, 8, "0.36 0.42 0.51", 8)
	}
	for _, t := range r.Tables {
		bands := columnBands(len(t.Columns), 7)
		for bi, band := range bands {
			if bi > 0 {
				p.newPage()
			}
			p.table(t, band, bi, len(bands))
		}
	}
	if p.missing {
		p.paragraph("Characters outside the report font are shown as [U+code]. Their original Unicode text is retained for copying and extraction. Word and HTML use the reader's available fonts.", 8, "0.36 0.42 0.51", 3)
	}
	if p.err != nil {
		return nil, p.err
	}
	return p.document(r), nil
}

func (p *pdfPainter) stream() *strings.Builder { return p.pages[len(p.pages)-1] }

func (p *pdfPainter) newPage() {
	p.pages = append(p.pages, &strings.Builder{})
	p.rect(36, 27, p.width-72, 3, "0.15 0.36 0.64")
	p.y = 43
	if len(p.pages) > 1 {
		p.text("Network Toolkit results", 36, 43, 9, "0.36 0.42 0.51")
		p.y = 59
	}
	p.text(fmt.Sprintf("Network Toolkit | Page %d", len(p.pages)), 36, p.height-25, 8, "0.46 0.52 0.60")
}

func (p *pdfPainter) rect(x, top, width, height float64, colour string) {
	fmt.Fprintf(p.stream(), "q %s rg %.3f %.3f %.3f %.3f re f Q\n", colour, x, p.height-top-height, width, height)
}

func pdfUnicode(s string) string {
	units := utf16.Encode([]rune(s))
	data := make([]byte, 2+len(units)*2)
	data[0], data[1] = 0xfe, 0xff
	for i, unit := range units {
		binary.BigEndian.PutUint16(data[2+i*2:], unit)
	}
	return strings.ToUpper(hex.EncodeToString(data))
}

func (p *pdfPainter) visibleRune(r rune) string {
	if r == '\t' {
		return "    "
	}
	if r >= 32 && p.font.glyph(r) != 0 {
		return string(r)
	}
	p.missing = true
	return fmt.Sprintf("[U+%04X]", r)
}

func (p *pdfPainter) visible(s string) string {
	var b strings.Builder
	for _, r := range s {
		b.WriteString(p.visibleRune(r))
	}
	return b.String()
}

func (p *pdfPainter) text(s string, x, baseline, size float64, colour string) {
	visible := p.visible(s)
	var encoded strings.Builder
	for _, r := range visible {
		cid, ok := p.cids[r]
		if !ok {
			if len(p.runes) >= 65534 {
				p.err = errors.New("This PDF has too many distinct characters. Export to Word or HTML instead.")
				return
			}
			p.runes = append(p.runes, r)
			cid = uint16(len(p.runes))
			p.cids[r] = cid
		}
		fmt.Fprintf(&encoded, "%04X", cid)
	}
	if s != visible {
		// ActualText retains the selected value even when the bundled font
		// has no glyph for it or a tab is expanded for page layout.
		fmt.Fprintf(p.stream(), "/Span << /ActualText <%s> >> BDC\n", pdfUnicode(s))
	}
	fmt.Fprintf(p.stream(), "BT /F1 %.3f Tf %s rg 1 0 0 1 %.3f %.3f Tm <%s> Tj ET\n", size, colour, x, p.height-baseline, encoded.String())
	if s != visible {
		p.stream().WriteString("EMC\n")
	}
}

// wrap keeps every rune, including whitespace, while ensuring even a long
// unbroken address or field fits within its cell. It never slices UTF-8 bytes.
func (p *pdfPainter) wrap(value string, width, size float64) []string {
	value = strings.ReplaceAll(strings.ReplaceAll(value, "\r\n", "\n"), "\r", "\n")
	var lines []string
	for _, paragraph := range strings.Split(value, "\n") {
		chars := []rune(paragraph)
		if len(chars) == 0 {
			lines = append(lines, "")
			continue
		}
		for len(chars) > 0 {
			used, lastSpace, n := 0.0, -1, 0
			for n < len(chars) {
				w := 0.0
				for _, v := range p.visibleRune(chars[n]) {
					w += p.font.width(v, size)
				}
				if used+w > width && n > 0 {
					break
				}
				used += w
				n++
				if chars[n-1] == ' ' || chars[n-1] == '\t' {
					lastSpace = n
				}
			}
			if n < len(chars) && lastSpace > 0 {
				n = lastSpace
			}
			lines = append(lines, string(chars[:n]))
			chars = chars[n:]
		}
	}
	return lines
}

func (p *pdfPainter) paragraph(s string, size float64, colour string, after float64) {
	for _, line := range p.wrap(s, p.width-72, size) {
		if p.y+size*1.4 > p.height-45 {
			p.newPage()
		}
		p.text(line, 36, p.y+size, size, colour)
		p.y += size * 1.4
	}
	p.y += after
}

func (p *pdfPainter) table(t Table, band []int, bandIndex, bandCount int) {
	widths := columnWeights(t, band)
	for i := range widths {
		widths[i] *= p.width - 72
	}
	head := make([][]string, len(band))
	headLines := 1
	for i, ci := range band {
		head[i] = p.wrap(t.Columns[ci].Label, widths[i]-12, 9)
		headLines = max(headLines, len(head[i]))
	}
	// If an unusually long heading needs more than a page, put the table
	// into a vertical field/value layout so nothing is silently cut off.
	if float64(headLines)*13.5+55 > p.height-120 {
		p.verticalTable(t, band, bandIndex, bandCount)
		return
	}
	headHeight := float64(headLines)*13.5 + 12
	heading := func(continued bool) {
		p.y += 9
		title := bandTitle(t, bandIndex, bandCount)
		if continued {
			title += " (continued)"
		}
		p.paragraph(title, 12, "0.14 0.30 0.48", 6)
		if bandCount > 1 && !continued {
			p.paragraph("The first selected column repeats for reference.", 8, "0.36 0.42 0.51", 5)
		}
		if p.y+headHeight+25 > p.height-45 {
			p.newPage()
		}
		p.rect(36, p.y, p.width-72, headHeight, "0.14 0.33 0.55")
		x := 36.0
		for i, lines := range head {
			for li, line := range lines {
				p.text(line, x+6, p.y+15+float64(li)*13.5, 9, "1 1 1")
			}
			x += widths[i]
		}
		p.y += headHeight
	}
	if p.y+headHeight+65 > p.height-45 {
		p.newPage()
	}
	heading(false)
	for ri, row := range t.Rows {
		lines := make([][]string, len(band))
		n := 1
		for i, ci := range band {
			lines[i] = p.wrap(row.Values[ci], widths[i]-12, 8.5)
			n = max(n, len(lines[i]))
		}
		colour := "1 1 1"
		if ri%2 == 1 {
			colour = "0.965 0.975 0.989"
		}
		edge := "0.59 0.67 0.76"
		switch severity(row.Severity) {
		case "good":
			edge = "0.24 0.57 0.47"
		case "bad":
			edge = "0.77 0.40 0.43"
		case "warn":
			edge = "0.70 0.54 0.23"
		}
		for start := 0; start < n; {
			available := int(math.Floor((p.height - 45 - p.y - 12) / 12))
			fresh := int(math.Floor((p.height - 45 - 100 - headHeight - 12) / 12))
			if available < 1 || (start == 0 && n > available && n <= fresh) {
				p.newPage()
				heading(true)
				available = int(math.Floor((p.height - 45 - p.y - 12) / 12))
			}
			if available < 1 {
				p.err = errors.New("This PDF table heading leaves no room for its rows. Export to Word or HTML instead.")
				return
			}
			end := min(n, start+available)
			height := float64(end-start)*12 + 12
			p.rect(36, p.y, p.width-72, height, colour)
			p.rect(36, p.y, 2, height, edge)
			p.rect(36, p.y+height-0.5, p.width-72, 0.5, "0.87 0.90 0.94")
			x := 36.0
			for i, cell := range lines {
				for li := start; li < end && li < len(cell); li++ {
					p.text(cell[li], x+6, p.y+14.5+float64(li-start)*12, 8.5, "0.14 0.20 0.28")
				}
				x += widths[i]
			}
			p.y += height
			start = end
			if start < n {
				p.newPage()
				heading(true)
			}
		}
	}
	if len(t.Rows) == 0 {
		p.y += 6
		p.paragraph("No results matched this selection.", 9, "0.36 0.42 0.51", 5)
	}
	p.y += 12
}

func (p *pdfPainter) verticalTable(t Table, band []int, bandIndex, bandCount int) {
	p.paragraph(bandTitle(t, bandIndex, bandCount), 12, "0.14 0.30 0.48", 6)
	for ri, row := range t.Rows {
		p.paragraph(fmt.Sprintf("Result %d", ri+1), 10, "0.14 0.30 0.48", 4)
		for _, ci := range band {
			p.paragraph(t.Columns[ci].Label, 9, "0.36 0.42 0.51", 2)
			p.paragraph(row.Values[ci], 9, "0.14 0.20 0.28", 5)
		}
	}
}

type pdfObjects struct{ data [][]byte }

func (o *pdfObjects) add(data string) int {
	o.data = append(o.data, []byte(data))
	return len(o.data)
}

func (o *pdfObjects) stream(data []byte, extra string) int {
	var compressed bytes.Buffer
	z := zlib.NewWriter(&compressed)
	_, _ = z.Write(data)
	_ = z.Close()
	var b bytes.Buffer
	fmt.Fprintf(&b, "<< /Length %d /Filter /FlateDecode %s >>\nstream\n", compressed.Len(), extra)
	b.Write(compressed.Bytes())
	b.WriteString("\nendstream")
	o.data = append(o.data, b.Bytes())
	return len(o.data)
}

func (p *pdfPainter) document(r Report) []byte {
	var o pdfObjects
	catalog := o.add("")
	pages := o.add("")
	fontFile := o.stream(pdfFontData, fmt.Sprintf("/Length1 %d", len(pdfFontData)))
	f := p.font
	descriptor := o.add(fmt.Sprintf("<< /Type /FontDescriptor /FontName /DejaVuSans /Flags 32 /FontBBox [%d %d %d %d] /ItalicAngle 0 /Ascent %d /Descent %d /CapHeight %d /StemV 80 /FontFile2 %d 0 R >>", f.scaled(f.box[0]), f.scaled(f.box[1]), f.scaled(f.box[2]), f.scaled(f.box[3]), f.scaled(f.ascent), f.scaled(f.descent), f.scaled(f.ascent), fontFile))
	glyphs := make([]byte, (len(p.runes)+1)*2)
	var widths strings.Builder
	widths.WriteString("[1 [")
	for i, ru := range p.runes {
		gid := f.glyph(ru)
		binary.BigEndian.PutUint16(glyphs[(i+1)*2:], gid)
		fmt.Fprintf(&widths, "%d ", f.scaled(int(f.advances[gid])))
	}
	widths.WriteString("]]")
	glyphMap := o.stream(glyphs, "")
	toUnicode := o.stream(p.unicodeMap(), "")
	cidFont := o.add(fmt.Sprintf("<< /Type /Font /Subtype /CIDFontType2 /BaseFont /DejaVuSans /CIDSystemInfo << /Registry (Adobe) /Ordering (Identity) /Supplement 0 >> /FontDescriptor %d 0 R /CIDToGIDMap %d 0 R /DW 1000 /W %s >>", descriptor, glyphMap, widths.String()))
	font := o.add(fmt.Sprintf("<< /Type /Font /Subtype /Type0 /BaseFont /DejaVuSans /Encoding /Identity-H /DescendantFonts [%d 0 R] /ToUnicode %d 0 R >>", cidFont, toUnicode))
	var kids strings.Builder
	for _, page := range p.pages {
		content := o.stream([]byte(page.String()), "")
		id := o.add(fmt.Sprintf("<< /Type /Page /Parent %d 0 R /MediaBox [0 0 %.0f %.0f] /Resources << /Font << /F1 %d 0 R >> >> /Contents %d 0 R >>", pages, p.width, p.height, font, content))
		fmt.Fprintf(&kids, "%d 0 R ", id)
	}
	o.data[catalog-1] = []byte(fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R /PageLayout /OneColumn >>", pages))
	o.data[pages-1] = []byte(fmt.Sprintf("<< /Type /Pages /Count %d /Kids [%s] >>", len(p.pages), kids.String()))
	info := o.add(fmt.Sprintf("<< /Title <%s> /Creator (Network Toolkit) /Producer (Network Toolkit results exporter) /Subject <%s> /FontLicense <%s> >>", pdfUnicode(r.Title), pdfUnicode(r.Scope), pdfUnicode(pdfFontLicense)))
	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n%\xe2\xe3\xcf\xd3\n")
	offsets := make([]int, len(o.data)+1)
	for i, data := range o.data {
		offsets[i+1] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n", i+1)
		b.Write(data)
		b.WriteString("\nendobj\n")
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(offsets))
	for _, off := range offsets[1:] {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root %d 0 R /Info %d 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets), catalog, info, xref)
	return b.Bytes()
}

func (p *pdfPainter) unicodeMap() []byte {
	var b strings.Builder
	b.WriteString("/CIDInit /ProcSet findresource begin\n12 dict begin\nbegincmap\n/CIDSystemInfo << /Registry (Adobe) /Ordering (UCS) /Supplement 0 >> def\n/CMapName /Adobe-Identity-UCS def\n/CMapType 2 def\n1 begincodespacerange\n<0000> <FFFF>\nendcodespacerange\n")
	for start := 0; start < len(p.runes); start += 100 {
		end := min(start+100, len(p.runes))
		fmt.Fprintf(&b, "%d beginbfchar\n", end-start)
		for i := start; i < end; i++ {
			// ToUnicode values are UTF-16BE without the BOM used by PDF
			// metadata strings; supplementary characters use surrogate pairs.
			fmt.Fprintf(&b, "<%04X> <%s>\n", i+1, pdfUnicode(string(p.runes[i]))[4:])
		}
		b.WriteString("endbfchar\n")
	}
	b.WriteString("endcmap\nCMapName currentdict /CMap defineresource pop\nend\nend\n")
	return []byte(b.String())
}
