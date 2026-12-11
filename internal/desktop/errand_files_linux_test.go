package desktop

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"golang.org/x/sys/unix"
)

// The sandbox may put a link where a folder was a moment ago, again and
// again, while Spark copies. However the two fall together, nothing is
// written outside the project and nothing is read from outside it.
//
// The folder and the link change places in one step (Linux's exchange of two
// names), so there is no moment when neither is there.
func TestALinkPutInTheWayWhileAnErrandsFilesAreCopied(t *testing.T) {
	a, lead, hand := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	e := errandOf(t, a)
	outside := t.TempDir()
	const secret = "the member's own"
	writeFiles(t, outside, map[string]string{"secret/key.txt": secret})
	writeFiles(t, hand, map[string]string{"x.desktop": "x", "tree/sub/key.txt": "the project's"})
	stolen := filepath.Join(outside, "stolen")
	if err := os.Mkdir(stolen, 0o755); err != nil {
		t.Fatal(err)
	}
	uploads := filepath.Join(lead, "uploads")
	if err := os.Mkdir(uploads, 0o755); err != nil {
		t.Fatal(err)
	}
	// Beside each folder, a link out of the project under another name.
	pairs := [][2]string{{uploads, stolen}, {filepath.Join(hand, "tree", "sub"), filepath.Join(outside, "secret")}}
	for _, p := range pairs {
		if err := os.Symlink(p[1], p[0]+".swap"); err != nil {
			t.Fatal(err)
		}
		if err := unix.Renameat2(unix.AT_FDCWD, p[0], unix.AT_FDCWD, p[0]+".swap", unix.RENAME_EXCHANGE); err != nil {
			t.Skip("this system does not exchange two names:", err)
		}
		if err := unix.Renameat2(unix.AT_FDCWD, p[0], unix.AT_FDCWD, p[0]+".swap", unix.RENAME_EXCHANGE); err != nil {
			t.Fatal(err)
		}
	}
	var stop atomic.Bool
	var swaps atomic.Int64
	done := make(chan struct{})
	go func() {
		defer close(done)
		for !stop.Load() {
			for _, p := range pairs {
				if unix.Renameat2(unix.AT_FDCWD, p[0], unix.AT_FDCWD, p[0]+".swap", unix.RENAME_EXCHANGE) == nil {
					swaps.Add(1)
				}
			}
		}
	}()
	copied := 0
	for range 300 {
		if _, _, code := runAssistant(t, a, "lead", "", "fetch", e.ID, "x.desktop", "tree"); code == 0 {
			copied++
		}
	}
	stop.Store(true)
	<-done
	t.Logf("%d of 300 fetches went through, over %d exchanges", copied, swaps.Load())
	if found := holds(t, stolen); len(found) != 0 {
		t.Fatalf("a fetch wrote outside the project: %v", found[:min(len(found), 5)])
	}
	err := filepath.WalkDir(lead, func(path string, d os.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		if data, _ := os.ReadFile(path); string(data) == secret {
			t.Fatalf("a file from outside the project was fetched: %s", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
