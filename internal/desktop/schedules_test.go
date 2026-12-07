package desktop

import (
	"strings"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/chat"
	"engineering-flow-platform-spark/internal/schedule"
	"engineering-flow-platform-spark/internal/store"
)

// scheduleApp is terminalApp whose assistants are let go when the test ends.
func scheduleApp(t *testing.T) *App {
	t.Helper()
	a, _ := terminalApp(t)
	t.Cleanup(func() {
		a.runGen.Add(1) // the runs still followed end
		a.mu.Lock()
		hubs := a.hubs
		a.mu.Unlock()
		for _, h := range hubs {
			h.Disconnect()
		}
	})
	return a
}

// waitRun waits for the schedule's latest run to be as wanted.
func waitRun(t *testing.T, a *App, id string, as func(schedule.Run) bool) schedule.Run {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	var last schedule.Run
	for time.Now().Before(deadline) {
		if s, ok := a.data().Schedule(id); ok && len(s.Runs) > 0 {
			last = s.Runs[0]
			if as(last) {
				return last
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("the run did not get there: %+v", last)
	return last
}

func TestScheduledRunOpensAConversationOfItsOwn(t *testing.T) {
	a := scheduleApp(t)
	saved, err := a.SaveSchedule(schedule.Schedule{
		Agent: "demo", Name: "Morning sum-up", Prompt: "Sum up yesterday's builds",
		Rule: schedule.Rule{Kind: schedule.Daily, At: "09:00"}, On: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if saved.Next.IsZero() || saved.Asks != schedule.AsksWait || saved.Limit != schedule.DefaultLimit {
		t.Fatalf("saved as %+v", saved)
	}
	if err := a.RunScheduleNow(saved.ID); err != nil {
		t.Fatal(err)
	}
	if err := a.RunScheduleNow(saved.ID); err == nil {
		t.Fatal("a second run started while the first went on")
	}
	run := waitRun(t, a, saved.ID, func(r schedule.Run) bool { return r.Over() })
	if run.Outcome != schedule.Done || run.Session == "" || !run.Due.IsZero() {
		t.Fatalf("the run ended as %+v", run)
	}
	// The conversation keeps the name it was given before the first message.
	list, err := a.ListSessions("demo")
	if err != nil {
		t.Fatal(err)
	}
	title := ""
	for _, s := range list.Sessions {
		if s.ID == run.Session {
			title = s.Title
		}
	}
	if !strings.HasPrefix(title, "Morning sum-up · ") {
		t.Fatalf("the run's conversation is called %q", title)
	}
	if s, _ := a.data().Schedule(saved.ID); !s.On {
		t.Fatal("a daily schedule switched off after a run")
	}
}

func TestWatchChecksUntilItIsSwitchedOff(t *testing.T) {
	a := scheduleApp(t)
	saved, err := a.SaveSchedule(schedule.Schedule{
		Agent: "demo", Prompt: "Is build 483 of release-build done?", Rule: schedule.Rule{Kind: schedule.Watch}, On: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if saved.Rule.Every != schedule.DefaultEvery || saved.Rule.For != schedule.DefaultFor {
		t.Fatalf("the watch is %+v", saved.Rule)
	}
	// Saved switched on, it started: the demo's first check finds the build going.
	run := waitRun(t, a, saved.ID, func(r schedule.Run) bool { return r.Checks == 1 && !r.NextCheck.IsZero() })
	if run.Outcome != schedule.Running || !strings.Contains(run.Status, "40%") {
		t.Fatalf("after the first check: %+v", run)
	}
	if next := time.Until(run.NextCheck); next < 9*time.Minute || next > 10*time.Minute {
		t.Fatalf("the next check is in %v", next)
	}
	s, _ := a.data().Schedule(saved.ID)
	s.On = false
	if _, err := a.SaveSchedule(s); err != nil {
		t.Fatal(err)
	}
	run = waitRun(t, a, saved.ID, func(r schedule.Run) bool { return r.Over() })
	if run.Outcome != schedule.Stopped || run.Why != schedule.WhyOff || !run.NextCheck.IsZero() {
		t.Fatalf("switched off, the run ended as %+v", run)
	}
}

func TestWatchEndsWhenTheAssistantSaysItIsOver(t *testing.T) {
	a := scheduleApp(t)
	// The demo's assistant finds the build over when asked "again".
	saved, err := a.SaveSchedule(schedule.Schedule{
		Agent: "demo", Prompt: "Check it again now: is build 483 of release-build done?", Rule: schedule.Rule{Kind: schedule.Watch, Every: 5, For: 1}, On: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	run := waitRun(t, a, saved.ID, func(r schedule.Run) bool { return r.Over() })
	if run.Outcome != schedule.Done || run.Checks != 1 || !strings.HasPrefix(run.Status, "Build #483 passed") || !run.NextCheck.IsZero() {
		t.Fatalf("the watch ended as %+v", run)
	}
	if s, _ := a.data().Schedule(saved.ID); s.On {
		t.Fatal("a watch that is over is still on")
	}
	// Started again by hand, it switches itself on.
	if err := a.RunScheduleNow(saved.ID); err != nil {
		t.Fatal(err)
	}
	if s, _ := a.data().Schedule(saved.ID); !s.On {
		t.Fatal("a watch started by hand is off")
	}
	waitRun(t, a, saved.ID, func(r schedule.Run) bool { return r.Over() })
}

// plainApp has an assistant in its store and no lor: nothing it starts gets far.
func plainApp(t *testing.T) (*App, *store.Store) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := st.PutAgent(store.Agent{Name: "demo", Workspace: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	return &App{main: st, hubs: map[string]*chat.Hub{}}, st
}

func TestRunsLeftWhenSparkEndedAreClosed(t *testing.T) {
	a, st := plainApp(t)
	left := schedule.Schedule{
		ID: "w", Name: "watch", Agent: "demo", Prompt: "x", Rule: schedule.Rule{Kind: schedule.Watch, Every: 10, For: 12}, On: true,
		Runs: []schedule.Run{{ID: "r", Started: time.Now().Add(-time.Hour), Outcome: schedule.Running, NextCheck: time.Now().Add(time.Minute)}},
	}
	if err := st.PutSchedule(left); err != nil {
		t.Fatal(err)
	}
	got := a.ListSchedules().Schedules[0]
	r := got.Runs[0]
	if got.On || r.Outcome != schedule.Stopped || r.Why != schedule.WhyClosed || r.Ended.IsZero() || !r.NextCheck.IsZero() {
		t.Fatalf("left run: on=%v %+v", got.On, r)
	}
}

func TestDueSchedulesAreDealtWithOnce(t *testing.T) {
	a, st := plainApp(t)
	day := func(text string) time.Time {
		at, err := time.ParseInLocation("2006-01-02 15:04", text, schedule.Zone)
		if err != nil {
			t.Fatal(err)
		}
		return at
	}
	base := schedule.Schedule{Agent: "demo", Prompt: "x", Rule: schedule.Rule{Kind: schedule.Daily, At: "09:00"}, On: true, Last: day("2026-12-04 10:00")}
	missed := base
	missed.ID, missed.Missed = "missed", schedule.MissedSkip
	busy := base
	busy.ID, busy.Last = "busy", day("2026-12-07 08:00")
	busy.Runs = []schedule.Run{{ID: "going", Outcome: schedule.Waiting}}
	once := missed
	once.ID, once.Rule = "once", schedule.Rule{Kind: schedule.Once, At: "2026-12-07T09:10"}
	for _, s := range []schedule.Schedule{missed, busy, once} {
		if err := st.PutSchedule(s); err != nil {
			t.Fatal(err)
		}
	}
	a.markLive("going")            // its run is followed: not one left by an ended Spark
	now := day("2026-12-07 09:30") // past the grace: 09:00 was missed
	a.checkSchedules(now)
	a.checkSchedules(now) // dealt with once: the second pass finds nothing due

	m, _ := st.Schedule("missed")
	if len(m.Runs) != 1 || m.Runs[0].Outcome != schedule.Missed || !m.Runs[0].Due.Equal(day("2026-12-07 09:00")) || !m.Last.Equal(day("2026-12-07 09:00")) {
		t.Fatalf("missed: %+v last %v", m.Runs, m.Last)
	}
	b, _ := st.Schedule("busy")
	if len(b.Runs) != 2 || b.Runs[0].Outcome != schedule.Skipped || b.Runs[0].Why != schedule.WhyBusy || b.Runs[1].Outcome != schedule.Waiting {
		t.Fatalf("busy: %+v", b.Runs)
	}
	if !b.On || !m.On {
		t.Fatal("a daily schedule switched off when it was dealt with")
	}
	// A schedule for once switches off with its one time, run or not.
	o, _ := st.Schedule("once")
	if len(o.Runs) != 1 || o.Runs[0].Outcome != schedule.Missed || o.On {
		t.Fatalf("once: on=%v %+v", o.On, o.Runs)
	}
}
