package schedule

import (
	"strings"
	"testing"
	"time"
)

func hk(text string) time.Time {
	t, err := time.ParseInLocation("2006-01-02 15:04", text, Zone)
	if err != nil {
		panic(err)
	}
	return t
}

func TestNextFollowsEachKindInHongKongTime(t *testing.T) {
	// 2026-12-07 is a Monday.
	for _, c := range []struct {
		name  string
		rule  Rule
		after string
		want  string // "" for never
	}{
		{"daily later today", Rule{Kind: Daily, At: "09:00"}, "2026-12-07 08:59", "2026-12-07 09:00"},
		{"daily at the time is tomorrow", Rule{Kind: Daily, At: "09:00"}, "2026-12-07 09:00", "2026-12-08 09:00"},
		{"weekdays skip the weekend", Rule{Kind: Weekdays, At: "18:30"}, "2026-12-11 19:00", "2026-12-14 18:30"},
		{"weekly on the days picked", Rule{Kind: Weekly, At: "10:00", Days: []int{0, 3}}, "2026-12-07 12:00", "2026-12-09 10:00"},
		{"weekly round the week", Rule{Kind: Weekly, At: "10:00", Days: []int{1}}, "2026-12-07 10:00", "2026-12-14 10:00"},
		{"hourly from its time", Rule{Kind: Hourly, At: "09:00", Hours: 2}, "2026-12-07 10:15", "2026-12-07 11:00"},
		{"hourly past midnight", Rule{Kind: Hourly, At: "09:00", Hours: 2}, "2026-12-07 23:30", "2026-12-08 01:00"},
		{"once ahead", Rule{Kind: Once, At: "2026-12-08T09:00"}, "2026-12-07 12:00", "2026-12-08 09:00"},
		{"once passed", Rule{Kind: Once, At: "2026-12-08T09:00"}, "2026-12-08 09:00", ""},
		{"a watch has no time", Rule{Kind: Watch, Every: 10, For: 12}, "2026-12-07 12:00", ""},
	} {
		got := Next(c.rule, hk(c.after))
		if c.want == "" {
			if !got.IsZero() {
				t.Errorf("%s: %v, want never", c.name, got)
			}
			continue
		}
		if !got.Equal(hk(c.want)) {
			t.Errorf("%s: %v, want %s", c.name, got.In(Zone), c.want)
		}
	}
	// The computer's own zone does not matter: 01:00 UTC is 09:00 in Hong Kong.
	if got := Next(Rule{Kind: Daily, At: "09:00"}, time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)); !got.Equal(time.Date(2026, 12, 7, 1, 0, 0, 0, time.UTC)) {
		t.Errorf("in UTC: %v", got.UTC())
	}
}

func TestDueFoldsWhatWasMissedAndTellsLate(t *testing.T) {
	s := Schedule{On: true, Rule: Rule{Kind: Daily, At: "09:00"}, Last: hk("2026-12-01 12:00")}
	if _, _, due := Due(s, hk("2026-12-01 23:00")); due {
		t.Fatal("due before its time")
	}
	at, late, due := Due(s, hk("2026-12-02 09:01"))
	if !due || late || !at.Equal(hk("2026-12-02 09:00")) {
		t.Fatalf("on time: %v %v %v", at, late, due)
	}
	// Spark was off for days: the latest time stands for all of them.
	at, late, due = Due(s, hk("2026-12-07 11:00"))
	if !due || !late || !at.Equal(hk("2026-12-07 09:00")) {
		t.Fatalf("after days off: %v %v %v", at, late, due)
	}
	s.Last = at
	if _, _, due := Due(s, hk("2026-12-07 11:00")); due {
		t.Fatal("due again for the same time")
	}
	s.On = false
	if _, _, due := Due(s, hk("2026-12-09 09:00")); due {
		t.Fatal("due while off")
	}
	if !Upcoming(s, hk("2026-12-09 09:00")).IsZero() {
		t.Fatal("an upcoming time while off")
	}
}

func TestAllowedReadsTheCondition(t *testing.T) {
	here := Presence{Known: true, Idle: time.Minute}
	locked := Presence{Known: true, Locked: true}
	idle := Presence{Known: true, Idle: 11 * time.Minute}
	for _, c := range []struct {
		when string
		p    Presence
		ok   bool
		why  string
	}{
		{Anytime, Presence{}, true, ""},
		{Away, here, false, WhyHere},
		{Away, locked, true, ""},
		{Away, idle, true, ""},
		{Here, here, true, ""},
		{Here, locked, false, WhyAway},
		{Here, idle, false, WhyAway},
		{Away, Presence{}, false, WhyUnknown},
		{Here, Presence{}, false, WhyUnknown},
	} {
		ok, why := Allowed(Schedule{When: c.when, Idle: 10}, c.p)
		if ok != c.ok || why != c.why {
			t.Errorf("%q with %+v: %v %q", c.when, c.p, ok, why)
		}
	}
}

