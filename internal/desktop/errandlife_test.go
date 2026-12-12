package desktop

import (
	"context"
	"encoding/json"
	"errors"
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
	stoppedByRestart(t, a, "hand")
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
	stoppedByRestart(t, a, "hand")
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
// call, and the turn would have gone on. So is one whose tool failed by
// itself (a file not found): the model would have been told and gone on. One
// whose tool call the member refused is not: the turn ended there, and the
// errand is done.
func TestAnErrandCutOffBetweenTwoRequestsIsNotDone(t *testing.T) {
	a, _, _ := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "lead")
	cut, _ := endedTurn(t, a, "hand", "Look at how the invoices are numbered.")
	refused, reply := endedTurn(t, a, "hand", "And at how the receipts are numbered.")
	failed, _ := endedTurn(t, a, "hand", "And at how the credit notes are numbered.")
	stoppedByRestart(t, a, "hand")
	if err := fakeopencode.CutAfterStep(keptBy("hand"), cut, ""); err != nil {
		t.Fatal(err)
	}
	if err := fakeopencode.CutAfterStep(keptBy("hand"), refused, fakeopencode.RefusedError); err != nil {
		t.Fatal(err)
	}
	if err := fakeopencode.CutAfterStep(keptBy("hand"), failed, "File not found: /workspace/credit-notes.csv"); err != nil {
		t.Fatal(err)
	}
	st := a.data()
	now := time.Now()
	for _, e := range []store.Errand{
		{ID: "step01", From: "lead", Agent: "hand", Title: "Invoice numbers", Session: cut, State: store.ErrandWorking, Started: now, Sent: now, Turns: 1},
		{ID: "step02", From: "lead", Agent: "hand", Title: "Receipt numbers", Session: refused, State: store.ErrandWorking, Started: now, Sent: now, Turns: 1},
		{ID: "step03", From: "lead", Agent: "hand", Title: "Credit note numbers", Session: failed, State: store.ErrandWorking, Started: now, Sent: now, Turns: 1},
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
	if e := waitErrand(t, a, "step03", func(e store.Errand) bool { return e.Told }); e.State != store.ErrandFailed ||
		e.Error != "the assistant stopped before the reply was done" {
		t.Errorf("an errand cut off after a tool that failed by itself ended as %+v", e)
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
	if e.State != store.ErrandFailed || !strings.HasPrefix(e.Error, "the assistant did not start again: ") {
		t.Fatalf("an errand whose assistant did not start again ended as %+v", e)
	}
	if ours := said(t, a, "lead", a.MainAssistant().Session); !strings.Contains(ours, "Errand gone01 “Invoice numbers” failed with hand: the assistant did not start again: ") {
		t.Errorf("the main assistant was told:\n%s", ours)
	}
}

// An errand whose conversation the sandbox does not give (each read of its
// messages fails) is not read again every followEvery for as long as Spark
// runs: the reads wait longer each time, and after errandReadTries the errand
// fails with that said, and the main assistant is told. Before, the whole
// conversation was asked for every two seconds, and the errand stayed under
// way.
func TestAnErrandWhoseConversationCannotBeReadFails(t *testing.T) {
	before := errandReadWait.Load()
	errandReadWait.Store(int64(10 * time.Millisecond))
	t.Cleanup(func() { errandReadWait.Store(before) })
	a, _, _ := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "lead")
	session, _ := endedTurn(t, a, "hand", "Look at how the invoices are numbered.")
	stoppedByRestart(t, a, "hand")
	t.Setenv("MOCKLOR_CURL_FAILS", "/session/"+session+"/message")
	st := a.data()
	now := time.Now()
	if err := st.PutErrand(store.Errand{ID: "read01", From: "lead", Agent: "hand", Title: "Invoice numbers", Session: session,
		State: store.ErrandWorking, Started: now, Sent: now, Turns: 1}); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "hand")
	e := waitErrand(t, a, "read01", func(e store.Errand) bool { return e.Told })
	if e.State != store.ErrandFailed || e.Error != "its conversation could not be read from the sandbox" {
		t.Fatalf("an errand whose conversation could not be read ended as %+v", e)
	}
	ours := said(t, a, "lead", a.MainAssistant().Session)
	if !strings.Contains(ours, "Errand read01 “Invoice numbers” failed with hand: its conversation could not be read from the sandbox") {
		t.Errorf("the main assistant was told:\n%s", ours)
	}
}

// The reads of an errand's conversation that fail wait twice as long each
// time, up to errandReadWaitMax, and the errand fails at errandReadTries in a
// row. A read that works, one made in another run of Spark, and one not made
// for the assistant was not connected start the count again or leave it.
func TestTheReadsOfAnErrandThatFailWaitLongerEachTime(t *testing.T) {
	a := &App{}
	broke := errors.New("curl: (28) Operation timed out")
	wait := func() time.Duration { return time.Until(a.errandMiss["e1"].next).Round(time.Second) }
	first := time.Duration(errandReadWait.Load())
	for i := 1; i < errandReadTries; i++ {
		if a.missed("e1", 1, broke) {
			t.Fatalf("the errand failed after %d reads", i)
		}
		want := min(first<<(i-1), errandReadWaitMax)
		if got := wait(); got != want.Round(time.Second) {
			t.Errorf("after %d failed reads the next waits %v, not %v", i, got, want)
		}
		if a.missed("e1", 1, chat.ErrNotConnected) || a.errandMiss["e1"].count != i {
			t.Errorf("a read not made for the assistant was not connected counted: %+v", a.errandMiss["e1"])
		}
	}
	if wait() != errandReadWaitMax {
		t.Errorf("the longest wait is %v", wait())
	}
	if !a.missed("e1", 1, broke) {
		t.Fatalf("the errand did not fail after %d reads", errandReadTries)
	}
	if _, ok := a.errandMiss["e1"]; ok {
		t.Error("the count stayed after the errand failed")
	}
	a.missed("e1", 1, broke)
	a.missed("e1", 1, broke)
	if a.missed("e1", 1, nil) || len(a.errandMiss) != 0 {
		t.Errorf("a read that worked left %+v", a.errandMiss)
	}
	a.missed("e1", 1, broke)
	a.missed("e1", 2, broke)
	if m := a.errandMiss["e1"]; m.count != 1 || m.gen != 2 {
		t.Errorf("a read in another run counted on from the last: %+v", m)
	}
}

