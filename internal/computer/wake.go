package computer

import "time"

// CanWake says whether Spark can wake this computer from sleep: on Windows,
// with a waitable timer of its own. A Mac needs an administrator to schedule
// a wake, so Spark does not offer it there.
func CanWake() bool { return canWake }

// WakeTimer wakes the computer from sleep at a time, while Spark runs.
type WakeTimer struct{ t *wakeTimer }

// NewWakeTimer makes the timer; fired is called each time it goes off, the
// computer awake again.
func NewWakeTimer(fired func()) (*WakeTimer, error) {
	t, err := newWakeTimer(fired)
	if err != nil {
		return nil, err
	}
	return &WakeTimer{t}, nil
}

// Set sets the time it goes off, in place of the one before; zero cancels it.
func (w *WakeTimer) Set(at time.Time) error { return w.t.set(at) }

// Wake timers the power plan allows: "on", "off", or "important" (only those
// Windows counts as important, which Spark's are not); "" where not known.
type WakeTimers struct {
	Plugged string `json:"plugged"`
	Battery string `json:"battery"`
}

// AllowedWakeTimers reads "Allow wake timers" of the power plan in use.
func AllowedWakeTimers() WakeTimers { return allowedWakeTimers() }
