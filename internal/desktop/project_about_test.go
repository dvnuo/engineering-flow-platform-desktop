package desktop

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"engineering-flow-platform-spark/internal/chat"
	"engineering-flow-platform-spark/internal/hosttools"
)

// What the roster quotes of another assistant's README is that project's
// own: a README that leads out of the project, by a link of its own or of a
// folder on the way, is not read.
func TestTheRosterQuotesAREADMEOfTheProjectOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a link needs a right of its own on Windows")
	}
	a, lead, hand := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	const token = "https://alice:ghp_0123456789abcdefghijklmnopqrstuvwxyzAB@github.com"
	outside := t.TempDir()
	writeFiles(t, outside, map[string]string{".git-credentials": token + "\n", "docs/README.md": "# Secrets\n\n" + token + "\n"})
	writeFiles(t, hand, map[string]string{"docs/intro.md": "# Billing\n\nInvoices.\n"})
	readme := filepath.Join(hand, "README.md")
	link := func(target string) {
		t.Helper()
		_ = os.Remove(readme)
		if err := os.Symlink(target, readme); err != nil {
			t.Fatal(err)
		}
	}
	told := func() (string, string) { return a.roster("lead"), a.mainNote("lead") }

	// Out of the project: by its full path, by a relative one as the sandbox
	// would write it, and through a folder of the project that is a link.
	if err := os.Symlink(filepath.Join(outside, "docs"), filepath.Join(hand, "away")); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{
		filepath.Join(outside, ".git-credentials"),
		filepath.Join("..", filepath.Base(outside), ".git-credentials"),
		filepath.Join("away", "README.md"),
	} {
		link(target)
		list, note := told()
		if strings.Contains(list, "ghp_") || strings.Contains(list, "README begins") {
			t.Errorf("efp assistant list quotes a README that leads to %s:\n%s", target, list)
		}
		if strings.Contains(note, "ghp_") || strings.Contains(note, "README begins") {
			t.Errorf("the note quotes a README that leads to %s:\n%s", target, note)
		}
	}
	// Nor is what is written into the main assistant's folder.
	connected(t, a, "lead")
	if note, err := os.ReadFile(filepath.Join(lead, chat.FolderName, hosttools.ToolsFile)); err != nil || strings.Contains(string(note), "ghp_") {
		t.Errorf("the note in the main assistant's folder (%v):\n%s", err, note)
	}

	// A link that stays in the project is read, by either kind of path.
	for _, target := range []string{filepath.Join("docs", "intro.md"), filepath.Join(hand, "docs", "intro.md")} {
		link(target)
		list, note := told()
		if !strings.Contains(list, "its README begins: Billing: Invoices.") || !strings.Contains(note, "(its README begins “Billing: Invoices.”)") {
			t.Errorf("a README that leads to %s in the project is not quoted:\n%s\n%s", target, list, note)
		}
	}

	// A README that is a folder is passed over for the next name.
	if err := os.Remove(readme); err != nil {
		t.Fatal(err)
	}
	writeFiles(t, hand, map[string]string{"README.md/x": "x", "README.txt": "Payments.\n"})
	if list, _ := told(); !strings.Contains(list, "its README begins: Payments.") {
		t.Errorf("the README after a folder of that name:\n%s", list)
	}
}
