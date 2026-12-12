package desktop

import (
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/schedule"
	"engineering-flow-platform-spark/internal/store"
)

// Which errands a run of the main assistant waits for: those its own turns
// handed over or went on with (store.Errand.Run), whenever they were first
// handed over, and no other run's.

// A run that goes on with an earlier errand (efp assistant send --to) waits
// for it as for one it handed over first: the errand is the run's from then
// on. Before, a run took only what was first handed over since it began for
// its own, and was recorded done while the errand it went on with was out.
func TestARunWaitsForAnEarlierErrandItGoesOnWith(t *testing.T) {
	a, _, _ := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	lead := connected(t, a, "lead")
	a.away.tell = func(string, string, string) {}
	// Yesterday's errand, which the member had handed over: back and told.
	if _, errs, code := runAssistant(t, a, "lead", "", "send", "hand", "See how the invoices are numbered"); code != 0 {
		t.Fatal(errs)
	}
	old := waitErrand(t, a, onlyErrand(t, a).ID, func(e store.Errand) bool { return e.Over() && e.Told })
	if old.State != store.ErrandDone || old.Run != "" {
		t.Fatalf("the earlier errand ended as %+v", old)
	}
	one := a.MainAssistant().Session
	still(t, lead, one)

	// The run's turn asks for permission before it pushes, and waits: the
	// main assistant goes on with the errand meanwhile, in that turn.
	saved, err := a.SaveSchedule(schedule.Schedule{
		Agent: "lead", Name: "Billing changes", Prompt: "Push what changed in billing",
		Rule: schedule.Rule{Kind: schedule.Daily, At: "09:00"}, On: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.RunScheduleNow(saved.ID); err != nil {
		t.Fatal(err)
	}
	run := waitRun(t, a, saved.ID, func(r schedule.Run) bool { return r.Outcome == schedule.Waiting })
	stand := lead.Standing(one)
	if !stand.At(byRun(run.ID)) || len(stand.Permissions) != 1 {
		t.Fatalf("the run's turn stands at %+v", stand)
	}
	// The stand-in's other assistant asks the member a question when told to.
	if _, errs, code := runAssistant(t, a, "lead", "", "send", "--to", old.ID, "Now write the release notes, and ask me which environment first."); code != 0 {
		t.Fatal(errs)
	}
	if now, _ := a.data().Errand(old.ID); now.Run != run.ID {
		t.Fatalf("the errand the run went on with is written down as %+v", now)
	}
	// The member refuses the push; the run's turn ends with the errand out.
	if err := a.ReplyPermission("lead", stand.Permissions[0], "reject"); err != nil {
		t.Fatal(err)
	}
	e := waitErrand(t, a, old.ID, func(e store.Errand) bool { return e.State == store.ErrandWaiting })
	still(t, lead, one)
	time.Sleep(2 * followEvery)
	if now := waitRun(t, a, saved.ID, func(schedule.Run) bool { return true }); now.Over() {
		t.Fatalf("the run is over while the errand it went on with is out: %+v, %+v", now, e)
	}
	// The member answers the errand: it comes back, and the run is done.
	hand := connected(t, a, "hand")
	asked := hand.Standing(e.Session).Questions
	if len(asked) != 1 {
		t.Fatalf("the errand's conversation waits with %+v", hand.Standing(e.Session))
	}
	if err := a.ReplyQuestion("hand", asked[0], [][]string{{"Staging"}}); err != nil {
		t.Fatal(err)
	}
	if run = waitRun(t, a, saved.ID, func(r schedule.Run) bool { return r.Over() }); run.Outcome != schedule.Done {
		t.Fatalf("the run ended as %+v", run)
	}
	if now, _ := a.data().Errand(old.ID); now.State != store.ErrandDone || !now.Told || now.Turns != 2 {
		t.Errorf("the run was over with the errand as %+v", now)
	}
}

// Two runs of the main assistant each wait for their own errands: one is
// over when its errand is back, while the other's still waits for the
// member, and nothing of the other's is stopped or answered for.
func TestTwoRunsOfTheMainAssistantEachWaitForTheirOwnErrands(t *testing.T) {
	a, _, _ := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "lead")
	a.away.tell = func(string, string, string) {}
	var ids []string
	for _, name := range []string{"Release notes", "Rollout notes"} {
		saved, err := a.SaveSchedule(schedule.Schedule{
			Agent: "lead", Name: name, Prompt: "Hand this over: write the " + name + ", and ask me which environment first.",
			Rule: schedule.Rule{Kind: schedule.Daily, At: "09:00"}, On: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, saved.ID)
	}
	for _, id := range ids {
		if err := a.RunScheduleNow(id); err != nil {
			t.Fatal(err)
		}
	}
	// Each run hands its errand over in a turn of its own, and waits with it.
	deadline := time.Now().Add(90 * time.Second)
	for len(a.data().Errands()) < 2 {
		if time.Now().After(deadline) {
			t.Fatalf("the runs handed over %+v", a.data().Errands())
		}
		time.Sleep(50 * time.Millisecond)
	}
	errands := map[string]store.Errand{}
	for _, e := range a.data().Errands() {
		errands[e.Run] = waitErrand(t, a, e.ID, func(e store.Errand) bool { return e.State == store.ErrandWaiting })
	}
	var runs []schedule.Run
	for _, id := range ids {
		run := waitRun(t, a, id, func(r schedule.Run) bool { return r.Outcome == schedule.Waiting })
		if _, ok := errands[run.ID]; !ok {
			t.Fatalf("run %s has no errand of its own: %+v", run.ID, errands)
		}
		runs = append(runs, run)
	}
	// The member answers the first run's errand.
	hand := connected(t, a, "hand")
	first, second := errands[runs[0].ID], errands[runs[1].ID]
	asked := hand.Standing(first.Session).Questions
	if len(asked) != 1 {
		t.Fatalf("the first errand's conversation waits with %+v", hand.Standing(first.Session))
	}
	if err := a.ReplyQuestion("hand", asked[0], [][]string{{"Staging"}}); err != nil {
		t.Fatal(err)
	}
	if run := waitRun(t, a, ids[0], func(r schedule.Run) bool { return r.Over() }); run.Outcome != schedule.Done {
		t.Fatalf("the first run ended as %+v", run)
	}
	s, _ := a.data().Schedule(ids[1])
	if run := s.Runs[0]; run.Over() || run.Outcome != schedule.Waiting {
		t.Fatalf("with the first run done the second is %+v", run)
	}
	if e, _ := a.data().Errand(second.ID); e.State != store.ErrandWaiting || e.Told || len(hand.Standing(second.Session).Questions) != 1 {
		t.Fatalf("the second run's errand was touched: %+v, %+v", e, hand.Standing(second.Session))
	}
	// Then the second's: it is done too.
	if err := a.ReplyQuestion("hand", hand.Standing(second.Session).Questions[0], [][]string{{"Production"}}); err != nil {
		t.Fatal(err)
	}
	if run := waitRun(t, a, ids[1], func(r schedule.Run) bool { return r.Over() }); run.Outcome != schedule.Done {
		t.Fatalf("the second run ended as %+v", run)
	}
}
