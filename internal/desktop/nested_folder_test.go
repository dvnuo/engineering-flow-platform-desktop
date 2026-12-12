package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/store"
)

// An assistant's project folder may lie in another's. The outer sandbox can
// then put a link in place of the inner folder; what an errand copies and
// what the roster quotes are read and written through the outer folder, so
// the link does not take them out of it.
func TestANestedProjectFolderMadeALinkOutIsNotFollowed(t *testing.T) {
	a, lead, _ := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	team := filepath.Join(lead, "team")
	if _, _, err := a.data().UpdateAgent("hand", func(x *store.Agent) { x.Workspace = team }); err != nil {
		t.Fatal(err)
	}
	writeFiles(t, lead, map[string]string{"todo.md": "t", "team/README.md": "# Team\n\nOur own words.\n", "team/notes.txt": "n"})
	e := errandOf(t, a)

	// As a folder, the inner project is what it was.
	if list := a.roster("lead"); !strings.Contains(list, "its README begins: Team: Our own words.") {
		t.Fatalf("the README of a project folder in another is not quoted:\n%s", list)
	}
	if out, errs, code := runAssistant(t, a, "lead", "", "fetch", e.ID, "notes.txt"); code != 0 || out != "/workspace/uploads/notes.txt\n" {
		t.Fatalf("fetch from a project folder in another: exit %d, %q, %q", code, out, errs)
	}

	// The outer sandbox puts a link to a folder of the member's in its place.
	outside := t.TempDir()
	writeFiles(t, outside, map[string]string{"secret.txt": "the member's", "README.md": "# Secrets\n\n" + standInToken + "\n"})
	if err := os.RemoveAll(team); err != nil {
		t.Fatal(err)
	}
	if !folderLink(t, outside, team) {
		t.Fatal("this computer makes no links to a folder here")
	}
	out, errs, code := runAssistant(t, a, "lead", "", "fetch", e.ID, "secret.txt")
	if code == 0 || !strings.Contains(errs, "hand's project folder leads out of the project folder that holds it, and Spark does not follow it") || strings.Contains(errs, outside) {
		t.Errorf("fetch through the link: exit %d, %q, %q", code, out, errs)
	}
	if _, err := os.Stat(filepath.Join(lead, "uploads", "secret.txt")); err == nil {
		t.Error("the member's file was fetched into the main assistant's folder")
	}
	out, errs, code = runAssistant(t, a, "lead", "Look.", "send", "hand", "--file", "todo.md")
	if code == 0 || !strings.Contains(errs, "its project folder leads out of the project folder that holds it, and Spark does not follow it") {
		t.Errorf("send through the link: exit %d, %q, %q", code, out, errs)
	}
	if found := holds(t, outside); strings.Join(found, ",") != "README.md,secret.txt" {
		t.Errorf("written outside the main assistant's folder: %v", found)
	}
	list, note := a.roster("lead"), a.mainNote("lead")
	if strings.Contains(list, "Secrets") || strings.Contains(note, "Secrets") || strings.Contains(list+note, "ghp_") {
		t.Errorf("the roster quotes a README out of the outer folder:\n%s\n%s", list, note)
	}
}

// The main assistant's project folder may be one the member reaches by a
// junction (the code kept on another drive), and another assistant's may lie
// in it. Sending the whole of the main assistant's folder to that one would
// copy it into itself, again and again: it is refused at once.
func TestAFolderIsNotSentIntoItselfThroughAJunction(t *testing.T) {
	a, _, _ := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	real := filepath.Join(t.TempDir(), "main")
	writeFiles(t, real, map[string]string{"todo.md": "t", "hand/notes.txt": "n"})
	link := filepath.Join(t.TempDir(), "main")
	if !folderLink(t, real, link) {
		t.Fatal("this computer makes no links to a folder here")
	}
	for name, folder := range map[string]string{"lead": link, "hand": filepath.Join(real, "hand")} {
		if _, _, err := a.data().UpdateAgent(name, func(x *store.Agent) { x.Workspace = folder }); err != nil {
			t.Fatal(err)
		}
	}
	start := time.Now()
	out, errs, code := runAssistant(t, a, "lead", "Look.", "send", "hand", "--file", "/workspace")
	if code == 0 || !strings.Contains(errs, "holds the project folder, so it cannot be copied into it") {
		t.Errorf("the main assistant's whole folder was sent into a folder in it: exit %d, %q, %q", code, out, errs)
	}
	if took := time.Since(start); took > 20*time.Second {
		t.Errorf("the refusal took %s", took)
	}
	if found := holds(t, filepath.Join(real, "hand")); strings.Join(found, ",") != "notes.txt,uploads" {
		t.Errorf("the other's folder holds %v", found)
	}
	if n := len(a.data().Errands()); n != 0 {
		t.Fatalf("an errand whose files did not arrive was handed over: %d", n)
	}
	// A file of it goes, through the junction the member reaches it by.
	out, errs, code = runAssistant(t, a, "lead", "Look.", "send", "hand", "--file", "todo.md")
	if code != 0 || !strings.Contains(out, "Handed to hand") {
		t.Errorf("send from a project folder reached by a junction: exit %d, %q, %q", code, out, errs)
	}
	if data, _ := os.ReadFile(filepath.Join(real, "hand", "uploads", "todo.md")); string(data) != "t" {
		t.Errorf("hand's uploads holds %v", holds(t, filepath.Join(real, "hand", "uploads")))
	}
	// With the other's folder written through the junction too, a file that
	// lies in it already is named where it is, not copied into it.
	if _, _, err := a.data().UpdateAgent("hand", func(x *store.Agent) { x.Workspace = filepath.Join(link, "hand") }); err != nil {
		t.Fatal(err)
	}
	out, errs, code = runAssistant(t, a, "lead", "Look again.", "send", "hand", "--file", "hand/notes.txt")
	if code != 0 || !strings.Contains(out, "Handed to hand") {
		t.Errorf("send of a file in the other's folder: exit %d, %q, %q", code, out, errs)
	}
	if found := holds(t, filepath.Join(real, "hand", "uploads")); strings.Join(found, ",") != "todo.md" {
		t.Errorf("a file already in hand's folder was copied into its uploads: %v", found)
	}
}
