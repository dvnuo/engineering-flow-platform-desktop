package schedule

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// WhenHelp is how an assistant writes when a schedule is due (efp schedule
// add --when), as ParseWhen reads it. Times are Hong Kong time.
const WhenHelp = `  "first-use [from HH:MM] [weekdays | mon,wed,...]"
                         each day, the first time the member is at the computer from
                         that time on (06:00 when not given): when they start it or
                         come back to it. For "every morning when I start work".
  "daily HH:MM"          every day
  "weekdays HH:MM"       Monday to Friday
  "weekly mon,thu HH:MM" on those days (sun mon tue wed thu fri sat)
  "every 2h [from HH:MM]"
                         every few hours (1 to 24), counted from that time of day
  "once YYYY-MM-DD HH:MM"
  "cron M H DoM Mon DoW" five cron fields, at least 5 minutes apart
  "watch [every 10m] [for 12h]"
                         ask again every few minutes (5 to 120) in one conversation
                         until you end a reply with [DONE] (at most 72 hours); it
                         starts when the member confirms it`

var dayWords = []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"} // as --when writes them

// ParseWhen reads when a schedule is due, as WhenHelp says it is written.
func ParseWhen(text string) (Rule, error) {
	words := strings.Fields(strings.ToLower(strings.TrimSpace(text)))
	if len(words) == 0 {
		return Rule{}, errors.New(`say when, such as --when "daily 09:00"`)
	}
	kind, rest := words[0], words[1:]
	bad := func(form string) (Rule, error) {
		return Rule{}, fmt.Errorf("%q is not understood: write %s", text, form)
	}
	switch kind {
	case "first-use", "firstuse", "first_use":
		r := Rule{Kind: FirstUse, At: "06:00"}
		for i := 0; i < len(rest); i++ {
			switch {
			case rest[i] == "from" && i+1 < len(rest):
				i++
				at, ok := hhmm(rest[i])
				if !ok {
					return bad(`"first-use from 07:30"`)
				}
				r.At = at
			case rest[i] == "weekdays":
				r.Days = []int{1, 2, 3, 4, 5}
			case rest[i] == "daily" || rest[i] == "everyday":
				r.Days = nil
			default:
				days, ok := dayList(rest[i])
				if !ok {
					return bad(`"first-use from 07:30 weekdays"`)
				}
				r.Days = days
			}
		}
		return r, nil
	case "daily", "weekdays":
		if len(rest) != 1 {
			return bad(fmt.Sprintf(`"%s 09:00"`, kind))
		}
		at, ok := hhmm(rest[0])
		if !ok {
			return bad(fmt.Sprintf(`"%s 09:00"`, kind))
		}
		if kind == "daily" {
			return Rule{Kind: Daily, At: at}, nil
		}
		return Rule{Kind: Weekdays, At: at}, nil
	case "weekly":
		if len(rest) != 2 {
			return bad(`"weekly mon,thu 09:00"`)
		}
		days, ok := dayList(rest[0])
		at, ok2 := hhmm(rest[1])
		if !ok || !ok2 || len(days) == 0 {
			return bad(`"weekly mon,thu 09:00"`)
		}
		return Rule{Kind: Weekly, At: at, Days: days}, nil
	case "every", "hourly":
		if len(rest) != 1 && len(rest) != 3 {
			return bad(`"every 2h from 09:00"`)
		}
		hours, err := strconv.Atoi(strings.TrimSuffix(strings.TrimSuffix(rest[0], "h"), "hours"))
		if err != nil {
			return bad(`"every 2h from 09:00"`)
		}
		r := Rule{Kind: Hourly, Hours: hours, At: "00:00"}
		if len(rest) == 3 {
			at, ok := hhmm(rest[2])
			if rest[1] != "from" || !ok {
				return bad(`"every 2h from 09:00"`)
			}
			r.At = at
		}
		return r, nil
	case "once", "at", "on":
		joined := strings.Join(rest, "T")
		if len(rest) == 1 {
			joined = strings.ToUpper(rest[0]) // written as one word, 2026-12-24T09:00
		}
		at, err := time.ParseInLocation("2006-01-02T15:04", joined, Zone)
		if err != nil {
			return bad(`"once 2026-12-24 09:00"`)
		}
		return Rule{Kind: Once, At: at.Format("2006-01-02T15:04")}, nil
	case "cron":
		if len(rest) != 5 {
			return bad(`"cron 0 9 * * 1-5"`)
		}
		return Rule{Kind: Cron, Cron: strings.Join(rest, " ")}, nil
	case "watch":
		r := Rule{Kind: Watch, Every: DefaultEvery, For: DefaultFor}
		for i := 0; i+1 < len(rest); i += 2 {
			n, err := strconv.Atoi(strings.TrimRight(rest[i+1], "mh"))
			if err != nil {
				return bad(`"watch every 10m for 12h"`)
			}
			switch rest[i] {
			case "every":
				r.Every = n
			case "for":
				r.For = n
			default:
				return bad(`"watch every 10m for 12h"`)
			}
		}
		if len(rest)%2 != 0 {
			return bad(`"watch every 10m for 12h"`)
		}
		return r, nil
	}
	return bad(`one of the forms efp schedule --help lists, such as "daily 09:00"`)
}

