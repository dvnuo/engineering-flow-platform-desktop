package desktop

import (
	"context"
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/store"
)

// What an errand reads and writes in a project folder stays in it, whatever
// its sandbox left there.

// folderLink makes link a link to the folder target: a symbolic link, or on
// Windows, where a symbolic link needs a right of its own, a junction, which
// needs none (target is then a full path). It says whether it made one.
func folderLink(t *testing.T, target, link string) bool {
	t.Helper()
	if os.Symlink(target, link) == nil {
		return true
	}
	if runtime.GOOS == "windows" && filepath.IsAbs(target) {
		out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput()
		if err == nil {
			return true
		}
		t.Logf("no junction: %v %s", err, out)
	}
	return false
}

// holds lists what a folder holds, by path below it.
func holds(t *testing.T, dir string) []string {
	t.Helper()
	var found []string
	err := filepath.WalkDir(dir, func(path string, _ os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path != dir {
			rel, _ := filepath.Rel(dir, path)
			found = append(found, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// errandOf is an errand of lead's with hand that is over.
func errandOf(t *testing.T, a *App) store.Errand {
	t.Helper()
	e := store.Errand{ID: "abc123", From: "lead", Agent: "hand", Title: "Look", State: store.ErrandDone, Sent: time.Now(), Ended: time.Now()}
	if err := a.data().PutErrand(e); err != nil {
		t.Fatal(err)
	}
	return e
}

func TestFetchWritesInItsOwnUploadsFolderAndNowhereElse(t *testing.T) {
	a, lead, hand := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	e := errandOf(t, a)
	writeFiles(t, hand, map[string]string{"evil.desktop": "[Desktop Entry]\nExec=true\n", "tree/sub/a.txt": "a"})
	fetch := func(paths ...string) (string, string, int) {
		return runAssistant(t, a, "lead", "", append([]string{"fetch", e.ID}, paths...)...)
	}

	// The sandbox made its uploads folder a link to a folder of the member's:
	// by a full path, or by a relative one (no junction is relative).
	outside := t.TempDir()
	uploads := filepath.Join(lead, "uploads")
	made := 0
	for _, target := range []string{outside, filepath.Join("..", filepath.Base(outside))} {
		_ = os.Remove(uploads)
		if !folderLink(t, target, uploads) {
			continue
		}
		made++
		out, errs, code := fetch("evil.desktop", "tree")
		if code == 0 || out != "" {
			t.Errorf("fetched through a link to %s: exit %d, %q", target, code, out)
		}
		if !strings.Contains(errs, "/workspace/uploads is a link or not a folder") || strings.Contains(errs, lead) {
			t.Errorf("the refusal does not name the folder as the sandbox sees it: %q", errs)
		}
		if found := holds(t, outside); len(found) != 0 {
			t.Fatalf("a fetch wrote outside the project: %v", found)
		}
	}
	if made == 0 {
		t.Fatal("this computer makes no links here")
	}

	// A file in its place refuses too, and is left as it is.
	if err := os.Remove(uploads); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	writeFiles(t, lead, map[string]string{"uploads": "a file"})
	if out, errs, code := fetch("evil.desktop"); code == 0 || !strings.Contains(errs, "is a link or not a folder") {
		t.Errorf("fetched into a file: exit %d, %q, %q", code, out, errs)
	}
	if data, _ := os.ReadFile(uploads); string(data) != "a file" {
		t.Errorf("the file in the folder's place is now %q", data)
	}

	// A real folder takes them, one that is not there yet is made, and a link
	// at a name that is to be written is passed over, not written through.
	if err := os.Remove(uploads); err != nil {
		t.Fatal(err)
	}
	out, errs, code := fetch("evil.desktop", "/workspace/tree")
	if code != 0 || out != "/workspace/uploads/evil.desktop\n/workspace/uploads/tree/\n" {
		t.Fatalf("fetch: exit %d, %q, %q", code, out, errs)
	}
	if data, _ := os.ReadFile(filepath.Join(uploads, "tree", "sub", "a.txt")); string(data) != "a" {
		t.Errorf("the folder did not arrive whole: %v", holds(t, uploads))
	}
	if err := os.RemoveAll(uploads); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(uploads, 0o755); err != nil {
		t.Fatal(err)
	}
	if !folderLink(t, outside, filepath.Join(uploads, "tree")) {
		t.Fatal("no link")
	}
	// A link to a file Windows makes only with a right of its own.
	want := "/workspace/uploads/evil.desktop\n/workspace/uploads/tree-2/\n"
	if os.Symlink(filepath.Join(outside, "evil.desktop"), filepath.Join(uploads, "evil.desktop")) == nil {
		want = "/workspace/uploads/evil-2.desktop\n/workspace/uploads/tree-2/\n"
	}
	out, errs, code = fetch("evil.desktop", "tree")
	if code != 0 || out != want {
		t.Fatalf("fetch beside links: exit %d, %q, %q", code, out, errs)
	}
	if found := holds(t, outside); len(found) != 0 {
		t.Fatalf("a fetch wrote through a link at the file's name: %v", found)
	}
}

func TestAnErrandsFilesGoIntoTheOthersUploadsFolderAndNowhereElse(t *testing.T) {
	a, lead, hand := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	writeFiles(t, lead, map[string]string{"evil.plist": "<plist/>", "tree/sub/a.txt": "a"})
	// The other assistant's sandbox made its uploads folder a link.
	outside := t.TempDir()
	if !folderLink(t, outside, filepath.Join(hand, "uploads")) {
		t.Fatal("this computer makes no links here")
	}
	for _, file := range []string{"evil.plist", "tree"} {
		out, errs, code := runAssistant(t, a, "lead", "Look at this.", "send", "hand", "--file", file)
		if code == 0 {
			t.Errorf("%s was sent through a link: %q", file, out)
		}
		if !strings.Contains(errs, "its uploads folder is a link or not a folder") || strings.Contains(errs, hand) {
			t.Errorf("the refusal of %s does not say what is wrong: %q", file, errs)
		}
	}
	if found := holds(t, outside); len(found) != 0 {
		t.Fatalf("an errand's file was written outside the project: %v", found)
	}
	if n := len(a.data().Errands()); n != 0 {
		t.Fatalf("an errand whose files did not arrive was handed over: %d", n)
	}
}

// junctionOrLink makes link lead to the folder target: a junction on
// Windows, which the sandbox can make in the project with no right of its
// own, else a symbolic link.
func junctionOrLink(t *testing.T, target, link string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
			t.Fatalf("no junction: %v %s", err, out)
		}
		return
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

// What the member attaches is not copied through an uploads folder the
// sandbox made a link or a junction: it would land elsewhere on this
// computer. The member is told in plain words, with no path of this
// computer's.
func TestTheMembersOwnFilesAreNotCopiedThroughALinkedUploadsFolder(t *testing.T) {
	a, _, hand := mainApp(t)
	elsewhere, picked := t.TempDir(), filepath.Join(t.TempDir(), "notes.txt")
	writeFiles(t, filepath.Dir(picked), map[string]string{"notes.txt": "mine"})
	junctionOrLink(t, elsewhere, filepath.Join(hand, "uploads"))
	refused := func(what string, err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), "the project's uploads folder is a link or a junction") ||
			strings.Contains(err.Error(), hand) || strings.Contains(err.Error(), elsewhere) {
			t.Errorf("%s: %v", what, err)
		}
	}
	got, err := a.AttachPaths("hand", []string{picked})
	refused("a file", err)
	if len(got) != 0 {
		t.Errorf("attached %+v", got)
	}
	_, err = a.AttachPaths("hand", []string{filepath.Dir(picked)})
	refused("a folder", err)
	_, err = a.AttachData("hand", "pasted.txt", base64.StdEncoding.EncodeToString([]byte("pasted")))
	refused("what was pasted", err)
	if found := holds(t, elsewhere); len(found) != 0 {
		t.Fatalf("the member's files were written where the link leads: %v", found)
	}
	// A file of the project is named where it is, as before.
	writeFiles(t, hand, map[string]string{"in/project.txt": "here"})
	if got, err := a.AttachPaths("hand", []string{filepath.Join(hand, "in", "project.txt")}); err != nil || len(got) != 1 || got[0].Path != "/workspace/in/project.txt" {
		t.Fatalf("a file of the project: %+v, %v", got, err)
	}
}

// An assistant whose .spark folder the sandbox made a link or a junction is
// not started: Spark would write its commands, and answer requests, where it
// leads. The member reads why, with no path of this computer's.
func TestAnAssistantWhoseSparkFolderIsALinkDoesNotStart(t *testing.T) {
	a, _, hand := mainApp(t)
	elsewhere := t.TempDir()
	writeFiles(t, elsewhere, map[string]string{"host/keep/file.txt": "the member's"})
	junctionOrLink(t, elsewhere, filepath.Join(hand, ".spark"))
	h, err := a.hub("hand")
	if err != nil {
		t.Fatal(err)
	}
	err = hubReady(context.Background(), h)
	if err == nil || !strings.Contains(err.Error(), "the project's .spark folder is a link or a junction") ||
		strings.Contains(err.Error(), hand) || strings.Contains(err.Error(), elsewhere) {
		t.Fatalf("an assistant whose .spark is a link: %v", err)
	}
	if found := holds(t, elsewhere); strings.Join(found, ",") != "host,host/keep,host/keep/file.txt" {
		t.Fatalf("Spark wrote where the link leads: %v", found)
	}
	if _, err := a.startTerminal("hand", 80, 24); err == nil || !strings.Contains(err.Error(), "is a link or a junction") {
		t.Fatalf("the terminal: %v", err)
	}
}
