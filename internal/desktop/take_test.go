package desktop

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// answerSave answers the save dialog in a test: with a file in folder under
// the name suggested, or with a cancel when folder is "". It returns the
// names that were suggested.
func answerSave(t *testing.T, folder *string) *[]string {
	t.Helper()
	before := saveWhere
	t.Cleanup(func() { saveWhere = before })
	var asked []string
	saveWhere = func(_ context.Context, name string) (string, error) {
		asked = append(asked, name)
		if *folder == "" {
			return "", nil
		}
		return filepath.Join(*folder, name), nil
	}
	return &asked
}

func TestACopyOfAFileIsSavedWhereTheMemberSays(t *testing.T) {
	app, project := attachApp(t)
	writeFiles(t, project, map[string]string{"output/report.pdf": "%PDF-1.7 the report", "output/sub/keep.txt": "kept"})
	written := time.Date(2026, 12, 1, 9, 30, 0, 0, time.UTC)
	if err := os.Chtimes(filepath.Join(project, "output", "report.pdf"), written, written); err != nil {
		t.Fatal(err)
	}
	folder := t.TempDir()
	asked := answerSave(t, &folder)

	to, err := app.SaveFileCopy("demo", "/workspace/output/report.pdf")
	if err != nil || to != filepath.Join(folder, "report.pdf") {
		t.Fatalf("saved to %q: %v", to, err)
	}
	if got, _ := os.ReadFile(to); string(got) != "%PDF-1.7 the report" {
		t.Fatalf("the copy reads %q", got)
	}
	if st, _ := os.Stat(to); !st.ModTime().Equal(written) {
		t.Errorf("the copy is dated %v, the file %v", st.ModTime(), written)
	}
	if len(*asked) != 1 || (*asked)[0] != "report.pdf" {
		t.Errorf("the dialog suggested %q", *asked)
	}
	// Saved again there, the copy is replaced, and nothing else is left in the folder.
	writeFiles(t, project, map[string]string{"output/report.pdf": "%PDF-1.7 the second report"})
	if _, err := app.SaveFileCopy("demo", "/workspace/output/report.pdf"); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(to); string(got) != "%PDF-1.7 the second report" {
		t.Fatalf("the second copy reads %q", got)
	}
	if left := tree(t, folder); len(left) != 1 {
		t.Errorf("the folder holds %v", left)
	}

	// Onto itself: refused, and the file is as it was.
	folder = filepath.Join(project, "output")
	if _, err := app.SaveFileCopy("demo", "/workspace/output/report.pdf"); err == nil || !strings.Contains(err.Error(), "the file itself") {
		t.Fatalf("saved onto itself: %v", err)
	}
	if got, _ := os.ReadFile(filepath.Join(project, "output", "report.pdf")); string(got) != "%PDF-1.7 the second report" {
		t.Fatalf("the file reads %q after that", got)
	}

	// A cancel saves nothing and is no error.
	folder = ""
	if to, err := app.SaveFileCopy("demo", "/workspace/output/report.pdf"); err != nil || to != "" {
		t.Fatalf("cancelled: %q %v", to, err)
	}

	// Not a folder, nor a file outside the project; neither is asked about.
	folder = t.TempDir()
	*asked = nil
	for _, guest := range []string{"/workspace/output/sub", "/workspace/../outside.txt", "/etc/passwd", "/workspace/output/none.pdf"} {
		if to, err := app.SaveFileCopy("demo", guest); err == nil {
			t.Errorf("%s was saved to %q", guest, to)
		}
	}
	if len(*asked) != 0 {
		t.Errorf("the dialog was shown for %q", *asked)
	}
}

