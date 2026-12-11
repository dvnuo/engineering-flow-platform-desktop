package attach

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A file that is there and does not open is not said to be missing: the
// error says why it did not open, with no path of this computer.
func TestAFileThatDoesNotOpenIsNotSaidToBeMissing(t *testing.T) {
	from, to := t.TempDir(), t.TempDir()
	writeFiles(t, from, map[string]string{"locked.txt": "x"})
	locked := filepath.Join(from, "locked.txt")
	if runtime.GOOS == "windows" {
		user := os.Getenv("USERNAME")
		if out, err := exec.Command("icacls", locked, "/deny", user+":(R)").CombinedOutput(); err != nil {
			t.Fatalf("icacls: %v %s", err, out)
		}
		t.Cleanup(func() { _ = exec.Command("icacls", locked, "/remove:d", user).Run() })
	} else {
		if os.Geteuid() == 0 {
			t.Skip("root reads every file")
		}
		if err := os.Chmod(locked, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(locked, 0o644) })
	}
	_, _, err := Across(ProjectAt(from), "locked.txt", ProjectAt(to), "uploads")
	var notOpened *NotOpened
	if errors.Is(err, ErrNotThere) || !errors.As(err, &notOpened) || !errors.Is(err, os.ErrPermission) {
		t.Fatalf("a file nobody may read: %v", err)
	}
	if msg := err.Error(); !strings.HasPrefix(msg, "locked.txt could not be opened: ") || strings.Contains(msg, from) {
		t.Errorf("it says %q", msg)
	}
	if _, _, err := Across(ProjectAt(from), "gone.txt", ProjectAt(to), "uploads"); !errors.Is(err, ErrNotThere) || errors.As(err, &notOpened) {
		t.Errorf("a file that is not there: %v", err)
	}
}
