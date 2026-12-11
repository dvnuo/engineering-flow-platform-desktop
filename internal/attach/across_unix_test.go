//go:build unix

package attach

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"syscall"
	"testing"
	"time"
)

// A pipe is not waited at, wherever it lies: what is to be copied, a file in
// a folder that is copied, the folder a copy goes into.
func TestAPipeIsNotWaitedAt(t *testing.T) {
	from, to := t.TempDir(), t.TempDir()
	writeFiles(t, from, map[string]string{"tree/a.txt": "a"})
	for _, pipe := range []string{filepath.Join(from, "pipe"), filepath.Join(from, "tree", "pipe"), filepath.Join(to, "piped")} {
		if err := syscall.Mkfifo(pipe, 0o644); err != nil {
			t.Skip("no pipe can be made here:", err)
		}
		// A read that waits at it when the test ends is let go.
		t.Cleanup(func() {
			if f, err := os.OpenFile(pipe, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
				f.Close()
			}
		})
	}
	// A socket does not open at all, and is no file either.
	if l, err := net.Listen("unix", filepath.Join(from, "sock")); err == nil {
		defer l.Close()
		if name, _, err := Across(ProjectAt(from), "sock", ProjectAt(to), "uploads"); !errors.Is(err, ErrNotFile) {
			t.Errorf("a socket was copied as %q, %v", name, err)
		}
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		if f, info, err := Open(ProjectAt(from), "pipe"); err != nil || info.Mode().IsRegular() {
			t.Errorf("a pipe opens as %v, %v", info, err)
		} else {
			f.Close()
		}
		if name, _, err := Across(ProjectAt(from), "pipe", ProjectAt(to), "uploads"); !errors.Is(err, ErrNotFile) {
			t.Errorf("a pipe was copied as %q, %v", name, err)
		}
		if name, _, err := Across(ProjectAt(from), "tree", ProjectAt(to), "uploads"); err != nil || name != "tree" {
			t.Errorf("a folder with a pipe in it: %q, %v", name, err)
		}
		if name, _, err := Across(ProjectAt(from), "tree", ProjectAt(to), "piped"); !errors.Is(err, ErrNotFolder) {
			t.Errorf("copied into a pipe as %q, %v", name, err)
		}
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("a copy waits at a pipe")
	}
	if have := tree(t, filepath.Join(to, "uploads")); !reflect.DeepEqual(have, []string{"tree/", "tree/a.txt"}) {
		t.Fatalf("copied %v", have)
	}
}
