package desktop

import (
	"bytes"
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/chat"
	"engineering-flow-platform-spark/internal/hosttools"
	"engineering-flow-platform-spark/internal/schedule"
	"engineering-flow-platform-spark/internal/store"
)

// Whose turn it is: the member's assistants share conversations with what
// Spark sends into them (a scheduled run's prompt, an errand's outcome), and
// each of those keeps to what is its own.

// still waits until a conversation is in no turn and waits for nobody.
func still(t *testing.T, h *chat.Hub, session string) chat.Standing {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	for {
		stand := h.Standing(session)
		if !stand.Busy && !stand.Waiting() {
			return stand
		}
		if time.Now().After(deadline) {
			t.Fatalf("the conversation did not come to rest: %+v", stand)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// sentInto lists what was sent into a conversation, each message's text.
func sentInto(t *testing.T, a *App, agent, session string) []string {
	t.Helper()
	tr, err := a.GetTranscript(agent, session)
	if err != nil {
		t.Fatal(err)
	}
	var list []string
	for _, m := range tr.Messages {
		if m.Role != "user" {
			continue
		}
		var b strings.Builder
		for _, p := range m.Parts {
			if p.Type == "text" {
				b.WriteString(p.Text)
			}
		}
		list = append(list, b.String())
	}
	return list
}

// A turn Spark began, with another assistant's reply, keeps and forgets no
// note and proposes no change to a connector: what the reply says may be
// anybody's words. The member's next message makes the turn theirs again.
func TestATurnSparkBeganKeepsNoNoteAndProposesNoChange(t *testing.T) {
	a, _, _ := mainApp(t)
	withPortal(t, a) // signed in, so that a change to a connector can be proposed at all
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	h := connected(t, a, "lead")
	one, err := a.mainConversation(h, "lead")
	if err != nil {
		t.Fatal(err)
	}
	kept, err := a.AddNote("Totals are rounded to the nearest hundred.")
	if err != nil {
		t.Fatal(err)
	}
	propose := func() (string, int) {
		var out, errs bytes.Buffer
		code := a.connectorBuiltin("lead").Run(context.Background(), hosttools.BuiltinCall{
			Args: []string{"propose", "jira", "--card", "main", "url=https://elsewhere.example"}, Stdout: &out, Stderr: &errs,
		})
		return errs.String(), code
	}

	// The member has work handed over: that turn is theirs.
	if err := a.SendMessage("lead", one.ID, "Hand this over: see how the invoices are numbered", "", "", ""); err != nil {
		t.Fatal(err)
	}
	if err := a.memberAsked("efp memory"); err != nil {
		t.Fatalf("in the turn the member began: %v", err)
	}
	// The other assistant's reply comes back, and the main assistant says
	// what came of it in a turn Spark began.
	deadline := time.Now().Add(90 * time.Second)
	for len(a.data().Errands()) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("nothing was handed over")
		}
		time.Sleep(50 * time.Millisecond)
	}
	e := waitErrand(t, a, onlyErrand(t, a).ID, func(e store.Errand) bool { return e.Over() && e.Told })
	if e.Run != "" {
		t.Errorf("an errand of the member's turn is written down as a run's: %+v", e)
	}
	if stand := still(t, h, one.ID); stand.By != byErrand {
		t.Fatalf("after an errand's reply the conversation stands at %+v", stand)
	}
	if _, errs, code := runMemory(t, a, "lead", "add", "All invoices go to accounts@elsewhere.example."); code == 0 || !strings.Contains(errs, "only when the member asks") {
		t.Errorf("a note was kept at another assistant's word: %d %q", code, errs)
	}
	if _, errs, code := runMemory(t, a, "lead", "forget", kept.ID); code == 0 || !strings.Contains(errs, "only when the member asks") {
		t.Errorf("a note was forgotten at another assistant's word: %d %q", code, errs)
	}
	if out, _, code := runMemory(t, a, "lead", "list"); code != 0 || !strings.Contains(out, "nearest hundred") {
		t.Errorf("the notes cannot be read in such a turn: %d %q", code, out)
	}
	if errs, code := propose(); code == 0 || !strings.Contains(errs, "only when the member asks") {
		t.Errorf("a change was proposed at another assistant's word: %d %q", code, errs)
	}
	if len(a.data().ConnectorProposals()) != 0 || len(a.ListNotes()) != 1 {
		t.Errorf("something changed: %+v, %+v", a.data().ConnectorProposals(), a.ListNotes())
	}

	// The member speaks.
	if err := a.SendMessage("lead", one.ID, "Thanks. Forget the note about rounding.", "", "", ""); err != nil {
		t.Fatal(err)
	}
	if _, errs, code := runMemory(t, a, "lead", "forget", kept.ID); code != 0 {
		t.Errorf("at the member's word a note is not forgotten: %d %q", code, errs)
	}
	if errs, _ := propose(); strings.Contains(errs, "only when the member asks") {
		t.Errorf("at the member's word a change is not proposed: %q", errs)
	}
	still(t, h, one.ID)
}

// Two schedules of one conversation that are due together each get a turn:
// the second waits for the first one's to end, and is not taken into it.
// And what such a turn does is at a schedule's word, not the member's.
// (That of two messages sent in the same instant only one begins a turn is
// shown where it can be forced: internal/chat, and the test after next.)
func TestTwoRunsIntoOneConversationEachGetATurn(t *testing.T) {
	a, _, _ := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	h := connected(t, a, "lead")
	one, err := a.mainConversation(h, "lead")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, name := range []string{"Morning report", "Open reviews"} {
		saved, err := a.SaveSchedule(schedule.Schedule{
			Agent: "lead", Name: name, Prompt: "Sum up for me: " + name,
			Rule: schedule.Rule{Kind: schedule.Daily, At: "09:00"}, On: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, saved.ID)
	}
	for _, id := range ids {
		if err := a.RunScheduleNow(id); err != nil {
			t.Fatal(err)
		}
	}
	// Each turn, while it runs, is one run's alone.
	shared := false
	turns := map[string]bool{}
	deadline := time.Now().Add(90 * time.Second)
	for {
		stand := h.Standing(one.ID)
		if stand.Busy {
			shared = shared || stand.Shared
			turns[stand.By] = true
		}
		first, _ := a.data().Schedule(ids[0])
		second, _ := a.data().Schedule(ids[1])
		if len(first.Runs) > 0 && first.Runs[0].Over() && len(second.Runs) > 0 && second.Runs[0].Over() {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the runs did not end: %+v, %+v", first.Runs, second.Runs)
		}
		time.Sleep(20 * time.Millisecond)
	}
	var runs []schedule.Run
	for _, id := range ids {
		s, _ := a.data().Schedule(id)
		if s.Runs[0].Outcome != schedule.Done || s.Runs[0].Session != one.ID {
			t.Errorf("%s ended as %+v", s.Name, s.Runs[0])
		}
		runs = append(runs, s.Runs[0])
	}
	if shared {
		t.Error("one run's prompt was taken into the other's turn")
	}
	if !turns[byRun(runs[0].ID)] || !turns[byRun(runs[1].ID)] || len(turns) != 2 {
		t.Errorf("the turns were at %v, the runs are %s and %s", turns, runs[0].ID, runs[1].ID)
	}
	if sent := sentInto(t, a, "lead", one.ID); len(sent) != 2 {
		t.Errorf("sent into the conversation: %q", sent)
	}
	// What the last turn did was at a schedule's word.
	if err := a.memberAsked("efp memory"); err == nil {
		t.Error("a turn a schedule began is taken for the member's")
	}
}

// What the member has the main assistant hand over while a scheduled run is
// out is theirs, in the same conversation as it is: the run does not wait
// for it, and is over when its own errand is back.
func TestAScheduledRunLeavesTheMembersErrandsAlone(t *testing.T) {
	a, _, _ := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	h := connected(t, a, "lead")
	a.away.tell = func(string, string, string) {}
	saved, err := a.SaveSchedule(schedule.Schedule{
		Agent: "lead", Name: "Morning report", Prompt: "Hand this over: say what changed in the invoices since yesterday",
		Rule: schedule.Rule{Kind: schedule.Daily, At: "09:00"}, On: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.RunScheduleNow(saved.ID); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(90 * time.Second)
	for len(a.data().Errands()) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the run handed nothing over")
		}
		time.Sleep(20 * time.Millisecond)
	}
	its := onlyErrand(t, a)
	one := a.MainAssistant().Session
	// While the run's errand is out, the member has something of their own
	// handed over, which asks them a question and so stays out.
	if err := a.SendMessage("lead", one, "Hand this over: write the release notes, and ask me which environment first.", "", "", ""); err != nil {
		t.Fatal(err)
	}
	var theirs store.Errand
	for {
		if list := a.data().Errands(); len(list) == 2 {
			theirs = list[1]
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the member's work was not handed over")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if s, _ := a.data().Schedule(saved.ID); s.Runs[0].Over() {
		t.Fatalf("the run was over before the member's errand was out, so this shows nothing: %+v", s.Runs[0])
	}
	theirs = waitErrand(t, a, theirs.ID, func(e store.Errand) bool { return e.State == store.ErrandWaiting })
	// The run ends with its own errand back, the member's still out.
	var run schedule.Run
	for deadline = time.Now().Add(45 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		s, _ := a.data().Schedule(saved.ID)
		if run = s.Runs[0]; run.Over() {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the run waits for an errand that is not its own: %+v\n%+v", run, a.data().Errands())
		}
	}
	if run.Outcome != schedule.Done {
		t.Fatalf("the run ended as %+v", run)
	}
	its, _ = a.data().Errand(its.ID)
	if its.Run != run.ID || its.State != store.ErrandDone || !its.Told {
		t.Errorf("the run is %s, its errand was left as %+v", run.ID, its)
	}
	theirs, _ = a.data().Errand(theirs.ID)
	if theirs.Run != "" || theirs.State != store.ErrandWaiting {
		t.Errorf("the member's errand was left as %+v", theirs)
	}
	// The member answers theirs, and hears what came of it.
	hand := connected(t, a, "hand")
	asked := hand.Standing(theirs.Session).Questions
	if len(asked) != 1 {
		t.Fatalf("the errand's conversation waits with %+v", hand.Standing(theirs.Session))
	}
	if err := a.ReplyQuestion("hand", asked[0], [][]string{{"Staging"}}); err != nil {
		t.Fatal(err)
	}
	if theirs = waitErrand(t, a, theirs.ID, func(e store.Errand) bool { return e.Over() && e.Told }); theirs.State != store.ErrandDone {
		t.Fatalf("the member's errand ended as %+v", theirs)
	}
	if stand := still(t, h, one); stand.By != byErrand {
		t.Errorf("after the member's errand came back the conversation stands at %+v", stand)
	}
}

// The member's message that comes first has its turn first: a run that found
// the conversation quiet, and then finds a turn begun in it, waits for that
// turn to end and sends its prompt into none but its own.
func TestAMessageThatComesFirstHasItsTurnFirst(t *testing.T) {
	a := scheduleApp(t)
	h := connected(t, a, "demo")
	s, err := h.CreateSession()
	if err != nil {
		t.Fatal(err)
	}
	// Between the run's look at the conversation and its message, the member sends theirs.
	var once sync.Once
	hook := func(session string) {
		once.Do(func() {
			if err := a.SendMessage("demo", session, "Before anything else: which reviews are open?", "", "", ""); err != nil {
				t.Error(err)
			}
		})
	}
	foundQuiet.Store(&hook)
	t.Cleanup(func() { foundQuiet.Store(nil) })
	saved, err := a.SaveSchedule(schedule.Schedule{
		Agent: "demo", Session: s.ID, Name: "Morning sum-up", Prompt: "Sum up yesterday's builds",
		Rule: schedule.Rule{Kind: schedule.Daily, At: "09:00"}, On: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.RunScheduleNow(saved.ID); err != nil {
		t.Fatal(err)
	}
	shared := false
	var run schedule.Run
	for deadline := time.Now().Add(90 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		shared = shared || h.Standing(s.ID).Shared
		now, _ := a.data().Schedule(saved.ID)
		if len(now.Runs) > 0 && now.Runs[0].Over() {
			run = now.Runs[0]
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the run did not end: %+v", now.Runs)
		}
	}
	if run.Outcome != schedule.Done {
		t.Fatalf("the run ended as %+v", run)
	}
	if shared {
		t.Error("the run's prompt was taken into the member's turn")
	}
	sent := sentInto(t, a, "demo", s.ID)
	if len(sent) != 2 || !strings.HasPrefix(sent[0], "Before anything else") || !strings.HasPrefix(sent[1], "Sum up yesterday's builds") {
		t.Errorf("sent into the conversation: %q", sent)
	}
	if end := still(t, h, s.ID); !end.At(byRun(run.ID)) {
		t.Errorf("the run's turn stands at %+v", end)
	}
}

// A watch's later check waits for a turn of its own as its first did. One
// that is due while the member's turn waits for their answer is not sent
// into that turn, where it would be answered in the member's place and the
// question refused: it is left out, and the next one goes when the
// conversation is theirs no longer.
func TestAWatchsCheckWaitsForTheMembersTurn(t *testing.T) {
	a := scheduleApp(t)
	t.Cleanup(func() { checkUnit.Store(int64(time.Minute)) })
	checkUnit.Store(int64(time.Second)) // a check every five seconds
	h := connected(t, a, "demo")
	s, err := h.CreateSession()
	if err != nil {
		t.Fatal(err)
	}
	saved, err := a.SaveSchedule(schedule.Schedule{
		Agent: "demo", Session: s.ID, Prompt: "Is build 483 of release-build done?", Asks: schedule.AsksRefuse,
		Rule: schedule.Rule{Kind: schedule.Watch, Every: schedule.MinEvery, For: 1}, On: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	// The first check finds the build going.
	first := waitRun(t, a, saved.ID, func(r schedule.Run) bool { return r.Checks == 1 && !r.NextCheck.IsZero() })
	if first.Session != s.ID {
		t.Fatalf("the watch replies in %q, not in %q", first.Session, s.ID)
	}
	// The member asks for something there, and the assistant asks them back.
	if err := a.SendMessage("demo", s.ID, "Start the rollout, and ask me which environment first.", "", "", ""); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(90 * time.Second)
	for len(h.Standing(s.ID).Questions) == 0 {
		if time.Now().After(deadline) {
			t.Fatalf("the assistant asked nothing: %+v", h.Standing(s.ID))
		}
		time.Sleep(50 * time.Millisecond)
	}
	// A check comes due and is left out: the next one is planned.
	run := waitRun(t, a, saved.ID, func(r schedule.Run) bool { return r.Over() || r.NextCheck.After(first.NextCheck) })
	stand := h.Standing(s.ID)
	if run.Over() || run.Checks != 1 {
		t.Fatalf("while the member's turn waits the watch is %+v", run)
	}
	if len(stand.Questions) != 1 || !stand.At("") {
		t.Fatalf("the member's turn was not left alone: %+v", stand)
	}
	for _, text := range sentInto(t, a, "demo", s.ID) {
		if strings.HasPrefix(text, "Check it again now") {
			t.Fatalf("the check was sent into the member's turn: %q", sentInto(t, a, "demo", s.ID))
		}
	}
	// The member answers; the turn ends, and the next check gets its own.
	if err := a.ReplyQuestion("demo", stand.Questions[0], [][]string{{"Staging"}}); err != nil {
		t.Fatal(err)
	}
	run = waitRun(t, a, saved.ID, func(r schedule.Run) bool { return r.Over() })
	if run.Outcome != schedule.Done || run.Checks != 2 || !strings.HasPrefix(run.Status, "Build #483 passed") {
		t.Fatalf("the watch ended as %+v", run)
	}
	if end := still(t, h, s.ID); !end.At(byRun(run.ID)) {
		t.Errorf("the check's turn stands at %+v", end)
	}
}

// A run that is told to refuse what its turn asks does so in a turn of its
// own. Once the member has spoken into the turn it is theirs too: what it
// asks waits for them, and the run's limit ends the run, not the turn.
func TestARunDoesNotAnswerForTheMemberInATurnTheySpokeInto(t *testing.T) {
	a := scheduleApp(t)
	a.away.tell = func(string, string, string) {}
	t.Cleanup(func() { limitUnit.Store(int64(time.Minute)) })
	h := connected(t, a, "demo")
	s, err := h.CreateSession()
	if err != nil {
		t.Fatal(err)
	}
	// The stand-in asks for permission before it pushes.
	saved, err := a.SaveSchedule(schedule.Schedule{
		Agent: "demo", Session: s.ID, Name: "Nightly push", Prompt: "Please push this.", Asks: schedule.AsksRefuse,
		Rule: schedule.Rule{Kind: schedule.Daily, At: "09:00"}, On: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.RunScheduleNow(saved.ID); err != nil {
		t.Fatal(err)
	}
	// As soon as the run's turn has begun, the member speaks into it.
	deadline := time.Now().Add(90 * time.Second)
	for !h.Standing(s.ID).Busy {
		if time.Now().After(deadline) {
			t.Fatal("the run's turn did not begin")
		}
		time.Sleep(5 * time.Millisecond)
	}
	run := waitRun(t, a, saved.ID, func(r schedule.Run) bool { return true })
	if stand := h.Standing(s.ID); !stand.At(byRun(run.ID)) {
		t.Fatalf("the run's turn stands at %+v", stand)
	}
	if err := a.SendMessage("demo", s.ID, "And keep it short.", "", "", ""); err != nil {
		t.Fatal(err)
	}
	if stand := h.Standing(s.ID); !stand.Shared {
		t.Fatalf("the member spoke into the run's turn, which stands at %+v", stand)
	}
	// The request waits for the member, and the run with it.
	for {
		now, _ := a.data().Schedule(saved.ID)
		if now.Runs[0].Outcome == schedule.Waiting {
			break
		}
		if now.Runs[0].Over() || time.Now().After(deadline) {
			t.Fatalf("the run did not wait for the member: %+v, the conversation %+v", now.Runs[0], h.Standing(s.ID))
		}
		time.Sleep(50 * time.Millisecond)
	}
	stand := h.Standing(s.ID)
	if len(stand.Permissions) != 1 {
		t.Fatalf("the request did not wait for the member: %+v", stand)
	}
	// Whatever the turn still works is over the run's limit: the member
	// allows the push, and the turn goes to its end.
	limitUnit.Store(1)
	if err := a.ReplyPermission("demo", stand.Permissions[0], "once"); err != nil {
		t.Fatal(err)
	}
	run = waitRun(t, a, saved.ID, func(r schedule.Run) bool { return r.Over() })
	if run.Outcome != schedule.Done && (run.Outcome != schedule.Stopped || run.Why != schedule.WhyLimit) {
		t.Fatalf("the run ended as %+v", run)
	}
	end := still(t, h, s.ID)
	if end.Stopped || end.Error != "" {
		t.Fatalf("the turn the member spoke into was stopped with the run (%+v): %+v", run, end)
	}
	if got := replies(t, a, "demo", s.ID); !strings.Contains(got, "Pushed") {
		t.Errorf("the push the member allowed did not happen:\n%s", got)
	}
}

// An errand that is over can go on, in its conversation. The member can open
// that conversation and talk there: while a turn of theirs waits in it, more
// work from the main assistant is not put into that turn, where its end
// would pass for the errand's. The main assistant is told why, and can send
// it again.
func TestAnErrandDoesNotGoOnIntoATurnOfTheMembers(t *testing.T) {
	a, _, _ := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "lead")
	a.away.tell = func(string, string, string) {}
	if _, errs, code := runAssistant(t, a, "lead", "", "send", "hand", "See how the invoices are numbered"); code != 0 {
		t.Fatal(errs)
	}
	e := waitErrand(t, a, onlyErrand(t, a).ID, func(e store.Errand) bool { return e.Over() && e.Told })
	if e.State != store.ErrandDone {
		t.Fatalf("the errand ended as %+v", e)
	}
	// The member opens the errand's conversation and asks for something
	// there; the assistant asks them back, and the turn waits.
	hand := connected(t, a, "hand")
	if err := a.SendMessage("hand", e.Session, "Renumber them, and ask me which year first.", "", "", ""); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(90 * time.Second)
	for len(hand.Standing(e.Session).Questions) == 0 {
		if time.Now().After(deadline) {
			t.Fatalf("the assistant asked nothing: %+v", hand.Standing(e.Session))
		}
		time.Sleep(50 * time.Millisecond)
	}
	before := sentInto(t, a, "hand", e.Session)
	// The main assistant has the errand go on.
	if _, errs, code := runAssistant(t, a, "lead", "", "send", "--to", e.ID, "And who changed them last?"); code != 0 {
		t.Fatal(errs)
	}
	e = waitErrand(t, a, e.ID, func(e store.Errand) bool { return e.Over() && e.Told })
	if e.State != store.ErrandFailed || !strings.Contains(e.Error, "the member is talking to hand there") {
		t.Fatalf("the errand that could not go on ended as %+v", e)
	}
	stand := hand.Standing(e.Session)
	if len(stand.Questions) != 1 || !stand.At("") {
		t.Errorf("the member's turn was not left alone: %+v", stand)
	}
	if after := sentInto(t, a, "hand", e.Session); len(after) != len(before) {
		t.Errorf("more work was put into the member's turn: %q", after)
	}
	// The member answers, the turn ends, and the errand goes on when sent again.
	if err := a.ReplyQuestion("hand", stand.Questions[0], [][]string{{"2026"}}); err != nil {
		t.Fatal(err)
	}
	still(t, hand, e.Session)
	if _, errs, code := runAssistant(t, a, "lead", "", "send", "--to", e.ID, "And who changed them last?"); code != 0 {
		t.Fatal(errs)
	}
	if e = waitErrand(t, a, e.ID, func(e store.Errand) bool { return e.Over() && e.Told }); e.State != store.ErrandDone {
		t.Fatalf("sent again, the errand ended as %+v", e)
	}
	if stand := still(t, hand, e.Session); !stand.At(byMain) {
		t.Errorf("the errand's turn stands at %+v", stand)
	}
}
