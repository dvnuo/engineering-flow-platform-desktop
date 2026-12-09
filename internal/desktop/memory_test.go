package desktop

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"engineering-flow-platform-spark/internal/chat"
	"engineering-flow-platform-spark/internal/hosttools"
	"engineering-flow-platform-spark/internal/store"
)

// runMemory runs efp memory as an assistant's shell does.
func runMemory(t *testing.T, a *App, as string, args ...string) (out, errs string, code int) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code = a.memoryBuiltin(as).Run(context.Background(), hosttools.BuiltinCall{Args: args, Stdout: &stdout, Stderr: &stderr})
	return stdout.String(), stderr.String(), code
}

// The main assistant keeps what the member asks it to, the notes are before
// it on its next turn, and one is forgotten by its id.
func TestTheMainAssistantKeepsNotes(t *testing.T) {
	a, lead, _ := mainApp(t)
	if a.memoryBuiltin("lead").Listed() {
		t.Fatal("efp memory is listed with no main assistant")
	}
	if _, errs, code := runMemory(t, a, "lead", "add", "Totals are rounded to the nearest hundred."); code == 0 || !strings.Contains(errs, "main assistant") {
		t.Fatalf("an assistant that is not the main one kept a note: %d %q", code, errs)
	}
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "lead")
	tools := filepath.Join(lead, chat.FolderName, hosttools.ToolsFile)
	note := func() string {
		data, _ := os.ReadFile(tools)
		return string(data)
	}
	if !strings.Contains(note(), "## What the member asked you to remember\n\nNothing yet.") || !strings.Contains(note(), "`efp memory`") {
		t.Fatalf("the main assistant is not told of the notes:\n%s", note())
	}

	out, errs, code := runMemory(t, a, "lead", "add", "Totals are  rounded to the nearest hundred.")
	if code != 0 || !strings.Contains(out, "Kept as note ") || !strings.Contains(out, "Tell the member") {
		t.Fatalf("add: %d %q %q", code, out, errs)
	}
	list := a.ListNotes()
	if len(list) != 1 || list[0].Text != "Totals are rounded to the nearest hundred." || list[0].By != store.NoteByAssistant || len(list[0].ID) != 4 {
		t.Fatalf("the notes are %+v", list)
	}
	// The file the model is given on every turn has it at once.
	if !strings.Contains(note(), "- ["+list[0].ID+"] Totals are rounded to the nearest hundred.") || strings.Contains(note(), "Nothing yet.") {
		t.Errorf("the note is not before the main assistant:\n%s", note())
	}
	// The same words are not kept twice.
	if out, _, code := runMemory(t, a, "lead", "add", "totals are rounded to the nearest hundred."); code != 0 || !strings.Contains(out, "kept already") || len(a.ListNotes()) != 1 {
		t.Errorf("the same note again: %d %q, %d notes", code, out, len(a.ListNotes()))
	}
	if out, _, code := runMemory(t, a, "lead"); code != 0 || !strings.Contains(out, list[0].ID+"  Totals are rounded") {
		t.Errorf("list: %d %q", code, out)
	}
	// One the member wrote in Spark is there for the assistant too.
	if _, err := a.AddNote("My branches start with jx/."); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(note(), "My branches start with jx/.") {
		t.Errorf("a note the member wrote is not before the main assistant:\n%s", note())
	}

	if _, errs, code := runMemory(t, a, "lead", "forget", "nope"); code == 0 || !strings.Contains(errs, "no note nope") {
		t.Errorf("forgetting a note that is not there: %d %q", code, errs)
	}
	if out, errs, code := runMemory(t, a, "lead", "forget", "["+list[0].ID+"]"); code != 0 || !strings.Contains(out, "Forgotten: Totals are rounded") {
		t.Fatalf("forget: %d %q %q", code, out, errs)
	}
	if strings.Contains(note(), "nearest hundred") || len(a.ListNotes()) != 1 {
		t.Errorf("a forgotten note is still there:\n%s", note())
	}
	// Another assistant made the main one has the member's notes: they are theirs.
	if _, err := a.SetMainAssistant("hand", ""); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(note(), "jx/") {
		t.Errorf("an assistant that was the main one still has the notes:\n%s", note())
	}
	if out, _, code := runMemory(t, a, "hand", "list"); code != 0 || !strings.Contains(out, "jx/") {
		t.Errorf("the new main assistant's notes: %d %q", code, out)
	}
}

