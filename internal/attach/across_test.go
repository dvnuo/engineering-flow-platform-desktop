package attach

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

// linkTo makes a link to a folder: a symbolic link, or on Windows a
// junction, which needs no right of its own. It says whether it made one.
func linkTo(t *testing.T, target, link string) bool {
	t.Helper()
	if os.Symlink(target, link) == nil {
		return true
	}
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err == nil {
			return true
		} else {
			t.Logf("no junction: %v %s", err, out)
		}
	}
	return false
}

// A file and a folder of one project folder go into a folder of another,
// each under a name that is not taken, the folder as Folder copies one.
func TestAcrossCopiesAFileAndAFolder(t *testing.T) {
	from, to := t.TempDir(), t.TempDir()
	writeFiles(t, from, map[string]string{
		"notes.txt": "n", "tree/a.txt": "a", "tree/sub/b.txt": "b",
		"tree/.git/HEAD": "x", "tree/node_modules/m.js": "x",
	})
	for _, want := range []string{"notes.txt", "notes-2.txt"} {
		if name, folder, err := Across(ProjectAt(from), "notes.txt", ProjectAt(to), "uploads"); err != nil || folder || name != want {
			t.Fatalf("the file came as %q, %v, %v, not %q", name, folder, err, want)
		}
	}
	for _, want := range []string{"tree", "tree-2"} {
		if name, folder, err := Across(ProjectAt(from), "tree", ProjectAt(to), "uploads"); err != nil || !folder || name != want {
			t.Fatalf("the folder came as %q, %v, %v, not %q", name, folder, err, want)
		}
	}
	if name, folder, err := Across(ProjectAt(from), filepath.Join("tree", "sub"), ProjectAt(to), "uploads"); err != nil || !folder || name != "sub" {
		t.Fatalf("a folder below came as %q, %v, %v", name, folder, err)
	}
	want := []string{"notes-2.txt", "notes.txt", "sub/", "sub/b.txt",
		"tree-2/", "tree-2/a.txt", "tree-2/sub/", "tree-2/sub/b.txt", "tree/", "tree/a.txt", "tree/sub/", "tree/sub/b.txt"}
	if have := tree(t, filepath.Join(to, "uploads")); !reflect.DeepEqual(have, want) {
		t.Fatalf("copied %v", have)
	}
	// The whole project folder goes under its own name.
	name, folder, err := Across(ProjectAt(from), ".", ProjectAt(to), "uploads")
	if err != nil || !folder || name != filepath.Base(from) {
		t.Fatalf("the whole folder came as %q, %v, %v", name, folder, err)
	}
	// A folder that holds the folder it is to go into is not copied into itself.
	writeFiles(t, from, map[string]string{"inner/x.txt": "x"})
	if _, _, err := Across(ProjectAt(from), ".", ProjectAt(filepath.Join(from, "inner")), "uploads"); err == nil || !strings.Contains(err.Error(), "holds the project folder") {
		t.Fatalf("a folder was copied into itself: %v", err)
	}
	// What is not there, and what a path leads out to, is not copied.
	for _, rel := range []string{"gone.txt", "..", filepath.Join("..", filepath.Base(to)), to, ""} {
		if name, _, err := Across(ProjectAt(from), rel, ProjectAt(to), "uploads"); !errors.Is(err, ErrNotThere) {
			t.Errorf("%q came as %q, %v", rel, name, err)
		}
	}
	// A folder over the limits is refused before anything of it is copied.
	items := maxFolderItems
	t.Cleanup(func() { maxFolderItems = items })
	maxFolderItems = 2
	before := tree(t, to)
	if _, _, err := Across(ProjectAt(from), "tree", ProjectAt(to), "uploads"); err == nil || !strings.Contains(err.Error(), "more than 2 files and folders") {
		t.Fatalf("a folder over the limit: %v", err)
	}
	if after := tree(t, to); !reflect.DeepEqual(after, before) {
		t.Fatalf("a refused folder left %v", after)
	}
}

