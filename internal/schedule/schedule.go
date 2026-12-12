// Package schedule is what a scheduled conversation is and when it is due:
// a prompt Spark sends to an assistant by itself, in a new conversation or
// in the one it replies in, at the times the member set (or confirmed, when
// the assistant proposed it), or a task a Spark app declares, run with no one
// watching. It holds the rules only; internal/desktop runs them.
package schedule

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"
)

// Zone is the time schedules are read in. Every member is in Hong Kong, so
// it is fixed rather than taken from the computer.
var Zone = time.FixedZone("HKT", 8*60*60)

// How often a schedule comes round.
const (
	Once     = "once"     // at one date and time
	Daily    = "daily"    // every day at a time
	Weekdays = "weekdays" // Monday to Friday at a time
	Weekly   = "weekly"   // on the days picked, at a time
	Hourly   = "hourly"   // every few hours, from a time of day
	Cron     = "cron"     // at the times a cron expression gives
	// FirstUse runs once a day, the first time the member is at the computer
	// from a time of day on (when they start it, or come back to it): it
	// waits for them rather than being skipped, and is never let go as missed.
	FirstUse = "firstuse"
	// Watch asks again every few minutes, in one conversation, until the
	// assistant says what it watches is over, or the hours run out. It starts
	// when it is saved switched on, or by hand, and switches off at its end.
	Watch = "watch"
)

// When a run may go ahead, read once when it is due.
const (
	Anytime = ""     // whatever the member is doing
	Away    = "away" // the screen is locked, or nothing was typed or clicked for a while
	Here    = "here" // the screen is unlocked and the member used the computer lately
)

// What a run that fell while Spark was not running (or the computer slept) does.
const (
	MissedRun  = ""     // runs once when Spark is next up
	MissedSkip = "skip" // is let go
)

// What a run does when the assistant asks the member something.
const (
	AsksWait   = ""       // waits for the member to answer in the conversation
	AsksRefuse = "refuse" // refuses each request and dismisses each question; never allows one
)

// How a run ended, or where it is.
const (
	Running = "running" // the assistant is working
	Waiting = "waiting" // the assistant asks the member something
	Done    = "done"
	Failed  = "failed"  // Error says why
	Stopped = "stopped" // Why says why: "limit" (it ran too long) or "closed" (Spark ended first)
	Skipped = "skipped" // Why says why: "here", "away", "unknown" or "busy"
	Missed  = "missed"  // it fell while Spark was not running, and the schedule lets such runs go
)

// The reasons a run was skipped or stopped.
const (
	WhyHere    = "here"    // the member was at the computer, and the run waits for them to be away
	WhyAway    = "away"    // the member was away, and the run waits for them to be here
	WhyUnknown = "unknown" // this computer cannot tell
	WhyBusy    = "busy"    // the schedule's run before is still going
	WhyLimit   = "limit"   // it ran past the schedule's limit
	WhyClosed  = "closed"  // Spark ended while it ran
	WhyGaveUp  = "gaveup"  // a watch ran out of hours before it was over
	WhyOff     = "off"     // the member switched a watch off
	WhyChat    = "chat"    // the conversation it replies in stayed in a turn
)

// Limits and defaults.
const (
	DefaultIdle  = 10 // minutes without input that count as away
	DefaultLimit = 60 // minutes a run may take before it is stopped
	MaxLimit     = 24 * 60
	MaxIdle      = 24 * 60
	MaxHours     = 24
	DefaultEvery = 10 // minutes between the checks of a watch
	MinEvery     = 5
	MaxEvery     = 120
	DefaultFor   = 12 // hours a watch goes on at most
	MaxFor       = 72
	KeepRuns     = 20 // runs kept with each schedule, newest first
	MaxPrompt    = 20000
	MaxName      = 80
	MaxFiles     = 20 // files sent with a scheduled prompt
)

// Workspace is where an assistant sees its project folder; attached files
// are named from it.
const Workspace = "/workspace/"

