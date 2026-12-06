package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"testing"

	"engineering-flow-platform-spark/internal/chat"
	"engineering-flow-platform-spark/internal/store"
)

func attachApp(t *testing.T) (*App, string) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	project := t.TempDir()
	if err := st.PutAgent(store.Agent{Name: "demo", Workspace: project}); err != nil {
		t.Fatal(err)
	}
	return &App{main: st, hubs: map[string]*chat.Hub{}}, project
}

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

// A folder from outside the project is copied into its uploads folder without
// .git and node_modules, and a second copy gets a name of its own.
func TestAFolderFromOutsideIsCopiedIntoUploads(t *testing.T) {
	a, project := attachApp(t)
	source := filepath.Join(t.TempDir(), "specs")
	writeFiles(t, source, map[string]string{
		"a.md":                     "alpha",
		"deep/b.txt":               "beta",
		".git/config":              "[core]",
		"node_modules/x/index.js":  "x",
		"deep/node_modules/y/y.js": "y",
		"deep/.gitignore":          "*.log",
	})
	if err := os.Mkdir(filepath.Join(source, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := a.AttachPaths("demo", []string{source})
	if err != nil {
		t.Fatal(err)
	}
	if want := []Attachment{{Name: "specs", Path: "/workspace/uploads/specs/"}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	copied := filepath.Join(project, "uploads", "specs")
	want := []string{"a.md", "deep/", "deep/.gitignore", "deep/b.txt", "empty/"}
	if have := tree(t, copied); !reflect.DeepEqual(have, want) {
		t.Fatalf("copied %v, want %v", have, want)
	}
	if text, _ := os.ReadFile(filepath.Join(copied, "deep", "b.txt")); string(text) != "beta" {
		t.Fatalf("deep/b.txt holds %q", text)
	}
	again, err := a.AttachPaths("demo", []string{source})
	if err != nil {
		t.Fatal(err)
	}
	if len(again) != 1 || again[0].Path != "/workspace/uploads/specs-2/" {
		t.Fatalf("a second copy is %+v", again)
	}
}

// A folder in the project is named where it is, the project itself as
// /workspace, and a file from outside is still copied.
func TestAFolderInTheProjectIsNamedWhereItIs(t *testing.T) {
	a, project := attachApp(t)
	writeFiles(t, project, map[string]string{"docs/readme.md": "hi"})
	outside := filepath.Join(t.TempDir(), "note.txt")
	writeFiles(t, filepath.Dir(outside), map[string]string{"note.txt": "n"})
	got, err := a.AttachPaths("demo", []string{filepath.Join(project, "docs"), project, outside})
	if err != nil {
		t.Fatal(err)
	}
	want := []Attachment{
		{Name: "docs", Path: "/workspace/docs/"},
		{Name: filepath.Base(project), Path: "/workspace/"},
		{Name: "note.txt", Path: "/workspace/uploads/note.txt"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

// A folder that holds the project would be copied into itself: refused.
func TestAFolderHoldingTheProjectIsRefused(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	parent := t.TempDir()
	project := filepath.Join(parent, "project")
	writeFiles(t, parent, map[string]string{"project/keep.txt": "k", "other.txt": "o"})
	if err := st.PutAgent(store.Agent{Name: "demo", Workspace: project}); err != nil {
		t.Fatal(err)
	}
	a := &App{main: st, hubs: map[string]*chat.Hub{}}
	if _, err := a.AttachPaths("demo", []string{parent}); err == nil || !strings.Contains(err.Error(), "holds the project folder") {
		t.Fatalf("got %v, want a refusal", err)
	}
	if entries, _ := os.ReadDir(filepath.Join(project, "uploads")); len(entries) != 0 {
		t.Fatalf("uploads holds %d entries after a refusal", len(entries))
	}
}

// A folder over the limits is refused before anything is copied; what is left
// out does not count.
func TestAFolderOverTheLimitsIsRefused(t *testing.T) {
	items, bytes := maxFolderItems, maxFolderBytes
	t.Cleanup(func() { maxFolderItems, maxFolderBytes = items, bytes })
	a, project := attachApp(t)
	source := filepath.Join(t.TempDir(), "big")
	writeFiles(t, source, map[string]string{
		"one.txt": "12345", "two.txt": "12345", "sub/three.txt": "12345",
		"node_modules/a.js": strings.Repeat("x", 100), ".git/HEAD": strings.Repeat("x", 100),
	})

	maxFolderItems, maxFolderBytes = 3, 1000
	if _, err := a.AttachPaths("demo", []string{source}); err == nil || !strings.Contains(err.Error(), "more than 3 files and folders") {
		t.Fatalf("got %v, want too many", err)
	}
	maxFolderItems, maxFolderBytes = 100, 14
	if _, err := a.AttachPaths("demo", []string{source}); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Fatalf("got %v, want too large", err)
	}
	if entries, _ := os.ReadDir(filepath.Join(project, "uploads")); len(entries) != 0 {
		t.Fatalf("uploads holds %d entries after a refusal", len(entries))
	}
	maxFolderItems, maxFolderBytes = 4, 15
	if _, err := a.AttachPaths("demo", []string{source}); err != nil {
		t.Fatalf("a folder at the limits: %v", err)
	}
}

// A link inside a copied folder, a Windows junction included, is neither
// followed nor copied.
func TestALinkInAFolderIsLeftOut(t *testing.T) {
	a, project := attachApp(t)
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
	if _, err := a.AttachPaths("demo", []string{source}); err != nil {
		t.Fatal(err)
	}
	if have := tree(t, filepath.Join(project, "uploads", "linked")); !reflect.DeepEqual(have, []string{"plain.txt"}) {
		t.Fatalf("copied %v", have)
	}
}
