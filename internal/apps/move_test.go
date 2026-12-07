package apps

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAnAppMovesFilesInsideOneFolder(t *testing.T) {
	w := newWorld(t)
	sess := w.open(t)
	write := func(path, text string) {
		t.Helper()
		if _, e := call(t, w, sess, "spark.files.write", map[string]any{"folder": "app", "path": path, "data": text}); e != nil {
			t.Fatal(e)
		}
	}
	move := func(from, to string) *Error {
		_, e := call(t, w, sess, "spark.files.move", map[string]any{"folder": "app", "from": from, "to": to})
		return e
	}
	write("inbox/a.png", "a")
	write("inbox/b.png", "b")

	// Into a folder that is made on the way.
	if e := move("inbox/a.png", "DEMO-1 Login/a.png"); e != nil {
		t.Fatal(e)
	}
	dir := w.d.Store.WorkDir("app-1")
	if data, err := os.ReadFile(filepath.Join(dir, "DEMO-1 Login", "a.png")); err != nil || string(data) != "a" {
		t.Fatalf("moved: %q %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "inbox", "a.png")); !os.IsNotExist(err) {
		t.Fatalf("the old name is still there: %v", err)
	}
	// Never over another file.
	if e := move("inbox/b.png", "DEMO-1 Login/a.png"); e == nil || e.Code != CodeFailed {
		t.Fatalf("over another file: %v", e)
	}
	// A change of case only is a rename.
	if e := move("inbox/b.png", "inbox/B.png"); e != nil {
		t.Fatal(e)
	}
	if entries, _ := os.ReadDir(filepath.Join(dir, "inbox")); len(entries) != 1 || entries[0].Name() != "B.png" {
		t.Fatalf("after a change of case: %v", entries)
	}
	// A folder, but not into itself.
	if e := move("DEMO-1 Login", "DEMO-1 Login/inner"); e == nil || e.Code != CodeBadParams {
		t.Fatalf("into itself: %v", e)
	}
	if e := move("DEMO-1 Login", "done/DEMO-1 Login"); e != nil {
		t.Fatal(e)
	}
	for _, bad := range [][2]string{{"../x", "y"}, {"inbox/B.png", "../B.png"}, {"", "y"}, {"inbox/B.png", ""}, {"missing.png", "y.png"}} {
		if e := move(bad[0], bad[1]); e == nil {
			t.Fatalf("%q → %q was moved", bad[0], bad[1])
		}
	}
	// A folder the member gave needs the files permission.
	if _, e := call(t, w, sess, "spark.files.move", map[string]any{"folder": "f1", "from": "a", "to": "b"}); e == nil || e.Code != CodeNotAllowed {
		t.Fatalf("without files: %v", e)
	}
}

func TestAFolderGoesNowhereInsideItself(t *testing.T) {
	for _, c := range []struct {
		from, to string
		inside   bool
	}{
		{"case", "case/inner", true},
		{"case", "case", false},
		{"case", "cases/inner", false},
		{"case", "done/case", false},
		{"case", "Case/inner", foldsCase}, // one folder where case is folded, another elsewhere
	} {
		if got := insideItself(c.from, c.to); got != c.inside {
			t.Errorf("%q → %q: inside = %v", c.from, c.to, got)
		}
	}
}