// stoppedByRestart stops an assistant's sandbox as the computer starting again
// does: Spark keeps no mark of the member's Stop (stoppedByMember), so an
// errand left under way starts it again.
func stoppedByRestart(t *testing.T, a *App, name string) {
	t.Helper()
	if err := a.StopAgent(name); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.data().UpdateAgent(name, func(x *store.Agent) { x.Stopped = false }); err != nil {
		t.Fatal(err)
	}
}

// An errand whose assistant stopped after the work went in and before its
// turn began is told to the main assistant as work that was not begun, which
// can be sent again; not as a reply that was cut off.
func TestAnErrandWhoseTurnNeverBeganIsToldAsNotBegun(t *testing.T) {
	a, _, _ := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "lead")
	session, _ := endedTurn(t, a, "hand", "Look at how the invoices are numbered.")
	stoppedByRestart(t, a, "hand")
	if err := fakeopencode.NotBegun(keptBy("hand"), session); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := a.data().PutErrand(store.Errand{ID: "new001", From: "lead", Agent: "hand", Title: "Invoice numbers", Session: session,
		State: store.ErrandWorking, Started: now, Sent: now, Turns: 1}); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "hand")
	e := waitErrand(t, a, "new001", func(e store.Errand) bool { return e.Told })
	if e.State != store.ErrandFailed || e.Error != errandNotBegun || e.Reply != "" {
		t.Fatalf("an errand whose turn never began ended as %+v", e)
	}
	if ours := said(t, a, "lead", a.MainAssistant().Session); !strings.Contains(ours,
		"Errand new001 “Invoice numbers” failed with hand: the work was not begun, because the assistant stopped before its turn began; nothing of it was done, so it can be sent again") {
		t.Errorf("the main assistant was told:\n%s", ours)
	}
}

// When Spark starts, the assistant of an errand left under way is not started
// again when the member had stopped it before Spark was closed: the sandbox
// stays stopped, the errand is stopped, and the main assistant is told why.
// One that is stopped only because the computer started again is started,
// as before.
func TestAnErrandOfAnAssistantTheMemberStoppedIsStoppedWhenSparkStarts(t *testing.T) {
	a, _, _ := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "lead")
	session, _ := endedTurn(t, a, "hand", "Look at how the invoices are numbered.")
	if err := a.StopAgent("hand"); err != nil {
		t.Fatal(err)
	}
	if err := fakeopencode.CutOff(keptBy("hand"), session, 10); err != nil {
		t.Fatal(err)
	}
	ended(a)
	now := time.Now()
	if err := a.data().PutErrand(store.Errand{ID: "stop01", From: "lead", Agent: "hand", Title: "Invoice numbers", Session: session,
		State: store.ErrandWorking, Started: now, Sent: now, Turns: 1}); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "lead")
	e := waitErrand(t, a, "stop01", func(e store.Errand) bool { return e.Told })
	if e.State != store.ErrandStopped || e.Error != errandAssistantStopped {
		t.Fatalf("an errand of an assistant the member stopped ended as %+v", e)
	}
	a.mu.Lock()
	h := a.hubs["hand"]
	a.mu.Unlock()
	if h != nil {
		t.Fatalf("the assistant the member stopped was started: %s", h.Status().State)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	list, err := a.lor().List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, sandbox := range list {
		if sandbox.Name == "hand" && sandbox.State != "stopped" {
			t.Fatalf("the sandbox the member stopped is %s", sandbox.State)
		}
	}
	ours := said(t, a, "lead", a.MainAssistant().Session)
	for _, want := range []string{"Errand stop01 “Invoice numbers” was stopped before hand had finished.", "because the member had stopped hand"} {
		if !strings.Contains(ours, want) {
			t.Errorf("the main assistant was not told %q in:\n%s", want, ours)
		}
	}

	// Stopped as the computer starting again stops it: started for its errand.
	stoppedByRestart(t, a, "hand")
	ended(a)
	if err := a.data().PutErrand(store.Errand{ID: "stop02", From: "lead", Agent: "hand", Title: "Invoice numbers", Session: session,
		State: store.ErrandWorking, Started: now, Sent: now, Turns: 1}); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "lead")
	e = waitErrand(t, a, "stop02", func(e store.Errand) bool { return e.Told })
	if e.State != store.ErrandFailed || e.Error != "the assistant stopped before the reply was done" {
		t.Fatalf("an errand of an assistant stopped by a restart ended as %+v", e)
	}
}
