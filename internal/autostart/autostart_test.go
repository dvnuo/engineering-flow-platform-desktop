package autostart

import "testing"

// Set is tried by hand on the built app (it writes the member's own Run key
// or LaunchAgent); what a start at sign-in is told is tried here.
func TestAStartAtSignInIsKnownByItsFlag(t *testing.T) {
	if !Started([]string{"--background"}) || !Started([]string{"-x", Flag}) {
		t.Fatal("a start at sign-in was not known")
	}
	if Started(nil) || Started([]string{"--backgrounds", "background"}) {
		t.Fatal("a start by hand was taken for one at sign-in")
	}
}