// The folder a copy goes into is a folder of the project: a link in its
// place is refused wherever it leads, and so is a file.
func TestAcrossWritesIntoAFolderOfTheProjectOnly(t *testing.T) {
	from, to, outside := t.TempDir(), t.TempDir(), t.TempDir()
	writeFiles(t, from, map[string]string{"evil.desktop": "x", "tree/a.txt": "a"})
	writeFiles(t, to, map[string]string{"inside/keep.txt": "k", "a-file": "f"})
	uploads := filepath.Join(to, "uploads")
	made := 0
	for _, target := range []string{outside, filepath.Join(to, "inside")} {
		_ = os.Remove(uploads)
		if !linkTo(t, target, uploads) {
			continue
		}
		made++
		for _, rel := range []string{"evil.desktop", "tree"} {
			if name, _, err := Across(ProjectAt(from), rel, ProjectAt(to), "uploads"); !errors.Is(err, ErrNotFolder) {
				t.Errorf("%s went through a link to %s as %q, %v", rel, target, name, err)
			}
			// A link further up is no better.
			if name, _, err := Across(ProjectAt(from), rel, ProjectAt(to), filepath.Join("uploads", "deeper")); !errors.Is(err, ErrNotFolder) {
				t.Errorf("%s went below a link to %s as %q, %v", rel, target, name, err)
			}
		}
	}
	if made == 0 {
		t.Log("this computer makes no links here")
	}
	if name, _, err := Across(ProjectAt(from), "tree", ProjectAt(to), "a-file"); !errors.Is(err, ErrNotFolder) {
		t.Errorf("copied into a file as %q, %v", name, err)
	}
	if have := tree(t, outside); len(have) != 0 {
		t.Fatalf("written outside the project folder: %v", have)
	}
	if have := tree(t, filepath.Join(to, "inside")); !reflect.DeepEqual(have, []string{"keep.txt"}) {
		t.Fatalf("written through a link inside the project folder: %v", have)
	}
	for _, dir := range []string{"..", filepath.Join("..", "x"), outside, ""} {
		if name, _, err := Across(ProjectAt(from), "evil.desktop", ProjectAt(to), dir); err == nil {
			t.Errorf("copied into %q as %q", dir, name)
		}
	}
}

// What is read is in the project folder: a link out of it is not followed,
// one that stays in it is.
func TestAcrossReadsInTheProjectFolderOnly(t *testing.T) {
	from, to, outside := t.TempDir(), t.TempDir(), t.TempDir()
	writeFiles(t, outside, map[string]string{"secret.txt": "s", "dir/secret.txt": "s"})
	writeFiles(t, from, map[string]string{"docs/intro.md": "i"})
	// Links to folders: symbolic links, or junctions on Windows, so that the
	// root's refusal of a junction out is seen there too.
	indir := filepath.Join(from, "indir")
	symlinked := os.Symlink(filepath.Join(from, "docs"), indir) == nil
	if !linkTo(t, filepath.Join(outside, "dir"), filepath.Join(from, "away")) || !symlinked && !linkTo(t, filepath.Join(from, "docs"), indir) {
		t.Fatal("this computer makes no links to a folder here")
	}
	out := []string{"away", filepath.Join("away", "secret.txt")}
	var want []string
	// Links to files, which Windows makes only with a right of its own.
	fileLinks := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(from, "out.txt")) == nil
	if fileLinks {
		for name, target := range map[string]string{
			"up.txt": filepath.Join("..", filepath.Base(outside), "secret.txt"), "in.md": filepath.Join("docs", "intro.md"),
		} {
			if err := os.Symlink(target, filepath.Join(from, name)); err != nil {
				t.Fatal(err)
			}
		}
		out, want = append(out, "out.txt", "up.txt"), []string{"in.md"}
	} else {
		t.Log("this computer makes no links to a file here: those are left out")
	}
	for _, rel := range out {
		if name, _, err := Across(ProjectAt(from), rel, ProjectAt(to), "uploads"); !errors.Is(err, ErrNotThere) {
			t.Errorf("%s was read through a link out of the project folder: %q, %v", rel, name, err)
		}
		if f, _, err := Open(ProjectAt(from), rel); err == nil {
			f.Close()
			t.Errorf("%s was opened through a link out of the project folder", rel)
		}
	}
	// A path through a link that stays in the project folder: a symbolic link
	// is followed below the root. A junction is not, as a root follows none on
	// Windows: the caller has followed it first (realInside in
	// internal/desktop), and one that is put in the way after is refused.
	name, folder, err := Across(ProjectAt(from), filepath.Join("indir", "intro.md"), ProjectAt(to), "uploads")
	switch {
	case symlinked && (err != nil || folder || name != "intro.md"):
		t.Errorf("a path through a link that stays in the project folder: %q, %v, %v", name, folder, err)
	case !symlinked && !errors.Is(err, ErrNotThere):
		t.Errorf("a path through a junction that stays in the project folder: %q, %v, %v", name, folder, err)
	case symlinked:
		want = append(want, "intro.md")
	}
	if fileLinks {
		if name, folder, err := Across(ProjectAt(from), "in.md", ProjectAt(to), "uploads"); err != nil || folder || name != "in.md" {
			t.Errorf("a link that stays in the project folder: %q, %v, %v", name, folder, err)
		}
		f, info, err := Open(ProjectAt(from), "in.md")
		if err != nil || !info.Mode().IsRegular() {
			t.Fatalf("a link that stays in the project folder opens as %v, %v", info, err)
		}
		if data, _ := io.ReadAll(f); string(data) != "i" {
			t.Errorf("it reads %q", data)
		}
		f.Close()
	}
	var have []string
	if _, err := os.Stat(filepath.Join(to, "uploads")); err == nil {
		have = tree(t, filepath.Join(to, "uploads"))
	}
	if strings.Join(have, ",") != strings.Join(want, ",") {
		t.Fatalf("copied %v", have)
	}
}

