package desktop

import (
	"strings"
	"sync"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/chat"
	"engineering-flow-platform-spark/internal/schedule"
	"engineering-flow-platform-spark/internal/store"
)

// A run's turn is over when the next turn is begun at another word, though
// the run did not look in between: the page sends the member's message
// that waited for the turn's end at once, and a run looks every two
// seconds. What the turn after it asks, and how long it works, is not the
// run's, and the run's end is read from its own turn.

// speakAfter waits for the turn going on in the conversation to end, and
// has the member's message begin the next turn at once, before the run's
// next look, as the page sends a message it held while the turn went on.
func speakAfter(t *testing.T, a *App, h *chat.Hub, agent, session, text string) {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	for h.Standing(session).Busy {
		if time.Now().After(deadline) {
			t.Fatal("the turn did not end")
		}
		time.Sleep(2 * time.Millisecond)
	}
	if err := a.SendMessage(agent, session, text, "", "", ""); err != nil {
		t.Fatal(err)
	}
}

// speakAfterRun waits for the run's own turn to begin, and has the member
// speak after it (speakAfter).
func speakAfterRun(t *testing.T, a *App, h *chat.Hub, agent, session, id, text string) {
	t.Helper()
	waitRun(t, a, id, func(r schedule.Run) bool { return h.Standing(session).At(byRun(r.ID)) && h.Standing(session).Busy })
	speakAfter(t, a, h, agent, session, text)
}

// overAndLeft waits for the run to end, and says how it ended and whether it
// was ever shown waiting. The member's turn then asks them, and waits.
func overAndLeft(t *testing.T, a *App, h *chat.Hub, session, id string) (schedule.Run, bool) {
	t.Helper()
	waited := false
	deadline := time.Now().Add(45 * time.Second)
	var run schedule.Run
	for {
		s, _ := a.data().Schedule(id)
		run = s.Runs[0]
		waited = waited || run.Outcome == schedule.Waiting
		if run.Over() {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the run went on with the member's turn: %+v, the conversation %+v", run, h.Standing(session))
		}
		time.Sleep(20 * time.Millisecond)
	}
	for stand := h.Standing(session); len(stand.Permissions) != 1 || !stand.At(""); stand = h.Standing(session) {
		if time.Now().After(deadline) {
			t.Fatalf("the member's turn does not wait for them: %+v", stand)
		}
		time.Sleep(20 * time.Millisecond)
	}
	return run, waited
}

