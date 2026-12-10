package desktop

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/chat"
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

// An errand whose assistant stopped between two of the model's requests in
// its turn is cut off as well: the request before came to its end in a tool
// call, and the turn would have gone on. One whose tool call the member
// refused is not: the turn ended there, and the errand is done.
func TestAnErrandCutOffBetweenTwoRequestsIsNotDone(t *testing.T) {
	a, _, _ := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "lead")
	cut, _ := endedTurn(t, a, "hand", "Look at how the invoices are numbered.")
	refused, reply := endedTurn(t, a, "hand", "And at how the receipts are numbered.")
	if err := a.StopAgent("hand"); err != nil {
		t.Fatal(err)
	}
	if err := fakeopencode.CutAfterStep(keptBy("hand"), cut, false); err != nil {
		t.Fatal(err)
	}
	if err := fakeopencode.CutAfterStep(keptBy("hand"), refused, true); err != nil {
		t.Fatal(err)
	}
	st := a.data()
	now := time.Now()
	for _, e := range []store.Errand{
		{ID: "step01", From: "lead", Agent: "hand", Title: "Invoice numbers", Session: cut, State: store.ErrandWorking, Started: now, Sent: now, Turns: 1},
		{ID: "step02", From: "lead", Agent: "hand", Title: "Receipt numbers", Session: refused, State: store.ErrandWorking, Started: now, Sent: now, Turns: 1},
	} {
		if err := st.PutErrand(e); err != nil {
			t.Fatal(err)
		}
	}
	connected(t, a, "hand")
	if e := waitErrand(t, a, "step01", func(e store.Errand) bool { return e.Told }); e.State != store.ErrandFailed ||
		e.Error != "the assistant stopped before the reply was done" {
		t.Errorf("an errand cut off between two requests ended as %+v", e)
	}
	if e := waitErrand(t, a, "step02", func(e store.Errand) bool { return e.Told }); e.State != store.ErrandDone ||
		e.Reply != cutText(strings.TrimSpace(reply), maxErrandReply) {
		t.Errorf("an errand whose tool call the member refused ended as %+v", e)
	}
}

// ended stands for Spark ending and starting again, as shutdown leaves it:
// no assistant is connected and the run is another.
func ended(a *App) {
	a.runGen.Add(1)
	a.mu.Lock()
	hubs := a.hubs
	a.hubs = map[string]*chat.Hub{}
	a.mu.Unlock()
	for _, h := range hubs {
		h.Disconnect()
	}
}

// An errand under way when Spark ended is followed in the next run: its
// assistant is started for it once, as it is when work is handed to it, and
// what came of the turn is sent to the main assistant. Before, it stayed
// "works on it" until something else started that assistant, and took one of
// the places of the errands that run at once.
func TestAnErrandLeftUnderWayIsFollowedInTheNextRun(t *testing.T) {
	a, _, _ := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	done, reply := endedTurn(t, a, "hand", "Look at how the invoices are numbered.")
	cut, _ := endedTurn(t, a, "hand", "And at how the receipts are numbered.")
	ended(a)
	if err := fakeopencode.CutOff(keptBy("hand"), cut, 10); err != nil {
		t.Fatal(err)
	}
	st := a.data()
	now := time.Now()
	for _, e := range []store.Errand{
		// The turn ended while Spark was closed.
		{ID: "left01", From: "lead", Agent: "hand", Title: "Invoice numbers", Session: done, State: store.ErrandWorking, Started: now, Sent: now, Turns: 1},
		// The sandbox ended with it, in the middle of the turn.
		{ID: "left02", From: "lead", Agent: "hand", Title: "Receipt numbers", Session: cut, State: store.ErrandWorking, Started: now, Sent: now, Turns: 1},
	} {
		if err := st.PutErrand(e); err != nil {
			t.Fatal(err)
		}
	}
	connected(t, a, "lead")
	e := waitErrand(t, a, "left01", func(e store.Errand) bool { return e.Told })
	if e.State != store.ErrandDone || e.Reply != cutText(strings.TrimSpace(reply), maxErrandReply) {
		t.Fatalf("an errand whose turn ended while Spark was closed ended as %+v", e)
	}
	e = waitErrand(t, a, "left02", func(e store.Errand) bool { return e.Told })
	if e.State != store.ErrandFailed || e.Error != "the assistant stopped before the reply was done" {
		t.Fatalf("an errand cut off while Spark was closed ended as %+v", e)
	}
	ours := said(t, a, "lead", a.MainAssistant().Session)
	for _, want := range []string{"Errand left01 “Invoice numbers” is done: hand has replied.", "Errand left02 “Receipt numbers” failed with hand"} {
		if !strings.Contains(ours, want) {
			t.Errorf("the main assistant was not told %q in:\n%s", want, ours)
		}
	}

	// An assistant the member stops in this run is not started again for an
	// errand: once is once a run.
	again, _ := endedTurn(t, a, "hand", "Look once more.")
	if err := a.StopAgent("hand"); err != nil {
		t.Fatal(err)
	}
	if err := st.PutErrand(store.Errand{ID: "left03", From: "lead", Agent: "hand", Title: "Once more", Session: again,
		State: store.ErrandWorking, Started: now, Sent: now, Turns: 1}); err != nil {
		t.Fatal(err)
	}
	a.errandMu.Lock()
	a.followed("left03") // as one handed over in this run is
	a.errandMu.Unlock()
	time.Sleep(3 * followEvery)
	a.mu.Lock()
	state := a.hubs["hand"].Status().State
	a.mu.Unlock()
	if e, _ := st.Errand("left03"); e.State != store.ErrandWorking || state != chat.StateStopped {
		t.Fatalf("an errand of an assistant the member stopped in this run: %+v, the assistant %s", e, state)
	}
}

