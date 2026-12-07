// Package computer reads what a scheduled run needs to know of this
// computer, and keeps it from sleeping while a run works. It reads when it is
// asked and listens to nothing: no hooks, no session notices.
package computer

import "engineering-flow-platform-spark/internal/schedule"

// Presence says whether the screen is locked and how long the keyboard and
// the mouse have not been used. Known is false where this computer cannot
// tell (another system, or a Mac build without cgo).
func Presence() schedule.Presence { return presence() }

// KeepAwake keeps the computer from going to sleep by itself until the
// function it returns is called. The screen may still turn off, and a
// computer that sleeps already is not woken.
func KeepAwake(reason string) (release func()) { return keepAwake(reason) }
