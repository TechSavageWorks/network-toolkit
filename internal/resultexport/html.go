package resultexport

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"html"
	"strings"
)

func htmlReport(r Report) []byte {
	var b strings.Builder
	e := html.EscapeString
	hash := sha256.Sum256([]byte(reportScript))
	b.WriteString("<!doctype html>\n<html lang=\"en\"><head><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width,initial-scale=1\">")
	fmt.Fprintf(&b, "<meta http-equiv=\"Content-Security-Policy\" content=\"default-src 'none'; style-src 'unsafe-inline'; script-src 'sha256-%s'; base-uri 'none'; form-action 'none'\"><title>%s</title><style>%s</style></head><body>", base64.StdEncoding.EncodeToString(hash[:]), e(r.Title), reportCSS)
	b.WriteString("<main><header class=\"hero\"><div class=\"eyebrow\">NETWORK TOOLKIT</div>")
	fmt.Fprintf(&b, "<h1>%s</h1>", e(r.Title))
	if r.Subtitle != "" {
		fmt.Fprintf(&b, "<p class=\"subtitle\">%s</p>", e(r.Subtitle))
	}
	fmt.Fprintf(&b, "<div class=\"meta\"><span><b>%d</b> %s</span><span><b>%d</b> %s</span>", rowCount(r), plural(rowCount(r), "result"), len(r.Tables), plural(len(r.Tables), "result set"))
	if r.Scope != "" {
		fmt.Fprintf(&b, "<span>%s</span>", e(r.Scope))
	}
	if r.Generated != "" {
		fmt.Fprintf(&b, "<span>Exported %s</span>", e(r.Generated))
	}
	b.WriteString("</div><div class=\"report-actions interactive\"><button id=\"print-report\" type=\"button\">Print report</button><span>Search, sort, and choose columns. Works offline.</span></div></header>")
	for i, t := range r.Tables {
		fmt.Fprintf(&b, "<section class=\"report-section\" aria-labelledby=\"title-%d\"><div class=\"section-heading\"><h2 id=\"title-%d\">%s</h2><p class=\"count\" aria-live=\"polite\">%d results</p></div>", i, i, e(tableTitle(t)), len(t.Rows))
		fmt.Fprintf(&b, "<div class=\"toolbar interactive\"><label class=\"search\" for=\"search-%d\"><span>Search results</span><input id=\"search-%d\" type=\"search\" placeholder=\"Search this result set\" autocomplete=\"off\"></label><details class=\"columns\"><summary>Columns</summary><fieldset><legend>Visible columns</legend>", i, i)
		for j, c := range t.Columns {
			fmt.Fprintf(&b, "<label><input type=\"checkbox\" data-column=\"%d\" checked> %s</label>", j, e(c.Label))
		}
		b.WriteString("</fieldset></details><button type=\"button\" class=\"reset\">Reset view</button></div><div class=\"table-wrap\"><table><thead><tr>")
		for j, c := range t.Columns {
			kind := "text"
			switch c.Type {
			case "number", "port":
				kind = "number"
			case "date":
				kind = "date"
			}
			fmt.Fprintf(&b, "<th scope=\"col\" aria-sort=\"none\" data-kind=\"%s\"><button type=\"button\" data-sort=\"%d\" title=\"Sort by %s\">%s<span class=\"sort-mark\" aria-hidden=\"true\"></span></button></th>", kind, j, e(c.Label), e(c.Label))
		}
		b.WriteString("</tr></thead><tbody>")
		for _, row := range t.Rows {
			fmt.Fprintf(&b, "<tr class=\"severity-%s\">", severity(row.Severity))
			for _, value := range row.Values {
				fmt.Fprintf(&b, "<td>%s</td>", e(value))
			}
			b.WriteString("</tr>")
		}
		b.WriteString("</tbody></table></div><p class=\"empty\"")
		if len(t.Rows) > 0 {
			b.WriteString(" hidden")
		}
		b.WriteString(">No results match the current search.</p></section>")
	}
	b.WriteString("<footer>Network Toolkit <span aria-hidden=\"true\">&#183;</span> This report contains only the results and columns selected at export.</footer></main><script>")
	b.WriteString(reportScript)
	b.WriteString("</script></body></html>\n")
	return []byte(b.String())
}

