package schedule

import "testing"

func TestCronNextInHongKongTime(t *testing.T) {
	// 2026-12-07 is a Monday.
	for _, c := range []struct {
		expr, after, want string // want "" for never
	}{
		{"0 9 * * *", "2026-12-07 08:59", "2026-12-07 09:00"},
		{"0 9 * * *", "2026-12-07 09:00", "2026-12-08 09:00"},
		{"30 18 * * MON-FRI", "2026-12-11 19:00", "2026-12-14 18:30"},
		{"0 10 * * 0,3", "2026-12-07 12:00", "2026-12-09 10:00"},
		{"0 10 * * 7", "2026-12-07 12:00", "2026-12-13 10:00"},      // 7 is Sunday
		{"*/15 * * * *", "2026-12-07 10:01", "2026-12-07 10:15"},    // steps from the start
		{"5/20 9-11 * * *", "2026-12-07 09:30", "2026-12-07 09:45"}, // a/n runs to the end
		{"0 8-18/2 * * *", "2026-12-07 08:00", "2026-12-07 10:00"},  // a range with a step
		{"0 9 1 * *", "2026-12-07 00:00", "2027-01-01 09:00"},       // into the next year
		{"0 9 15 * mon", "2026-12-08 00:00", "2026-12-14 09:00"},    // day or weekday, whichever is first
		{"0 9 15 * mon", "2026-12-14 10:00", "2026-12-15 09:00"},    // both given: either one
		{"0 9 */2 * MON", "2026-12-07 10:00", "2026-12-21 09:00"},   // a day starting with *: both must match
		{"0 0 29 2 *", "2026-12-07 00:00", "2028-02-29 00:00"},      // a leap day
		{"0 12 31 FEB *", "2026-12-07 00:00", ""},                   // never
		{"59 23 31 dec *", "2026-12-31 23:59", "2027-12-31 23:59"},  // the last minute of the year
	} {
		got := Next(Rule{Kind: Cron, Cron: c.expr}, hk(c.after))
		if c.want == "" {
			if !got.IsZero() {
				t.Errorf("%s after %s: %v, want never", c.expr, c.after, got.In(Zone))
			}
			continue
		}
		if !got.Equal(hk(c.want)) {
			t.Errorf("%s after %s: %v, want %s", c.expr, c.after, got.In(Zone), c.want)
		}
	}
}

func TestCronRefusesWhatCannotRun(t *testing.T) {
	for _, expr := range []string{
		"",
		"0 9 * *",            // four fields
		"0 9 * * * *",        // six
		"60 9 * * *",         // no 60th minute
		"0 24 * * *",         // no 24th hour
		"0 9 0 * *",          // no day 0
		"0 9 * 13 *",         // no 13th month
		"0 9 * * 8",          // no 8th weekday
		"0 9-7 * * *",        // backwards
		"0 9 * * FUN",        // no such day
		"*/0 * * * *",        // no step of 0
		"* 9 * * *",          // every minute
		"0,3 9 * * *",        // three minutes apart
		"0 12 31 2 *",        // never
		"58 8,9 * * * extra", // six again
	} {
		if _, err := Clean(Schedule{Agent: "a", Prompt: "x", Rule: Rule{Kind: Cron, Cron: expr}}); err == nil {
			t.Errorf("accepted %q", expr)
		}
	}
	for _, expr := range []string{"*/5 * * * *", "0 9 * * 1-5", "0 0 1 1 *", "0 9 * JAN-MAR MON"} {
		if _, err := Clean(Schedule{Agent: "a", Prompt: "x", Rule: Rule{Kind: Cron, Cron: expr}}); err != nil {
			t.Errorf("refused %q: %v", expr, err)
		}
	}
}

func TestCronDueFoldsMissedTimes(t *testing.T) {
	s := Schedule{On: true, Rule: Rule{Kind: Cron, Cron: "0 */2 * * *"}, Last: hk("2026-12-07 07:30")}
	at, late, due := Due(s, hk("2026-12-07 12:10"))
	if !due || !late || !at.Equal(hk("2026-12-07 12:00")) {
		t.Fatalf("%v %v %v", at.In(Zone), late, due)
	}
}
