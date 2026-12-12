package hosttools

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// The agent's server reads the tools' file at any moment, while Spark may be
// writing it: on every system the file can be opened then. On Windows a
// reader that opens it while it is replaced by a rename is refused ("being
// used by another process"), so there it is written in place.
func TestTheToolsFileIsAlwaysOpened(t *testing.T) {
	folder := filepath.Join(t.TempDir(), ".spark")
	commands := []Command{{Name: "jira", About: "Jira issues, searches and comments"}}
	note := "## What the member asked you to remember\n\n" + strings.Repeat("- [ab12] Totals are rounded to the nearest hundred.\n", 100)
	if err := WriteCommands(folder, commands, note); err != nil {
		t.Fatal(err)
	}
	var stop atomic.Bool
	done := make(chan error)
	go func() {
		for !stop.Load() {
			if err := WriteCommands(folder, commands, note); err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	const reads = 5000
	refused, first := 0, ""
	for range reads {
		if _, err := os.ReadFile(filepath.Join(folder, ToolsFile)); err != nil {
			if refused++; first == "" {
				first = err.Error()
			}
		}
	}
	stop.Store(true)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if refused > 0 {
		t.Errorf("of %d reads while the file was written again, %d could not open it: %s", reads, refused, first)
	}
}
