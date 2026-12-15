package resultexport

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"
)

func xmlText(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func wordReport(r Report) ([]byte, error) {
	landscape := false
	for _, t := range r.Tables {
		if len(t.Columns) > 4 {
			landscape = true
		}
	}
	pageW, pageH := 12240, 15840 // US Letter; half-inch margins.
	if landscape {
		pageW, pageH = pageH, pageW
	}
	width := pageW - 1440
	var doc strings.Builder
	doc.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><w:body>`)
	doc.WriteString(wordParagraph("NETWORK TOOLKIT", "Eyebrow"))
	doc.WriteString(wordParagraph(r.Title, "Title"))
	if r.Subtitle != "" {
		doc.WriteString(wordParagraph(r.Subtitle, "Subtitle"))
	}
	meta := reportCounts(r)
	if r.Scope != "" {
		meta += " | " + r.Scope
	}
	if r.Generated != "" {
		meta += "\nExported " + r.Generated
	}
	doc.WriteString(wordParagraph(meta, "Metadata"))
	for _, t := range r.Tables {
		bands := columnBands(len(t.Columns), 7)
		for bi, band := range bands {
			if bi > 0 {
				doc.WriteString(`<w:p><w:r><w:br w:type="page"/></w:r></w:p>`)
			}
			doc.WriteString(wordParagraph(bandTitle(t, bi, len(bands)), "Heading1"))
			if len(bands) > 1 {
				doc.WriteString(wordParagraph("The first selected column is repeated in each column group to identify the same rows.", "Metadata"))
			}
			weights := columnWeights(t, band)
			widths := make([]int, len(band))
			used := 0
			for i, v := range weights {
				widths[i] = int(v * float64(width))
				used += widths[i]
			}
			widths[len(widths)-1] += width - used
			doc.WriteString(`<w:tbl><w:tblPr><w:tblStyle w:val="Results"/><w:tblW w:w="5000" w:type="pct"/><w:tblLayout w:type="fixed"/><w:tblCellMar><w:top w:w="100" w:type="dxa"/><w:left w:w="110" w:type="dxa"/><w:bottom w:w="100" w:type="dxa"/><w:right w:w="110" w:type="dxa"/></w:tblCellMar></w:tblPr><w:tblGrid>`)
			for _, v := range widths {
				fmt.Fprintf(&doc, `<w:gridCol w:w="%d"/>`, v)
			}
			doc.WriteString(`</w:tblGrid><w:tr><w:trPr><w:tblHeader/></w:trPr>`)
			for i, ci := range band {
				doc.WriteString(wordCell(t.Columns[ci].Label, widths[i], "245891", true))
			}
			doc.WriteString(`</w:tr>`)
			for ri, row := range t.Rows {
				fill := "FFFFFF"
				if ri%2 == 1 {
					fill = "F5F8FC"
				}
				switch severity(row.Severity) {
				case "good":
					fill = "F0F8F4"
				case "bad":
					fill = "FCF2F2"
				case "warn":
					fill = "FCF8ED"
				}
				doc.WriteString(`<w:tr>`)
				for i, ci := range band {
					doc.WriteString(wordCell(row.Values[ci], widths[i], fill, false))
				}
				doc.WriteString(`</w:tr>`)
			}
			doc.WriteString(`</w:tbl>`)
			if len(t.Rows) == 0 {
				doc.WriteString(wordParagraph("No results matched this selection.", "Metadata"))
			}
		}
	}
	fmt.Fprintf(&doc, `<w:sectPr><w:footerReference w:type="default" r:id="rFooter"/><w:pgSz w:w="%d" w:h="%d"`, pageW, pageH)
	if landscape {
		doc.WriteString(` w:orient="landscape"`)
	}
	doc.WriteString(`/><w:pgMar w:top="720" w:right="720" w:bottom="720" w:left="720" w:header="360" w:footer="360"/></w:sectPr></w:body></w:document>`)
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	parts := []struct{ name, content string }{
		{"[Content_Types].xml", wordContentTypes},
		{"_rels/.rels", wordRelationships},
		{"word/document.xml", doc.String()},
		{"word/styles.xml", wordStyles},
		{"word/_rels/document.xml.rels", wordDocRelationships},
		{"word/footer1.xml", wordFooter},
		{"docProps/core.xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties" xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>` + xmlText(r.Title) + `</dc:title><dc:creator>Network Toolkit</dc:creator><dc:description>` + xmlText(r.Scope) + `</dc:description></cp:coreProperties>`},
		{"docProps/app.xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Properties xmlns="http://schemas.openxmlformats.org/officeDocument/2006/extended-properties"><Application>Network Toolkit</Application></Properties>`},
	}
	for _, part := range parts {
		h := &zip.FileHeader{Name: part.name, Method: zip.Deflate}
		// There is no filesystem path or host timestamp in the document.
		h.SetModTime(time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC))
		f, err := w.CreateHeader(h)
		if err != nil {
			return nil, err
		}
		if _, err = f.Write([]byte(part.content)); err != nil {
			return nil, err
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func wordRuns(s string, properties string) string {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	var b strings.Builder
	b.WriteString("<w:r>")
	if properties != "" {
		b.WriteString("<w:rPr>" + properties + "</w:rPr>")
	}
	for i, line := range strings.Split(s, "\n") {
		if i > 0 {
			b.WriteString("<w:br/>")
		}
		for j, chunk := range strings.Split(line, "\t") {
			if j > 0 {
				b.WriteString("<w:tab/>")
			}
			b.WriteString(`<w:t xml:space="preserve">` + xmlText(chunk) + `</w:t>`)
		}
	}
	b.WriteString("</w:r>")
	return b.String()
}

func wordParagraph(s, style string) string {
	return `<w:p><w:pPr><w:pStyle w:val="` + style + `"/></w:pPr>` + wordRuns(s, "") + `</w:p>`
}

func wordCell(value string, width int, fill string, heading bool) string {
	properties := `<w:color w:val="243449"/>`
	if heading {
		properties = `<w:b/><w:color w:val="FFFFFF"/>`
	}
	return fmt.Sprintf(`<w:tc><w:tcPr><w:tcW w:w="%d" w:type="dxa"/><w:shd w:val="clear" w:fill="%s"/><w:vAlign w:val="top"/></w:tcPr><w:p><w:pPr><w:spacing w:after="0" w:line="240" w:lineRule="auto"/><w:wordWrap/></w:pPr>%s</w:p></w:tc>`, width, fill, wordRuns(value, properties))
}

// Content influences widths without letting one very long field crush the
// other columns. The same weights serve the Word and PDF page layouts.
func columnWeights(t Table, band []int) []float64 {
	out := make([]float64, len(band))
	total := 0.0
	for i, ci := range band {
		length := math.Max(12, float64(utf8.RuneCountInString(t.Columns[ci].Label)))
		for _, row := range t.Rows {
			for _, line := range strings.Split(row.Values[ci], "\n") {
				length = math.Max(length, math.Min(44, float64(utf8.RuneCountInString(line))))
			}
		}
		out[i] = math.Sqrt(math.Min(length, 44))
		total += out[i]
	}
	for i := range out {
		out[i] /= total
	}
	return out
}

const wordContentTypes = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/><Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/><Override PartName="/word/footer1.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.footer+xml"/><Override PartName="/docProps/core.xml" ContentType="application/vnd.openxmlformats-package.core-properties+xml"/><Override PartName="/docProps/app.xml" ContentType="application/vnd.openxmlformats-officedocument.extended-properties+xml"/></Types>`

const wordRelationships = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rDocument" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/><Relationship Id="rCore" Type="http://schemas.openxmlformats.org/package/2006/relationships/metadata/core-properties" Target="docProps/core.xml"/><Relationship Id="rApp" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/extended-properties" Target="docProps/app.xml"/></Relationships>`

const wordDocRelationships = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rStyles" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/><Relationship Id="rFooter" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/footer" Target="footer1.xml"/></Relationships>`

const wordFooter = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:ftr xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:p><w:pPr><w:jc w:val="center"/></w:pPr><w:r><w:rPr><w:color w:val="75849A"/><w:sz w:val="16"/></w:rPr><w:t xml:space="preserve">Network Toolkit | Page </w:t></w:r><w:fldSimple w:instr="PAGE"/></w:p></w:ftr>`

const wordStyles = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:docDefaults><w:rPrDefault><w:rPr><w:rFonts w:ascii="Calibri" w:hAnsi="Calibri" w:eastAsia="Calibri" w:cs="Calibri"/><w:sz w:val="20"/><w:szCs w:val="20"/><w:color w:val="243449"/></w:rPr></w:rPrDefault><w:pPrDefault><w:pPr><w:spacing w:after="120"/></w:pPr></w:pPrDefault></w:docDefaults><w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/></w:style><w:style w:type="paragraph" w:styleId="Title"><w:name w:val="Title"/><w:basedOn w:val="Normal"/><w:pPr><w:keepNext/><w:spacing w:after="160"/></w:pPr><w:rPr><w:b/><w:sz w:val="44"/><w:color w:val="1E487B"/></w:rPr></w:style><w:style w:type="paragraph" w:styleId="Eyebrow"><w:name w:val="Eyebrow"/><w:basedOn w:val="Normal"/><w:pPr><w:keepNext/></w:pPr><w:rPr><w:b/><w:sz w:val="18"/><w:color w:val="2563AD"/></w:rPr></w:style><w:style w:type="paragraph" w:styleId="Subtitle"><w:name w:val="Subtitle"/><w:basedOn w:val="Normal"/><w:rPr><w:sz w:val="22"/><w:color w:val="55637A"/></w:rPr></w:style><w:style w:type="paragraph" w:styleId="Metadata"><w:name w:val="Metadata"/><w:basedOn w:val="Normal"/><w:rPr><w:sz w:val="18"/><w:color w:val="657287"/></w:rPr></w:style><w:style w:type="paragraph" w:styleId="Heading1"><w:name w:val="Heading 1"/><w:basedOn w:val="Normal"/><w:pPr><w:keepNext/><w:spacing w:before="240" w:after="140"/><w:outlineLvl w:val="0"/></w:pPr><w:rPr><w:b/><w:sz w:val="28"/><w:color w:val="244C7F"/></w:rPr></w:style><w:style w:type="table" w:styleId="Results"><w:name w:val="Results"/><w:tblPr><w:tblBorders><w:top w:val="single" w:sz="4" w:color="DCE4EE"/><w:left w:val="single" w:sz="4" w:color="DCE4EE"/><w:bottom w:val="single" w:sz="4" w:color="DCE4EE"/><w:right w:val="single" w:sz="4" w:color="DCE4EE"/><w:insideH w:val="single" w:sz="4" w:color="E4EAF2"/><w:insideV w:val="single" w:sz="4" w:color="E4EAF2"/></w:tblBorders></w:tblPr></w:style></w:styles>`