const reportCSS = `:root{color-scheme:light;font:14px/1.5 Calibri,"Segoe UI",Arial,sans-serif;color:#233047;background:#f2f5fa}*{box-sizing:border-box}body{margin:0;padding:28px}main{max-width:1600px;margin:auto}.hero,.report-section{background:#fff;border:1px solid #dce4ee;border-radius:14px;box-shadow:0 4px 18px #19355408}.hero{padding:28px 30px;border-top:5px solid #2563ad;margin-bottom:24px}.eyebrow{font-size:11px;letter-spacing:1.8px;font-weight:700;color:#2563ad}h1{font-size:29px;line-height:1.2;margin:10px 0 12px;overflow-wrap:anywhere}h2{font-size:18px;margin:0;overflow-wrap:anywhere}.subtitle{margin:0 0 17px;color:#55637a;white-space:pre-wrap;overflow-wrap:anywhere}.meta{display:flex;gap:8px;flex-wrap:wrap}.meta span{padding:5px 10px;background:#f1f5fb;border-radius:6px;font-size:12px;overflow-wrap:anywhere}.meta b{color:#1e4e8c}.report-actions{display:flex;align-items:center;gap:14px;margin-top:22px}.report-actions span{color:#657287;font-size:12px}button,input,summary{font:inherit}button,summary{border:1px solid #cad5e3;border-radius:7px;background:#fff;color:#213c60;cursor:pointer;padding:7px 12px}button:hover,summary:hover{background:#edf4fd}button:focus-visible,input:focus-visible,summary:focus-visible{outline:3px solid #80b1ed;outline-offset:2px}#print-report{background:#2563ad;color:#fff;border-color:#2563ad}.report-section{margin:0 0 22px;overflow:hidden}.section-heading{display:flex;gap:16px;justify-content:space-between;align-items:center;padding:18px 22px 10px}.count{color:#657287;font-size:12px;white-space:nowrap;margin:0}.toolbar{display:flex;gap:10px;align-items:end;padding:10px 22px 18px;flex-wrap:wrap}.search{flex:1;min-width:220px;max-width:600px}.search span{display:block;font-size:11px;color:#657287;margin-bottom:4px}.search input{width:100%;border:1px solid #cad5e3;border-radius:7px;padding:8px 10px;background:#fafcff;color:#233047}.columns{position:relative}.columns summary{list-style:none}.columns summary::-webkit-details-marker{display:none}.columns[open] summary{background:#e7f0fb}.columns fieldset{z-index:5;position:absolute;right:0;top:100%;min-width:230px;max-width:min(420px,80vw);max-height:330px;overflow:auto;margin:6px 0 0;padding:12px;background:#fff;border:1px solid #cad5e3;border-radius:9px;box-shadow:0 8px 30px #152b4520}.columns legend{font-weight:600;font-size:12px}.columns label{display:flex;align-items:start;gap:7px;padding:6px;overflow-wrap:anywhere}.columns input{accent-color:#2563ad}.table-wrap{overflow:auto}table{border-collapse:separate;border-spacing:0;width:100%;font-size:12px}th{position:sticky;top:0;background:#edf3fa;color:#325070;text-align:left;white-space:nowrap;border-top:1px solid #e1e8f1;border-bottom:1px solid #d8e2ee;z-index:1}th button{color:inherit;font-weight:700;border:0;background:transparent;border-radius:0;padding:12px 16px;width:100%;text-align:left}.sort-mark::after{content:"\2195";padding-left:10px;color:#8494aa}th[aria-sort=ascending] .sort-mark::after{content:"\2191";color:#2563ad}th[aria-sort=descending] .sort-mark::after{content:"\2193";color:#2563ad}td{padding:11px 16px;border-bottom:1px solid #e8edf4;min-width:92px;max-width:480px;vertical-align:top;white-space:pre-wrap;overflow-wrap:anywhere}tbody tr:nth-child(even){background:#fafcff}tbody tr:hover{background:#edf4fd}tr.severity-good td:first-child{border-left:3px solid #3d9179}tr.severity-bad td:first-child{border-left:3px solid #c5676d}tr.severity-warn td:first-child{border-left:3px solid #b38a3a}tr.severity-info td:first-child{border-left:3px solid #96aac3}.empty{padding:25px;color:#657287;text-align:center}footer{color:#7b8799;text-align:center;font-size:11px;margin:26px 0 8px}[hidden]{display:none!important}@media(max-width:700px){body{padding:12px}.hero{padding:22px 20px}h1{font-size:24px}.section-heading,.toolbar{padding-left:16px;padding-right:16px}.report-actions{align-items:start;flex-direction:column}}@media print{@page{size:landscape;margin:12mm}body{padding:0;background:#fff;font-size:10pt}.hero,.report-section{box-shadow:none;border-radius:0;overflow:visible}.hero{padding:12px 0;margin-bottom:16px;border:0;border-bottom:2px solid #2563ad}.interactive{display:none!important}.section-heading{padding:10px 0}.table-wrap{overflow:visible}table{font-size:8pt;table-layout:fixed;width:100%}th{position:static;white-space:normal}th button{padding:6px;cursor:auto}.sort-mark{display:none}td{min-width:0;max-width:none;padding:6px;word-break:break-word}thead{display:table-header-group}tr{break-inside:avoid}h2{break-after:avoid}footer{font-size:8pt}.report-section{border:0;margin-bottom:18px}}`