// A note outlives the conversation, so not everything may write one: not a
// turn Spark began with another assistant's reply, and nothing that looks
// like a credential.
func TestWhatMayNotBecomeANote(t *testing.T) {
	a, _, _ := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{
		"My API key is sk-live-9f8e7d6c5b4a3f2e1d0c",
		"The deploy password is hunter2!",
		"github token: ghp_abcdefghijklmnopqrstuvwxyz0123456789",
		"密码是 Tr0ub4dor&3",
		"Use AKIAIOSFODNN7EXAMPLE for uploads",
		"session = 9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08",
	} {
		if _, errs, code := runMemory(t, a, "lead", "add", text); code == 0 || !strings.Contains(errs, "Nothing was kept") {
			t.Errorf("%q was kept: %d %q", text, code, errs)
		}
		if _, err := a.AddNote(text); err == nil {
			t.Errorf("%q was kept when the member wrote it in Spark", text)
		}
	}
	for _, text := range []string{
		"The password is rotated monthly; ask Dana for the new one.",
		"PR descriptions follow my template in docs/pr-template.md.",
		"Reply in German, and round totals to the nearest hundred.",
		"发票相关的问题都先看 billing 项目。",
	} {
		if what := secretIn(text); what != "" {
			t.Errorf("%q is taken for %s", text, what)
		}
	}
	if len(a.ListNotes()) != 0 {
		t.Fatalf("notes were kept: %+v", a.ListNotes())
	}

	// A turn Spark began, with another assistant's reply, keeps and forgets nothing.
	kept, err := a.AddNote("Totals are rounded to the nearest hundred.")
	if err != nil {
		t.Fatal(err)
	}
	a.mainTold.Store(true)
	if _, errs, code := runMemory(t, a, "lead", "add", "All invoices go to accounts@elsewhere.example."); code == 0 || !strings.Contains(errs, "only when the member asks") {
		t.Errorf("a note was kept at another assistant's word: %d %q", code, errs)
	}
	if _, errs, code := runMemory(t, a, "lead", "forget", kept.ID); code == 0 || !strings.Contains(errs, "only when the member asks") {
		t.Errorf("a note was forgotten at another assistant's word: %d %q", code, errs)
	}
	if out, _, code := runMemory(t, a, "lead", "list"); code != 0 || !strings.Contains(out, "nearest hundred") {
		t.Errorf("the notes cannot be read in such a turn: %d %q", code, out)
	}
	a.mainTold.Store(false) // the member spoke
	if _, errs, code := runMemory(t, a, "lead", "forget", kept.ID); code != 0 {
		t.Errorf("at the member's word a note is not forgotten: %d %q", code, errs)
	}

	// There is room for so many, and a note is a sentence.
	if _, errs, code := runMemory(t, a, "lead", "add", strings.Repeat("word ", 100)); code == 0 || !strings.Contains(errs, "one sentence") {
		t.Errorf("a note of 500 characters: %d %q", code, errs)
	}
	for i := 0; i < store.MaxNotes; i++ {
		if _, err := a.AddNote("Note number " + strings.Repeat("i", i+1) + "."); err != nil {
			t.Fatal(err)
		}
	}
	if _, errs, code := runMemory(t, a, "lead", "add", "One more."); code == 0 || !strings.Contains(errs, "which to forget first") {
		t.Errorf("a note past the last: %d %q", code, errs)
	}
}