// An errand left under way by an assistant that is no longer the main one
// has nobody to hear of it: its assistant is not started for it, as before.
// Nor is anything started for a member with no main assistant.
func TestAnErrandLeftByAFormerMainAssistantStartsNothing(t *testing.T) {
	a, _, _ := mainApp(t)
	if err := a.data().PutAgent(store.Agent{Name: "other", Workspace: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := a.data().PutErrand(store.Errand{ID: "past01", From: "lead", Agent: "hand", Title: "Invoice numbers", Session: "ses_x",
		State: store.ErrandWorking, Started: now, Sent: now, Turns: 1, Told: true}); err != nil {
		t.Fatal(err)
	}
	for _, main := range []string{"", "other"} {
		if main != "" {
			if _, err := a.SetMainAssistant(main, ""); err != nil {
				t.Fatal(err)
			}
		}
		time.Sleep(3 * followEvery)
		a.mu.Lock()
		h := a.hubs["hand"]
		a.mu.Unlock()
		if e, _ := a.data().Errand("past01"); e.State != store.ErrandWorking || h != nil {
			t.Fatalf("with %q the main assistant, an errand of a former one: %+v, its assistant started %v", main, e, h != nil)
		}
	}
}

// An errand left under way whose assistant does not start again fails with
// the reason, and the main assistant is told.
func TestAnErrandLeftUnderWayWhoseAssistantDoesNotStartFails(t *testing.T) {
	a, lead, _ := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	// Its sandbox is gone: lor does not know it.
	state, _ := json.Marshal(map[string]any{"sandboxes": map[string]any{
		"lead": map[string]any{"workspace": lead, "state": "running"},
	}})
	if err := os.WriteFile(filepath.Join(os.Getenv("MOCKLOR_HOME"), "state.json"), state, 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := a.data().PutErrand(store.Errand{ID: "gone01", From: "lead", Agent: "hand", Title: "Invoice numbers", Session: "ses_x",
		State: store.ErrandWorking, Started: now, Sent: now, Turns: 1}); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "lead")
	e := waitErrand(t, a, "gone01", func(e store.Errand) bool { return e.Told })
	if e.State != store.ErrandFailed || !strings.HasPrefix(e.Error, "Spark was closed while hand worked on it, and hand did not start again: ") {
		t.Fatalf("an errand whose assistant did not start again ended as %+v", e)
	}
	if ours := said(t, a, "lead", a.MainAssistant().Session); !strings.Contains(ours, "Errand gone01 “Invoice numbers” failed with hand: Spark was closed while hand worked on it") {
		t.Errorf("the main assistant was told:\n%s", ours)
	}
}