// Rule says when a schedule is due.
type Rule struct {
	Kind string `json:"kind"`
	// At is the time of day as 15:04, or for Once the date and time as
	// 2006-01-02T15:04, in Hong Kong time.
	At string `json:"at"`
	// Days are the days of the week for Weekly, 0 for Sunday to 6 for Saturday.
	Days []int `json:"days,omitempty"`
	// Hours is how many hours apart the runs of Hourly are.
	Hours int `json:"hours,omitempty"`
	// Every is the minutes between the checks of a Watch, and For the hours
	// it goes on at most.
	Every int `json:"every,omitempty"`
	For   int `json:"for,omitempty"`
	// Cron is the expression of a Cron rule.
	Cron string `json:"cron,omitempty"`
}

// File is a file sent with a scheduled prompt: a path in the assistant's
// project, as the composer attaches it.
type File struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// Schedule is one scheduled conversation, or one scheduled app task.
type Schedule struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Agent  string `json:"agent"` // the assistant; its project folder comes with it
	Prompt string `json:"prompt"`
	// Model and Effort are the model and thinking level the runs use; empty
	// for the assistant's own at the time.
	Model  string `json:"model"`
	Effort string `json:"effort"`
	Files  []File `json:"files"`
	// App and Task name a task a Spark app declares, run in place of a
	// conversation: App is the app's id on the Portal.
	App  string `json:"app"`
	Task string `json:"task"`
	Rule Rule   `json:"rule"`
	On   bool   `json:"on"`
	// Wake wakes the computer from sleep for the runs, where it can.
	Wake bool `json:"wake"`
	// When is the condition: Anytime, Away or Here.
	When string `json:"when"`
	// Idle is the minutes without keyboard or mouse that count as away.
	Idle   int    `json:"idleMinutes"`
	Missed string `json:"missed"`
	Asks   string `json:"asks"`
	// Notify tells the member when a run is done too, not only when it failed
	// or waits for them.
	Notify bool `json:"notify"`
	// Limit is the minutes a run may take before it is stopped.
	Limit int `json:"limitMinutes"`
	// Session is the conversation the runs reply in; empty for a new
	// conversation each run.
	Session string `json:"session"`
	// Origin is the conversation the assistant proposed the schedule from
	// (efp schedule), where the member confirms it; empty for one the member
	// made.
	Origin string `json:"origin"`
	// Chat says the assistant set it up from the chat (efp schedule), with
	// the conversation known or not: it may pause, resume and remove it.
	Chat bool `json:"chat"`
	// Proposed says the assistant proposed it and the member has not
	// confirmed it yet: it is off, and switches on when they do.
	Proposed bool `json:"proposed"`
	// Replaces is a schedule of the same assistant the proposal takes the
	// place of: it is removed when the member confirms.
	Replaces string `json:"replaces"`
	// Ended is when Spark switched the schedule off because it is over, and
	// EndedWhy why: EndedDone, EndedOnce or EndedLimit. Both are empty while
	// it is on, paused or proposed, and are cleared when it is switched on.
	Ended    time.Time `json:"ended,omitzero"`
	EndedWhy string    `json:"endedWhy,omitempty"`
	Created  time.Time `json:"created"`
	// Last is the latest time the rule came due that was dealt with (run,
	// skipped or let go), or when the rule was last saved: it is due next at
	// the first time after it.
	Last time.Time `json:"last"`
	Runs []Run     `json:"runs"` // newest first, at most KeepRuns
}

// Run is one time a schedule came due, or was started by hand.
type Run struct {
	ID      string    `json:"id"`
	Due     time.Time `json:"due,omitzero"` // zero for a run started by hand
	Started time.Time `json:"started"`
	Ended   time.Time `json:"ended,omitzero"`
	Session string    `json:"session,omitempty"` // its conversation, once there is one
	Outcome string    `json:"outcome"`
	Why     string    `json:"why,omitempty"`
	Error   string    `json:"error,omitempty"`
	// A watch's checks so far, what the assistant said at the last one, and
	// when it checks next.
	Checks    int       `json:"checks,omitempty"`
	Status    string    `json:"status,omitempty"`
	NextCheck time.Time `json:"nextCheck,omitzero"`
}

