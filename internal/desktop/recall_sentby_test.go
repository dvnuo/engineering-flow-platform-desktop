package desktop

import (
	"strings"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/demo/fakemodel"
	"engineering-flow-platform-spark/internal/opencode"
	"engineering-flow-platform-spark/internal/schedule"
)

// efp recall says who each message is from: a schedule's prompt, a watch's
// check and an errand's outcome without a reply are Spark's, not the
// member's, however long the prompt (its line naming the schedule may be cut
// off in what is shown).
func TestRecallTellsSparksMessagesFromTheMembers(t *testing.T) {
	a, _, _ := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	h := connected(t, a, "lead")
	one, err := a.mainConversation(h, "lead")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SendMessage("lead", one.ID, "Billing keeps old invoices for seven years before they are deleted.", "", "", ""); err != nil {
		t.Fatal(err)
	}
	still(t, h, one.ID)

	// A schedule's prompt, long enough that what is shown of it does not
	// reach its last line.
	prompt := "Delete what is not needed in the billing project. " + strings.Repeat("Look through every folder of it first. ", 30)
	saved, err := a.SaveSchedule(schedule.Schedule{
		Agent: "lead", Name: "Night clean-up", Prompt: prompt,
		Rule: schedule.Rule{Kind: schedule.Daily, At: "03:00"}, On: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.RunScheduleNow(saved.ID); err != nil {
		t.Fatal(err)
	}
	run := waitRun(t, a, saved.ID, func(r schedule.Run) bool { return r.Over() })
	if run.Session != one.ID {
		t.Fatalf("the run was in %q, not the main conversation %q", run.Session, one.ID)
	}
	still(t, h, one.ID)

	// A watch's check, as a run sends it, and an errand's outcome with no
	// reply, as Spark sends one: with the errand's mark, which the word goes
	// beside.
	if err := h.SendFor(byRun(run.ID), true, one.ID, schedule.WatchAgain, "", ""); err != nil {
		t.Fatal(err)
	}
	still(t, h, one.ID)
	mark := &opencode.ErrandMark{ID: "9f3c", Agent: "billing", Title: "Old invoices", State: "failed", Error: "its conversation was deleted"}
	if err := h.SendNote(byErrand, one.ID, mark, "billing's reply", "Errand 9f3c “Old invoices” failed: its conversation was deleted.", "", "", ""); err != nil {
		t.Fatal(err)
	}
	still(t, h, one.ID)
	if err := a.SendMessage("lead", one.ID, "What did we say about deleting in billing?", "", "", ""); err != nil {
		t.Fatal(err)
	}

	hits := func(words ...string) string {
		t.Helper()
		out, err := a.recallCommand("lead", words)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	// The line above the passage that starts so: its number, when, and who.
	who := func(out, starts string) string {
		lines := strings.Split(out, "\n")
		for i := 1; i < len(lines); i++ {
			if strings.HasPrefix(lines[i], "    "+starts) {
				return lines[i-1]
			}
		}
		return ""
	}
	out := hits("delete", "billing")
	if got := who(out, "Delete what is not needed"); !strings.HasSuffix(got, "  Spark, for a schedule") {
		t.Errorf("the schedule's prompt is said to be from %q:\n%s", got, out)
	}
	if strings.Contains(out, "Sent by the schedule") {
		t.Fatalf("what is shown of the prompt reaches its last line, so the test shows nothing:\n%s", out)
	}
	if got := who(out, "Billing keeps old invoices"); !strings.HasSuffix(got, "  the member") {
		t.Errorf("the member's own message is said to be from %q:\n%s", got, out)
	}
	out = hits("check", "again")
	if got := who(out, "Check it again now"); !strings.HasSuffix(got, "  Spark, for a schedule") {
		t.Errorf("a watch's check is said to be from %q:\n%s", got, out)
	}
	out = hits("old", "invoices")
	if got := who(out, "Errand 9f3c"); !strings.HasSuffix(got, "  Spark, of an errand") {
		t.Errorf("an errand's outcome with no reply is said to be from %q:\n%s", got, out)
	}
	// The word does not take the place of the marks the conversation draws
	// on a schedule's prompt and an errand's outcome.
	tr, err := a.GetTranscript("lead", one.ID)
	if err != nil {
		t.Fatal(err)
	}
	found, scheduled := false, false
	for _, m := range tr.Messages {
		for _, p := range m.Parts {
			if p.Type == "text" && strings.HasPrefix(p.Text, strings.TrimSpace(prompt)) {
				scheduled = true
				if p.By != byRun(run.ID) || p.Schedule == nil || p.Schedule.ID != saved.ID || p.Schedule.Run != run.ID {
					t.Errorf("the schedule's prompt came back with the word %q and the mark %+v", p.By, p.Schedule)
				}
			}
			if p.Type == "text" && strings.HasPrefix(p.Text, "Errand 9f3c") {
				found = true
				if p.By != byErrand || p.Errand == nil || p.Errand.ID != "9f3c" {
					t.Errorf("the errand's outcome came back with the word %q and the mark %+v", p.By, p.Errand)
				}
			}
		}
	}
	if !found {
		t.Error("the errand's outcome is not in the conversation")
	}
	if !scheduled {
		t.Error("the schedule's prompt is not in the conversation")
	}
	still(t, h, one.ID)
}

// TestRecallTellsSparksMessagesOnARealOpenCode: a real OpenCode keeps the
// word Spark marks its own message with, on the text the conversation shows,
// so efp recall still tells it from the member's when it reads the
// conversation back. It needs an opencode program (SPARK_E2E_OPENCODE) and
// is skipped without.
func TestRecallTellsSparksMessagesOnARealOpenCode(t *testing.T) {
	model, err := fakemodel.Start(func(r fakemodel.Request) fakemodel.Answer { return fakemodel.Say("Noted.") })
	if err != nil {
		t.Fatal(err)
	}
	defer model.Close()
	t.Setenv("OPENCODE_DISABLE_MODELS_FETCH", "true")
	a, _ := realApp(t, model.Config())
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	h := connected(t, a, "lead")
	one, err := a.mainConversation(h, "lead")
	if err != nil {
		t.Fatal(err)
	}
	turn(t, a, "lead", one.ID, "Billing keeps old invoices for seven years before they are deleted.", 2*time.Minute)
	if err := h.SendFor(byRun("r1"), true, one.ID, "Delete what is not needed in the billing project.", "", ""); err != nil {
		t.Fatal(err)
	}
	rested(t, a, h, "lead", one.ID, 2*time.Minute)
	turn(t, a, "lead", one.ID, "What did we say about deleting in billing?", 2*time.Minute)
	tr, err := a.GetTranscript("lead", one.ID)
	if err != nil {
		t.Fatal(err)
	}
	marks := map[string]string{}
	for _, m := range tr.Messages {
		for _, p := range m.Parts {
			if m.Role == "user" && p.Type == "text" {
				marks[p.Text] = p.By
			}
		}
	}
	if marks["Delete what is not needed in the billing project."] != byRun("r1") || marks["Billing keeps old invoices for seven years before they are deleted."] != "" {
		t.Fatalf("the marks OpenCode gives back: %q", marks)
	}
	// The mark is the conversation's, not the model's: it is not sent.
	for _, r := range model.Asked() {
		for _, m := range r.Messages {
			if strings.Contains(m.Text, "sparkSent") || strings.Contains(m.Text, byRun("r1")) {
				t.Errorf("the model was sent the mark (%s): %q", m.Role, m.Text)
			}
		}
	}
	out, err := a.recallCommand("lead", []string{"billing"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Spark, for a schedule\n    Delete what is not needed") || !strings.Contains(out, "the member\n    Billing keeps old invoices") {
		t.Errorf("efp recall billing:\n%s", out)
	}
}
