package desktop

import (
	"sync"
	"time"

	"engineering-flow-platform-spark/internal/computer"
	"engineering-flow-platform-spark/internal/schedule"
)

// Waking the computer for a schedule (Windows): one timer, set a minute
// before the earliest time a schedule that wakes the computer is due (or a
// waking watch checks next), and set again whenever that time changes. When
// it goes off, Spark keeps the computer awake for a few minutes, so the
// check every half minute finds the run due and starts it; the run keeps it
// awake from there. It needs Spark running, in the notification area at
// least, and the power plan's "Allow wake timers".

const (
	wakeEarly = time.Minute
	wakeHold  = 3 * time.Minute
)

// waker is the timer and the time it is set for.
type waker struct {
	mu    sync.Mutex
	timer *computer.WakeTimer
	at    time.Time
	err   error // why the timer could not be made or set
}

func canWake() bool { return computer.CanWake() }

// wakeAt is when to wake the computer for these schedules: zero for never.
func wakeAt(list []ScheduleView, now time.Time) time.Time {
	var next time.Time
	for _, v := range list {
		s := v.Schedule
		if !s.Wake || !s.On {
			continue
		}
		due := v.Next
		if s.Rule.Kind == schedule.Watch {
			if run, ok := s.ActiveRun(); ok {
				due = run.NextCheck
			}
		}
		if due.IsZero() || !due.After(now) {
			continue
		}
		if next.IsZero() || due.Before(next) {
			next = due
		}
	}
	if next.IsZero() {
		return next
	}
	if at := next.Add(-wakeEarly); at.After(now) {
		return at
	}
	return next
}

// planWake sets the timer for these schedules, when the time changed.
func (a *App) planWake(list []ScheduleView) {
	if !canWake() {
		return
	}
	at := wakeAt(list, time.Now())
	w := &a.waking
	w.mu.Lock()
	defer w.mu.Unlock()
	if at.Equal(w.at) && w.err == nil {
		return
	}
	if w.timer == nil {
		if at.IsZero() {
			return
		}
		w.timer, w.err = computer.NewWakeTimer(func() {
			release := computer.KeepAwake("Spark woke the computer for a scheduled run")
			time.AfterFunc(wakeHold, release)
		})
		if w.err != nil {
			return
		}
	}
	w.err = w.timer.Set(at)
	w.at = at
}

// WakeView is what the Scheduled view says of waking the computer.
type WakeView struct {
	Can    bool                `json:"can"` // this computer can be woken by Spark
	Timers computer.WakeTimers `json:"timers"`
	At     time.Time           `json:"at,omitzero"` // when Spark wakes it next
	Error  string              `json:"error"`       // why the timer could not be set
}

// ComputerWake says whether Spark can wake this computer, what the power plan
// allows, and when it is set to.
func (a *App) ComputerWake() WakeView {
	if !canWake() {
		return WakeView{}
	}
	w := &a.waking
	w.mu.Lock()
	defer w.mu.Unlock()
	v := WakeView{Can: true, Timers: computer.AllowedWakeTimers(), At: w.at}
	if w.err != nil {
		v.Error = w.err.Error()
	}
	return v
}