// Over says the run has ended one way or another.
func (r Run) Over() bool { return r.Outcome != Running && r.Outcome != Waiting }

// ActiveRun finds a run still going, even after a later due time was skipped.
func (s Schedule) ActiveRun() (Run, bool) {
	for _, r := range s.Runs {
		if !r.Over() {
			return r, true
		}
	}
	return Run{}, false
}

// Busy says a run is working or waiting for the member.
func (s Schedule) Busy() bool {
	_, ok := s.ActiveRun()
	return ok
}

// Add puts a run in front. Drop the oldest ended run first: a member can
// take longer to answer than KeepRuns skipped times.
func (s *Schedule) Add(r Run) {
	s.Runs = append([]Run{r}, s.Runs...)
	for len(s.Runs) > KeepRuns {
		i := len(s.Runs) - 1
		for i > 0 && !s.Runs[i].Over() {
			i--
		}
		s.Runs = slices.Delete(s.Runs, i, i+1)
	}
}

// Why a schedule ended: Spark switched it off because nothing is to come.
const (
	EndedDone  = "done"  // a watch's check said it is over ([DONE])
	EndedOnce  = "once"  // its one time came and was dealt with
	EndedLimit = "limit" // a watch's hours ran out before it was over
)

// End switches the schedule off because it is over.
func (s *Schedule) End(why string, at time.Time) {
	s.On, s.Ended, s.EndedWhy = false, at, why
}

// Unend forgets that the schedule ended: it is switched on, or proposed again.
func (s *Schedule) Unend() {
	s.Ended, s.EndedWhy = time.Time{}, ""
}

// Change applies a change to the run with that id, if it is still kept.
func (s *Schedule) Change(id string, change func(*Run)) bool {
	for i := range s.Runs {
		if s.Runs[i].ID == id {
			change(&s.Runs[i])
			return true
		}
	}
	return false
}

// Clean tidies what the member typed and fills the defaults. It refuses a
// schedule that cannot run.
func Clean(s Schedule) (Schedule, error) {
	s.Name = strings.TrimSpace(s.Name)
	s.Agent = strings.TrimSpace(s.Agent)
	s.Prompt = strings.TrimSpace(s.Prompt)
	s.Model = strings.TrimSpace(s.Model)
	s.Effort = strings.TrimSpace(s.Effort)
	s.App = strings.TrimSpace(s.App)
	s.Task = strings.TrimSpace(s.Task)
	if s.App != "" {
		// An app's task: the app does the work, with no assistant, prompt or
		// asks of its own.
		switch {
		case s.Task == "":
			return s, errors.New("pick the app's task")
		case s.Rule.Kind == Watch:
			return s, errors.New("an app's task cannot be watched until done")
		}
		s.Agent, s.Prompt, s.Model, s.Effort, s.Files, s.Asks = "", "", "", "", nil, AsksWait
		s.Session, s.Origin, s.Chat, s.Proposed, s.Replaces = "", "", false, false, ""
		if s.Name == "" {
			s.Name = s.Task
		}
	} else {
		s.Task = ""
		switch {
		case s.Agent == "":
			return s, errors.New("pick an assistant")
		case s.Prompt == "":
			return s, errors.New("write what to ask")
		case len(s.Prompt) > MaxPrompt:
			return s, fmt.Errorf("what to ask is longer than %d characters", MaxPrompt)
		}
		if s.Name == "" {
			s.Name = firstLine(s.Prompt)
		}
		if s.Model == "" {
			s.Effort = "" // a level belongs to a model: with the assistant's own, its own level too
		} else if !strings.Contains(s.Model, "/") {
			return s, fmt.Errorf("unknown model %q", s.Model)
		}
		files, err := cleanFiles(s.Files)
		if err != nil {
			return s, err
		}
		s.Files = files
	}
	if s.Files == nil {
		s.Files = []File{}
	}
	if r := []rune(s.Name); len(r) > MaxName {
		s.Name = string(r[:MaxName])
	}
	rule, err := cleanRule(s.Rule)
	if err != nil {
		return s, err
	}
	s.Rule = rule
	s.Session = strings.TrimSpace(s.Session)
	s.Origin = strings.TrimSpace(s.Origin)
	s.Replaces = strings.TrimSpace(s.Replaces)
	switch s.When {
	case Anytime, Away, Here:
	default:
		return s, fmt.Errorf("unknown condition %q", s.When)
	}
	if rule.Kind == FirstUse {
		// It waits for the member to be at the computer, which is its own
		// condition; a time that passed while they were not is what it is for.
		s.When, s.Missed, s.Wake = Anytime, MissedRun, false
	}
	if s.Idle <= 0 {
		s.Idle = DefaultIdle
	}
	s.Idle = min(s.Idle, MaxIdle)
	if s.Missed != MissedSkip {
		s.Missed = MissedRun
	}
	if s.Asks != AsksRefuse {
		s.Asks = AsksWait
	}
	if s.Limit <= 0 {
		s.Limit = DefaultLimit
	}
	s.Limit = min(s.Limit, MaxLimit)
	if s.Runs == nil {
		s.Runs = []Run{}
	}
	return s, nil
}

