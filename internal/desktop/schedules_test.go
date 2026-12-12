package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/chat"
	"engineering-flow-platform-spark/internal/opencode"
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
	if s, _ := a.data().Schedule(saved.ID); s.On || s.EndedWhy != schedule.EndedDone || s.Ended.IsZero() {
		t.Fatalf("a watch that is over: on=%v ended %q", s.On, s.EndedWhy)
	}
	// Started again by hand, it switches itself on, and has not ended.
	if err := a.RunScheduleNow(saved.ID); err != nil {
		t.Fatal(err)
	}
	if s, _ := a.data().Schedule(saved.ID); !s.On || s.EndedWhy != "" || !s.Ended.IsZero() {
		t.Fatalf("a watch started by hand: on=%v ended %q", s.On, s.EndedWhy)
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

func TestAnUnfinishedRunBehindASkip(t *testing.T) {
	a, st := plainApp(t)
	now := time.Date(2026, 12, 8, 9, 0, 0, 0, schedule.Zone)
	s := schedule.Schedule{
		ID: "s", Agent: "demo", Prompt: "x", On: true,
		Rule: schedule.Rule{Kind: schedule.Daily, At: "09:00"}, Last: now.Add(-24 * time.Hour),
		Runs: []schedule.Run{
			{ID: "skip", Outcome: schedule.Skipped, Why: schedule.WhyBusy},
			{ID: "going", Session: "chat", Outcome: schedule.Waiting},
		},
	}
	if err := st.PutSchedule(s); err != nil {
		t.Fatal(err)
	}
	a.markLive("going")
	if _, tell := a.awayTitle(s.Agent, "chat"); tell {
		t.Error("the run already tells the member of its conversation")
	}
	if _, tell := a.awayTitle(s.Agent, "other"); !tell {
		t.Error("another conversation was silenced")
	}
	a.checkSchedules(now)
	got, _ := st.Schedule(s.ID)
	if len(got.Runs) != 3 || got.Runs[0].Why != schedule.WhyBusy || got.Runs[2].Outcome != schedule.Waiting {
		t.Fatalf("another run was not skipped: %+v", got.Runs)
	}
	if err := a.RunScheduleNow(s.ID); err == nil || !strings.Contains(err.Error(), "still going") {
		t.Fatalf("Run now did not wait for the earlier run: %v", err)
	}
	// On restart the skipped times stay skipped and the old run is closed.
	a.unmarkLive("going")
	runs := a.ListSchedules().Schedules[0].Runs
	if runs[0].Outcome != schedule.Skipped || runs[1].Outcome != schedule.Skipped || runs[2].Why != schedule.WhyClosed {
		t.Fatalf("after restart: %+v", runs)
	}
}

func TestAWakeAfterASkip(t *testing.T) {
	now := time.Now()
	s := schedule.Schedule{
		On: true, Wake: true, Rule: schedule.Rule{Kind: schedule.Watch},
		Runs: []schedule.Run{
			{Outcome: schedule.Skipped},
			{Outcome: schedule.Running, NextCheck: now.Add(10 * time.Minute)},
		},
	}
	if got := wakeAt([]ScheduleView{{Schedule: s}}, now); !got.Equal(s.Runs[1].NextCheck.Add(-wakeEarly)) {
		t.Fatalf("wake for a watch behind a skip: %v", got)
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

func TestARunGoesWithItsModelAndFiles(t *testing.T) {
	a := scheduleApp(t)
	info, _ := a.data().Agent("demo")
	if err := os.MkdirAll(filepath.Join(info.Workspace, "uploads"), 0o700); err != nil {
		t.Fatal(err)
	}
	notes := filepath.Join(info.Workspace, "uploads", "notes.md")
	if err := os.WriteFile(notes, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	sum := schedule.Schedule{
		Agent: "demo", Prompt: "Sum up the notes", Rule: schedule.Rule{Kind: schedule.Cron, Cron: "0 9 * * 1-5"},
		Model: "github-copilot/gpt-5.5", Effort: "high", Files: []schedule.File{{Name: "notes.md", Path: "/workspace/uploads/notes.md"}},
	}
	gone := sum
	gone.Files = []schedule.File{{Name: "gone.md", Path: "/workspace/uploads/gone.md"}}
	if _, err := a.SaveSchedule(gone); err == nil || !strings.Contains(err.Error(), "gone.md") {
		t.Fatalf("a file not in the project was saved: %v", err)
	}
	saved, err := a.SaveSchedule(sum)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.RunScheduleNow(saved.ID); err != nil {
		t.Fatal(err)
	}
	run := waitRun(t, a, saved.ID, func(r schedule.Run) bool { return r.Over() })
	if run.Outcome != schedule.Done {
		t.Fatalf("the run ended as %+v", run)
	}
	tr, err := a.GetTranscript("demo", run.Session)
	if err != nil {
		t.Fatal(err)
	}
	var first *opencode.Message
	for i := range tr.Messages {
		if tr.Messages[i].Role == "user" {
			first = &tr.Messages[i]
			break
		}
	}
	if first == nil {
		t.Fatal("the run's conversation has no message")
	}
	text := ""
	for _, p := range first.Parts {
		text += p.Text
	}
	if first.Model != "github-copilot/gpt-5.5" || first.Variant != "high" {
		t.Fatalf("the message went to %q at %q", first.Model, first.Variant)
	}
	if !strings.HasPrefix(text, "Sum up the notes\n\n") || !strings.HasSuffix(text, "\n- /workspace/uploads/notes.md") {
		t.Fatalf("the message said %q", text)
	}

	// A file taken away since fails the run, saying which.
	if err := os.Remove(notes); err != nil {
		t.Fatal(err)
	}
	if err := a.RunScheduleNow(saved.ID); err != nil {
		t.Fatal(err)
	}
	run = waitRun(t, a, saved.ID, func(r schedule.Run) bool { return r.Over() })
	if run.Outcome != schedule.Failed || !strings.Contains(run.Error, "notes.md") || run.Session != "" {
		t.Fatalf("with its file gone the run ended as %+v", run)
	}
	// It can still be switched off, as the switch on its head saves it.
	listed := findSchedule(t, a, saved.ID)
	listed.On = !listed.On
	if _, err := a.SaveSchedule(listed); err != nil {
		t.Fatalf("switching a schedule whose file is gone: %v", err)
	}
	// Attached again, a file not there is refused.
	listed.Files = append(listed.Files, schedule.File{Path: "/workspace/uploads/gone.md"})
	if _, err := a.SaveSchedule(listed); err == nil {
		t.Fatal("a file newly attached that is not there was saved")
	}
}

func findSchedule(t *testing.T, a *App, id string) schedule.Schedule {
	t.Helper()
	for _, v := range a.ListSchedules().Schedules {
		if v.ID == id {
			return v.Schedule
		}
	}
	t.Fatalf("no schedule %s", id)
	return schedule.Schedule{}
}

func TestTheComputerWakesAMinuteBeforeTheFirstRunThatWakesIt(t *testing.T) {
	now := time.Date(2026, 12, 7, 8, 0, 0, 0, schedule.Zone)
	view := func(wake, on bool, next time.Time) ScheduleView {
		return ScheduleView{Schedule: schedule.Schedule{Wake: wake, On: on, Rule: schedule.Rule{Kind: schedule.Daily, At: "09:00"}}, Next: next}
	}
	watch := ScheduleView{Schedule: schedule.Schedule{
		Wake: true, On: true, Rule: schedule.Rule{Kind: schedule.Watch, Every: 10, For: 12},
		Runs: []schedule.Run{{Outcome: schedule.Running, NextCheck: now.Add(40 * time.Minute)}},
	}}
	for name, c := range map[string]struct {
		list []ScheduleView
		want time.Time
	}{
		"none wakes":        {[]ScheduleView{view(false, true, now.Add(time.Hour))}, time.Time{}},
		"off":               {[]ScheduleView{view(true, false, now.Add(time.Hour))}, time.Time{}},
		"the earliest":      {[]ScheduleView{view(true, true, now.Add(2*time.Hour)), view(true, true, now.Add(time.Hour)), view(false, true, now.Add(time.Minute))}, now.Add(59 * time.Minute)},
		"a watch's check":   {[]ScheduleView{view(true, true, now.Add(time.Hour)), watch}, now.Add(39 * time.Minute)},
		"due in seconds":    {[]ScheduleView{view(true, true, now.Add(30*time.Second))}, now.Add(30 * time.Second)},
		"past":              {[]ScheduleView{view(true, true, now.Add(-time.Minute))}, time.Time{}},
		"never comes again": {[]ScheduleView{view(true, true, time.Time{})}, time.Time{}},
	} {
		if got := wakeAt(c.list, now); !got.Equal(c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