// Before, the run went on with the member's turn as its own: it was shown
// waiting for the member's request and told them so, and was not over
// until they had answered it.
func TestARunIsOverWhenTheMembersTurnFollowsItsOwn(t *testing.T) {
	a := scheduleApp(t)
	h := connected(t, a, "demo")
	s, err := h.CreateSession()
	if err != nil {
		t.Fatal(err)
	}
	saved, err := a.SaveSchedule(schedule.Schedule{
		Agent: "demo", Session: s.ID, Name: "Morning sum-up", Prompt: "Sum up yesterday's builds",
		Rule: schedule.Rule{Kind: schedule.Daily, At: "09:00"}, On: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.RunScheduleNow(saved.ID); err != nil {
		t.Fatal(err)
	}
	// The stand-in asks for permission before it pushes.
	speakAfterRun(t, a, h, "demo", s.ID, saved.ID, "Commit and push this.")
	run, waited := overAndLeft(t, a, h, s.ID, saved.ID)
	if run.Outcome != schedule.Done || waited {
		t.Errorf("the run ended as %+v, shown waiting: %v", run, waited)
	}
}

// A watch reads its check from the check's own turn: what the member's turn
// after it says is not the watch's word on the build.
func TestAWatchReadsItsCheckThoughTheMembersTurnFollowsIt(t *testing.T) {
	a := scheduleApp(t)
	h := connected(t, a, "demo")
	s, err := h.CreateSession()
	if err != nil {
		t.Fatal(err)
	}
	// A watch starts as it is saved; the stand-in finds the build going.
	saved, err := a.SaveSchedule(schedule.Schedule{
		Agent: "demo", Session: s.ID, Prompt: "Is build 483 of release-build done?",
		Rule: schedule.Rule{Kind: schedule.Watch, Every: schedule.MinEvery, For: 1}, On: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	speakAfterRun(t, a, h, "demo", s.ID, saved.ID, "Commit and push this.")
	run := waitRun(t, a, saved.ID, func(r schedule.Run) bool { return r.Over() || r.Checks > 0 })
	if run.Over() || run.Checks != 1 || run.NextCheck.IsZero() || run.Status != "Build #483 is at about 40% (integration tests)." {
		t.Fatalf("the watch's check is %+v", run)
	}
}

// A run whose turn failed has failed, though the member's turn followed it.
func TestARunFailsWithItsTurnThoughTheMembersTurnFollowsIt(t *testing.T) {
	a := scheduleApp(t)
	h := connected(t, a, "demo")
	s, err := h.CreateSession()
	if err != nil {
		t.Fatal(err)
	}
	// The stand-in's model fails the turn when told to.
	saved, err := a.SaveSchedule(schedule.Schedule{
		Agent: "demo", Session: s.ID, Name: "Nightly sum-up", Prompt: "Simulate error in the nightly sum-up",
		Rule: schedule.Rule{Kind: schedule.Daily, At: "02:00"}, On: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.RunScheduleNow(saved.ID); err != nil {
		t.Fatal(err)
	}
	speakAfterRun(t, a, h, "demo", s.ID, saved.ID, "Commit and push this.")
	run, _ := overAndLeft(t, a, h, s.ID, saved.ID)
	if run.Outcome != schedule.Failed || !strings.Contains(run.Error, "503") {
		t.Errorf("the run ended as %+v", run)
	}
}

// The same in the main assistant's one conversation, where the run, once its
// turn is over, looks at what follows for more of its own.
func TestARunOfTheMainAssistantIsOverWhenTheMembersTurnFollowsItsOwn(t *testing.T) {
	a, _, _ := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	h := connected(t, a, "lead")
	a.away.tell = func(string, string, string) {}
	saved, err := a.SaveSchedule(schedule.Schedule{
		Agent: "lead", Name: "Open reviews", Prompt: "Sum up for me: open reviews",
		Rule: schedule.Rule{Kind: schedule.Daily, At: "09:00"}, On: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.RunScheduleNow(saved.ID); err != nil {
		t.Fatal(err)
	}
	one := waitRun(t, a, saved.ID, func(r schedule.Run) bool { return r.Session != "" }).Session
	speakAfterRun(t, a, h, "lead", one, saved.ID, "Commit and push this.")
	run, waited := overAndLeft(t, a, h, one, saved.ID)
	if run.Outcome != schedule.Done || waited {
		t.Errorf("the run ended as %+v, shown waiting: %v", run, waited)
	}
}

// A run of the main assistant whose errand is back is over when the main
// assistant has said what came of it, in a turn of the run's: the member's
// turn right after that one is not the run's either.
func TestARunOfTheMainAssistantIsOverWhenTheMembersTurnFollowsItsReport(t *testing.T) {
	a, _, _ := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	h := connected(t, a, "lead")
	a.away.tell = func(string, string, string) {}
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
	// The errand's reply begins the main assistant's turn on it when it is told.
	e := waitErrand(t, a, onlyErrand(t, a).ID, func(e store.Errand) bool { return e.Told })
	one := a.MainAssistant().Session
	if stand := h.Standing(one); !stand.Busy || !stand.At(byRun(e.Run)) {
		t.Fatalf("the turn on the errand's reply is not going on, so this shows nothing: %+v", stand)
	}
	speakAfter(t, a, h, "lead", one, "Commit and push this.")
	run, waited := overAndLeft(t, a, h, one, saved.ID)
	if run.Outcome != schedule.Done || waited || run.ID != e.Run {
		t.Errorf("the run ended as %+v, shown waiting: %v; its errand %+v", run, waited, e)
	}
	if got := replies(t, a, "lead", one); !strings.Contains(got, "is back with a result") {
		t.Errorf("the main assistant did not say what came of the errand:\n%s", got)
	}
}

// A run set to refuse each request refuses what its own turn asks, and no
// other turn's: another schedule's prompt that begins the next turn, before
// the run looked, asks the member, and the run is over without waiting
// with it. Before, the run went on with that turn as its own and was shown
// waiting for its request until the member answered it.
func TestARefusingRunLeavesTheNextRunsTurnAlone(t *testing.T) {
	a := scheduleApp(t)
	h := connected(t, a, "demo")
	s, err := h.CreateSession()
	if err != nil {
		t.Fatal(err)
	}
	saved, err := a.SaveSchedule(schedule.Schedule{
		Agent: "demo", Session: s.ID, Name: "Morning sum-up", Prompt: "Sum up yesterday's builds", Asks: schedule.AsksRefuse,
		Rule: schedule.Rule{Kind: schedule.Daily, At: "09:00"}, On: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.RunScheduleNow(saved.ID); err != nil {
		t.Fatal(err)
	}
	waitRun(t, a, saved.ID, func(r schedule.Run) bool { return h.Standing(s.ID).At(byRun(r.ID)) && h.Standing(s.ID).Busy })
	deadline := time.Now().Add(90 * time.Second)
	for h.Standing(s.ID).Busy {
		if time.Now().After(deadline) {
			t.Fatal("the run's turn did not end")
		}
		time.Sleep(2 * time.Millisecond)
	}
	// Another schedule's prompt, as its run sends it; the stand-in asks for
	// permission before it pushes.
	other := byRun("0123456789abcdef")
	if err := h.SendFor(other, true, s.ID, "Commit and push this.", "", ""); err != nil {
		t.Fatal(err)
	}
	waited := false
	var run schedule.Run
	for {
		now, _ := a.data().Schedule(saved.ID)
		run = now.Runs[0]
		waited = waited || run.Outcome == schedule.Waiting
		if run.Over() {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the run went on with the other run's turn: %+v, the conversation %+v", run, h.Standing(s.ID))
		}
		time.Sleep(20 * time.Millisecond)
	}
	if run.Outcome != schedule.Done || waited {
		t.Errorf("the run ended as %+v, shown waiting: %v", run, waited)
	}
	stand := h.Standing(s.ID)
	for ; len(stand.Permissions) != 1; stand = h.Standing(s.ID) {
		if !stand.Busy || time.Now().After(deadline) {
			t.Fatalf("the other run's request did not wait for the member: %+v", stand)
		}
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(2 * followEvery)
	if now := h.Standing(s.ID); len(now.Permissions) != 1 || !now.At(other) {
		t.Errorf("the other run's request was answered: %+v", now)
	}
}

// With the window in the notification area, what the member's turn after a
// run's asks is told of at once, though the run has not looked since its own
// turn ended: the run no longer follows the conversation, and tells of
// nothing in it. Its own turn's end is still the run's to tell of.
func TestARequestInTheTurnAfterARunsIsToldInTheTray(t *testing.T) {
	a := scheduleApp(t)
	h := connected(t, a, "demo")
	s, err := h.CreateSession()
	if err != nil {
		t.Fatal(err)
	}
	// A run that follows the conversation and does not look meanwhile.
	sched := schedule.Schedule{ID: "sch1", Agent: "demo", Session: s.ID, Name: "Morning sum-up", Prompt: "Sum up yesterday's builds",
		Rule: schedule.Rule{Kind: schedule.Daily, At: "09:00"}}
	sched.Add(schedule.Run{ID: "r1", Session: s.ID, Outcome: schedule.Running, Started: time.Now()})
	if err := a.data().PutSchedule(sched); err != nil {
		t.Fatal(err)
	}
	a.markLive("r1")
	t.Cleanup(func() { a.unmarkLive("r1") })
	type heard struct {
		body string
		told bool
	}
	var mu sync.Mutex
	var got []heard
	a.inTray.Store(true)
	a.away.tell = func(agent, session, body string) {
		_, told := a.awayTitle(agent, session) // what tellAway decides by
		mu.Lock()
		defer mu.Unlock()
		got = append(got, heard{body, told})
	}
	seen := func(body string) (heard, bool) {
		mu.Lock()
		defer mu.Unlock()
		for _, x := range got {
			if x.body == body {
				return x, true
			}
		}
		return heard{}, false
	}
	wait := func(body string) heard {
		t.Helper()
		for deadline := time.Now().Add(90 * time.Second); ; time.Sleep(5 * time.Millisecond) {
			if x, ok := seen(body); ok {
				return x
			}
			if time.Now().After(deadline) {
				t.Fatalf("not heard: %q; the conversation %+v", body, h.Standing(s.ID))
			}
		}
	}
	if err := h.SendFor(byRun("r1"), true, s.ID, "Sum up yesterday's builds", "", ""); err != nil {
		t.Fatal(err)
	}
	// The page sends the member's message as it hears the turn end.
	if x := wait(a.words().runDone); x.told {
		t.Errorf("the end of the run's own turn was told of as the conversation's")
	}
	if err := a.SendMessage("demo", s.ID, "Commit and push this.", "", "", ""); err != nil {
		t.Fatal(err)
	}
	if x := wait(a.words().runWaiting); !x.told {
		t.Errorf("the request of the member's turn after the run's was not told of: %+v", h.Standing(s.ID))
	}
}
