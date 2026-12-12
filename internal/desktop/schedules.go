package desktop

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"engineering-flow-platform-spark/internal/chat"
	"engineering-flow-platform-spark/internal/computer"
	"engineering-flow-platform-spark/internal/opencode"
	"engineering-flow-platform-spark/internal/platform"
	"engineering-flow-platform-spark/internal/schedule"
	"engineering-flow-platform-spark/internal/store"
)

// Scheduled conversations: a prompt Spark sends to an assistant by itself,
// in a new conversation, at the times the member set (internal/schedule).
// A check every half minute starts what is due; each run is followed until
// its turn ends, and the member is told when it failed, waits for them, or,
// if they asked, when it is done. Runs need Spark to be running: on Windows
// closing the window leaves it in the notification area while a schedule is
// on (background.go).

const (
	evSchedules    = "schedules:changed" // a ScheduleList
	evScheduleOpen = "schedules:open"    // {agent, session}: the member clicked a notification, or opened Spark from its marked icon
)

// How often due schedules are looked for, and a run followed.
const (
	scheduleEvery = 30 * time.Second
	followEvery   = 2 * time.Second
	startWait     = 5 * time.Minute // for the assistant to start
)

// limitUnit is what a schedule's limit counts in, and checkUnit what a watch
// counts between its checks: minutes. A test makes them less.
var limitUnit, checkUnit atomic.Int64

func init() {
	limitUnit.Store(int64(time.Minute))
	checkUnit.Store(int64(time.Minute))
}

// limitOf is how long a run of the schedule may work.
func limitOf(s schedule.Schedule) time.Duration {
	return time.Duration(s.Limit) * time.Duration(limitUnit.Load())
}

// everyOf is how long a watch waits between two checks.
func everyOf(s schedule.Schedule) time.Duration {
	return time.Duration(s.Rule.Every) * time.Duration(checkUnit.Load())
}

// ScheduleView is a scheduled conversation as the page shows it.
type ScheduleView struct {
	schedule.Schedule
	Next time.Time `json:"next,omitzero"` // when it is due next; zero when it is off or done
}

// ScheduleList is the scheduled conversations, whether closing the window
// leaves Spark running for them, and whether a schedule may wake the
// computer (both Windows).
type ScheduleList struct {
	Schedules  []ScheduleView `json:"schedules"`
	Background bool           `json:"background"`
	Wake       bool           `json:"wake"`
}

// PresenceView is what Spark reads of the member's presence now.
type PresenceView struct {
	Known  bool `json:"known"`
	Locked bool `json:"locked"`
	Idle   int  `json:"idleSeconds"`
}

func newScheduleID() string {
	raw := make([]byte, 8)
	_, _ = rand.Read(raw)
	return hex.EncodeToString(raw)
}

// ListSchedules returns the scheduled conversations in the order they were made.
func (a *App) ListSchedules() ScheduleList {
	st := a.data()
	a.closeLeftRuns(st)
	endPastOnce(st, time.Now())
	now := time.Now()
	out := ScheduleList{Schedules: []ScheduleView{}, Background: platform.IsWindows(platform.Name()), Wake: canWake()}
	for _, s := range st.Schedules() {
		out.Schedules = append(out.Schedules, ScheduleView{Schedule: s, Next: schedule.Upcoming(s, now)})
	}
	return out
}

func (a *App) emitSchedules() {
	list := a.ListSchedules()
	a.planWake(list.Schedules)
	a.emit(evSchedules, list)
}

