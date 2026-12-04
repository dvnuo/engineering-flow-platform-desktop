package lorica

import "time"

// Settle shortens the waits of a `lor run` in the hidden console for a test
// and returns the function that puts them back.
func Settle(poll, grace time.Duration) func() {
	oldPoll, oldGrace := settlePoll, settleGrace
	settlePoll, settleGrace = poll, grace
	return func() { settlePoll, settleGrace = oldPoll, oldGrace }
}