// A link put in the way after Spark looked is not followed out of the
// project folder either: the copy does not rest on the look.
func TestALinkPutInTheWayAfterTheLook(t *testing.T) {
	from, to, outside := t.TempDir(), t.TempDir(), t.TempDir()
	writeFiles(t, outside, map[string]string{"secret/key.txt": "the member's"})
	writeFiles(t, from, map[string]string{"tree/a.txt": "a", "tree/sub/key.txt": "the project's"})
	stolen := filepath.Join(outside, "stolen")
	if err := os.Mkdir(stolen, 0o755); err != nil {
		t.Fatal(err)
	}
	if !linkTo(t, outside, filepath.Join(t.TempDir(), "try")) {
		t.Skip("this computer makes no links here")
	}
	swap := func(path, target string) {
		t.Helper()
		if err := os.RemoveAll(path); err != nil {
			t.Fatal(err)
		}
		if !linkTo(t, target, path) {
			t.Fatal("no link")
		}
	}

	// Where it writes: the folder was a folder when Spark looked.
	dst, err := openInto(ProjectAt(to), "uploads")
	if err != nil {
		t.Fatal(err)
	}
	defer dst.root.Close()
	swap(filepath.Join(to, "uploads"), stolen)
	if name, err := write(dst, "evil.desktop", strings.NewReader("x")); err == nil {
		t.Errorf("a file was written through the link as %q", name)
	}
	if err := dst.Mkdir("tree", 0o755); err == nil {
		t.Error("a folder was made through the link")
	}
	open := func(rel string) (*os.File, error) { return os.Open(filepath.Join(from, "tree", rel)) }
	walkTree := func(visit func(string, fs.DirEntry) error) error { return walk(filepath.Join(from, "tree"), visit) }
	if name, err := copyFolder(dst, "tree", walkTree, open); err == nil {
		t.Errorf("a folder was copied through the link as %q", name)
	}
	if have := tree(t, stolen); len(have) != 0 {
		t.Fatalf("written outside the project folder: %v", have)
	}

	// Where it reads: a folder that was listed as one is a link when it is read.
	src, err := os.OpenRoot(from)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	var seen []string
	err = walkIn(src, "tree", func(rel string, d fs.DirEntry) error {
		seen = append(seen, filepath.ToSlash(rel))
		if rel == "sub" {
			swap(filepath.Join(from, "tree", "sub"), filepath.Join(outside, "secret"))
		}
		return nil
	})
	if err == nil || !reflect.DeepEqual(seen, []string{"a.txt", "sub"}) {
		t.Errorf("the folder behind the link was read: %v, %v", seen, err)
	}
	// And a file that was listed as one is a link when it is opened.
	if f, _, err := openIn(src, filepath.Join("tree", "sub", "key.txt")); err == nil {
		f.Close()
		t.Error("a file behind the link was opened")
	}
	if name, _, err := Across(ProjectAt(from), "tree", ProjectAt(t.TempDir()), "uploads"); err != nil || name != "tree" {
		t.Fatalf("the folder with a link in it: %q, %v", name, err)
	}
}

// One file is held to the size a folder is: one larger is refused before
// anything is made or copied. The file is made that large by Truncate,
// which writes none of it.
func TestAcrossRefusesAFileOverTheFolderLimit(t *testing.T) {
	from, to := t.TempDir(), t.TempDir()
	f, err := os.Create(filepath.Join(from, "big.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(maxFolderBytes + 1); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	defer os.Remove(filepath.Join(from, "big.bin"))
	_, _, err = Across(ProjectAt(from), "big.bin", ProjectAt(to), "uploads")
	if !errors.Is(err, ErrTooLarge) || !strings.Contains(err.Error(), "larger than 500 MB") {
		t.Fatalf("a file over the limit: %v", err)
	}
	if entries, _ := os.ReadDir(to); len(entries) != 0 {
		t.Fatalf("something was made for it: %v", entries)
	}
	// At the limit it is taken: here a lower one, so that little is written.
	before := maxFolderBytes
	maxFolderBytes = 4
	t.Cleanup(func() { maxFolderBytes = before })
	if err := os.WriteFile(filepath.Join(from, "small.txt"), []byte("1234"), 0o644); err != nil {
		t.Fatal(err)
	}
	if name, _, err := Across(ProjectAt(from), "small.txt", ProjectAt(to), "uploads"); err != nil || name != "small.txt" {
		t.Fatalf("a file at the limit: %q, %v", name, err)
	}
}
