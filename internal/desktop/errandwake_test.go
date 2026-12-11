package desktop

import (
	"strings"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/chat"
	"engineering-flow-platform-spark/internal/store"
)

// An errand left under way whose assistant the member stops while Spark
// starts it for the errand is not failed: it is followed once the assistant
// runs, and ends as its turn did. Before, it failed with "Spark was closed
// while hand worked on it, and hand did not start again: context canceled".
func TestAnErrandWhoseAssistantTheMemberStopsWhileItWakesWaits(t *testing.T) {
	a, _, _ := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "lead")
	done, reply := endedTurn(t, a, "hand", "Look at how the invoices are numbered.")
	ended(a)
	connected(t, a, "lead")
	t.Setenv("MOCKLOR_DELAY_MS", "1500") // lor is slow: starting an assistant takes seconds
	now := time.Now()
	if err := a.data().PutErrand(store.Errand{ID: "wake01", From: "lead", Agent: "hand", Title: "Invoice numbers", Session: done,
		State: store.ErrandWorking, Started: now, Sent: now, Turns: 1}); err != nil {
		t.Fatal(err)
	}
	// Spark starts hand for the errand; the member presses Stop meanwhile.
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		a.mu.Lock()
		h := a.hubs["hand"]
		a.mu.Unlock()
		if h != nil && h.Status().State == chat.StateStarting {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("hand was not started for the errand")
		}
	}
	if err := a.StopAgent("hand"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(4 * followEvery)
	a.mu.Lock()
	state := a.hubs["hand"].Status().State
	a.mu.Unlock()
	if e, _ := a.data().Errand("wake01"); e.State != store.ErrandWorking || state != chat.StateStopped {
		t.Fatalf("an errand whose assistant the member stopped while it started: %+v, the assistant %s", e, state)
	}

	// The member starts it again: the errand is followed, and is done.
	t.Setenv("MOCKLOR_DELAY_MS", "0")
	connected(t, a, "hand")
	e := waitErrand(t, a, "wake01", func(e store.Errand) bool { return e.Told })
	if e.State != store.ErrandDone || e.Reply != cutText(strings.TrimSpace(reply), maxErrandReply) {
		t.Fatalf("once its assistant ran again the errand ended as %+v", e)
	}
}