// Report values are never interpolated into JavaScript. All behavior operates
// on the escaped, selected table cells already present in the document.
const reportScript = `'use strict';
document.getElementById('print-report').addEventListener('click', () => window.print());
const collator = new Intl.Collator(undefined, {numeric: true, sensitivity: 'base'});
const numberUnits = {'': 1, '%': 1, ns: 1e-9, us: 1e-6, 'µs': 1e-6, 'μs': 1e-6, ms: 1e-3, s: 1, sec: 1, min: 60, h: 3600, hr: 3600, d: 86400, Hz: 1, kHz: 1e3, MHz: 1e6, GHz: 1e9, dB: 1, dBm: 1};
function numericValue(value) {
  // Parse the whole displayed value, never an expression or a numeric prefix
  // followed by arbitrary text. Unit scales also preserve Mbps/Gbps order.
  const match = /^([+-]?(?:(?:\d{1,3}(?:,\d{3})+|\d+)(?:\.\d*)?|\.\d+)(?:[eE][+-]?\d+)?)\s*(\S*)$/.exec(value);
  if (!match) return NaN;
  const number = Number(match[1].replace(/,/g, '')), unit = match[2];
  if (Object.hasOwn(numberUnits, unit)) return number * numberUnits[unit];
  // Data sizes and rates use decimal prefixes or their explicit binary form.
  // Convert bytes to bits so 125 MB/s and 1 Gbps compare equally.
  const dataUnit = /^([kKMGTPE]?)(i?)([bB])(?:ps|\/s)?$/.exec(unit);
  if (!dataUnit) return NaN;
  const power = dataUnit[1] ? 'KMGTPE'.indexOf(dataUnit[1].toUpperCase()) + 1 : 0;
  return number * Math.pow(dataUnit[2] ? 1024 : 1000, power) * (dataUnit[3] === 'B' ? 8 : 1);
}
document.querySelectorAll('.report-section').forEach(section => {
  const table = section.querySelector('table');
  const body = table.tBodies[0];
  const rows = Array.from(body.rows);
  const headers = Array.from(table.tHead.rows[0].cells);
  const search = section.querySelector('input[type=search]');
  const checks = Array.from(section.querySelectorAll('input[data-column]'));
  const count = section.querySelector('.count');
  const empty = section.querySelector('.empty');
  const original = new Map(rows.map((row, i) => [row, i]));
  let sortColumn = -1, direction = 1;
  function filter() {
    const q = search.value.trim().toLocaleLowerCase();
    let matches = 0;
    rows.forEach(row => {
      row.hidden = q !== '' && !Array.from(row.cells).some(cell => !cell.hidden && cell.textContent.toLocaleLowerCase().includes(q));
      if (!row.hidden) matches++;
    });
    count.textContent = matches + ' of ' + rows.length + ' results';
    empty.hidden = matches !== 0;
  }
  function compare(a, b, column) {
    const av = a.cells[column].textContent.trim(), bv = b.cells[column].textContent.trim();
    if (!av || !bv) return av === bv ? 0 : av ? -1 : 1;
    let delta = 0;
    const kind = headers[column].dataset.kind;
    if (kind === 'number') {
      const an = numericValue(av), bn = numericValue(bv);
      if (Number.isFinite(an) && Number.isFinite(bn)) delta = an - bn;
      else delta = collator.compare(av, bv);
    } else if (kind === 'date') {
      const an = Date.parse(av), bn = Date.parse(bv);
      delta = Number.isFinite(an) && Number.isFinite(bn) ? an - bn : collator.compare(av, bv);
    } else delta = collator.compare(av, bv);
    return delta * direction;
  }
  search.addEventListener('input', filter);
  headers.forEach((header, column) => header.querySelector('button').addEventListener('click', () => {
    direction = sortColumn === column ? -direction : 1;
    sortColumn = column;
    headers.forEach(h => h.setAttribute('aria-sort', 'none'));
    header.setAttribute('aria-sort', direction === 1 ? 'ascending' : 'descending');
    const ordered = rows.slice().sort((a, b) => compare(a, b, column) || original.get(a) - original.get(b));
    const fragment = document.createDocumentFragment();
    ordered.forEach(row => fragment.appendChild(row));
    body.appendChild(fragment);
  }));
  checks.forEach(check => check.addEventListener('change', () => {
    if (!checks.some(c => c.checked)) check.checked = true;
    const column = Number(check.dataset.column);
    headers[column].hidden = !check.checked;
    rows.forEach(row => { row.cells[column].hidden = !check.checked; });
    filter();
  }));
  section.querySelector('.reset').addEventListener('click', () => {
    search.value = ''; sortColumn = -1; direction = 1;
    checks.forEach(c => { c.checked = true; });
    headers.forEach(h => { h.hidden = false; h.setAttribute('aria-sort', 'none'); });
    rows.forEach(row => { Array.from(row.cells).forEach(cell => { cell.hidden = false; }); body.appendChild(row); });
    filter();
  });
  filter();
});`
