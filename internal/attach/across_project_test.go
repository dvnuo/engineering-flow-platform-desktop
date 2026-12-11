package attach

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// A project folder that lies in another is opened through that one: a link
// its sandbox puts in place of the inner folder does not lead out of the
// outer one. A project folder no other one holds is opened through whatever
// link the member reaches it by.
func TestAProjectFolderInAnotherIsOpenedThroughIt(t *testing.T) {
	outer, to, outside := t.TempDir(), t.TempDir(), t.TempDir()
	writeFiles(t, outer, map[string]string{"team/a.txt": "a", "real/b.txt": "b"})
	writeFiles(t, outside, map[string]string{"secret.txt": "the member's"})
	team := Project{Outer: outer, Rel: "team"}
	if name, _, err := Across(team, "a.txt", ProjectAt(to), "uploads"); err != nil || name != "a.txt" {
		t.Fatalf("from a project folder in another: %q, %v", name, err)
	}
	// A link that stays in the outer folder is followed.
	if !linkTo(t, filepath.Join(outer, "real"), filepath.Join(outer, "alias")) {
		t.Fatal("this computer makes no links to a folder here")
	}
	if name, _, err := Across(Project{Outer: outer, Rel: "alias"}, "b.txt", ProjectAt(to), "uploads"); err != nil || name != "b.txt" {
		t.Fatalf("from a project folder reached by a link in the outer one: %q, %v", name, err)
	}

	// The outer sandbox puts a link out in place of the inner folder.
	if err := os.RemoveAll(filepath.Join(outer, "team")); err != nil {
		t.Fatal(err)
	}
	if !linkTo(t, outside, filepath.Join(outer, "team")) {
		t.Fatal("no link")
	}
	var notProject *ProjectNotOpened
	_, _, err := Across(team, "secret.txt", ProjectAt(to), "uploads")
	if !errors.As(err, &notProject) || !notProject.From || !errors.Is(err, ErrLeadsOut) {
		t.Fatalf("read through a link out of the outer folder: %v", err)
	}
	if msg := err.Error(); msg != "the project folder leads out of the project folder that holds it, and Spark does not follow it" {
		t.Errorf("it says %q", msg)
	}
	if f, _, err := Open(team, "secret.txt"); err == nil {
		f.Close()
		t.Error("opened through a link out of the outer folder")
	}
	writeFiles(t, to, map[string]string{"evil.desktop": "x"})
	_, _, err = Across(ProjectAt(to), "evil.desktop", team, "uploads")
	if !errors.As(err, &notProject) || notProject.From || !errors.Is(err, ErrLeadsOut) {
		t.Fatalf("written through a link out of the outer folder: %v", err)
	}
	if have := tree(t, outside); !reflect.DeepEqual(have, []string{"secret.txt"}) {
		t.Fatalf("written outside the outer folder: %v", have)
	}
	if have := tree(t, filepath.Join(to, "uploads")); !reflect.DeepEqual(have, []string{"a.txt", "b.txt"}) {
		t.Fatalf("read from outside the outer folder: %v", have)
	}

	// The same folder opened as it is, as one that no other holds is: the
	// link the member reaches it by is followed.
	if name, _, err := Across(ProjectAt(filepath.Join(outer, "team")), "secret.txt", ProjectAt(to), "uploads"); err != nil || name != "secret.txt" {
		t.Fatalf("from a project folder reached by a link: %q, %v", name, err)
	}
}

// A folder that holds the folder it is to go into is not copied into it,
// however the two are reached: by a junction on Windows too, which Go does
// not follow of its own accord.
func TestAFolderIsNotCopiedIntoItselfThroughALink(t *testing.T) {
	d := t.TempDir()
	main := filepath.Join(d, "main")
	writeFiles(t, main, map[string]string{"a.txt": "a", "team/b.txt": "b"})
	link := filepath.Join(d, "link")
	if !linkTo(t, main, link) {
		t.Fatal("this computer makes no links to a folder here")
	}
	// Were it copied, it would stop at the limit instead of at the start.
	items := maxFolderItems
	t.Cleanup(func() { maxFolderItems = items })
	maxFolderItems = 60
	for _, c := range []struct{ from, to string }{
		{main, filepath.Join(link, "team")},
		{link, filepath.Join(main, "team")},
		{link, filepath.Join(link, "team")},
	} {
		if _, _, err := Across(ProjectAt(c.from), ".", ProjectAt(c.to), "uploads"); err == nil || !strings.Contains(err.Error(), "holds the project folder, so it cannot be copied into it") {
			t.Errorf("%s into %s: %v", c.from, c.to, err)
		}
		if have := tree(t, filepath.Join(main, "team", "uploads")); len(have) != 0 {
			t.Fatalf("%s into %s left %v", c.from, c.to, have)
		}
	}
}

// A project folder that does not open is said to be so, with the system's
// reason and no path of this computer, and apart from a file of it.
func TestAProjectFolderThatDoesNotOpenIsSaidSo(t *testing.T) {
	from, to := t.TempDir(), t.TempDir()
	writeFiles(t, from, map[string]string{"a.txt": "a"})
	gone := filepath.Join(t.TempDir(), "gone")
	var notProject *ProjectNotOpened
	for _, c := range []struct {
		from, to Project
		isFrom   bool
	}{
		{ProjectAt(gone), ProjectAt(to), true},
		{ProjectAt(from), ProjectAt(gone), false},
	} {
		_, _, err := Across(c.from, "a.txt", c.to, "uploads")
		if !errors.As(err, &notProject) || notProject.From != c.isFrom || !errors.Is(err, fs.ErrNotExist) || errors.Is(err, ErrNotThere) {
			t.Errorf("from %s to %s: %v", c.from.Path(), c.to.Path(), err)
			continue
		}
		if msg := err.Error(); !strings.HasPrefix(msg, "the project folder could not be opened: ") || strings.Contains(msg, gone) {
			t.Errorf("it says %q", msg)
		}
	}
	if _, _, err := Open(ProjectAt(gone), "README.md"); !errors.As(err, &notProject) || strings.Contains(err.Error(), gone) {
		t.Errorf("a README of a project folder that is not there: %v", err)
	}
}
