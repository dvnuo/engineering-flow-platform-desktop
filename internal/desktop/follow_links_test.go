package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"engineering-flow-platform-spark/internal/store"
)

// A project folder, and what lies in it, is reached through the links and
// junctions on the way, which the system follows: on Windows too, where Go
// follows no junction of its own accord. What leads out of the project
// folder is still not read.

// A project folder that the member reaches by a link or a junction (the code
// kept on another drive) is the project: its README is quoted as before.
func TestTheRosterQuotesTheREADMEOfAProjectFolderReachedByALink(t *testing.T) {
	a, _, _ := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	real, billing := t.TempDir(), filepath.Join(t.TempDir(), "billing")
	writeFiles(t, real, map[string]string{"README.md": "# Billing\n\nInvoices.\n"})
	if !folderLink(t, real, billing) {
		t.Skip("this computer makes no links here")
	}
	if _, _, err := a.data().UpdateAgent("hand", func(x *store.Agent) { x.Workspace = billing }); err != nil {
		t.Fatal(err)
	}
	list, note := a.roster("lead"), a.mainNote("lead")
	if !strings.Contains(list, "its README begins: Billing: Invoices.") || !strings.Contains(note, "(its README begins “Billing: Invoices.”)") {
		t.Errorf("the README of a project folder reached by a link is not quoted:\n%s\n%s", list, note)
	}
}

// A link or a junction that stays in a project folder is followed for an
// errand's files, and so is one the member reaches the project folder by; one
// that leads out of it is not.
func TestAnErrandsFilesAreReadThroughALinkThatStaysInTheProject(t *testing.T) {
	a, lead, hand := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	e := errandOf(t, a)
	outside := t.TempDir()
	writeFiles(t, outside, map[string]string{"secret.txt": "the member's"})
	writeFiles(t, hand, map[string]string{"docs/intro.md": "i"})
	writeFiles(t, lead, map[string]string{"notes/todo.md": "t"})
	// The other's project folder by a link, and links in both projects.
	billing := filepath.Join(t.TempDir(), "billing")
	if !folderLink(t, hand, billing) || !folderLink(t, filepath.Join(hand, "docs"), filepath.Join(hand, "alias")) ||
		!folderLink(t, outside, filepath.Join(hand, "away")) || !folderLink(t, filepath.Join(lead, "notes"), filepath.Join(lead, "mine")) {
		t.Fatal("this computer makes no links here")
	}
	if _, _, err := a.data().UpdateAgent("hand", func(x *store.Agent) { x.Workspace = billing }); err != nil {
		t.Fatal(err)
	}
	out, errs, code := runAssistant(t, a, "lead", "", "fetch", e.ID, "alias/intro.md", "alias")
	// A folder is copied under the name of the folder the link leads to.
	if code != 0 || out != "/workspace/uploads/intro.md\n/workspace/uploads/docs/\n" {
		t.Errorf("fetch through a link in the project: exit %d, %q, %q", code, out, errs)
	}
	if out, errs, code := runAssistant(t, a, "lead", "", "fetch", e.ID, "away/secret.txt"); code == 0 || !strings.Contains(errs, "is not in hand's /workspace, or leads out of it") {
		t.Errorf("fetch through a link out of the project: exit %d, %q, %q", code, out, errs)
	}
	out, errs, code = runAssistant(t, a, "lead", "Look.", "send", "hand", "--file", "mine/todo.md")
	if code != 0 || !strings.Contains(out, "Handed to hand") {
		t.Errorf("send through a link in the project: exit %d, %q, %q", code, out, errs)
	}
	if data, _ := os.ReadFile(filepath.Join(hand, "uploads", "todo.md")); string(data) != "t" {
		t.Errorf("hand's uploads holds %v", holds(t, filepath.Join(hand, "uploads")))
	}
}
