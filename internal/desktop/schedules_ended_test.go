package desktop

import (
	"encoding/json"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/schedule"
)

func TestSchedulesSayWhyTheyEnded(t *testing.T) {
	a, st := plainApp(t)
	at, _ := time.ParseInLocation("2006-01-02 15:04", "2026-12-07 09:30", schedule.Zone)
	watch := schedule.Rule{Kind: schedule.Watch, Every: 10, For: 12}
	running := func(id string) []schedule.Run {
		return []schedule.Run{{ID: id, Started: at.Add(-time.Hour), Outcome: schedule.Running}}
	}
	put := func(s schedule.Schedule) {
		t.Helper()
		if s.Agent == "" {
			s.Agent, s.Prompt = "demo", "x"
		}
		if err := st.PutSchedule(s); err != nil {
			t.Fatal(err)
		}
	}
	got := func(id string) schedule.Schedule {
		t.Helper()
		s, ok := st.Schedule(id)
		if !ok {
			t.Fatalf("%s is gone", id)
		}
		return s
	}

	// A watch ends when its check says it is over, or its hours run out; it
	// is paused when it fails, the member switches it off, or Spark closed.
	for _, c := range []struct{ id, outcome, why, ended string }{
		{"done", schedule.Done, "", schedule.EndedDone},
		{"gaveup", schedule.Stopped, schedule.WhyGaveUp, schedule.EndedLimit},
		{"failed", schedule.Failed, "", ""},
		{"off", schedule.Stopped, schedule.WhyOff, ""},
		{"limit", schedule.Stopped, schedule.WhyLimit, ""},
	} {
		put(schedule.Schedule{ID: c.id, Rule: watch, On: true, Runs: running("r-" + c.id)})
		a.markLive("r-" + c.id)
		r := &scheduleRun{a: a, st: st, s: got(c.id), id: "r-" + c.id}
		r.end(c.outcome, c.why, "")
		s := got(c.id)
		if s.On || s.EndedWhy != c.ended || s.Ended.IsZero() != (c.ended == "") {
			t.Fatalf("%s: on=%v ended %q at %v", c.id, s.On, s.EndedWhy, s.Ended)
		}
	}

	// A watch whose run Spark left behind is paused, not ended.
	put(schedule.Schedule{ID: "left", Rule: watch, On: true, Runs: running("r-left")})
	a.closeLeftRuns(st)
	if s := got("left"); s.On || s.EndedWhy != "" || !s.Ended.IsZero() {
		t.Fatalf("left: on=%v ended %q", s.On, s.EndedWhy)
	}

	// A schedule for once ends with its one time.
	put(schedule.Schedule{ID: "once", Rule: schedule.Rule{Kind: schedule.Once, At: "2026-12-07T09:10"}, On: true, Missed: schedule.MissedSkip, Last: at.Add(-time.Hour)})
	a.checkSchedules(at)
	if s := got("once"); s.On || s.EndedWhy != schedule.EndedOnce || !s.Ended.Equal(at) {
		t.Fatalf("once: on=%v ended %q at %v", s.On, s.EndedWhy, s.Ended)
	}

	// Saved off, it stays ended; switched on, it is not; paused, it is not ended.
	future := schedule.Rule{Kind: schedule.Once, At: time.Now().Add(48 * time.Hour).In(schedule.Zone).Format("2006-01-02T15:04")}
	put(schedule.Schedule{ID: "again", Rule: future, Ended: at, EndedWhy: schedule.EndedOnce})
	off := got("again")
	off.Name = "renamed"
	if _, err := a.SaveSchedule(off); err != nil {
		t.Fatal(err)
	}
	if s := got("again"); s.EndedWhy != schedule.EndedOnce || !s.Ended.Equal(at) {
		t.Fatalf("saved off: ended %q at %v", s.EndedWhy, s.Ended)
	}
	on := got("again")
	on.On = true
	if _, err := a.SaveSchedule(on); err != nil {
		t.Fatal(err)
	}
	if s := got("again"); !s.On || s.EndedWhy != "" || !s.Ended.IsZero() {
		t.Fatalf("switched on: ended %q at %v", s.EndedWhy, s.Ended)
	}
	paused := got("again")
	paused.On = false
	if _, err := a.SaveSchedule(paused); err != nil {
		t.Fatal(err)
	}
	if s := got("again"); s.On || s.EndedWhy != "" || !s.Ended.IsZero() {
		t.Fatalf("paused: ended %q at %v", s.EndedWhy, s.Ended)
	}

	// efp schedule resume makes it a proposal again, which has not ended.
	put(schedule.Schedule{ID: "resumed", Rule: watch, Origin: "ses_1", Chat: true, Ended: at, EndedWhy: schedule.EndedDone})
	if _, err := a.proposeAgain("demo", got("resumed")); err != nil {
		t.Fatal(err)
	}
	if s := got("resumed"); !s.Proposed || s.EndedWhy != "" || !s.Ended.IsZero() {
		t.Fatalf("resumed: proposed=%v ended %q", s.Proposed, s.EndedWhy)
	}

	// One saved before Spark said why loads as not ended.
	var old schedule.Schedule
	if err := json.Unmarshal([]byte(`{"id":"x","on":false,"rule":{"kind":"once","at":"2026-12-01T09:00"}}`), &old); err != nil {
		t.Fatal(err)
	}
	if old.EndedWhy != "" || !old.Ended.IsZero() {
		t.Fatalf("old: ended %q at %v", old.EndedWhy, old.Ended)
	}
}