// SaveSchedule adds a scheduled conversation (no id) or changes one. A change
// of when it is due, or switching it on, counts from now: times that passed
// before are not run.
func (a *App) SaveSchedule(s schedule.Schedule) (ScheduleView, error) {
	st := a.data()
	named := strings.TrimSpace(s.Name) != ""
	// What the member saves is theirs: one the assistant proposed is confirmed
	// by it. Where it was proposed from is not the form's to change.
	s.Proposed, s.Origin, s.Chat, s.Replaces = false, "", false, ""
	// Whether it ended is Spark's to say, and over once it is switched on.
	s.Unend()
	s, err := schedule.Clean(s)
	if err != nil {
		return ScheduleView{}, err
	}
	if !canWake() {
		s.Wake = false
	}
	if s.App != "" {
		// The app is looked up when it or its task is new, or the task's name
		// is wanted: switching a schedule on or off needs no Portal.
		old, known := st.Schedule(s.ID)
		if s.ID == "" || !known || old.App != s.App || old.Task != s.Task || !named {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			_, task, _, _, err := a.appTask(ctx, s.App, s.Task)
			cancel()
			if err != nil {
				return ScheduleView{}, err
			}
			if !named {
				s.Name = task.Name
			}
		}
	} else {
		info, ok := st.Agent(s.Agent)
		if !ok {
			return ScheduleView{}, fmt.Errorf("no assistant named %q", s.Agent)
		}
		// Only a file just attached is looked for: one gone since is the run's
		// to report, and must not stop the schedule from being switched off.
		old, _ := st.Schedule(s.ID)
		added := []schedule.File{}
		for _, f := range s.Files {
			if s.ID == "" || old.Agent != s.Agent || !slices.ContainsFunc(old.Files, func(g schedule.File) bool { return g.Path == f.Path }) {
				added = append(added, f)
			}
		}
		if err := missingFile(info, added); err != nil {
			return ScheduleView{}, err
		}
	}
	now := time.Now()
	watch := s.Rule.Kind == schedule.Watch
	passed := errors.New("that time has passed")
	startWatch := false
	replaces := ""
	if s.ID == "" {
		s.ID, s.Created, s.Last, s.Runs = newScheduleID(), now, now, []schedule.Run{}
		if s.On && !watch && schedule.Next(s.Rule, now).IsZero() {
			return ScheduleView{}, passed
		}
		if err := st.PutSchedule(s); err != nil {
			return ScheduleView{}, err
		}
		startWatch = watch && s.On
	} else {
		var refused error
		saved, ok, err := st.UpdateSchedule(s.ID, func(old *schedule.Schedule) bool {
			s.Created, s.Runs, s.Last, s.Origin, s.Chat = old.Created, old.Runs, old.Last, old.Origin, old.Chat
			if !s.On {
				s.Ended, s.EndedWhy = old.Ended, old.EndedWhy
			}
			if old.Proposed {
				replaces = old.Replaces // confirmed now: the one it takes the place of goes
			}
			if !reflect.DeepEqual(old.Rule, s.Rule) || (s.On && !old.On) {
				s.Last = now
				if s.On && !watch && schedule.Next(s.Rule, now).IsZero() {
					refused = passed
					return false
				}
			}
			// A watch switched on starts, unless it goes on already.
			startWatch = watch && s.On && !old.Busy()
			*old = s
			return true
		})
		switch {
		case err != nil:
			return ScheduleView{}, err
		case !ok:
			return ScheduleView{}, errors.New("this schedule is no longer there")
		case refused != nil:
			return ScheduleView{}, refused
		}
		s = saved
	}
	if old, ok := st.Schedule(replaces); ok && replaces != s.ID && old.Agent == s.Agent && old.App == "" {
		_ = st.RemoveSchedule(replaces)
	}
	if startWatch {
		if err := a.RunScheduleNow(s.ID); err != nil {
			return ScheduleView{}, err
		}
		if one, ok := st.Schedule(s.ID); ok {
			s = one
		}
	} else {
		a.emitSchedules()
	}
	return ScheduleView{Schedule: s, Next: schedule.Upcoming(s, now)}, nil
}

// ConfirmSchedule switches on a schedule the assistant proposed (efp
// schedule add): the member's click on its card.
func (a *App) ConfirmSchedule(id string) (ScheduleView, error) {
	s, ok := a.data().Schedule(id)
	if !ok {
		return ScheduleView{}, errors.New("this schedule is no longer there")
	}
	if !s.Proposed {
		return ScheduleView{Schedule: s, Next: schedule.Upcoming(s, time.Now())}, nil // confirmed already
	}
	s.On = true
	return a.SaveSchedule(s)
}

// RemoveSchedule deletes a scheduled conversation. A run that goes on ends as
// it would; the conversations of its runs stay with the assistant.
func (a *App) RemoveSchedule(id string) error {
	if err := a.data().RemoveSchedule(id); err != nil {
		return err
	}
	a.emitSchedules()
	return nil
}

// RunScheduleNow starts a run at once, whatever the condition says: to try
// a schedule out, or to start a watch (which switches it on). It refuses
// while a run of that schedule goes on.
func (a *App) RunScheduleNow(id string) error {
	st := a.data()
	a.closeLeftRuns(st)
	run := schedule.Run{ID: newScheduleID(), Started: time.Now(), Outcome: schedule.Running}
	started := false
	proposed := false
	one, ok, err := st.UpdateSchedule(id, func(s *schedule.Schedule) bool {
		if s.Proposed {
			proposed = true
			return false
		}
		if s.Busy() {
			return false
		}
		if s.Rule.Kind == schedule.Watch {
			s.On = true
			s.Unend()
		}
		s.Add(run)
		a.markLive(run.ID)
		started = true
		return true
	})
	switch {
	case err != nil:
		a.unmarkLive(run.ID)
		return err
	case !ok:
		return errors.New("this schedule is no longer there")
	case proposed:
		return errors.New("confirm it first")
	case !started:
		return errors.New("its run before is still going")
	}
	go a.runSchedule(st, one, run.ID)
	a.emitSchedules()
	return nil
}

// ScheduleTimes are the next three times a rule is due, from now: shown
// beside a cron expression as it is typed. It refuses a rule that cannot run.
func (a *App) ScheduleTimes(r schedule.Rule) ([]time.Time, error) {
	s, err := schedule.Clean(schedule.Schedule{Agent: "-", Prompt: "-", Rule: r})
	if err != nil {
		return nil, err
	}
	out := []time.Time{}
	t := time.Now()
	for range 3 {
		if t = schedule.Next(s.Rule, t); t.IsZero() {
			break
		}
		out = append(out, t)
	}
	return out, nil
}