// cleanFiles keeps each file once, refusing one outside the project folder.
func cleanFiles(in []File) ([]File, error) {
	files := []File{}
	for _, f := range in {
		f.Path = strings.TrimSpace(f.Path)
		f.Name = strings.TrimSpace(f.Name)
		if f.Path == "" || slices.ContainsFunc(files, func(g File) bool { return g.Path == f.Path }) {
			continue
		}
		rel := strings.TrimPrefix(f.Path, Workspace)
		if rel == f.Path || rel == "" || slices.Contains(strings.Split(strings.TrimSuffix(rel, "/"), "/"), "..") {
			return nil, fmt.Errorf("%q is not in the assistant's project", f.Path)
		}
		if f.Name == "" {
			f.Name = path.Base(strings.TrimSuffix(rel, "/"))
		}
		files = append(files, f)
	}
	if len(files) > MaxFiles {
		return nil, fmt.Errorf("at most %d files go with a scheduled prompt", MaxFiles)
	}
	return files, nil
}

// Attached ends a prompt with its files as the composer lists them, under
// the label in the member's language, so the conversation shows them as
// files too.
func Attached(prompt, label string, files []File) string {
	if len(files) == 0 {
		return prompt
	}
	var b strings.Builder
	b.WriteString(prompt)
	b.WriteString("\n\n")
	b.WriteString(label)
	for _, f := range files {
		b.WriteString("\n- ")
		b.WriteString(f.Path)
	}
	return b.String()
}

func firstLine(text string) string {
	line, _, _ := strings.Cut(text, "\n")
	return strings.TrimSpace(line)
}

