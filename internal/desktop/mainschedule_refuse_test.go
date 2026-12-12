package desktop

import (
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"engineering-flow-platform-spark/internal/schedule"
	"engineering-flow-platform-spark/internal/store"
)

// A slow refusal spans several looks at the same errand. Each look still
// sees its request waiting until the sandbox answers.
func TestAnErrandSendsOneRefusalAtATime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := &App{}
		finish := make(chan struct{})
		sent := make(chan string, 4)
		look := func(id string) {
			a.errandMu.Lock()
			defer a.errandMu.Unlock()
			a.refuseErrand(id, func() {
				sent <- id
				<-finish
			})
		}
		look("first")
		synctest.Wait()
		look("first")
		look("second")
		synctest.Wait()
		close(finish)
		synctest.Wait()
		if len(sent) != 2 || <-sent != "first" || <-sent != "second" {
			t.Fatal("repeated a refusal in flight or held up a different errand")
		}
		look("first") // a failed request may be tried again
		synctest.Wait()
		if len(sent) != 1 || <-sent != "first" {
			t.Error("the errand could not retry after its answer returned")
		}
	})
}

// A schedule of the main assistant set to refuse each request refuses what
// its errand asks, as it refuses what its own turn asks: nobody is asked or
// told, and the run does not wait for the member. The other assistant goes
// on with the refusal, and the run is done when it is back.
func TestARefusingRunRefusesWhatItsErrandAsks(t *testing.T) {
	a, _, _ := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "lead")
	// The window is in the notification area, where a request is told of.
	var mu sync.Mutex
	var told []string
	a.away.tell = func(agent, _, body string) {
		mu.Lock()
		defer mu.Unlock()
		told = append(told, agent+": "+body)
	}
	a.inTray.Store(true)
	// The stand-in asks for permission before it pushes.
	saved, err := a.SaveSchedule(schedule.Schedule{
		Agent: "lead", Name: "Nightly release", Prompt: "Hand this over: push the release branch.", Asks: schedule.AsksRefuse,
		Rule: schedule.Rule{Kind: schedule.Daily, At: "02:00"}, On: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.RunScheduleNow(saved.ID); err != nil {
		t.Fatal(err)
	}
	var run schedule.Run
	for deadline := time.Now().Add(90 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		for _, e := range a.data().Errands() {
			if e.State == store.ErrandWaiting {
				t.Fatalf("the run's errand waits for the member: %+v", e)
			}
		}
		s, _ := a.data().Schedule(saved.ID)
		if run = s.Runs[0]; run.Over() {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the run did not end: %+v\n%+v", run, a.data().Errands())
		}
	}
	if run.Outcome != schedule.Done {
		t.Fatalf("the run ended as %+v", run)
	}
	e := onlyErrand(t, a)
	if e.Run != run.ID || e.State != store.ErrandDone || !e.Told || !strings.Contains(e.Reply, "nothing was pushed") {
		t.Errorf("the run %s left its errand as %+v", run.ID, e)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, line := range told {
		if strings.HasSuffix(line, a.words().runWaiting) {
			t.Errorf("the member was told of a request the run refuses: %q", told)
		}
	}
}

// What the member spoke into is theirs too: a request in a turn of the
// errand's conversation that has their message waits for them, as in a
// run's own turn, and the run waits with it.
func TestARefusingRunLeavesTheMembersRequestInItsErrandToThem(t *testing.T) {
	a, _, _ := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "lead")
	hand := connected(t, a, "hand")
	a.away.tell = func(string, string, string) {}
	saved, err := a.SaveSchedule(schedule.Schedule{
		Agent: "lead", Name: "Nightly release", Prompt: "Hand this over: push the release branch.", Asks: schedule.AsksRefuse,
		Rule: schedule.Rule{Kind: schedule.Daily, At: "02:00"}, On: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.RunScheduleNow(saved.ID); err != nil {
		t.Fatal(err)
	}
	// As soon as the errand's turn has begun, the member speaks into it.
	deadline := time.Now().Add(90 * time.Second)
	var e store.Errand
	for {
		if list := a.data().Errands(); len(list) == 1 && list[0].Session != "" && hand.Standing(list[0].Session).Busy {
			e = list[0]
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the errand's turn did not begin: %+v", a.data().Errands())
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := a.SendMessage("hand", e.Session, "And keep it short.", "", "", ""); err != nil {
		t.Fatal(err)
	}
	if stand := hand.Standing(e.Session); !stand.Shared {
		t.Fatalf("the member spoke into the errand's turn, which stands at %+v", stand)
	}
	e = waitErrand(t, a, e.ID, func(e store.Errand) bool { return e.Over() || e.State == store.ErrandWaiting })
	stand := hand.Standing(e.Session)
	if e.State != store.ErrandWaiting || len(stand.Permissions) != 1 {
		t.Fatalf("the request did not wait for the member: %+v, %+v", e, stand)
	}
	waitRun(t, a, saved.ID, func(r schedule.Run) bool { return r.Outcome == schedule.Waiting })
	if err := a.ReplyPermission("hand", stand.Permissions[0], "once"); err != nil {
		t.Fatal(err)
	}
	if run := waitRun(t, a, saved.ID, func(r schedule.Run) bool { return r.Over() }); run.Outcome != schedule.Done {
		t.Fatalf("the run ended as %+v", run)
	}
	if got := replies(t, a, "hand", e.Session); !strings.Contains(got, "Pushed") {
		t.Errorf("the push the member allowed did not happen:\n%s", got)
	}
}

// A due time that comes while the run goes on is recorded as skipped, in
// front of the run (schedule.Schedule.Add). The run still refuses what its
// errand asks then: it is found by its id, not as the schedule's latest.
func TestARefusingRunRefusesWhatItsErrandAsksAfterADueTimeIsSkipped(t *testing.T) {
	a, _, _ := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "lead")
	var mu sync.Mutex
	var told []string
	a.away.tell = func(agent, _, body string) {
		mu.Lock()
		defer mu.Unlock()
		told = append(told, agent+": "+body)
	}
	a.inTray.Store(true)
	saved, err := a.SaveSchedule(schedule.Schedule{
		Agent: "lead", Name: "Nightly release", Prompt: "Hand this over: push the release branch.", Asks: schedule.AsksRefuse,
		Rule: schedule.Rule{Kind: schedule.Daily, At: "02:00"}, On: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.RunScheduleNow(saved.ID); err != nil {
		t.Fatal(err)
	}
	s, _ := a.data().Schedule(saved.ID)
	id := s.Runs[0].ID
	a.checkSchedules(schedule.Next(s.Rule, s.Last).Add(time.Second))
	if s, _ = a.data().Schedule(saved.ID); len(s.Runs) != 2 || s.Runs[0].Outcome != schedule.Skipped || s.Runs[1].ID != id {
		t.Fatalf("the next due time was not skipped in front of the run: %+v", s.Runs)
	}
	var run schedule.Run
	for deadline := time.Now().Add(90 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		for _, e := range a.data().Errands() {
			if e.State == store.ErrandWaiting {
				mu.Lock()
				defer mu.Unlock()
				t.Fatalf("the run's errand waits for the member: %+v; told %q", e, told)
			}
		}
		s, _ := a.data().Schedule(saved.ID)
		for _, r := range s.Runs {
			if r.ID == id {
				run = r
			}
		}
		if run.Over() {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the run did not end: %+v\n%+v", run, a.data().Errands())
		}
	}
	if run.Outcome != schedule.Done {
		t.Fatalf("the run ended as %+v", run)
	}
	if e := onlyErrand(t, a); e.Run != id || e.State != store.ErrandDone || !strings.Contains(e.Reply, "nothing was pushed") {
		t.Errorf("the run %s left its errand as %+v", id, e)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, line := range told {
		if strings.HasSuffix(line, a.words().runWaiting) {
			t.Errorf("the member was told of a request the run refuses: %q", told)
		}
	}
}