// ComputerPresence says what a condition would read now.
func (a *App) ComputerPresence() PresenceView {
	p := computer.Presence()
	return PresenceView{Known: p.Known, Locked: p.Locked, Idle: int(p.Idle / time.Second)}
}

// --- running ---

func (a *App) markLive(run string) {
	a.schedMu.Lock()
	defer a.schedMu.Unlock()
	if a.liveRuns == nil {
		a.liveRuns = map[string]bool{}
	}
	a.liveRuns[run] = true
}

func (a *App) unmarkLive(run string) {
	a.schedMu.Lock()
	defer a.schedMu.Unlock()
	delete(a.liveRuns, run)
}

func (a *App) isLive(run string) bool {
	a.schedMu.Lock()
	defer a.schedMu.Unlock()
	return a.liveRuns[run]
}

// closeLeftRuns ends the runs nothing follows any more: Spark ended while
// they went on, or left that mode. A run is marked live in the same step it
// is stored in, so a new one is never taken for a left one.
func (a *App) closeLeftRuns(st *store.Store) {
	now := time.Now()
	for _, s := range st.Schedules() {
		if !slices.ContainsFunc(s.Runs, func(r schedule.Run) bool { return !r.Over() && !a.isLive(r.ID) }) {
			continue
		}
		_, _, _ = st.UpdateSchedule(s.ID, func(s *schedule.Schedule) bool {
			changed := false
			for i := range s.Runs {
				if r := &s.Runs[i]; !r.Over() && !a.isLive(r.ID) {
					r.Outcome, r.Why, r.Ended, r.NextCheck = schedule.Stopped, schedule.WhyClosed, now, time.Time{}
					changed = true
				}
			}
			if changed && s.Rule.Kind == schedule.Watch {
				// Paused, not ended: what it watched may be over by now, or
				// not; the member starts it again by hand.
				s.On = false
			}
			return changed
		})
	}
}

// endPastOnce marks as ended a schedule for once that is off, ran, and whose
// time has passed: one saved before Spark said why a schedule is off, which
// would read as paused with nothing to resume. It ended with its latest run.
func endPastOnce(st *store.Store, now time.Time) {
	for _, s := range st.Schedules() {
		if s.Rule.Kind != schedule.Once || s.On || s.Proposed || s.EndedWhy != "" || len(s.Runs) == 0 || !schedule.Next(s.Rule, now).IsZero() {
			continue
		}
		_, _, _ = st.UpdateSchedule(s.ID, func(s *schedule.Schedule) bool {
			if s.On || s.Proposed || s.EndedWhy != "" || len(s.Runs) == 0 {
				return false
			}
			s.End(schedule.EndedOnce, s.Runs[0].Started)
			return true
		})
	}
}

// watchSchedules starts what is due, every half minute while Spark runs.
func (a *App) watchSchedules(ctx context.Context) {
	a.closeLeftRuns(a.data())
	if a.sweepEnded(time.Now()) {
		a.emitSchedules()
	}
	a.planWake(a.ListSchedules().Schedules)
	tick := time.NewTicker(scheduleEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			a.checkSchedules(time.Now())
		}
	}
}

// checkSchedules deals with each schedule that is due: a run starts, or is
// skipped or let go with the reason, and the schedule is due next after it.
// The member's presence is read once, and only when a condition needs it.
func (a *App) checkSchedules(now time.Time) {
	st := a.data()
	a.closeLeftRuns(st)
	var presence *schedule.Presence
	changed := a.sweepEnded(now)
	for _, s := range st.Schedules() {
		if _, _, due := schedule.Due(s, now); !due {
			continue
		}
		if s.Rule.Kind == schedule.FirstUse && !s.Busy() {
			// A day gone by waits for today's time when today has one: the
			// two are one run, not one now and one at the time.
			if schedule.FoldsIntoToday(s, now) {
				continue
			}
			// It waits for the member, checked again each half minute, rather
			// than being skipped: nothing is recorded until they are here.
			if presence == nil {
				p := computer.Presence()
				presence = &p
			}
			if !schedule.AtComputer(s, *presence) {
				continue
			}
		}
		run := schedule.Run{ID: newScheduleID(), Started: now, Ended: now}
		start := false
		one, ok, err := st.UpdateSchedule(s.ID, func(s *schedule.Schedule) bool {
			at, late, due := schedule.Due(*s, now)
			if !due {
				return false
			}
			s.Last, run.Due = at, at
			switch {
			case late && s.Missed == schedule.MissedSkip:
				run.Outcome = schedule.Missed
			case s.Busy():
				run.Outcome, run.Why = schedule.Skipped, schedule.WhyBusy
			default:
				if presence == nil && s.When != schedule.Anytime {
					p := computer.Presence()
					presence = &p
				}
				allowed, why := true, ""
				if presence != nil {
					allowed, why = schedule.Allowed(*s, *presence)
				}
				if allowed {
					run.Outcome, run.Ended = schedule.Running, time.Time{}
					a.markLive(run.ID)
					start = true
				} else {
					run.Outcome, run.Why = schedule.Skipped, why
				}
			}
			s.Add(run)
			if s.Rule.Kind == schedule.Once {
				s.End(schedule.EndedOnce, now) // its one time was dealt with: nothing is to come
			}
			return true
		})
		if !ok || err != nil {
			if start {
				a.unmarkLive(run.ID)
			}
			continue
		}
		changed = true
		if start {
			go a.runSchedule(st, one, run.ID)
		}
	}
	if changed {
		a.emitSchedules()
	} else {
		// The wake timer follows the clock too: a once schedule's time passes.
		a.planWake(a.ListSchedules().Schedules)
	}
}

