//go:build unix

package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// pipeAt makes a pipe that nobody writes to. A read that waits at it when
// the test ends is let go.
func pipeAt(t *testing.T, path string) {
	t.Helper()
	if err := syscall.Mkfifo(path, 0o644); err != nil {
		t.Skip("no pipe can be made here:", err)
	}
	t.Cleanup(func() {
		if f, err := os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
			f.Close()
		}
	})
}

// within10s runs what must not wait, and fails when it does.
func within10s(t *testing.T, what string, run func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); run() }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatalf("%s waits at a pipe", what)
	}
}

func TestAPipeIsNotCopiedForAnErrand(t *testing.T) {
	a, lead, hand := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	e := errandOf(t, a)
	writeFiles(t, hand, map[string]string{"tree/a.txt": "a"})
	writeFiles(t, lead, map[string]string{"tree/a.txt": "a"})
	for _, project := range []string{lead, hand} {
		pipeAt(t, filepath.Join(project, "pipe"))
		pipeAt(t, filepath.Join(project, "tree", "pipe"))
	}
	within10s(t, "efp assistant fetch", func() {
		if out, errs, code := runAssistant(t, a, "lead", "", "fetch", e.ID, "pipe"); code == 0 || !strings.Contains(errs, "pipe is neither a file nor a folder") {
			t.Errorf("a pipe was fetched: exit %d, %q, %q", code, out, errs)
		}
		// In a folder it is left out, as a link is.
		if out, errs, code := runAssistant(t, a, "lead", "", "fetch", e.ID, "tree"); code != 0 || out != "/workspace/uploads/tree/\n" {
			t.Errorf("a folder with a pipe in it: exit %d, %q, %q", code, out, errs)
		}
	})
	if got := holds(t, filepath.Join(lead, "uploads")); strings.Join(got, " ") != "tree tree/a.txt" {
		t.Errorf("fetched: %v", got)
	}
	within10s(t, "efp assistant send", func() {
		if out, errs, code := runAssistant(t, a, "lead", "Look.", "send", "hand", "--file", "pipe"); code == 0 || !strings.Contains(errs, "/workspace/pipe is neither a file nor a folder") {
			t.Errorf("a pipe was sent: exit %d, %q, %q", code, out, errs)
		}
	})
	if n := len(a.data().Errands()); n != 1 {
		t.Errorf("an errand whose file is a pipe was handed over: %d errands", n)
	}
	// A pipe where the uploads folder should be is no folder.
	if err := os.RemoveAll(filepath.Join(lead, "uploads")); err != nil {
		t.Fatal(err)
	}
	pipeAt(t, filepath.Join(lead, "uploads"))
	within10s(t, "efp assistant fetch into a pipe", func() {
		if out, errs, code := runAssistant(t, a, "lead", "", "fetch", e.ID, "tree"); code == 0 || !strings.Contains(errs, "/workspace/uploads is a link or not a folder") {
			t.Errorf("fetched into a pipe: exit %d, %q, %q", code, out, errs)
		}
	})
}
