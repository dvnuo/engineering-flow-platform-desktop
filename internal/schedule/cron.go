package schedule

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// A cron expression: five fields, minute hour day-of-month month weekday, in
// Hong Kong time. A field takes *, a number, a range a-b, a list a,b and a step
// */n or a-b/n; months may be JAN to DEC and weekdays SUN to SAT, with 7 also
// Sunday. As in cron, when both the day of the month and the weekday are
// given (neither starts with *), a day that matches either is taken; when one
// starts with *, a day must match both.
type cron struct {
	minute, hour, day, month, weekday uint64 // bit n set: n matches
	anyDay, anyWeekday                bool   // the field starts with *
}

var (
	monthNames   = []string{"JAN", "FEB", "MAR", "APR", "MAY", "JUN", "JUL", "AUG", "SEP", "OCT", "NOV", "DEC"}
	weekdayNames = []string{"SUN", "MON", "TUE", "WED", "THU", "FRI", "SAT"}
)

// MinCronGap is how close two runs of a cron schedule may come: each run is a
// conversation of its own.
const MinCronGap = 5 * time.Minute

func parseCron(expr string) (cron, error) {
	fields := strings.Fields(expr)
	if len(fields) != 5 {
		return cron{}, errors.New("a cron expression has five fields: minute hour day month weekday")
	}
	var c cron
	var err error
	parts := []struct {
		name     string
		lo, hi   int
		names    []string
		nameBase int
		into     *uint64
	}{
		{"minute", 0, 59, nil, 0, &c.minute},
		{"hour", 0, 23, nil, 0, &c.hour},
		{"day of the month", 1, 31, nil, 0, &c.day},
		{"month", 1, 12, monthNames, 1, &c.month},
		{"weekday", 0, 7, weekdayNames, 0, &c.weekday},
	}
	for i, p := range parts {
		if *p.into, err = cronField(fields[i], p.lo, p.hi, p.names, p.nameBase); err != nil {
			return cron{}, fmt.Errorf("the %s field: %w", p.name, err)
		}
	}
	if c.weekday&(1<<7) != 0 { // 7 is Sunday too
		c.weekday = c.weekday&^(1<<7) | 1
	}
	c.anyDay = strings.HasPrefix(fields[2], "*")
	c.anyWeekday = strings.HasPrefix(fields[4], "*")
	return c, nil
}

func cronField(field string, lo, hi int, names []string, base int) (uint64, error) {
	var bits uint64
	for item := range strings.SplitSeq(field, ",") {
		span, stepText, stepped := strings.Cut(item, "/")
		step := 1
		if stepped {
			n, err := strconv.Atoi(stepText)
			if err != nil || n < 1 || n > hi {
				return 0, fmt.Errorf("%q is not a step", stepText)
			}
			step = n
		}
		from, to := lo, hi
		switch {
		case span == "*":
		case strings.Contains(span, "-"):
			a, b, _ := strings.Cut(span, "-")
			var err error
			if from, err = cronValue(a, lo, hi, names, base); err != nil {
				return 0, err
			}
			if to, err = cronValue(b, lo, hi, names, base); err != nil {
				return 0, err
			}
			if from > to {
				return 0, fmt.Errorf("%q runs backwards", span)
			}
		default:
			n, err := cronValue(span, lo, hi, names, base)
			if err != nil {
				return 0, err
			}
			from = n
			if !stepped {
				to = n // a/n runs from a to the end
			}
		}
		for n := from; n <= to; n += step {
			bits |= 1 << n
		}
	}
	return bits, nil
}

func cronValue(text string, lo, hi int, names []string, base int) (int, error) {
	for i, name := range names {
		if strings.EqualFold(text, name) {
			return base + i, nil
		}
	}
	n, err := strconv.Atoi(text)
	if err != nil || n < lo || n > hi {
		return 0, fmt.Errorf("%q is not %d to %d", text, lo, hi)
	}
	return n, nil
}

func (c cron) onDay(t time.Time) bool {
	day := c.day&(1<<t.Day()) != 0
	weekday := c.weekday&(1<<int(t.Weekday())) != 0
	if c.anyDay || c.anyWeekday {
		return day && weekday
	}
	return day || weekday
}

// next is the first minute after after that matches, zero when none does in
// five years (a day that never comes, such as the 31st of February).
func (c cron) next(after time.Time) time.Time {
	t := after.In(Zone)
	t = time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), 0, 0, Zone).Add(time.Minute)
	end := t.AddDate(5, 0, 0)
	for t.Before(end) {
		switch {
		case c.month&(1<<int(t.Month())) == 0:
			t = time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, Zone)
		case !c.onDay(t):
			t = time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, Zone)
		case c.hour&(1<<t.Hour()) == 0:
			t = time.Date(t.Year(), t.Month(), t.Day(), t.Hour()+1, 0, 0, 0, Zone)
		case c.minute&(1<<t.Minute()) == 0:
			t = t.Add(time.Minute)
		default:
			return t
		}
	}
	return time.Time{}
}

// checkCron refuses an expression that never comes due or whose runs come
// closer than MinCronGap, looking over a year of its times.
func checkCron(c cron) error {
	from := time.Date(2026, 1, 1, 0, 0, 0, 0, Zone)
	prev := c.next(from)
	if prev.IsZero() {
		return errors.New("that cron expression never comes due")
	}
	end := prev.AddDate(1, 0, 0)
	for range 2000 {
		t := c.next(prev)
		if t.IsZero() || t.After(end) {
			break
		}
		if t.Sub(prev) < MinCronGap {
			return fmt.Errorf("runs must be at least %d minutes apart", int(MinCronGap/time.Minute))
		}
		prev = t
	}
	return nil
}
