package desktop

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"engineering-flow-platform-spark/internal/chat"
	"engineering-flow-platform-spark/internal/hosttools"
)

// Two changes of the notes at once, one from the assistant's shell and one
// from the page: when both have returned, the file the model is given on
// every turn holds both, and once both are forgotten it holds neither. Each
// change writes the whole file from what it reads, so the writer that read
// first must not write last.
func TestTwoNoteChangesAtOnceBothReachTheFile(t *testing.T) {
	a, lead, _ := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	membersTurn(t, a) // the shell's changes are asked for in a turn of the member's
	tools := filepath.Join(lead, chat.FolderName, hosttools.ToolsFile)
	has := func(words string) bool {
		data, err := os.ReadFile(tools)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Contains(string(data), words)
	}
	const rounds = 200
	missing, kept := 0, 0
	for i := range rounds {
		page := "The page's note of round " + strconv.Itoa(i) + "."
		shell := "The shell's note of round " + strconv.Itoa(i) + "."
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			if _, err := a.AddNote(page); err != nil {
				t.Error(err)
			}
		}()
		go func() {
			defer wg.Done()
			if _, errs, code := runMemory(t, a, "lead", "add", shell); code != 0 {
				t.Errorf("efp memory add: %d %q", code, errs)
			}
		}()
		wg.Wait()
		if !has(page) || !has(shell) {
			missing++
			if missing == 1 {
				t.Logf("round %d: both kept, the file has the page's %v and the shell's %v", i, has(page), has(shell))
			}
		}
		var ids [2]string
		for _, n := range a.ListNotes() {
			switch n.Text {
			case page:
				ids[0] = n.ID
			case shell:
				ids[1] = n.ID
			}
		}
		wg.Add(2)
		go func() {
			defer wg.Done()
			if err := a.ForgetNote(ids[0]); err != nil {
				t.Error(err)
			}
		}()
		go func() {
			defer wg.Done()
			if _, errs, code := runMemory(t, a, "lead", "forget", ids[1]); code != 0 {
				t.Errorf("efp memory forget: %d %q", code, errs)
			}
		}()
		wg.Wait()
		if has(page) || has(shell) {
			kept++
			if kept == 1 {
				t.Logf("round %d: both forgotten, the file still has the page's %v and the shell's %v", i, has(page), has(shell))
			}
		}
	}
	if missing > 0 || kept > 0 {
		t.Errorf("of %d rounds, %d left a kept note out of the file and %d left a forgotten one in it", rounds, missing, kept)
	}
}
