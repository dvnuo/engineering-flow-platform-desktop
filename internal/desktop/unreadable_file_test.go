package desktop

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// unreadable has nobody read a file any more, until the test ends.
func unreadable(t *testing.T, path string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		user := os.Getenv("USERNAME")
		if out, err := exec.Command("icacls", path, "/deny", user+":(R)").CombinedOutput(); err != nil {
			t.Fatalf("icacls: %v %s", err, out)
		}
		t.Cleanup(func() { _ = exec.Command("icacls", path, "/remove:d", user).Run() })
		return
	}
	if os.Geteuid() == 0 {
		t.Skip("root reads every file")
	}
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o644) })
}

// A file that is there and cannot be opened is not said to be missing: the
// model would look for another path, or tell the member it is not there.
func TestAFileThatCannotBeOpenedIsNotSaidToBeMissing(t *testing.T) {
	a, lead, hand := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	e := errandOf(t, a)
	writeFiles(t, hand, map[string]string{"locked.txt": "x"})
	writeFiles(t, lead, map[string]string{"locked.txt": "x"})
	unreadable(t, filepath.Join(hand, "locked.txt"))
	unreadable(t, filepath.Join(lead, "locked.txt"))
	out, errs, code := runAssistant(t, a, "lead", "", "fetch", e.ID, "locked.txt")
	if code == 0 || !strings.Contains(errs, "efp assistant fetch: locked.txt could not be opened: ") || strings.Contains(errs, hand) {
		t.Errorf("fetch: exit %d, %q, %q", code, out, errs)
	}
	out, errs, code = runAssistant(t, a, "lead", "Look.", "send", "hand", "--file", "locked.txt")
	if code == 0 || !strings.Contains(errs, "into hand's project: /workspace/locked.txt could not be opened: ") || strings.Contains(errs, lead) {
		t.Errorf("send: exit %d, %q, %q", code, out, errs)
	}
}
