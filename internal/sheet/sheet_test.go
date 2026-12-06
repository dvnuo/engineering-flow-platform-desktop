package sheet

import (
	"archive/zip"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// workbook writes a workbook of the given parts to a file in a test folder.
func workbook(t *testing.T, parts map[string]string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "book.xlsx")
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	for name, body := range parts {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return file
}

const (
	ns   = `xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"`
	rels = `<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`
)

func basic(sheet1, sheet2 string) map[string]string {
	return map[string]string{
		"_rels/.rels": rels + `<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`,
		"xl/workbook.xml": `<?xml version="1.0"?><workbook ` + ns + `><workbookPr/><sheets>` +
			`<sheet name="Summary" sheetId="1" r:id="rId1"/><sheet name="Raw" sheetId="2" state="hidden" r:id="rId2"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": rels +
			`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/>` +
			`<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="/xl/worksheets/sheet2.xml"/>` +
			`<Relationship Id="rId3" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/sharedStrings" Target="sharedStrings.xml"/>` +
			`<Relationship Id="rId4" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/></Relationships>`,
		"xl/sharedStrings.xml": `<?xml version="1.0"?><sst ` + ns + `>` +
			`<si><t>Region</t></si>` +
			`<si><r><t>Hong </t></r><r><rPr><b/></rPr><t>Kong</t></r></si>` +
			`<si><t>東京</t><rPh sb="0" eb="2"><t>トウキョウ</t></rPh></si>` +
			`<si><t xml:space="preserve"> padded </t></si></sst>`,
		"xl/styles.xml": `<?xml version="1.0"?><styleSheet ` + ns + `>` +
			`<numFmts count="3"><numFmt numFmtId="164" formatCode="yyyy/mm/dd;@"/><numFmt numFmtId="165" formatCode="[$-409]h:mm AM/PM"/>` +
			`<numFmt numFmtId="166" formatCode="&quot;Day&quot; 0"/></numFmts>` +
			`<cellStyleXfs count="1"><xf numFmtId="14"/></cellStyleXfs>` +
			`<cellXfs count="7"><xf numFmtId="0"/><xf numFmtId="14"/><xf numFmtId="164"/><xf numFmtId="165"/><xf numFmtId="22"/><xf numFmtId="10"/><xf numFmtId="166"/></cellXfs></styleSheet>`,
		"xl/worksheets/sheet1.xml": sheet1,
		"xl/worksheets/sheet2.xml": sheet2,
	}
}

func sheetXML(rows string) string {
	return `<?xml version="1.0"?><worksheet ` + ns + `><sheetData>` + rows + `</sheetData></worksheet>`
}

func TestAWorkbookIsReadAsExcelShowsIt(t *testing.T) {
	file := workbook(t, basic(sheetXML(
		`<row r="1"><c r="A1" t="s"><v>0</v></c><c r="C1" t="s"><v>1</v></c></row>`+
			`<row r="2"><c r="A2"><v>42</v></c><c r="B2"><v>2.5</v></c><c r="C2"><v>0.30000000000000004</v></c><c r="D2"><v>1234567890123</v></c></row>`+
			`<row r="3"><c r="A3" t="b"><v>1</v></c><c r="B3" t="e"><v>#DIV/0!</v></c><c r="C3" t="inlineStr"><is><t>inline</t></is></c>`+
			`<c r="D3" t="str"><f>A1&amp;"x"</f><v>Regionx</v></c></row>`+
			`<row r="5"><c r="A5" s="1"><v>45266</v></c><c r="B5" s="2"><v>45266</v></c><c r="C5" s="3"><v>0.75</v></c>`+
			`<c r="D5" s="4"><v>45266.5</v></c><c r="E5" s="5"><v>0.125</v></c><c r="F5" s="6"><v>7</v></c></row>`+
			`<row><c t="s"><v>2</v></c><c t="s"><v>3</v></c></row>`,
	), sheetXML(`<row r="1"><c r="A1"><v>1</v></c></row>`)))

	got, err := Read(file, Limits{Rows: 100, Cols: 50})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Name != "Summary" || got[1].Name != "Raw" || got[0].Hidden || !got[1].Hidden {
		t.Fatalf("sheets: %+v", got)
	}
	want := [][]string{
		{"Region", "", "Hong Kong"},
		{"42", "2.5", "0.3", "1234567890123"},
		{"TRUE", "#DIV/0!", "inline", "Regionx"},
		{},
		{"2023-12-06", "2023-12-06", "18:00:00", "2023-12-06 12:00:00", "12.5%", "7"},
		{"東京", " padded "},
	}
	if !reflect.DeepEqual(got[0].Rows, want) {
		t.Errorf("rows:\n got %q\nwant %q", got[0].Rows, want)
	}
	if got[0].More {
		t.Error("nothing was left out")
	}
}

func TestTheLimitsAreKept(t *testing.T) {
	var rows strings.Builder
	for i := 1; i <= 50; i++ {
		rows.WriteString(`<row><c><v>1</v></c><c><v>2</v></c><c><v>3</v></c></row>`)
	}
	file := workbook(t, basic(sheetXML(rows.String()), sheetXML("")))
	got, err := Read(file, Limits{Rows: 10, Cols: 2, Sheets: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || len(got[0].Rows) != 10 || len(got[0].Rows[0]) != 2 || !got[0].More {
		t.Fatalf("got %d sheets, %d rows, %d columns, more=%v", len(got), len(got[0].Rows), len(got[0].Rows[0]), got[0].More)
	}
	// The cells of all the sheets together: a sheet past them is named and not read.
	file = workbook(t, basic(sheetXML(rows.String()), sheetXML(`<row><c><v>9</v></c></row>`)))
	got, err = Read(file, Limits{Cells: 30})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || len(got[0].Rows) != 10 || !got[0].More || len(got[1].Rows) != 0 || !got[1].More {
		t.Fatalf("got %+v", got)
	}
	// A row far down does not fill the rows up to it.
	file = workbook(t, basic(sheetXML(`<row r="1"><c><v>1</v></c></row><row r="1000000"><c><v>2</v></c></row>`), sheetXML("")))
	got, err = Read(file, Limits{Rows: 100})
	if err != nil {
		t.Fatal(err)
	}
	if len(got[0].Rows) != 1 || !got[0].More {
		t.Fatalf("rows %d, more=%v", len(got[0].Rows), got[0].More)
	}
}

func TestDatesOfThe1904System(t *testing.T) {
	parts := basic(sheetXML(`<row><c s="1"><v>0</v></c></row>`), sheetXML(""))
	parts["xl/workbook.xml"] = strings.Replace(parts["xl/workbook.xml"], "<workbookPr/>", `<workbookPr date1904="1"/>`, 1)
	got, err := Read(workbook(t, parts), Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Rows[0][0] != "1904-01-01" {
		t.Errorf("got %q", got[0].Rows[0][0])
	}
}

func TestWhatIsNotAWorkbookIsRefused(t *testing.T) {
	file := filepath.Join(t.TempDir(), "notes.xlsx")
	if err := os.WriteFile(file, []byte("not a zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(file, Limits{}); err == nil {
		t.Error("a file that is not a zip was read")
	}
	if _, err := Read(workbook(t, map[string]string{"word/document.xml": "<w/>"}), Limits{}); err == nil {
		t.Error("a zip without a workbook was read")
	}
}

func TestFormatCodes(t *testing.T) {
	for code, want := range map[string]dateKind{
		"yyyy-mm-dd":            dateOnly,
		"General":               notDate,
		"0.00":                  notDate,
		`#,##0 "days"`:          notDate,
		"[h]:mm":                timeOnly,
		"[Red]0.00":             notDate,
		"d/m/yyyy h:mm":         dateAndTime,
		`[$-F800]dddd, mmmm dd`: dateOnly,
		`0.00E+00`:              notDate,
	} {
		if got := dateOf(code); got != want {
			t.Errorf("%s: %v, want %v", code, got, want)
		}
	}
}
