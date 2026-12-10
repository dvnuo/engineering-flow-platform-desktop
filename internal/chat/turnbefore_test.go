package chat

import (
	"testing"
)

// A turn begun from here keeps how the conversation stood when it began: the
// turn before it, at whose word it was and how it ended. A scheduled run that
// looks at its turn every so often reads its own end there when the member's
// message began the next turn before the run looked. A message that joins a
// turn changes nothing of it.
func TestATurnKeepsHowTheTurnBeforeItEnded(t *testing.T) {
	f := setup(t)
	s, err := f.hub.CreateSession()
	if err != nil {
		t.Fatal(err)
	}
	if st := f.hub.Standing(s.ID); st.Before != nil {
		t.Fatalf("a conversation nothing was sent into has a turn before: %+v", st.Before)
	}

	// A run's turn, and the member's right after it.
	from := f.rec.count()
	if err := f.hub.SendFor("run:1", true, s.ID, "hello there", "", ""); err != nil {
		t.Fatal(err)
	}
	f.rec.wait(t, from, "the run's turn to end", idle(s.ID))
	ran := f.hub.Standing(s.ID)
	if !ran.At("run:1") || ran.Reply == "" || ran.Error != "" {
		t.Fatalf("the run's turn ended as %+v", ran)
	}
	from = f.rec.count()
	if err := f.hub.Send(s.ID, "please push this", "", ""); err != nil {
		t.Fatal(err)
	}
	st := f.hub.Standing(s.ID)
	if !st.At("") || st.Before == nil {
		t.Fatalf("the member's turn stands at %+v", st)
	}
	if b := st.Before; !b.At("run:1") || b.Reply != ran.Reply || b.Error != "" || b.Stopped {
		t.Fatalf("the turn before the member's is %+v, it ended as %+v", b, ran)
	}
	// Spark's message joins the member's turn: the turn before is the same.
	payload, _ := f.rec.wait(t, from, "a permission request", func(name string, _ any) bool { return name == EvPermission })
	if err := f.hub.SendNote("run:2", s.ID, "A reply", "It is back.", "All went well.", "", ""); err != nil {
		t.Fatal(err)
	}
	if st := f.hub.Standing(s.ID); !st.Shared || st.Before == nil || !st.Before.At("run:1") {
		t.Fatalf("after a message joined the member's turn it stands at %+v, the turn before at %+v", st, st.Before)
	}
	if err := f.hub.ReplyPermission(payload.(PermissionRequest).Permission.ID, "once"); err != nil {
		t.Fatal(err)
	}
	f.rec.wait(t, from, "the member's turn to end", idle(s.ID))

	// A turn that failed, and the next one: the failure is kept with it.
	from = f.rec.count()
	if err := f.hub.SendFor("run:3", true, s.ID, "simulate error", "", ""); err != nil {
		t.Fatal(err)
	}
	f.rec.wait(t, from, "the failing turn to end", idle(s.ID))
	failed := f.hub.Standing(s.ID)
	if failed.Error == "" {
		t.Fatalf("the turn did not fail: %+v", failed)
	}
	from = f.rec.count()
	if err := f.hub.SendFor("run:4", true, s.ID, "hello again", "", ""); err != nil {
		t.Fatal(err)
	}
	if b := f.hub.Standing(s.ID).Before; b == nil || !b.At("run:3") || b.Error != failed.Error {
		t.Fatalf("the turn before the next one is %+v, it ended as %+v", b, failed)
	}
	f.rec.wait(t, from, "the last turn to end", idle(s.ID))
}
