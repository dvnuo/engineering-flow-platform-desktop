package hosttools

import (
	"path/filepath"
	"testing"
)

func TestABuiltinNamesPathsAsTheSandboxDoes(t *testing.T) {
	project := t.TempDir()
	c := BuiltinCall{Dir: filepath.Join(project, "apps"), Workspace: project}
	for guest, want := range map[string]string{
		"/workspace/apps/a": filepath.Join(project, "apps", "a"),
		"a":                 filepath.Join(project, "apps", "a"),
		"../..wip":          filepath.Join(project, "..wip"),
	} {
		if got, ok := c.Host(guest); !ok || got != want {
			t.Errorf("Host(%q) = %q %v, want %q", guest, got, ok, want)
		}
	}
	for _, out := range []string{"../..", "/etc/passwd"} {
		if got, ok := c.Host(out); ok {
			t.Errorf("Host(%q) = %q, which is outside", out, got)
		}
	}
	for host, want := range map[string]string{
		project:                                   "/workspace",
		filepath.Join(project, "apps", "a"):       "/workspace/apps/a",
		filepath.Join(project, "..wip", "x"):      "/workspace/..wip/x",
		filepath.Join(filepath.Dir(project), "x"): filepath.Join(filepath.Dir(project), "x"),
	} {
		if got := c.Guest(host); got != want {
			t.Errorf("Guest(%q) = %q, want %q", host, got, want)
		}
	}
}
