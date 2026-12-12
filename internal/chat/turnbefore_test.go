package chat

import (
	"testing"
	"time"
)

// atRest waits until the conversation has been in no turn, and has waited
// for nobody, for a second: a message that joined a turn may be answered in
// a turn of its own after it.
func atRest(t *testing.T, h *Hub, sessionID string) Standing {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	quiet := 0
	for {
		st := h.Standing(sessionID)
		if st.Busy || st.Waiting() {
			quiet = 0
		} else if quiet++; quiet >= 10 {
			return st
		}
		if time.Now().After(deadline) {
			t.Fatalf("the conversation did not come to rest: %+v", st)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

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
	if err := f.hub.SendFor("run:1", true, s.ID, "hello there", "", ""); err != nil {
		t.Fatal(err)
	}
	ran := atRest(t, f.hub, s.ID)
	if !ran.At("run:1") || ran.Reply == "" || ran.Error != "" {
		t.Fatalf("the run's turn ended as %+v", ran)
	}
	if err := f.hub.Send(s.ID, "and now the next thing", "", ""); err != nil {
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
	if err := f.hub.SendNote("run:2", s.ID, nil, "A reply", "It is back.", "All went well.", "", ""); err != nil {
		t.Fatal(err)
	}
	if st := f.hub.Standing(s.ID); !st.Shared || st.Before == nil || !st.Before.At("run:1") {
		t.Fatalf("after a message joined the member's turn it stands at %+v, the turn before at %+v", st, st.Before)
	}
	atRest(t, f.hub, s.ID)

	// A turn that failed, and the next one: the failure is kept with it.
	if err := f.hub.SendFor("run:3", true, s.ID, "simulate error", "", ""); err != nil {
		t.Fatal(err)
	}
	failed := atRest(t, f.hub, s.ID)
	if failed.Error == "" || !failed.At("run:3") {
		t.Fatalf("the turn did not fail: %+v", failed)
	}
	if err := f.hub.SendFor("run:4", true, s.ID, "hello again", "", ""); err != nil {
		t.Fatal(err)
	}
	if b := f.hub.Standing(s.ID).Before; b == nil || !b.At("run:3") || b.Error != failed.Error {
		t.Fatalf("the turn before the next one is %+v, it ended as %+v", b, failed)
	}
	atRest(t, f.hub, s.ID)
}
