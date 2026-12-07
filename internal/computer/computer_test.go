package computer

import "testing"

// What a computer says depends on where the test runs (a build machine has
// no one at it), so this only checks that asking is safe.
func TestPresenceAndKeepAwakeAreSafeToCall(t *testing.T) {
	p := Presence()
	if p.Idle < 0 {
		t.Fatalf("idle for %v", p.Idle)
	}
	t.Logf("known=%v locked=%v idle=%v", p.Known, p.Locked, p.Idle)
	release := KeepAwake("Spark test")
	release()
	release() // a second release does nothing
}
