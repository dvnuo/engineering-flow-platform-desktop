package desktop

import (
	"strings"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/schedule"
	"engineering-flow-platform-spark/internal/store"
)

// runWithErrandOut runs a schedule of the main assistant whose errand asks
// the member a question, and returns once the run waits with it.
func runWithErrandOut(t *testing.T, a *App) (string, store.Errand) {
	t.Helper()
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "lead")
	a.away.tell = func(string, string, string) {}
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
	waitRun(t, a, saved.ID, func(r schedule.Run) bool { return r.Outcome == schedule.Waiting })
	return saved.ID, e
}

// A run of the main assistant whose errand's assistant stopped (the member
// stopped it, or its sandbox ended) gets nothing back from it until it is
// started again: the run fails and says so, as a run does whose own
// assistant stops, and does not wait on to its limit or for ever. The
// errand is left as it is.
func TestARunFailsWhenItsErrandsAssistantStops(t *testing.T) {
	a, _, _ := mainApp(t)
	id, e := runWithErrandOut(t, a)
	connected(t, a, "hand").Disconnect()
	stopped := time.Now()
	run := waitRun(t, a, id, func(r schedule.Run) bool { return r.Over() })
	if run.Outcome != schedule.Failed || !strings.Contains(run.Error, "hand stopped before errand "+e.ID+" was done") {
		t.Fatalf("with hand stopped the run ended as %+v", run)
	}
	if took := time.Since(stopped); took < stoppedWait {
		t.Errorf("the run failed %v after hand stopped, before one connected anew is back", took)
	}
	if now, _ := a.data().Errand(e.ID); now.State != store.ErrandWaiting || now.Told {
		t.Errorf("the errand was not left as it was: %+v", now)
	}
}

// The same when the main assistant stops while the run's errand is out: it
// is the one to hear of the errand and to say what came of it.
func TestARunFailsWhenTheMainAssistantStopsWithItsErrandOut(t *testing.T) {
	a, _, _ := mainApp(t)
	id, e := runWithErrandOut(t, a)
	connected(t, a, "lead").Disconnect()
	run := waitRun(t, a, id, func(r schedule.Run) bool { return r.Over() })
	if run.Outcome != schedule.Failed || !strings.Contains(run.Error, "the assistant stopped before the reply was done") {
		t.Fatalf("with lead stopped the run ended as %+v", run)
	}
	if now, _ := a.data().Errand(e.ID); now.Over() || now.Told {
		t.Errorf("the errand was not left as it was: %+v", now)
	}
}

// A main assistant connected anew while the run's errand is out (a change of
// its instructions does that) is stopped for a moment only: the run goes on,
// and is done when the errand is back.
func TestARunGoesOnWhenTheMainAssistantIsConnectedAnew(t *testing.T) {
	a, _, _ := mainApp(t)
	id, e := runWithErrandOut(t, a)
	lead := connected(t, a, "lead")
	began := time.Now()
	if err := lead.Reconnect(); err != nil {
		t.Fatal(err)
	}
	t.Logf("lead was connected anew in %v", time.Since(began))
	hand := connected(t, a, "hand")
	asked := hand.Standing(e.Session).Questions
	if len(asked) != 1 {
		t.Fatalf("the errand's conversation waits with %+v", hand.Standing(e.Session))
	}
	if err := a.ReplyQuestion("hand", asked[0], [][]string{{"Staging"}}); err != nil {
		t.Fatal(err)
	}
	if run := waitRun(t, a, id, func(r schedule.Run) bool { return r.Over() }); run.Outcome != schedule.Done {
		t.Fatalf("the run ended as %+v", run)
	}
}
