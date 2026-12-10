package desktop

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/demo/fakeopencode"
	"engineering-flow-platform-spark/internal/store"
)

// keptBy is where the stand-in OpenCode of an assistant keeps its
// conversations between runs, in a test on mainApp.
func keptBy(agent string) string {
	return filepath.Join(os.Getenv("MOCKLOR_HOME"), agent+".conversations.json")
}

// keptMessages counts the messages of a conversation the stand-in kept.
func keptMessages(agent, session string) int {
	data, _ := os.ReadFile(keptBy(agent))
	var kept map[string]struct {
		Messages []json.RawMessage `json:"messages"`
	}
	if json.Unmarshal(data, &kept) != nil {
		return 0
	}
	return len(kept[session].Messages)
}

// endedTurn has an assistant reply in a conversation of its own, made as an
// errand's is, and waits until the stand-in has kept the turn: the
// conversation an errand left behind. It returns the conversation and the
// reply.
func endedTurn(t *testing.T, a *App, agent, words string) (session, reply string) {
	t.Helper()
	h := connected(t, a, agent)
	made, _, err := h.CreateSessionWith(errandRules())
	if err != nil {
		t.Fatal(err)
	}
	if err := h.SendFor(byMain, true, made.ID, words, "", ""); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(60 * time.Second)
	for {
		stand := h.Standing(made.ID)
		if !stand.Busy && stand.Ended && keptMessages(agent, made.ID) >= 2 {
			return made.ID, stand.Reply
		}
		if time.Now().After(deadline) {
			t.Fatalf("the turn did not end: %+v", stand)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// An errand whose assistant is stopped in the middle of its turn (the member
// stops it in the Assistants view, or its sandbox or the computer starts
// again) is cut off: OpenCode keeps the reply as it was, with no time of
// completion and no error. Once the assistant runs again the errand fails
// with that said, and what was written by then goes with it; it is not told
// to the main assistant as done.
func TestAnErrandCutOffWhenItsAssistantStoppedIsNotDone(t *testing.T) {
	a, _, _ := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "lead")
	session, reply := endedTurn(t, a, "hand", "Look at how the invoices are numbered.")
	if err := a.StopAgent("hand"); err != nil {
		t.Fatal(err)
	}
	if err := fakeopencode.CutOff(keptBy("hand"), session, 20); err != nil {
		t.Fatal(err)
	}
	st := a.data()
	now := time.Now()
	if err := st.PutErrand(store.Errand{ID: "cut001", From: "lead", Agent: "hand", Title: "Invoice numbers", Session: session,
		State: store.ErrandWorking, Started: now, Sent: now, Turns: 1}); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "hand")
	e := waitErrand(t, a, "cut001", func(e store.Errand) bool { return e.Told })
	if e.State != store.ErrandFailed || e.Error != "the assistant stopped before the reply was done" || e.Reply != reply[:20] {
		t.Fatalf("an errand cut off with its assistant ended as %+v", e)
	}
	ours := said(t, a, "lead", a.MainAssistant().Session)
	if !strings.Contains(ours, "Errand cut001 “Invoice numbers” failed with hand: the assistant stopped before the reply was done") {
		t.Errorf("the main assistant was told:\n%s", ours)
	}
}

// The same conversation, left with the reply whole, is done: what decides is
// whether the reply came to its end, not that the assistant was stopped and
// started again.
func TestAnErrandThatEndedBeforeItsAssistantStoppedIsDone(t *testing.T) {
	a, _, _ := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "lead")
	session, reply := endedTurn(t, a, "hand", "Look at how the invoices are numbered.")
	if err := a.StopAgent("hand"); err != nil {
		t.Fatal(err)
	}
	st := a.data()
	now := time.Now()
	if err := st.PutErrand(store.Errand{ID: "end001", From: "lead", Agent: "hand", Title: "Invoice numbers", Session: session,
		State: store.ErrandWorking, Started: now, Sent: now, Turns: 1}); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "hand")
	e := waitErrand(t, a, "end001", func(e store.Errand) bool { return e.Told })
	if e.State != store.ErrandDone || e.Error != "" || e.Reply != cutText(strings.TrimSpace(reply), maxErrandReply) {
		t.Fatalf("an errand whose reply had ended ended as %+v", e)
	}
}