func TestEndedChatSchedulesGoAfterAWeek(t *testing.T) {
	a, st := plainApp(t)
	now, _ := time.ParseInLocation("2006-01-02 15:04", "2026-12-10 12:00", schedule.Zone)
	long := now.Add(-endedKeep - time.Minute)
	rule := schedule.Rule{Kind: schedule.Once, At: "2026-11-01T09:00"}
	for _, s := range []schedule.Schedule{
		{ID: "old", Chat: true, Ended: long, EndedWhy: schedule.EndedDone},
		{ID: "recent", Chat: true, Ended: now.Add(-endedKeep + 10*time.Minute), EndedWhy: schedule.EndedOnce},
		{ID: "members", Ended: long, EndedWhy: schedule.EndedOnce},
		{ID: "paused", Chat: true, Last: long},
		{ID: "proposed", Chat: true, Proposed: true, Ended: long, EndedWhy: schedule.EndedDone},
	} {
		s.Agent, s.Prompt, s.Rule = "demo", "x", rule
		if err := st.PutSchedule(s); err != nil {
			t.Fatal(err)
		}
	}
	left := func() (ids []string) {
		for _, s := range st.Schedules() {
			ids = append(ids, s.ID)
		}
		return ids
	}
	a.checkSchedules(now)
	if ids := left(); len(ids) != 4 || ids[0] != "recent" {
		t.Fatalf("after the first sweep: %v", ids)
	}
	// Looked for at most once an hour: "recent" is past its week at +30m,
	// and goes at the next look, an hour after the first.
	a.checkSchedules(now.Add(30 * time.Minute))
	if ids := left(); len(ids) != 4 {
		t.Fatalf("swept again within the hour: %v", ids)
	}
	a.checkSchedules(now.Add(sweepEvery))
	if ids := left(); len(ids) != 3 || ids[0] != "members" {
		t.Fatalf("after the hour: %v", ids)
	}
}

func TestAOnceScheduleThatRanBeforeLoadsAsEnded(t *testing.T) {
	a, st := plainApp(t)
	ran := time.Now().Add(-48 * time.Hour)
	past := schedule.Rule{Kind: schedule.Once, At: ran.In(schedule.Zone).Format("2006-01-02T15:04")}
	future := schedule.Rule{Kind: schedule.Once, At: time.Now().Add(48 * time.Hour).In(schedule.Zone).Format("2006-01-02T15:04")}
	runs := []schedule.Run{{ID: "r", Started: ran, Ended: ran, Outcome: schedule.Done}}
	for _, s := range []schedule.Schedule{
		{ID: "ran", Rule: past, Runs: runs},
		{ID: "never", Rule: past},               // paused before its time came: nothing ran
		{ID: "ahead", Rule: future, Runs: runs}, // tried by hand, its time still to come
		{ID: "daily", Rule: schedule.Rule{Kind: schedule.Daily, At: "09:00"}, Runs: runs},
	} {
		s.Agent, s.Prompt = "demo", "x"
		if err := st.PutSchedule(s); err != nil {
			t.Fatal(err)
		}
	}
	got := map[string]schedule.Schedule{}
	for _, s := range a.ListSchedules().Schedules {
		got[s.ID] = s.Schedule
	}
	if s := got["ran"]; s.EndedWhy != schedule.EndedOnce || !s.Ended.Equal(ran) {
		t.Fatalf("ran: ended %q at %v", s.EndedWhy, s.Ended)
	}
	for _, id := range []string{"never", "ahead", "daily"} {
		if s := got[id]; s.EndedWhy != "" {
			t.Fatalf("%s: ended %q", id, s.EndedWhy)
		}
	}
}