func cleanRule(r Rule) (Rule, error) {
	r.At = strings.TrimSpace(r.At)
	r.Cron = strings.Join(strings.Fields(r.Cron), " ")
	if r.Kind != Watch {
		r.Every, r.For = 0, 0
	}
	if r.Kind != Cron {
		r.Cron = ""
	}
	switch r.Kind {
	case Cron:
		c, err := parseCron(r.Cron)
		if err != nil {
			return r, err
		}
		if err := checkCron(c); err != nil {
			return r, err
		}
		r.At, r.Days, r.Hours = "", nil, 0
	case Watch:
		if r.Every == 0 {
			r.Every = DefaultEvery
		}
		if r.For == 0 {
			r.For = DefaultFor
		}
		if r.Every < MinEvery || r.Every > MaxEvery {
			return r, fmt.Errorf("the minutes between checks must be %d to %d", MinEvery, MaxEvery)
		}
		if r.For < 1 || r.For > MaxFor {
			return r, fmt.Errorf("the hours to watch must be 1 to %d", MaxFor)
		}
		r.At, r.Days, r.Hours = "", nil, 0
	case Once:
		if _, err := time.ParseInLocation("2006-01-02T15:04", r.At, Zone); err != nil {
			return r, errors.New("pick the date and time")
		}
		r.Days, r.Hours = nil, 0
	case Daily, Weekdays, Weekly, Hourly, FirstUse:
		if _, _, ok := clock(r.At); !ok {
			return r, errors.New("pick the time of day")
		}
		if r.Kind == Weekly || r.Kind == FirstUse {
			days := []int{}
			for _, d := range r.Days {
				if d >= 0 && d <= 6 && !slices.Contains(days, d) {
					days = append(days, d)
				}
			}
			slices.Sort(days)
			switch {
			case len(days) == 0 && r.Kind == Weekly:
				return r, errors.New("pick the days of the week")
			case len(days) == 0 || len(days) == 7:
				days = nil // every day
			}
			r.Days = days
		} else {
			r.Days = nil
		}
		if r.Kind == Hourly {
			if r.Hours < 1 || r.Hours > MaxHours {
				return r, fmt.Errorf("the hours apart must be 1 to %d", MaxHours)
			}
		} else {
			r.Hours = 0
		}
	default:
		return r, fmt.Errorf("unknown kind of schedule %q", r.Kind)
	}
	return r, nil
}

// clock reads 15:04.
func clock(at string) (hour, minute int, ok bool) {
	t, err := time.Parse("15:04", at)
	if err != nil {
		return 0, 0, false
	}
	return t.Hour(), t.Minute(), true
}

// Next is the first time the rule is due after after; zero when it is not
// due again. A watch is never due by the clock: it starts when it is saved.
func Next(r Rule, after time.Time) time.Time {
	after = after.In(Zone)
	switch r.Kind {
	case Cron:
		c, err := parseCron(r.Cron)
		if err != nil {
			return time.Time{}
		}
		return c.next(after)
	case Once:
		at, err := time.ParseInLocation("2006-01-02T15:04", r.At, Zone)
		if err != nil || !at.After(after) {
			return time.Time{}
		}
		return at
	case Hourly:
		hour, minute, ok := clock(r.At)
		if !ok || r.Hours < 1 {
			return time.Time{}
		}
		// Counted from that time of day, day after day: every 2 hours from
		// 09:00 is 09:00, 11:00 ... 23:00, 01:00 and on. An hour count that
		// does not divide a day moves on from day to day.
		start := time.Date(2026, 1, 1, hour, minute, 0, 0, Zone)
		step := time.Duration(r.Hours) * time.Hour
		if after.Before(start) {
			return start
		}
		n := after.Sub(start)/step + 1
		return start.Add(n * step)
	case Daily, Weekdays, Weekly, FirstUse:
		hour, minute, ok := clock(r.At)
		if !ok {
			return time.Time{}
		}
		day := time.Date(after.Year(), after.Month(), after.Day(), hour, minute, 0, 0, Zone)
		for range 8 { // a week and a day finds every day of the week
			if day.After(after) && onDay(r, day.Weekday()) {
				return day
			}
			day = day.AddDate(0, 0, 1)
		}
	}
	return time.Time{}
}

func onDay(r Rule, day time.Weekday) bool {
	switch r.Kind {
	case Weekdays:
		return day >= time.Monday && day <= time.Friday
	case Weekly:
		return slices.Contains(r.Days, int(day))
	case FirstUse:
		return len(r.Days) == 0 || slices.Contains(r.Days, int(day))
	}
	return true
}

// Grace is how late a due time may be seen and still count as on time: the
// check runs every half minute, and a busy computer may be slower.
const Grace = 5 * time.Minute