// endedKeep is how long a schedule set up from the chat is kept after it
// ended; then Spark removes it.
const endedKeep = 7 * 24 * time.Hour

// sweepEvery is how often the scheduler looks for ended schedules to remove.
const sweepEvery = time.Hour

// sweepEnded removes the schedules the assistant set up from the chat that
// ended more than endedKeep ago, at most once each sweepEvery; it says
// whether it removed any. What the member made, and what is paused, stays.
func (a *App) sweepEnded(now time.Time) bool {
	if last := a.swept.Load(); last != 0 && now.Sub(time.Unix(0, last)) < sweepEvery {
		return false
	}
	a.swept.Store(now.UnixNano())
	gone, _ := a.data().RemoveSchedules(func(s schedule.Schedule) bool {
		return s.Chat && !s.On && !s.Proposed && s.EndedWhy != "" && !s.Ended.IsZero() && now.Sub(s.Ended) > endedKeep && !s.Busy()
	})
	return gone > 0
}

// scheduleRun is one run as it goes.
type scheduleRun struct {
	a       *App
	st      *store.Store
	s       schedule.Schedule
	id      string
	gen     int64  // the hubs it was started with: a newer one means Spark dropped them
	release func() // ends the keep-awake request while one is held
}

// wake keeps the computer from sleeping while the assistant works on a turn.
func (r *scheduleRun) wake() {
	if r.release == nil {
		r.release = computer.KeepAwake("Spark is running a scheduled conversation")
	}
}

// rest lets the computer sleep again: between a watch's checks, and while the
// run waits for the member, which may be hours.
func (r *scheduleRun) rest() {
	if r.release != nil {
		r.release()
		r.release = nil
	}
}

// runSchedule starts the assistant, opens a conversation, sends the prompt
// and follows the turn to its end; a watch asks again in the same
// conversation until it is over. The computer stays awake while a turn goes
// on.
func (a *App) runSchedule(st *store.Store, s schedule.Schedule, runID string) {
	defer a.unmarkLive(runID)
	r := &scheduleRun{a: a, st: st, s: s, id: runID, gen: a.runGen.Load()}
	defer r.rest()
	r.wake()
	if s.App != "" {
		r.runApp()
		return
	}
	w := a.words()
	watch := s.Rule.Kind == schedule.Watch
	// Which schedule sent it and when, for the member reading the
	// conversation and for the assistant, which learns the date from it
	// ("yesterday" is the day before). After the prompt: one that names a
	// skill (/name) still starts with it.
	prompt := s.Prompt + "\n\n" + fmt.Sprintf(w.sentBy, s.Name, time.Now().In(schedule.Zone).Format("2006-01-02 15:04 Mon"))
	if watch {
		prompt += fmt.Sprintf(schedule.WatchBrief, s.Rule.Every)
	}
	if len(s.Files) > 0 {
		info, _ := st.Agent(s.Agent)
		if err := missingFile(info, s.Files); err != nil {
			r.fail(err, "")
			return
		}
		// Last, as the composer puts them, so the conversation shows them as files.
		prompt = schedule.Attached(prompt, w.attachedFiles, s.Files)
	}
	began := time.Now()
	h, session, err := r.start(prompt)
	for {
		if errors.Is(err, errRecorded) {
			return
		}
		if err != nil {
			r.fail(err, session)
			return
		}
		stand, ok := r.follow(h, session)
		if !ok {
			return // it ended there, and the member was told
		}
		// The main assistant's turn ends with the work handed over: what it
		// has to say comes when the other assistants are back.
		if r.a.isMain(s.Agent) {
			if stand, ok = r.back(h, session); !ok {
				return
			}
		}
		if !watch {
			r.end(schedule.Done, "", "")
			if s.Notify {
				r.tell(w.runDone, session)
			}
			return
		}
		over, line := schedule.Verdict(stand.Reply)
		every := everyOf(s)
		next := time.Now().Add(every)
		r.change(func(run *schedule.Run) {
			run.Checks++
			run.Status = line
			if !over {
				run.NextCheck = next
			}
		})
		switch {
		case over:
			r.end(schedule.Done, "", "")
			if line == "" {
				line = w.runDone
			}
			r.tell(line, session)
			return
		case next.Sub(began) > time.Duration(s.Rule.For)*time.Hour:
			r.end(schedule.Stopped, schedule.WhyGaveUp, "")
			r.tell(fmt.Sprintf(w.runGaveUp, s.Rule.For), session)
			return
		}
		for {
			r.rest()
			if !r.wait(next) {
				return
			}
			r.wake()
			r.change(func(run *schedule.Run) { run.NextCheck = time.Time{} })
			if err = r.again(h, session); !errors.Is(err, errBusy) {
				break
			}
			// The conversation stayed in somebody else's turn: this check is
			// left out, and the watch looks again at the next one.
			next = time.Now().Add(every)
			if next.Sub(began) > time.Duration(s.Rule.For)*time.Hour {
				r.end(schedule.Stopped, schedule.WhyGaveUp, "")
				r.tell(fmt.Sprintf(w.runGaveUp, s.Rule.For), session)
				return
			}
			r.change(func(run *schedule.Run) { run.NextCheck = next })
		}
	}
}

