package desktop

import (
	"strings"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/schedule"
	"engineering-flow-platform-spark/internal/store"
)

// A schedule of the main assistant is how it does something unasked: a report
// each morning. Its turn hands the looking to another assistant and ends,
// and the report is what it says when that one is back. The run is over
// then, and not before: "done" with nothing to read is no report.
func TestAScheduledRunOfTheMainAssistantEndsWhenItsErrandsAreBack(t *testing.T) {
	a, _, _ := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "lead")
	// The stand-in's main assistant hands over what begins with these words.
	saved, err := a.SaveSchedule(schedule.Schedule{
		Agent: "lead", Name: "Morning report", Prompt: "Hand this over: say what changed in the invoices since yesterday",
		Rule: schedule.Rule{Kind: schedule.Daily, At: "09:00"}, On: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.RunScheduleNow(saved.ID); err != nil {
		t.Fatal(err)
	}
	// While the errand is out the run goes on.
	deadline := time.Now().Add(90 * time.Second)
	for len(a.data().Errands()) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the run handed nothing over")
		}
		time.Sleep(50 * time.Millisecond)
	}
	e := onlyErrand(t, a)
	run := waitRun(t, a, saved.ID, func(r schedule.Run) bool { return r.Over() })
	if run.Outcome != schedule.Done {
		t.Fatalf("the run ended as %+v", run)
	}
	// It is over: the errand is back, the main assistant was told, and it
	// has said what came of it in its one conversation.
	now, _ := a.data().Errand(e.ID)
	if !now.Told || now.State != store.ErrandDone {
		t.Fatalf("the run was over with the errand as %+v", now)
	}
	main := a.MainAssistant()
	if run.Session != main.Session {
		t.Fatalf("the run was in %q, the main conversation is %q", run.Session, main.Session)
	}
	if got := replies(t, a, "lead", main.Session); !strings.Contains(got, "is back with a result") {
		t.Fatalf("the run was over before the main assistant said what came of it:\n%s", got)
	}
	if run.Ended.Before(now.Ended) {
		t.Fatalf("the run ended at %v, the errand at %v", run.Ended, now.Ended)
	}
}

// An errand of the run that asks the member something has the run wait with
// it: it is not over, and it does not count as working.
func TestAScheduledRunOfTheMainAssistantWaitsWithItsErrand(t *testing.T) {
	a, _, _ := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "lead")
	a.away.tell = func(string, string, string) {}
	// The stand-in asks a question when told to.
	saved, err := a.SaveSchedule(schedule.Schedule{
		Agent: "lead", Name: "Release notes", Prompt: "Hand this over: write the release notes, and ask me which environment first.",
		Rule: schedule.Rule{Kind: schedule.Daily, At: "09:00"}, On: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.RunScheduleNow(saved.ID); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(90 * time.Second)
	for len(a.data().Errands()) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the run handed nothing over")
		}
		time.Sleep(50 * time.Millisecond)
	}
	e := waitErrand(t, a, onlyErrand(t, a).ID, func(e store.Errand) bool { return e.State == store.ErrandWaiting })
	run := waitRun(t, a, saved.ID, func(r schedule.Run) bool { return r.Outcome == schedule.Waiting })
	if run.Over() {
		t.Fatalf("the run is over while its errand waits: %+v", run)
	}
	// The member answers in the other assistant's conversation; the errand
	// ends, the main assistant says what came of it, and the run is done.
	hand := connected(t, a, "hand")
	asked := hand.Standing(e.Session).Questions
	if len(asked) != 1 {
		t.Fatalf("the errand's conversation waits with %+v", hand.Standing(e.Session))
	}
	if err := a.ReplyQuestion("hand", asked[0], [][]string{{"Staging"}}); err != nil {
		t.Fatal(err)
	}
	run = waitRun(t, a, saved.ID, func(r schedule.Run) bool { return r.Over() })
	if run.Outcome != schedule.Done {
		t.Fatalf("the run ended as %+v", run)
	}
	if now, _ := a.data().Errand(e.ID); !now.Told || now.State != store.ErrandDone {
		t.Fatalf("the run was over with the errand as %+v", now)
	}
}

// What the run's errands work counts against the schedule's limit as a turn
// does: past it they are stopped, the run with them, and the member told.
func TestAScheduledRunOfTheMainAssistantStopsItsErrandsAtTheLimit(t *testing.T) {
	a, _, _ := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "lead")
	a.away.tell = func(string, string, string) {}
	t.Cleanup(func() { limitUnit.Store(int64(time.Minute)) })
	saved, err := a.SaveSchedule(schedule.Schedule{
		Agent: "lead", Name: "Morning report", Prompt: "Hand this over: say what changed in the invoices since yesterday",
		Rule: schedule.Rule{Kind: schedule.Daily, At: "09:00"}, On: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.RunScheduleNow(saved.ID); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(90 * time.Second)
	for len(a.data().Errands()) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the run handed nothing over")
		}
		time.Sleep(20 * time.Millisecond)
	}
	// The main assistant's own turn goes on under the limit it began with;
	// what follows it finds a limit that is over at once.
	limitUnit.Store(1)
	run := waitRun(t, a, saved.ID, func(r schedule.Run) bool { return r.Over() })
	if run.Outcome != schedule.Stopped || run.Why != schedule.WhyLimit {
		t.Fatalf("the run ended as %+v", run)
	}
	e := onlyErrand(t, a)
	if e.State != store.ErrandStopped || !e.Told {
		t.Fatalf("the run's errand was left as %+v", e)
	}
}