// hhmm reads 9:00 or 09:00 as 09:00.
func hhmm(s string) (string, bool) {
	t, err := time.Parse("15:04", s)
	if err != nil {
		if t, err = time.Parse("3:04", s); err != nil {
			return "", false
		}
	}
	return t.Format("15:04"), true
}

// dayList reads mon,thu or mon-fri or 1,4 (0 for Sunday).
func dayList(s string) ([]int, bool) {
	var days []int
	add := func(d int) {
		if !slices.Contains(days, d) {
			days = append(days, d)
		}
	}
	day := func(w string) (int, bool) {
		if n, err := strconv.Atoi(w); err == nil && n >= 0 && n <= 7 {
			return n % 7, true
		}
		for i, name := range dayWords {
			if strings.HasPrefix(w, name) {
				return i, true
			}
		}
		return 0, false
	}
	for _, part := range strings.Split(s, ",") {
		if part == "" {
			continue
		}
		if from, to, ok := strings.Cut(part, "-"); ok {
			a, ok1 := day(from)
			b, ok2 := day(to)
			if !ok1 || !ok2 {
				return nil, false
			}
			for d := a; ; d = (d + 1) % 7 {
				add(d)
				if d == b {
					break
				}
			}
			continue
		}
		d, ok := day(part)
		if !ok {
			return nil, false
		}
		add(d)
	}
	slices.Sort(days)
	return days, len(days) > 0
}

// Describe says in English when a rule is due, for the assistant.
func Describe(r Rule) string {
	days := func(list []int) string {
		names := make([]string, len(list))
		for i, d := range list {
			names[i] = strings.ToUpper(dayWords[d][:1]) + dayWords[d][1:]
		}
		return strings.Join(names, ", ")
	}
	switch r.Kind {
	case FirstUse:
		on := "each day"
		switch {
		case slices.Equal(r.Days, []int{1, 2, 3, 4, 5}):
			on = "Monday to Friday"
		case len(r.Days) > 0:
			on = "on " + days(r.Days)
		}
		return fmt.Sprintf("%s, the first time the member is at the computer from %s on (Hong Kong time)", on, r.At)
	case Daily:
		return "every day at " + r.At + " (Hong Kong time)"
	case Weekdays:
		return "Monday to Friday at " + r.At + " (Hong Kong time)"
	case Weekly:
		return "on " + days(r.Days) + " at " + r.At + " (Hong Kong time)"
	case Hourly:
		return fmt.Sprintf("every %d hours from %s (Hong Kong time)", r.Hours, r.At)
	case Once:
		return "once, at " + strings.Replace(r.At, "T", " ", 1) + " (Hong Kong time)"
	case Cron:
		return "at the times of cron " + strconv.Quote(r.Cron) + " (Hong Kong time)"
	case Watch:
		return fmt.Sprintf("every %d minutes in one conversation until it is over, for at most %d hours", r.Every, r.For)
	}
	return r.Kind
}