func (r *scheduleRun) dropped() bool { return r.a.runGen.Load() != r.gen }

// fail ends the run on an error and tells the member.
func (r *scheduleRun) fail(err error, session string) {
	if r.dropped() {
		r.end(schedule.Stopped, schedule.WhyClosed, "")
		return
	}
	r.end(schedule.Failed, "", err.Error())
	r.tell(fmt.Sprintf(r.a.words().runFailed, err.Error()), session)
}

// ready connects the assistant, or waits for the start under way.
func (r *scheduleRun) ready(h *chat.Hub) error { return hubReady(context.Background(), h) }

// errDropped ends a run whose assistants Spark dropped (fail records it as closed).
var errDropped = errors.New("Spark dropped its assistants")

func (r *scheduleRun) start(prompt string) (*chat.Hub, string, error) {
	// A run that was starting as Spark switched modes must not reach the
	// assistants of the new mode.
	if r.dropped() {
		return nil, "", errDropped
	}
	h, err := r.a.hub(r.s.Agent)
	if err != nil {
		return nil, "", err
	}
	if err := r.ready(h); err != nil {
		return nil, "", err
	}
	if r.dropped() {
		return nil, "", errDropped
	}
	// The main assistant has one conversation: its runs reply there, whatever
	// the schedule says.
	if r.a.isMain(r.s.Agent) {
		one, err := r.a.mainConversation(h, r.s.Agent)
		if err != nil {
			return nil, "", err
		}
		r.s.Session = one.ID
	}
	if r.s.Session != "" {
		has, known := h.Has(r.s.Session)
		if has || !known {
			err := r.enter(h, r.s.Session, prompt, chatWait)
			if errors.Is(err, errBusy) {
				// The member is working there: the run is left out.
				r.end(schedule.Skipped, schedule.WhyChat, "")
				err = errRecorded
			}
			if !errors.Is(err, errRecorded) {
				r.change(func(run *schedule.Run) { run.Session = r.s.Session })
			}
			return h, r.s.Session, err
		}
		// The member deleted the conversation: the runs start their own now.
		_, _, _ = r.st.UpdateSchedule(r.s.ID, func(s *schedule.Schedule) bool {
			changed := s.Session == r.s.Session
			if changed {
				s.Session = ""
			}
			return changed
		})
	}
	session, err := h.CreateSession()
	if err != nil {
		return nil, "", err
	}
	// Named before the first message, so OpenCode keeps the name.
	title := fmt.Sprintf("%s · %s", r.s.Name, time.Now().In(schedule.Zone).Format("01-02 15:04"))
	_ = h.RenameSession(session.ID, title)
	r.change(func(run *schedule.Run) { run.Session = session.ID })
	return h, session.ID, r.send(h, session.ID, prompt)
}

// errRecorded ends a run whose end start already recorded.
var errRecorded = errors.New("recorded")

// chatWait is how long a run that replies in a conversation waits for the
// turn going on in it (the member is working there) before it is skipped.
var chatWait = 30 * time.Minute

// errBusy says the conversation a run sends into stayed in a turn, or kept
// waiting for the member, for as long as the run would wait.
var errBusy = errors.New("the conversation stayed busy")

// foundQuiet is for a test: it is called when a run has found its
// conversation quiet and is about to send into it, which is when somebody
// else's message can still come first.
var foundQuiet atomic.Pointer[func(session string)]

// word is at whose word the run sends its messages (chat.Standing.By): by it
// the run knows the turns that are its own, and its errands.
func (r *scheduleRun) word() string { return byRun(r.id) }

