package attach

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"testing"
)

func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// tree lists what is under root, folders with a trailing slash.
func tree(t *testing.T, root string) []string {
	t.Helper()
	out := []string{}
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || path == root {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			rel += "/"
		}
		out = append(out, rel)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(out)
	return out
}

// A folder over the limits is refused before anything is copied; what is left
// out does not count.
func TestAFolderOverTheLimitsIsRefused(t *testing.T) {
	items, bytes := maxFolderItems, maxFolderBytes
	t.Cleanup(func() { maxFolderItems, maxFolderBytes = items, bytes })
	uploads := filepath.Join(t.TempDir(), "uploads")
	source := filepath.Join(t.TempDir(), "big")
	writeFiles(t, source, map[string]string{
		"one.txt": "12345", "two.txt": "12345", "sub/three.txt": "12345",
		"node_modules/a.js": strings.Repeat("x", 100), ".git/HEAD": strings.Repeat("x", 100),
	})

	maxFolderItems, maxFolderBytes = 3, 1000
	if _, err := Folder(uploads, source); err == nil || !strings.Contains(err.Error(), "more than 3 files and folders") {
		t.Fatalf("got %v, want too many", err)
	}
	maxFolderItems, maxFolderBytes = 100, 14
	if _, err := Folder(uploads, source); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Fatalf("got %v, want too large", err)
	}
	if entries, _ := os.ReadDir(uploads); len(entries) != 0 {
		t.Fatalf("uploads holds %d entries after a refusal", len(entries))
	}
	maxFolderItems, maxFolderBytes = 4, 15
	if _, err := Folder(uploads, source); err != nil {
		t.Fatalf("a folder at the limits: %v", err)
	}
}

// A link inside a copied folder, a Windows junction included, is neither
// followed nor copied.
func TestALinkInAFolderIsLeftOut(t *testing.T) {
	uploads := filepath.Join(t.TempDir(), "uploads")
	elsewhere := t.TempDir()
	writeFiles(t, elsewhere, map[string]string{"secret.txt": "s"})
	source := filepath.Join(t.TempDir(), "linked")
	writeFiles(t, source, map[string]string{"plain.txt": "p"})
	made := 0
	if err := os.Symlink(elsewhere, filepath.Join(source, "away")); err == nil {
		made++
	}
	if err := os.Symlink(filepath.Join(elsewhere, "secret.txt"), filepath.Join(source, "secret.txt")); err == nil {
		made++
	}
	// A junction needs no privilege, so this computer can always make one.
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", filepath.Join(source, "junction"), elsewhere).CombinedOutput(); err == nil {
			made++
		} else {
			t.Logf("no junction: %v %s", err, out)
		}
	}
	if made == 0 {
		t.Skip("this computer makes no links here")
	}
	name, err := Folder(uploads, source)
	if err != nil {
		t.Fatal(err)
	}
	if have := tree(t, filepath.Join(uploads, name)); !reflect.DeepEqual(have, []string{"plain.txt"}) {
		t.Fatalf("copied %v", have)
	}
}

// Write takes the next free name; a pasted picture gets a name of its own.
func TestWriteAndPastedNames(t *testing.T) {
	dir := t.TempDir()
	for _, want := range []string{"notes.txt", "notes-2.txt", "notes-3.txt"} {
		got, err := Write(dir, "notes.txt", strings.NewReader("n"))
		if err != nil || got != want {
			t.Fatalf("Write: %q %v, want %q", got, err, want)
		}
	}
	for in, want := range map[string]string{
		`C:\Users\x\report.pdf`: "report.pdf",
		"a<b>:c.txt":            "a-b--c.txt",
		" .. ":                  "pasted",
	} {
		if got := PastedName(in); got != want {
			t.Errorf("PastedName(%q) = %q, want %q", in, got, want)
		}
	}
	if got := PastedName("image.png"); !strings.HasPrefix(got, "screenshot-") || !strings.HasSuffix(got, ".png") {
		t.Errorf("a pasted picture is named %q", got)
	}
}

// A folder is made only in the project, never through a link the sandbox
// left on the way.
func TestMakeDirStaysInTheProject(t *testing.T) {
	project := t.TempDir()
	if err := MakeDir(project, filepath.Join(project, ".spark", "shots")); err != nil {
		t.Fatal(err)
	}
	if err := MakeDir(project, filepath.Dir(project)); err == nil {
		t.Fatal("a folder outside the project was made")
	}
	outside := t.TempDir()
	link := filepath.Join(project, "pictures")
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, outside).CombinedOutput(); err != nil {
			t.Skipf("no junction: %v %s", err, out)
		}
	} else if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	if err := MakeDir(project, filepath.Join(link, "shots")); err == nil || !strings.Contains(err.Error(), "does not follow it") {
		t.Fatalf("through a link: %v", err)
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Fatalf("something was made outside the project: %v", entries)
	}
}