func TestCleanFillsAndRefuses(t *testing.T) {
	s, err := Clean(Schedule{Agent: " demo ", Prompt: "Sum up yesterday\nin three lines", Rule: Rule{Kind: Weekly, At: "09:00", Days: []int{5, 1, 5, 9}}})
	if err != nil {
		t.Fatal(err)
	}
	if s.Agent != "demo" || s.Name != "Sum up yesterday" || s.Idle != DefaultIdle || s.Limit != DefaultLimit || s.Missed != MissedRun || s.Asks != AsksWait {
		t.Fatalf("defaults: %+v", s)
	}
	if got := s.Rule.Days; len(got) != 2 || got[0] != 1 || got[1] != 5 {
		t.Fatalf("days: %v", got)
	}
	w, err := Clean(Schedule{Agent: "demo", Prompt: "Is job 12 done?", Rule: Rule{Kind: Watch, At: "09:00", Hours: 3}})
	if err != nil || w.Rule.Every != DefaultEvery || w.Rule.For != DefaultFor || w.Rule.At != "" || w.Rule.Hours != 0 {
		t.Fatalf("watch: %+v %v", w.Rule, err)
	}
	for _, bad := range []Schedule{
		{Prompt: "x", Rule: Rule{Kind: Daily, At: "09:00"}},
		{Agent: "a", Rule: Rule{Kind: Daily, At: "09:00"}},
		{Agent: "a", Prompt: "x", Rule: Rule{Kind: Daily, At: "9am"}},
		{Agent: "a", Prompt: "x", Rule: Rule{Kind: Weekly, At: "09:00"}},
		{Agent: "a", Prompt: "x", Rule: Rule{Kind: Hourly, At: "09:00", Hours: 25}},
		{Agent: "a", Prompt: "x", Rule: Rule{Kind: Once, At: "tomorrow"}},
		{Agent: "a", Prompt: "x", Rule: Rule{Kind: Watch, Every: 1}},
		{Agent: "a", Prompt: "x", Rule: Rule{Kind: Watch, For: 100}},
		{Agent: "a", Prompt: "x", Rule: Rule{Kind: "cron", At: "* * * * *"}},
		{Agent: "a", Prompt: "x", Rule: Rule{Kind: Daily, At: "09:00"}, When: "sometimes"},
		{Agent: "a", Prompt: strings.Repeat("x", MaxPrompt+1), Rule: Rule{Kind: Daily, At: "09:00"}},
	} {
		if _, err := Clean(bad); err == nil {
			t.Errorf("accepted %+v", bad.Rule)
		}
	}
}

func TestRunsKeepTheNewest(t *testing.T) {
	s := Schedule{}
	for i := range KeepRuns + 5 {
		s.Add(Run{ID: string(rune('a' + i)), Outcome: Done})
	}
	if len(s.Runs) != KeepRuns || s.Runs[0].ID != string(rune('a'+KeepRuns+4)) {
		t.Fatalf("kept %d, first %q", len(s.Runs), s.Runs[0].ID)
	}
	s.Add(Run{ID: "now", Outcome: Running})
	if !s.Busy() {
		t.Fatal("not busy with a run going")
	}
	if !s.Change("now", func(r *Run) { r.Outcome = Waiting }) || !s.Busy() {
		t.Fatal("waiting is not busy")
	}
	s.Change("now", func(r *Run) { r.Outcome = Failed })
	if s.Busy() {
		t.Fatal("busy after it failed")
	}
}

func TestVerdictReadsTheLastMark(t *testing.T) {
	for _, c := range []struct {
		reply string
		over  bool
		line  string
	}{
		{"Checked the job.\n[WAITING] Build #123 is at 40%.", false, "Build #123 is at 40%."},
		{"It finished.\n\n**[DONE]** Build #123 passed.", true, "Build #123 passed."},
		{"`[done]`: 构建 #123 失败了", true, "构建 #123 失败了"},
		{"[DONE] earlier\nnow\n[WAITING] still queued", false, "still queued"},
		{"No mark at all", false, ""},
	} {
		over, line := Verdict(c.reply)
		if over != c.over || line != c.line {
			t.Errorf("%q: %v %q", c.reply, over, line)
		}
	}
}