// enter sends text into a conversation as a turn of its own. It waits, for
// as long as wait, until the conversation is in no turn and waits for
// nobody; and what it sends then begins the turn in the step that checks
// once more (chat.ErrInTurn), so the member's message, or another run's,
// that came first has its turn first and is not joined. A conversation that
// stays busy answers errBusy.
func (r *scheduleRun) enter(h *chat.Hub, session, text string, wait time.Duration) error {
	deadline := time.Now().Add(wait)
	for {
		if err := r.quiet(h, session, deadline); err != nil {
			return err
		}
		if hook := foundQuiet.Load(); hook != nil {
			(*hook)(session)
		}
		err := r.send(h, session, text)
		if !errors.Is(err, chat.ErrInTurn) {
			return err
		}
		time.Sleep(followEvery)
	}
}

// quiet waits until the conversation a run sends into is not in a turn and
// waits for nobody, so the prompt is not taken into what goes on there. A
// conversation that stays busy until deadline answers errBusy.
func (r *scheduleRun) quiet(h *chat.Hub, session string, deadline time.Time) error {
	// Waiting is not working: the computer may sleep meanwhile.
	r.rest()
	defer r.wake()
	for {
		// Removed or switched off meanwhile, the run sends nothing.
		now, ok := r.st.Schedule(r.s.ID)
		if !ok {
			return errRecorded
		}
		if r.s.On && !now.On {
			r.end(schedule.Stopped, schedule.WhyOff, "")
			return errRecorded
		}
		stand := h.Standing(session)
		if !stand.Connected {
			return errors.New("the assistant stopped")
		}
		if !stand.Busy && !stand.Waiting() {
			return nil
		}
		if r.dropped() {
			return errDropped
		}
		if time.Now().After(deadline) {
			return errBusy
		}
		time.Sleep(followEvery)
	}
}

// again asks a watch's question once more, starting the assistant again if
// it was stopped meanwhile. The question waits for a turn of its own as the
// prompt did, but no longer than to the check after it: errBusy leaves this
// check out.
func (r *scheduleRun) again(h *chat.Hub, session string) error {
	if err := r.ready(h); err != nil {
		return err
	}
	wait := everyOf(r.s)
	if wait > chatWait {
		wait = chatWait
	}
	return r.enter(h, session, schedule.WatchAgain, wait)
}

// send uses the schedule's model and thinking level, or with none picked,
// the assistant's as they are now. The message begins a turn of its own, at
// the run's word, or is not sent (chat.ErrInTurn). It is marked as the run's
// (opencode.ScheduleMark), which the conversation draws as an event; the
// model reads the text alone.
func (r *scheduleRun) send(h *chat.Hub, session, text string) error {
	model, effort := r.s.Model, r.s.Effort
	if model == "" {
		agent, _ := r.st.Agent(r.s.Agent)
		model, effort = r.a.modelFor(agent), agent.Effort
	}
	return h.SendRun(r.word(), true, session, text, model, effort, opencode.ScheduleMark{ID: r.s.ID, Run: r.id, Name: r.s.Name})
}

// wait waits for a watch's next check. It says false when the watch ended
// meanwhile: Spark dropped its assistants, or the member switched it off or
// deleted it.
func (r *scheduleRun) wait(until time.Time) bool {
	for time.Now().Before(until) {
		time.Sleep(followEvery)
		if r.dropped() {
			r.end(schedule.Stopped, schedule.WhyClosed, "")
			return false
		}
		if s, ok := r.st.Schedule(r.s.ID); !ok || !s.On {
			r.end(schedule.Stopped, schedule.WhyOff, "")
			return false
		}
	}
	return true
}

// follow watches the turn until it ends. Time spent waiting for the member
// does not count towards the limit. It says false when the run ended there:
// it failed, ran too long, or Spark dropped the assistant; the run is then
// recorded and the member told.
//
// The run refuses what the turn asks, and stops it at the limit, only while
// the turn is its own: one the member spoke into, or that carries the
// outcome of an errand of theirs, is the member's too. Their questions wait
// for them, and at the limit the run ends and the turn goes on.
//
// A turn begun at another word after the run's (passed) says the run's turn
// is over, though the run did not look between its end and the next one's
// beginning: what that one asks or works, and its reply, are not the run's.
// The run's own end is read from the turn before it (ended).
func (r *scheduleRun) follow(h *chat.Hub, session string) (chat.Standing, bool) {
	w := r.a.words()
	limit := limitOf(r.s)
	var worked time.Duration
	last := time.Now()
	waiting, told := false, false
	for {
		time.Sleep(followEvery)
		now := time.Now()
		if !waiting {
			worked += now.Sub(last)
		}
		last = now
		if r.dropped() {
			r.end(schedule.Stopped, schedule.WhyClosed, "")
			return chat.Standing{}, false
		}
		stand := h.Standing(session)
		if !stand.Connected {
			r.fail(errors.New("the assistant stopped before the reply was done"), session)
			return chat.Standing{}, false
		}
		if r.passed(stand) {
			if waiting {
				r.wake()
				r.change(func(run *schedule.Run) { run.Outcome = schedule.Running })
			}
			return r.ended(stand, session)
		}
		own := stand.At(r.word())
		if stand.Waiting() {
			if r.s.Asks == schedule.AsksRefuse && own {
				refuse(h, stand)
				continue
			}
			if !waiting {
				waiting = true
				r.rest()
				r.change(func(run *schedule.Run) { run.Outcome = schedule.Waiting })
				if !told {
					told = true
					r.tell(w.runWaiting, session)
				}
			}
			continue
		}
		if waiting {
			waiting = false
			r.wake()
			r.change(func(run *schedule.Run) { run.Outcome = schedule.Running })
		}
		if !stand.Busy {
			if stand.Error != "" {
				r.fail(errors.New(stand.Error), session)
				return chat.Standing{}, false
			}
			return stand, true
		}
		if worked > limit {
			if own {
				_ = h.Abort(session)
			}
			r.end(schedule.Stopped, schedule.WhyLimit, "")
			r.tell(fmt.Sprintf(w.runStopped, r.s.Limit), session)
			return chat.Standing{}, false
		}
	}
}