// Due says whether the schedule is due at now: at is the latest time it came
// due by now (the earlier ones fold into it), and late says that time passed
// longer ago than Grace, while Spark was not running or the computer slept.
func Due(s Schedule, now time.Time) (at time.Time, late, due bool) {
	if !s.On {
		return time.Time{}, false, false
	}
	next := Next(s.Rule, s.Last)
	if next.IsZero() || next.After(now) {
		return time.Time{}, false, false
	}
	at = next
	for range 100000 { // every hour for over ten years
		n := Next(s.Rule, at)
		if n.IsZero() || n.After(now) {
			break
		}
		at = n
	}
	return at, now.Sub(at) > Grace, true
}

// Upcoming is when the schedule is due next, zero when it is off or done.
func Upcoming(s Schedule, now time.Time) time.Time {
	if !s.On {
		return time.Time{}
	}
	if at, _, due := Due(s, now); due {
		if FoldsIntoToday(s, now) {
			return Next(s.Rule, at)
		}
		return at
	}
	return Next(s.Rule, s.Last)
}

// What a watch says to the assistant: with the member's words the first
// time, alone at each check after. The assistant answers in the member's
// language; the marks it ends with are Spark's and stay as they are.
const (
	WatchBrief = "\n\n---\nSpark asks this again every %d minutes, in this conversation, until you say it is over. " +
		"Each time, check it now; do not wait or loop inside one reply. End your reply with one line: " +
		"`[DONE]` and one sentence on the result once it is over (whatever the result, or if you cannot check it at all), " +
		"or `[WAITING]` and one sentence on where it stands."
	WatchAgain = "Check it again now, and end with the `[DONE]` or `[WAITING]` line as before."
)

// Verdict reads a watch's reply: over says it ended with [DONE], and line is
// the sentence after the mark. A reply without a mark counts as not over.
func Verdict(reply string) (over bool, line string) {
	lines := strings.Split(reply, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		text := strings.Trim(strings.TrimSpace(lines[i]), "*_`> ")
		upper := strings.ToUpper(text)
		for _, mark := range []string{"[DONE]", "[WAITING]"} {
			if strings.HasPrefix(upper, mark) {
				rest := strings.Trim(strings.TrimSpace(text[len(mark):]), "*_`:：- ")
				return mark == "[DONE]", short(rest)
			}
		}
	}
	return false, ""
}

func short(text string) string {
	if r := []rune(text); len(r) > 200 {
		return string(r[:200]) + "…"
	}
	return text
}

// Presence is what the computer says of its member when a run is due.
type Presence struct {
	Known  bool          // false when this computer cannot tell
	Locked bool          // the screen is locked, or the session is not on the screen
	Idle   time.Duration // since the keyboard or the mouse was last used
}

// FoldsIntoToday says a FirstUse schedule due since an earlier day waits for
// today's time, which comes later today: the member came back before it, and
// one run at today's time stands for both.
func FoldsIntoToday(s Schedule, now time.Time) bool {
	at, _, due := Due(s, now)
	if !due || s.Rule.Kind != FirstUse {
		return false
	}
	y, m, d := now.In(Zone).Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, Zone)
	if !at.Before(today) {
		return false
	}
	next := Next(s.Rule, at)
	return next.After(now) && next.Before(today.AddDate(0, 0, 1))
}

// AtComputer says whether the member is at the computer, for a FirstUse
// schedule: the screen is unlocked and they used it within the schedule's
// idle minutes. A computer that cannot tell counts as yes: the run would
// otherwise never come.
func AtComputer(s Schedule, p Presence) bool {
	if !p.Known {
		return true
	}
	return !p.Locked && p.Idle < time.Duration(max(s.Idle, 1))*time.Minute
}

// Allowed says whether a run due now may go ahead under the schedule's
// condition, and why not when it may not.
func Allowed(s Schedule, p Presence) (ok bool, why string) {
	if s.When == Anytime {
		return true, ""
	}
	if !p.Known {
		return false, WhyUnknown
	}
	idle := time.Duration(max(s.Idle, 1)) * time.Minute
	away := p.Locked || p.Idle >= idle
	switch {
	case s.When == Away && !away:
		return false, WhyHere
	case s.When == Here && away:
		return false, WhyAway
	}
	return true, ""
}
