package hosttools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A picture goes where the assistant names it in the project, as a PNG, or
// among the pictures Spark keeps, where the oldest go.
func TestPicturesGoOnlyIntoTheProjectAndOldOnesGo(t *testing.T) {
	project := t.TempDir()
	c := BuiltinCall{Dir: project, Workspace: project}
	saved, err := c.SaveShot("", "app-", []byte("png"))
	if err != nil || !strings.HasPrefix(saved, "/workspace/.spark/shots/app-") || !strings.HasSuffix(saved, ".png") {
		t.Fatalf("kept by Spark: %q %v", saved, err)
	}
	if saved, err := c.SaveShot("out/page.png", "app-", []byte("png")); err != nil || saved != "/workspace/out/page.png" {
		t.Fatalf("named: %q %v", saved, err)
	}
	if text, _ := os.ReadFile(filepath.Join(project, "out", "page.png")); string(text) != "png" {
		t.Fatalf("the named picture holds %q", text)
	}
	if _, err := c.SaveShot("page.jpg", "app-", []byte("png")); err == nil || !strings.Contains(err.Error(), ".png") {
		t.Fatalf("not a PNG: %v", err)
	}
	if _, err := c.SaveShot("../page.png", "app-", []byte("png")); err == nil || !strings.Contains(err.Error(), "not in /workspace") {
		t.Fatalf("outside the project: %v", err)
	}

	shots := filepath.Join(project, ".spark", "shots")
	entries, _ := os.ReadDir(shots)
	for _, e := range entries {
		_ = os.Remove(filepath.Join(shots, e.Name()))
	}
	for i := 0; i < 5; i++ {
		name := filepath.Join(shots, "app-2026120"+string(rune('1'+i))+"-120000.png")
		if err := os.WriteFile(name, []byte("png"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(filepath.Join(shots, "mine.png"), []byte("kept"), 0o644)
	pruneShots(shots, "app-", 3)
	entries, _ = os.ReadDir(shots)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if strings.Join(names, ",") != "app-20261203-120000.png,app-20261204-120000.png,app-20261205-120000.png,mine.png" {
		t.Fatalf("kept: %v", names)
	}
}