// passed says the conversation's turn, the one that runs or the last one,
// was begun from here after another, at another word than the run's, and is
// at that word alone: the member's message, another run's prompt or the
// outcome of an errand that is not the run's had a turn of its own after the
// run's. A turn the run's message began stands at the run's word, and one
// that others spoke into is Shared.
func (r *scheduleRun) passed(stand chat.Standing) bool { return passedBy(stand, r.word()) }

// passedBy is passed for the turn begun at word.
func passedBy(stand chat.Standing, word string) bool {
	return stand.Before != nil && stand.By != word && !stand.Shared
}

// turnPassed says the conversation's turn has passed the run's (passed): the
// run no longer follows the conversation, and tells the member nothing of it.
func (a *App) turnPassed(agent, session, run string) bool {
	a.mu.Lock()
	h := a.hubs[agent]
	a.mu.Unlock()
	return h != nil && passedBy(h.Standing(session), byRun(run))
}

// ended is how the run's turn ended when the next one has passed it: as the
// turn before the one there now ended, when the run's message was the last
// one sent into it. Otherwise the run can tell no more than that its turn is
// over. It says false when that turn failed; the run is then recorded and
// the member told, as follow does.
func (r *scheduleRun) ended(stand chat.Standing, session string) (chat.Standing, bool) {
	end := chat.Standing{Connected: true}
	if b := stand.Before; b != nil && b.By == r.word() {
		end.By, end.Shared, end.Reply, end.Error, end.Stopped = b.By, b.Shared, b.Reply, b.Error, b.Stopped
	}
	if end.Error != "" {
		r.fail(errors.New(end.Error), session)
		return chat.Standing{}, false
	}
	return end, true
}

// refuse answers what a conversation asks with no: each request is rejected
// and each question dismissed.
func refuse(h *chat.Hub, stand chat.Standing) {
	for _, id := range stand.Permissions {
		_ = h.ReplyPermission(id, "reject")
	}
	for _, id := range stand.Questions {
		_ = h.RejectQuestion(id)
	}
}

// refusedFor says the scheduled run that handed an errand over refuses what
// the errand's conversation asks now, as it refuses what its own turn asks:
// the run goes on, its schedule is set to refuse each request, and the turn
// is the main assistant's alone. One the member spoke into is theirs too,
// and what it asks waits for them. A request the run refuses is not the
// member's to hear of (followErrand, heard). The run is found by its id: a
// due time skipped while it goes on is recorded in front of it.
func (a *App) refusedFor(e store.Errand, stand chat.Standing) bool {
	if e.Run == "" || !stand.At(byMain) || !a.isLive(e.Run) {
		return false
	}
	for _, s := range a.data().Schedules() {
		for _, run := range s.Runs {
			if run.ID == e.Run {
				return s.Asks == schedule.AsksRefuse && !run.Over()
			}
		}
	}
	return false
}

// refusedIn is refusedFor for a conversation: false for one that is not an
// errand's under way.
func (a *App) refusedIn(agent, session string) bool {
	for _, e := range a.data().Errands() {
		if e.Agent != agent || e.Session != session || e.Over() {
			continue
		}
		a.mu.Lock()
		h := a.hubs[agent]
		a.mu.Unlock()
		return h != nil && a.refusedFor(e, h.Standing(session))
	}
	return false
}

