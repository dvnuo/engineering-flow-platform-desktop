package hosttools

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

// The agent's server reads the tools' file at any moment, while Spark may be
// writing it: it reads the file as it was or as it is, whole, never an empty
// or a cut-short one.
func TestTheToolsFileIsNeverReadHalfWritten(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("on Windows the file is written in place, and a reader can find it empty for a moment (TestTheToolsFileIsAlwaysOpened)")
	}
	folder := filepath.Join(t.TempDir(), ".spark")
	commands := []Command{{Name: "jira", About: "Jira issues, searches and comments"}}
	note := "## What the member asked you to remember\n\n" + strings.Repeat("- [ab12] Totals are rounded to the nearest hundred.\n", 100)
	if err := WriteCommands(folder, commands, note); err != nil {
		t.Fatal(err)
	}
	whole, err := os.ReadFile(filepath.Join(folder, ToolsFile))
	if err != nil {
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
	const reads = 20000
	empty, short := 0, 0
	for range reads {
		data, err := os.ReadFile(filepath.Join(folder, ToolsFile))
		switch {
		case err != nil:
			t.Fatal(err)
		case len(data) == 0:
			empty++
		case len(data) < len(whole):
			short++
		}
	}
	stop.Store(true)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if empty > 0 || short > 0 {
		t.Errorf("of %d reads while the file was written again, %d found it empty and %d cut short (whole it is %d bytes)", reads, empty, short, len(whole))
	}
	// Nothing is left beside it.
	entries, _ := os.ReadDir(folder)
	for _, e := range entries {
		if e.Name() != ToolsFile && e.Name() != BinDir && e.Name() != RequestsDir {
			t.Errorf("left in the folder: %s", e.Name())
		}
	}
}
