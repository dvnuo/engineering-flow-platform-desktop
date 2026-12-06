package hosttools

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestInspectImageCommandsThatAreNotRun(t *testing.T) {
	for _, args := range [][]string{
		{"inspect", "--config", "members-own.yaml", "--image", "a.png"},
		{"--config=members-own.yaml", "models"},
		{"auth", "login", "--provider", "ai_platform"},
		{"auth", "logout", "--yes"},
		{"--format", "json", "auth", "login"},
		{"AUTH", "LOGIN"},
		{"auth", "--provider", "ai_platform", "login", "--username", "someone", "--password", "x"},
		{"auth", "--usercase", "y", "logout", "--yes"},
	} {
		if why := refusedCommand("inspect-image", args); why == "" {
			t.Errorf("inspect-image %s is run", strings.Join(args, " "))
		}
	}
	for _, args := range [][]string{
		nil,
		{"inspect", "--image", "shot.png", "--prompt", "auth login screen: what does it say?", "--json"},
		{"inspect", "--image=shot.png", "--prompt=auth logout"},
		{"auth", "status", "--json"},
		{"auth", "test", "--json"},
		{"models", "--json"},
		{"help", "llm", "--json"},
		{"version"},
	} {
		if why := refusedCommand("inspect-image", args); why != "" {
			t.Errorf("inspect-image %s is refused: %s", strings.Join(args, " "), why)
		}
	}
}

func TestInspectImageStaysInTheProjectFolder(t *testing.T) {
	workspace := t.TempDir()
	dir := filepath.Join(workspace, "sub")
	outside := filepath.Join(t.TempDir(), "secret.png")
	for _, args := range [][]string{
		{"inspect", "--image", outside, "--prompt", "what is it"},
		{"inspect", "--image=" + outside},
		{"inspect", outside, "--prompt", "what is it"},
		{"inspect", "--image", "../../x.png"},
		{"inspect", "--image", "shot.png", "--prompt-file", outside},
		{"inspect", "--image", "shot.png", "--prompt", "x", "--out", outside},
		{"inspect", "--image", "shot.png", "--out=" + filepath.Join(filepath.Dir(workspace), "Startup", "x.bat")},
	} {
		if got := inspectImageOutside(args, dir, workspace); got == "" {
			t.Errorf("inspect-image %s stays inside", strings.Join(args, " "))
		}
	}
	if runtime.GOOS == "windows" {
		if got := inspectImageOutside([]string{"inspect", "--image", `\Users\m\Pictures\x.png`}, dir, workspace); got == "" {
			t.Error("a path from the drive's root stays inside")
		}
	}
	for _, args := range [][]string{
		{"inspect", "--image", "shot.png", "--prompt", "/approve? C: drive is full, see ../logs", "--json"},
		{"inspect", "--image", filepath.Join(workspace, "uploads", "shot@2x.png"), "--prompt=/etc/passwd is in the picture"},
		{"inspect", "--image", "../shot.png", "--model", "gpt-6-luna", "--reasoning", "high", "--preset", "ui", "--timeout", "60"},
		{"inspect", "shot.png", "--out", "result.json", "--prompt-file", "task.txt", "--format", "/json"},
		{"auth", "status", "--json"},
	} {
		if got := inspectImageOutside(args, dir, workspace); got != "" {
			t.Errorf("inspect-image %s is refused for %q", strings.Join(args, " "), got)
		}
	}

	// A link the sandbox made in the project folder counts as outside,
	// wherever it leads: a symbolic link, or on Windows a junction.
	away := t.TempDir()
	if err := os.WriteFile(filepath.Join(away, "secret.png"), []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	link(t, away, filepath.Join(workspace, "away"))
	for _, path := range []string{"../away/secret.png", filepath.Join(workspace, "away", "secret.png"), "../away/new/out.json"} {
		if got := inspectImageOutside([]string{"inspect", "--image", path}, dir, workspace); got == "" {
			t.Errorf("%s stays inside", path)
		}
	}
	if got := inspectImageOutside([]string{"inspect", "--image", "../not-yet/out.json"}, dir, workspace); got != "" {
		t.Errorf("a file still to be written is refused for %q", got)
	}
}

// link makes a link at path to the folder target: a symbolic link, or where
// that takes a privilege this account lacks (Windows), a junction.
func link(t *testing.T, target, path string) {
	t.Helper()
	err := os.Symlink(target, path)
	if err != nil && runtime.GOOS == "windows" {
		var out []byte
		out, err = exec.Command("cmd", "/c", "mklink", "/J", path, target).CombinedOutput()
		if err != nil {
			err = fmt.Errorf("%v: %s", err, out)
		}
	}
	if err != nil {
		t.Fatalf("no link: %v", err)
	}
}