// back waits, in a run of the main assistant, for the errands the run handed
// to other assistants: a run is over when they are back and the main
// assistant has said what came of them, in the turn Spark starts with each
// reply. Until then a report is only asked for, and "done" would tell the
// member of nothing to read. The computer stays awake while another
// assistant works for the run, and may sleep while all that is left waits
// for the member. The time errands work counts against the schedule's limit
// as a turn's does: past it they are stopped, and the run with them. It
// says false when the run ended here, as follow does.
//
// The run's errands are the ones its own turns handed over (store.Errand.Run):
// what the member has the main assistant hand over meanwhile, in the same
// conversation, is not waited for and not stopped.
//
// An assistant the errands need that stopped brings nothing back until the
// member starts it again: the main assistant, which is to hear of each, or
// the assistant of one under way. The run fails then, as it does when its
// own turn's assistant stops, and the errands are left as they are, to be
// told of when both run again.
func (r *scheduleRun) back(h *chat.Hub, session string) (chat.Standing, bool) {
	w := r.a.words()
	limit := limitOf(r.s)
	var worked time.Duration
	last := time.Now()
	waiting := false
	var down time.Time // since when an assistant the errands need is found stopped
	for {
		var out []store.Errand
		asking := 0
		for _, e := range r.st.Errands() {
			if e.From != r.s.Agent || e.Told || e.Run != r.id {
				continue
			}
			out = append(out, e)
			if e.State == store.ErrandWaiting {
				asking++
			}
		}
		if waiting && (len(out) == 0 || asking < len(out)) {
			waiting = false
			r.wake()
			r.change(func(run *schedule.Run) { run.Outcome = schedule.Running })
		}
		if len(out) == 0 {
			now := h.Standing(session)
			if !now.Connected {
				r.fail(errors.New("the assistant stopped before the reply was done"), session)
				return chat.Standing{}, false
			}
			if r.passed(now) {
				// What goes on there now, or went on last, is somebody else's.
				return r.ended(now, session)
			}
			if !now.Busy && !now.Waiting() {
				if now.Error != "" {
					r.fail(errors.New(now.Error), session)
					return chat.Standing{}, false
				}
				return now, true
			}
			// The turn a reply started, which may hand over more.
			if _, ok := r.follow(h, session); !ok {
				return chat.Standing{}, false
			}
			last = time.Now()
			continue
		}
		if r.dropped() {
			r.end(schedule.Stopped, schedule.WhyClosed, "")
			return chat.Standing{}, false
		}
		now := time.Now()
		if err := r.stopped(h, out); err == nil {
			down = time.Time{}
		} else if down.IsZero() {
			down = now
		} else if now.Sub(down) > stoppedWait {
			r.fail(err, session)
			return chat.Standing{}, false
		}
		if asking == len(out) {
			// Each of them told the member that it waits (watchErrands).
			if !waiting {
				waiting = true
				r.rest()
				r.change(func(run *schedule.Run) { run.Outcome = schedule.Waiting })
			}
		} else {
			worked += now.Sub(last)
		}
		last = now
		if worked > limit {
			for _, e := range out {
				_, _ = r.a.stopErrand(e)
			}
			r.end(schedule.Stopped, schedule.WhyLimit, "")
			r.tell(fmt.Sprintf(w.runStopped, r.s.Limit), session)
			return chat.Standing{}, false
		}
		time.Sleep(followEvery)
	}
}

// stoppedWait is how long an assistant a run's errands need may be found
// stopped before the run ends for it: one connected anew, for a change of
// its instructions, is stopped for some seconds on its way back.
var stoppedWait = 15 * time.Second

// stopped says which assistant the run's errands need is not running, or
// on its way to: the main assistant, h, or the assistant of an errand under
// way. An errand still being sent is startErrand's to settle.
func (r *scheduleRun) stopped(h *chat.Hub, out []store.Errand) error {
	if !h.Live() {
		return errors.New("the assistant stopped before the reply was done")
	}
	for _, e := range out {
		if e.Over() || e.State == store.ErrandStarting {
			continue
		}
		r.a.mu.Lock()
		other := r.a.hubs[e.Agent]
		r.a.mu.Unlock()
		if other == nil || !other.Live() {
			return fmt.Errorf("%s stopped before errand %s was done", e.Agent, e.ID)
		}
	}
	return nil
}

// change applies a change to the run as stored and tells the page.
func (r *scheduleRun) change(change func(*schedule.Run)) {
	_, _, _ = r.st.UpdateSchedule(r.s.ID, func(s *schedule.Schedule) bool { return s.Change(r.id, change) })
	r.a.emitSchedules()
}

// end records how the run ended. A watch switches off with it: it has
// nothing more to watch, or the member has to look at why not. It has ended
// when its check said it is over or its hours ran out; otherwise (a failure,
// a turn past the limit, Spark closing, the member switching it off) it is
// paused.
func (r *scheduleRun) end(outcome, why, problem string) {
	now := time.Now()
	_, _, _ = r.st.UpdateSchedule(r.s.ID, func(s *schedule.Schedule) bool {
		if s.Rule.Kind == schedule.Watch {
			s.On = false
			switch {
			case outcome == schedule.Done:
				s.End(schedule.EndedDone, now)
			case why == schedule.WhyGaveUp:
				s.End(schedule.EndedLimit, now)
			}
		}
		return s.Change(r.id, func(run *schedule.Run) {
			run.Outcome, run.Why, run.Error, run.Ended, run.NextCheck = outcome, why, problem, now, time.Time{}
		})
	})
	r.a.emitSchedules()
}

// tell lets the member know, with a notification that opens the conversation.
func (r *scheduleRun) tell(body, session string) {
	r.a.notify(fmt.Sprintf(r.a.words().runTitle, r.s.Name), body, r.s.Agent, session)
}
