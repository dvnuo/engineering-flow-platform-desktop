package desktop

import (
	"os"
	"path/filepath"
	"testing"
)

// Project folders go where Lorica shares folders from: C:\workspace on
// Windows, the workspace folder in the member's home on a Mac.
func TestProjectsGoWhereLoricaSharesFolders(t *testing.T) {
	if got := projectsRoot("windows-amd64"); got != `C:\workspace` {
		t.Errorf("on Windows: %q", got)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home folder here")
	}
	if got, want := projectsRoot("darwin-arm64"), filepath.Join(home, "workspace"); got != want {
		t.Errorf("on a Mac: %q, want %q", got, want)
	}
}

// A project folder must be a folder inside the root, not the root itself.
func TestAProjectFolderIsInsideTheRoot(t *testing.T) {
	root := t.TempDir()
	cases := map[string]bool{
		filepath.Join(root, "QA"):              true,
		filepath.Join(root, "team", "QA"):      true,
		root:                                   false,
		filepath.Join(root, "..", "elsewhere"): false,
		"QA":                                   false,
	}
	for folder, ok := range cases {
		_, err := workspaceIn(root, folder)
		if (err == nil) != ok {
			t.Errorf("%s: %v", folder, err)
		}
	}
}
