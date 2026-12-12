package desktop

import (
	"archive/zip"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTheFilesOfAProjectArePreviewedByKind(t *testing.T) {
	app, project := attachApp(t)
	t.Cleanup(func() {
		if app.apps != nil {
			app.apps.server.Close()
		}
	})
	writeFiles(t, project, map[string]string{
		"output/report.html": "<p>report</p>",
		"output/notes.md":    "\xef\xbb\xbf# Notes",
		"output/data.csv":    "a,b\n1,2\n",
		"output/flow.mmd":    "graph TD; A-->B",
		"src/main.go":        "package main\n",
		"Dockerfile":         "FROM scratch\n",
		"output/blob.bin":    "\x00\x01\x02binary",
		"output/deck.pptx":   "PK",
		"output/run.bat":     "echo hi",
	})
	// A workbook and a document, as zips of XML.
	book := filepath.Join(project, "output", "numbers.xlsx")
	writeZip(t, book, map[string]string{
		"xl/workbook.xml":            `<workbook xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="One" r:id="rId1"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<Relationships><Relationship Id="rId1" Target="worksheets/sheet1.xml"/></Relationships>`,
		"xl/worksheets/sheet1.xml":   `<worksheet><sheetData><row><c><v>7</v></c></row></sheetData></worksheet>`,
	})
	writeZip(t, filepath.Join(project, "output", "letter.docx"), map[string]string{"word/document.xml": "<w:document/>"})

	for guest, want := range map[string]string{
		"/workspace/output/report.html":  "page",
		"/workspace/output/notes.md":     "markdown",
		"/workspace/output/data.csv":     "csv",
		"/workspace/output/flow.mmd":     "diagram",
		"/workspace/src/main.go":         "text",
		"/workspace/Dockerfile":          "text",
		"/workspace/output/blob.bin":     "other",
		"/workspace/output/deck.pptx":    "other",
		"/workspace/output/numbers.xlsx": "sheet",
		"/workspace/output/letter.docx":  "docx",
	} {
		p, err := app.PreviewFile("demo", guest)
		if err != nil {
			t.Fatalf("%s: %v", guest, err)
		}
		if p.Kind != want || p.Stamp == "" || p.Path != guest {
			t.Errorf("%s: %+v", guest, p)
		}
		switch want {
		case "page":
			// A page is not opened in the browser, where its scripts would have the network.
			if !strings.Contains(p.URL, "/preview/"+p.ID+"/output/report.html") || p.Openable {
				t.Errorf("the page: %+v", p)
			}
		case "markdown":
			if p.Text != "# Notes" {
				t.Errorf("the byte-order mark was kept: %q", p.Text)
			}
		case "text":
			if guest == "/workspace/src/main.go" && p.Language != "go" || guest == "/workspace/Dockerfile" && p.Language != "dockerfile" {
				t.Errorf("%s is written in %q", guest, p.Language)
			}
		case "sheet":
			if len(p.Sheets) != 1 || p.Sheets[0].Rows[0][0] != "7" {
				t.Errorf("the workbook: %+v", p.Sheets)
			}
		case "docx":
			if data, err := base64.StdEncoding.DecodeString(p.Data); err != nil || len(data) == 0 {
				t.Error("the document's bytes are missing")
			}
		}
	}

	for name, guest := range map[string]string{
		"outside the project": "/etc/passwd",
		"a way up":            "/workspace/../secret.txt",
		"a missing file":      "/workspace/output/none.html",
		"a folder":            "/workspace/output/",
	} {
		if _, err := app.PreviewFile("demo", guest); err == nil {
			t.Errorf("%s was previewed", name)
		}
	}

	// A program or a script is never opened from Spark.
	for _, guest := range []string{"/workspace/output/run.bat", "/workspace/output/report.html"} {
		if err := app.OpenFile("demo", guest); err == nil || !strings.Contains(err.Error(), "not opened from Spark") {
			t.Errorf("%s was opened: %v", guest, err)
		}
	}

	// A new version of a file has a new stamp.
	before, _ := app.PreviewStamp("demo", "/workspace/output/data.csv")
	writeFiles(t, project, map[string]string{"output/data.csv": "a,b\n1,2\n3,4\n"})
	after, _ := app.PreviewStamp("demo", "/workspace/output/data.csv")
	if before == "" || before == after {
		t.Errorf("stamps %q then %q", before, after)
	}

	// A page of a reply.
	page, err := app.PreviewPage("html", "<p>hi</p>")
	if err != nil || page.Kind != "page" || page.URL == "" {
		t.Fatalf("a reply's page: %+v %v", page, err)
	}
	if _, err := app.PreviewPage("exe", "x"); err == nil {
		t.Error("a block of another kind was served")
	}
}

func TestLongTextIsCutAtAWholeCharacter(t *testing.T) {
	file := filepath.Join(t.TempDir(), "long.txt")
	if err := os.WriteFile(file, []byte(strings.Repeat("中", 10)), 0o644); err != nil {
		t.Fatal(err)
	}
	text, more, err := readText(file, 7) // two characters and a third of one
	if err != nil || !more || text != "中中" {
		t.Errorf("%q %v %v", text, more, err)
	}
}

func TestSavePlanWritesIntoOpenCodePlansFolder(t *testing.T) {
	app, project := attachApp(t)
	p, err := app.SavePlan("demo", "ses_123", "", "# Plan\n\n1. Step one\n")
	if err != nil {
		t.Fatal(err)
	}
	if p.Path != "/workspace/.opencode/plans/ses_123.md" || p.Kind != "markdown" || p.Text != "# Plan\n\n1. Step one\n" {
		t.Fatalf("saved plan preview = %+v", p)
	}
	// Git ignores the plans folder alone: the rest of .opencode may be the member's.
	if data, err := os.ReadFile(filepath.Join(project, ".opencode", "plans", ".gitignore")); err != nil || string(data) != "*\n" {
		t.Fatalf(".opencode/plans/.gitignore = %q, %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(project, ".opencode", ".gitignore")); err == nil {
		t.Error("a .gitignore was written for the whole .opencode folder")
	}
	// Paths from OpenCode's data directory or relative .opencode/plans map to the shared folder.
	p2, err := app.SavePlan("demo", "ses_123", "/home/agent/.local/share/opencode/plans/1700-feature.md", "# Updated\n")
	if err != nil {
		t.Fatal(err)
	}
	if p2.Path != "/workspace/.opencode/plans/1700-feature.md" || p2.Text != "# Updated\n" {
		t.Fatalf("mapped plan preview = %+v", p2)
	}

	// Old plans: Spark's own go, OpenCode's (the member's) stay.
	plans := filepath.Join(project, ".opencode", "plans")
	old := time.Now().Add(-8 * 24 * time.Hour)
	for _, name := range []string{"ses_old.md", "1600-old-feature.md"} {
		if err := os.WriteFile(filepath.Join(plans, name), []byte("# Old\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(filepath.Join(plans, name), old, old)
	}
	if _, err := app.SavePlan("demo", "ses_456", "", "# Another\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(plans, "ses_old.md")); err == nil {
		t.Error("Spark's week-old plan file was kept")
	}
	if _, err := os.Stat(filepath.Join(plans, "1600-old-feature.md")); err != nil {
		t.Errorf("OpenCode's plan was removed: %v", err)
	}
	// A conversation removed takes its plan files along, its turns' too.
	for _, name := range []string{"ses_789.md", "ses_789-msg_1.md", "ses_7890.md"} {
		_ = os.WriteFile(filepath.Join(plans, name), []byte("# P\n"), 0o644)
	}
	app.removeSessionPlan("demo", "ses_789")
	for name, kept := range map[string]bool{"ses_789.md": false, "ses_789-msg_1.md": false, "ses_7890.md": true} {
		if _, err := os.Stat(filepath.Join(plans, name)); (err == nil) != kept {
			t.Errorf("%s kept = %v", name, err == nil)
		}
	}
}

func writeZip(t *testing.T, file string, parts map[string]string) {
	t.Helper()
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	for name, body := range parts {
		w, _ := z.Create(name)
		_, _ = w.Write([]byte(body))
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
}
