package schedule

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestParseWhen(t *testing.T) {
	good := map[string]Rule{
		"first-use":                    {Kind: FirstUse, At: "06:00"},
		"first-use from 8:30 weekdays": {Kind: FirstUse, At: "08:30", Days: []int{1, 2, 3, 4, 5}},
		"FirstUse from 07:00 mon,wed":  {Kind: FirstUse, At: "07:00", Days: []int{1, 3}},
		"daily 09:00":                  {Kind: Daily, At: "09:00"},
		"weekdays 9:05":                {Kind: Weekdays, At: "09:05"},
		"weekly mon,thu 17:00":         {Kind: Weekly, At: "17:00", Days: []int{1, 4}},
		"weekly fri-mon 08:00":         {Kind: Weekly, At: "08:00", Days: []int{0, 1, 5, 6}},
		"every 2h from 09:00":          {Kind: Hourly, Hours: 2, At: "09:00"},
		"every 3h":                     {Kind: Hourly, Hours: 3, At: "00:00"},
		"once 2030-01-02 09:00":        {Kind: Once, At: "2030-01-02T09:00"},
		"once 2030-01-02T09:00":        {Kind: Once, At: "2030-01-02T09:00"},
		"cron 0 9 * * 1-5":             {Kind: Cron, Cron: "0 9 * * 1-5"},
		"watch":                        {Kind: Watch, Every: DefaultEvery, For: DefaultFor},
		"watch every 15m for 6h":       {Kind: Watch, Every: 15, For: 6},
	}
	for text, want := range good {
		got, err := ParseWhen(text)
		if err != nil || got.Kind != want.Kind || got.At != want.At || got.Hours != want.Hours || got.Cron != want.Cron ||
			got.Every != want.Every || got.For != want.For || !slices.Equal(got.Days, want.Days) {
			t.Errorf("ParseWhen(%q) = %+v, %v; want %+v", text, got, err, want)
		}
		if _, err := cleanRule(got); err != nil {
			t.Errorf("ParseWhen(%q) gave a rule Clean refuses: %v", text, err)
		}
	}
	for _, text := range []string{"", "tomorrow", "daily", "daily 25:00", "weekly 09:00", "weekly xyz 09:00", "every x", "once soon",
		"cron 0 9 * *", "first-use from noon", "watch every", "watch often 5m"} {
		if got, err := ParseWhen(text); err == nil {
			t.Errorf("ParseWhen(%q) took it as %+v", text, got)
		}
	}
}

func TestDescribe(t *testing.T) {
	for rule, want := range map[*Rule]string{
		{Kind: FirstUse, At: "08:00", Days: []int{1, 2, 3, 4, 5}}: "Monday to Friday, the first time the member is at the computer from 08:00",
		{Kind: FirstUse, At: "06:00"}:                             "each day, the first time",
		{Kind: Weekly, At: "09:00", Days: []int{1, 4}}:            "on Mon, Thu at 09:00",
		{Kind: Hourly, At: "09:00", Hours: 2}:                     "every 2 hours from 09:00",
		{Kind: Watch, Every: 10, For: 12}:                         "every 10 minutes",
	} {
		if got := Describe(*rule); !strings.Contains(got, want) {
			t.Errorf("Describe(%+v) = %q, want it to say %q", *rule, got, want)
		}
	}
}

func TestFirstUse(t *testing.T) {
	s, err := Clean(Schedule{Agent: "a", Prompt: "p", When: Away, Missed: MissedSkip, Wake: true,
		Rule: Rule{Kind: FirstUse, At: "08:00", Days: []int{5, 1, 1, 2, 3, 4}}})
	if err != nil {
		t.Fatal(err)
	}
	// It is its own condition, and a time that passed is what it is for.
	if s.When != Anytime || s.Missed != MissedRun || s.Wake || !slices.Equal(s.Rule.Days, []int{1, 2, 3, 4, 5}) {
		t.Fatalf("cleaned as %+v", s)
	}
	every, err := Clean(Schedule{Agent: "a", Prompt: "p", Rule: Rule{Kind: FirstUse, At: "08:00", Days: []int{0, 1, 2, 3, 4, 5, 6}}})
	if err != nil || every.Rule.Days != nil {
		t.Fatalf("every day: %+v %v", every.Rule, err)
	}
	// Friday 2026-12-11 10:00 in Hong Kong: next is Monday at 08:00.
	friday := time.Date(2026, 12, 11, 10, 0, 0, 0, Zone)
	if next := Next(s.Rule, friday); !next.Equal(time.Date(2026, 12, 14, 8, 0, 0, 0, Zone)) {
		t.Fatalf("next after Friday: %v", next)
	}
	if next := Next(every.Rule, friday); !next.Equal(time.Date(2026, 12, 12, 8, 0, 0, 0, Zone)) {
		t.Fatalf("next every day: %v", next)
	}
	// Due since Monday 08:00, the member comes at 09:40: still the one run.
	s.On, s.Last = true, friday
	at, _, due := Due(s, time.Date(2026, 12, 14, 9, 40, 0, 0, Zone))
	if !due || !at.Equal(time.Date(2026, 12, 14, 8, 0, 0, 0, Zone)) {
		t.Fatalf("due: %v %v", at, due)
	}

	// Away all Monday, back Tuesday at 07:30: Monday's run waits for
	// Tuesday's 08:00 and the two are one.
	s.Last = time.Date(2026, 12, 11, 8, 0, 0, 0, Zone)
	early := time.Date(2026, 12, 15, 7, 30, 0, 0, Zone)
	if !FoldsIntoToday(s, early) || !Upcoming(s, early).Equal(time.Date(2026, 12, 15, 8, 0, 0, 0, Zone)) {
		t.Fatalf("Tuesday 07:30: folds=%v upcoming=%v", FoldsIntoToday(s, early), Upcoming(s, early))
	}
	if at, _, _ := Due(s, time.Date(2026, 12, 15, 8, 1, 0, 0, Zone)); !at.Equal(time.Date(2026, 12, 15, 8, 0, 0, 0, Zone)) || FoldsIntoToday(s, time.Date(2026, 12, 15, 8, 1, 0, 0, Zone)) {
		t.Fatalf("Tuesday 08:01: due at %v", at)
	}
	// Back on Saturday, a day it does not run: Friday's runs now.
	s.Last = time.Date(2026, 12, 10, 8, 0, 0, 0, Zone)
	if FoldsIntoToday(s, time.Date(2026, 12, 12, 7, 0, 0, 0, Zone)) {
		t.Fatal("Saturday held Friday's run back")
	}

	s.Idle = 10
	for _, c := range []struct {
		p    Presence
		here bool
	}{
		{Presence{Known: true, Idle: time.Minute}, true},
		{Presence{Known: true, Idle: 20 * time.Minute}, false},
		{Presence{Known: true, Locked: true}, false},
		{Presence{}, true}, // a computer that cannot tell does not hold the run back for ever
	} {
		if got := AtComputer(s, c.p); got != c.here {
			t.Errorf("AtComputer(%+v) = %v", c.p, got)
		}
	}
}

func TestAnAppTaskHasNoConversation(t *testing.T) {
	s, err := Clean(Schedule{App: "app-1", Task: "t", Session: "ses_1", Origin: "ses_1", Proposed: true, Replaces: "x",
		Rule: Rule{Kind: Daily, At: "09:00"}})
	if err != nil {
		t.Fatal(err)
	}
	if s.Session != "" || s.Origin != "" || s.Proposed || s.Replaces != "" {
		t.Fatalf("an app's task kept a conversation's fields: %+v", s)
	}
}
