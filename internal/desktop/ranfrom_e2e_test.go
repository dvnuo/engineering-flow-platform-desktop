package desktop

import (
	"slices"
	"strings"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/demo/fakemodel"
)

// On a real OpenCode, with a stand-in for the model: another conversation of
// the main assistant is in a turn, running a shell command of its own, while
// the member asks for a note in the main conversation. Spark finds efp memory
// running in the main conversation's shell, and keeps the note.
// It needs an opencode program (SPARK_E2E_OPENCODE) and is skipped without.
func TestANoteIsKeptWhileAnotherConversationRunsACommand(t *testing.T) {
	const wish = "Totals are rounded to the nearest hundred."
	model, err := startMemoryModel(func(r fakemodel.Request) fakemodel.Answer {
		switch {
		case r.Last().Role == "tool":
			return fakemodel.Say("Done: " + r.Last().Text)
		case strings.Contains(r.Said(), "From now on"):
			return fakemodel.Shell(`efp memory add "` + wish + `"`)
		case strings.Contains(r.Said(), "Take your time"):
			return fakemodel.Shell("sleep 40")
		}
		return fakemodel.Say("Noted.")
	})
	if err != nil {
		t.Fatal(err)
	}
	defer model.Close()
	t.Setenv("OPENCODE_DISABLE_MODELS_FETCH", "true")
	a, _ := realApp(t, model.Config())
	h := connected(t, a, "lead")
	other, err := a.CreateSession("lead")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	h = connected(t, a, "lead")
	one, err := a.mainConversation(h, "lead")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SendMessage("lead", other.ID, "Take your time over this one.", "", "", ""); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Minute)
	for !slices.Contains(h.Running("sleep"), other.ID) {
		if time.Now().After(deadline) {
			t.Fatalf("the other conversation runs no command: %+v", h.Standing(other.ID))
		}
		time.Sleep(200 * time.Millisecond)
	}

	stand := turn(t, a, "lead", one.ID, "From now on, round every total to the nearest hundred.", 2*time.Minute)
	if !h.Standing(other.ID).Busy {
		t.Fatal("the other conversation's turn ended first, so this shows nothing")
	}
	if !strings.Contains(stand.Reply, "Kept as note ") {
		t.Errorf("with another conversation in a turn, the note the member asked for was not kept: %q", stand.Reply)
	}
	if list := a.ListNotes(); len(list) != 1 || list[0].Text != wish {
		t.Errorf("the notes are %+v", list)
	}
	_ = a.Abort("lead", other.ID)
}
