package fakeopencode

import (
	"archive/zip"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The report the scripted agent writes when asked for one: files of each kind
// the preview panel shows, in the project's output folder, and a reply with a
// diagram, math, a table of values and links to them.

// reportFiles are written into the project folder (the folder above the app's).
var reportFiles = map[string]string{
	"output/report.html": `<!doctype html><html><head><meta charset="utf-8"><title>Quarterly report</title><link rel="stylesheet" href="report.css"></head>
<body><h1>Quarterly report</h1><p id="state">Scripts did not run.</p><p id="net">Network: asking...</p><img src="chart.svg" alt="chart">
<script>document.getElementById('state').textContent = 'Scripts run.';
var net = document.getElementById('net');
fetch('https://example.com/').then(function () { net.textContent = 'Network: OPEN' }, function () { net.textContent = 'Network: blocked' });</script></body></html>`,
	"output/report.css": "body{font:14px system-ui,sans-serif;margin:24px}h1{font-size:20px}",
	"output/chart.svg":  `<svg xmlns="http://www.w3.org/2000/svg" width="240" height="120"><rect width="240" height="120" fill="#eee"/><rect x="20" y="70" width="40" height="40" fill="#555"/><rect x="80" y="50" width="40" height="60" fill="#555"/><rect x="140" y="30" width="40" height="80" fill="#555"/></svg>`,
	"output/sales.csv":  "Quarter,Region,Sales\nQ1,East,42\nQ2,East,55\nQ3,\"West, coast\",61\nQ4,West,73\n",
	"output/summary.md": "# Summary\n\nSales grew **74%** over the year: $\\frac{73-42}{42}$.\n",
	"output/flow.mmd":   "flowchart LR\n  A[Collect] --> B[Analyse] --> C[Report]\n",
}

// reportZips are workbooks and documents, as the zips of XML they are.
var reportZips = map[string]map[string]string{
	"output/sales.xlsx": {
		"xl/workbook.xml":            `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Summary" sheetId="1" r:id="rId1"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`,
		"xl/worksheets/sheet1.xml":   `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row r="1"><c r="A1" t="inlineStr"><is><t>Quarter</t></is></c><c r="B1" t="inlineStr"><is><t>Sales</t></is></c></row><row r="2"><c r="A2" t="inlineStr"><is><t>Q1</t></is></c><c r="B2"><v>42</v></c></row><row r="3"><c r="A3" t="inlineStr"><is><t>Q4</t></is></c><c r="B3"><v>73</v></c></row></sheetData></worksheet>`,
	},
	"output/memo.docx": {
		"[Content_Types].xml": `<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`,
		"_rels/.rels":         `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`,
		"word/document.xml":   `<?xml version="1.0" encoding="UTF-8"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t>Memo</w:t></w:r></w:p><w:p><w:r><w:t>Sales grew in every quarter.</w:t></w:r></w:p></w:body></w:document>`,
	},
}

// writeReport writes the report's files into the project folder; false when
// there is none to write to (no HostFolder).
func (s *Server) writeReport() bool {
	if s.HostFolder == "" {
		return false
	}
	project := filepath.Dir(s.HostFolder)
	for name, body := range reportFiles {
		file := filepath.Join(project, filepath.FromSlash(name))
		if os.MkdirAll(filepath.Dir(file), 0o755) != nil || os.WriteFile(file, []byte(body), 0o644) != nil {
			return false
		}
	}
	for name, parts := range reportZips {
		if writeZip(filepath.Join(project, filepath.FromSlash(name)), parts) != nil {
			return false
		}
	}
	if os.WriteFile(filepath.Join(project, "output", "brief.pdf"), minimalPDF("Quarterly brief"), 0o644) != nil {
		return false
	}
	// The agent goes on with the data after its reply: the panel shows the
	// new version by itself.
	time.AfterFunc(8*time.Second, func() {
		_ = os.WriteFile(filepath.Join(project, "output", "sales.csv"), []byte(reportFiles["output/sales.csv"]+"Q5,East,80\n"), 0o644)
	})
	return true
}

// minimalPDF is a one-page PDF that shows a line of text.
func minimalPDF(line string) []byte {
	stream := "BT /F1 24 Tf 72 720 Td (" + line + ") Tj ET"
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
	}
	var b strings.Builder
	b.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objects))
	for i, o := range objects {
		offsets[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, off := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)
	return []byte(b.String())
}

func writeZip(file string, parts map[string]string) error {
	f, err := os.Create(file)
	if err != nil {
		return err
	}
	z := zip.NewWriter(f)
	for name, body := range parts {
		w, err := z.Create(name)
		if err != nil {
			_ = f.Close()
			return err
		}
		if _, err := w.Write([]byte(body)); err != nil {
			_ = f.Close()
			return err
		}
	}
	if err := z.Close(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// reportReply is what the agent says once the files are written.
func reportReply(intro string) string {
	return strings.Join([]string{
		intro,
		"",
		"- [report.html](workspace:output/report.html), `output/sales.csv`, `output/sales.xlsx`, [memo.docx](workspace:output/memo.docx), `output/summary.md`, `output/flow.mmd`, `output/brief.pdf`",
		"",
		"```mermaid",
		"flowchart LR",
		"  A[Collect] --> B{Clean?}",
		"  B -- yes --> C[Analyse] --> D[Report]",
		"  B -- no --> E[Fix] --> B",
		"```",
		"",
		"$$",
		`g = \frac{73 - 42}{42} \approx 73.8\%`,
		"$$",
		"",
		"Prices stay text: $5 and $10.",
		"",
		"```csv",
		"Quarter,Sales",
		"Q1,42",
		"Q4,73",
		"```",
		"",
		"```html",
		`<h2>A page of the reply</h2><p id="t"></p><script>document.getElementById("t").textContent = "scripts run"</script>`,
		"```",
		"",
	}, "\n")
}