func TestWhatThePageDrewIsSavedUnderASafeName(t *testing.T) {
	app, _ := attachApp(t)
	folder := t.TempDir()
	asked := answerSave(t, &folder)
	picture := base64.StdEncoding.EncodeToString([]byte("\x89PNG\r\n\x1a\n drawn"))

	to, err := app.SaveData(`..\..\Start Menu/diagram.png`, picture)
	if err != nil || to != filepath.Join(folder, "diagram.png") {
		t.Fatalf("saved to %q: %v", to, err)
	}
	if got, _ := os.ReadFile(to); string(got) != "\x89PNG\r\n\x1a\n drawn" {
		t.Fatalf("the file reads %q", got)
	}
	// Never a program or a script, whatever the page says; nor what is no base64.
	*asked = nil
	for _, name := range []string{"run.bat", "tool.exe", "page.html.lnk", "notes", "picture.png:stream.exe"} {
		if to, err := app.SaveData(name, picture); err == nil {
			t.Errorf("%s was saved to %q", name, to)
		}
	}
	if _, err := app.SaveData("page.html", "<p>not base64</p>"); err == nil {
		t.Error("what is not base64 was saved")
	}
	if len(*asked) != 0 {
		t.Errorf("the dialog was shown for %q", *asked)
	}
	for name, want := range map[string]string{
		"a<b>c?.svg": "abc.svg", " spaced .md": "spaced .md", "/workspace/output/chart.png": "chart.png",
		".env": ".env", "trailing.txt. ": "trailing.txt", "": "file", strings.Repeat("长", 200) + ".csv": strings.Repeat("长", 116) + ".csv",
		// A long name that is all extension, or mostly: cut as a whole, never past its start.
		"." + strings.Repeat("a", 150):                            "." + strings.Repeat("a", 119),
		"report." + strings.Repeat("x", 130):                      "report." + strings.Repeat("x", 113),
		strings.Repeat("b", 119) + ". " + strings.Repeat("c", 30): strings.Repeat("b", 119),
	} {
		if got := safeName(name); got != want {
			t.Errorf("safeName(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestAFileGoesOnTheClipboardByItsPlaceOnThisComputer(t *testing.T) {
	app, project := attachApp(t)
	writeFiles(t, project, map[string]string{"output/sales.xlsx": "PK", "output/sub/keep.txt": "kept"})
	before := copyFiles
	t.Cleanup(func() { copyFiles = before })
	var copied [][]string
	copyFiles = func(paths []string) error {
		copied = append(copied, paths)
		return nil
	}
	root, err := filepath.EvalSymlinks(project)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(root, "output", "sales.xlsx")

	if err := app.CopyFile("demo", "/workspace/output/sales.xlsx"); err != nil {
		t.Fatal(err)
	}
	if len(copied) != 1 || len(copied[0]) != 1 || copied[0][0] != want {
		t.Fatalf("copied %q, want %q", copied, want)
	}
	if got, err := app.LocalPath("demo", "/workspace/output/sales.xlsx"); err != nil || got != want {
		t.Errorf("the path is %q: %v", got, err)
	}
	// A folder has a path, and is not copied as a file; nothing outside the project has either.
	if got, err := app.LocalPath("demo", "/workspace/output/sub"); err != nil || got != filepath.Join(root, "output", "sub") {
		t.Errorf("the folder's path is %q: %v", got, err)
	}
	for _, guest := range []string{"/workspace/output/sub", "/workspace/../outside.txt", "/workspace/output/none.xlsx"} {
		if err := app.CopyFile("demo", guest); err == nil {
			t.Errorf("%s was copied", guest)
		}
	}
	if _, err := app.LocalPath("demo", "/workspace/../outside.txt"); err == nil {
		t.Error("a file outside the project has a path")
	}
	if len(copied) != 1 {
		t.Errorf("the clipboard was given %q", copied)
	}
}

func TestAPictureThePageDrewGoesOnTheClipboardWhole(t *testing.T) {
	app, _ := attachApp(t)
	before := copyPicture
	t.Cleanup(func() { copyPicture = before })
	var copied [][]byte
	copyPicture = func(data []byte) error {
		copied = append(copied, data)
		return nil
	}
	png := "\x89PNG\r\n\x1a\n drawn by the page"
	if err := app.CopyPicture(base64.StdEncoding.EncodeToString([]byte(png))); err != nil {
		t.Fatal(err)
	}
	if len(copied) != 1 || string(copied[0]) != png {
		t.Fatalf("the clipboard was given %q", copied)
	}
	if err := app.CopyPicture("data:image/png;base64,AAAA"); err == nil {
		t.Error("what is not base64 was copied")
	}
	if len(copied) != 1 {
		t.Errorf("the clipboard was given %d pictures", len(copied))
	}
}

func TestAPictureIsHandedOverToBeCopied(t *testing.T) {
	app, project := attachApp(t)
	png := "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"
	writeFiles(t, project, map[string]string{
		"output/chart.png":  png,
		"output/logo.svg":   `<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"/>`,
		"output/notes.svg":  "only named like a picture",
		"output/report.png": "<html>named like a picture</html>",
	})
	got, err := app.PictureData("demo", "/workspace/output/chart.png")
	if err != nil || got != "data:image/png;base64,"+base64.StdEncoding.EncodeToString([]byte(png)) {
		t.Fatalf("the PNG came as %q: %v", got, err)
	}
	if got, err := app.PictureData("demo", "/workspace/output/logo.svg"); err != nil || !strings.HasPrefix(got, "data:image/svg+xml;base64,") {
		t.Fatalf("the SVG came as %.40q: %v", got, err)
	}
	for _, guest := range []string{"/workspace/output/notes.svg", "/workspace/output/report.png", "/workspace/output", "/workspace/../chart.png"} {
		if got, err := app.PictureData("demo", guest); err == nil {
			t.Errorf("%s came as %.40q", guest, got)
		}
	}
}
