//go:build !windows

package computer

import (
	"errors"
	"time"
)

const canWake = false

type wakeTimer struct{}

func newWakeTimer(func()) (*wakeTimer, error) {
	return nil, errors.New("Spark cannot wake this computer")
}

func (*wakeTimer) set(time.Time) error { return errors.New("Spark cannot wake this computer") }

func allowedWakeTimers() WakeTimers { return WakeTimers{} }
