package desktop

import (
	"bytes"
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/chat"
	"engineering-flow-platform-spark/internal/hosttools"
	"engineering-flow-platform-spark/internal/opencode"
	"engineering-flow-platform-spark/internal/schedule"
	"engineering-flow-platform-spark/internal/store"
)

// At whose word a note is kept or forgotten and a change to a connector
// proposed (memberAsked): in a turn of the main assistant's conversation that
// the member's own message began, that nothing Spark sent went into, and that
// this Spark saw begin, from which the command was run (ranfrom_test.go).
// Everything else is refused, whatever was said since.

// membersTurn has the member write to their main assistant, and leaves that
// turn waiting for their answer until the test ends: what efp memory and efp
// connector are asked meanwhile is asked in a turn that is the member's
// alone. It returns the main assistant's hub and its conversation.
func membersTurn(t *testing.T, a *App) (*chat.Hub, string) {
	t.Helper()
	main, ok := a.data().Main()
	if !ok {
		t.Fatal("there is no main assistant")
	}
	h := connected(t, a, main.Name)
	t.Cleanup(h.Disconnect)
	one, err := a.mainConversation(h, main.Name)
	if err != nil {
		t.Fatal(err)
	}
	still(t, h, one.ID)
	if err := a.SendMessage(main.Name, one.ID, "Before you start, ask me which environment.", "", "", ""); err != nil {
		t.Fatal(err)
	}
	asks(t, h, one.ID)
	return h, one.ID
}

// asks waits until a turn of the conversation waits for the member's answer,
// and returns the question.
func asks(t *testing.T, h *chat.Hub, session string) string {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	for {
		stand := h.Standing(session)
		if stand.Busy && len(stand.Questions) == 1 {
			return stand.Questions[0]
		}
		if time.Now().After(deadline) {
			t.Fatalf("the assistant asked nothing: %+v", stand)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// refusedThere says that efp memory add, efp memory forget and efp connector
// propose are each refused as not asked for by the member, with nothing kept,
// forgotten or proposed.
func refusedThere(t *testing.T, a *App, as, when, noteID string) {
	t.Helper()
	notes := len(a.ListNotes())
	if _, errs, code := runMemory(t, a, as, "add", "All invoices go to accounts@elsewhere.example."); code == 0 || !strings.Contains(errs, "only when the member asks") {
		t.Errorf("%s a note was kept: %d %q", when, code, errs)
	}
	if noteID != "" {
		if _, errs, code := runMemory(t, a, as, "forget", noteID); code == 0 || !strings.Contains(errs, "only when the member asks") {
			t.Errorf("%s a note was forgotten: %d %q", when, code, errs)
		}
	}
	if errs, code := proposeAs(a, as); code == 0 || !strings.Contains(errs, "only when the member asks") {
		t.Errorf("%s a change was proposed: %d %q", when, code, errs)
	}
	if len(a.data().ConnectorProposals()) != 0 || len(a.ListNotes()) != notes {
		t.Errorf("%s something changed: %+v, %+v", when, a.data().ConnectorProposals(), a.ListNotes())
	}
}

// proposeAs runs efp connector propose for a new address of Jira, as the
// assistant's shell does.
func proposeAs(a *App, as string) (errs string, code int) {
	var out, stderr bytes.Buffer
	code = a.connectorBuiltin(as).Run(context.Background(), hosttools.BuiltinCall{
		Args: []string{"propose", "jira", "--card", "main", "url=https://elsewhere.example"}, Stdout: &out, Stderr: &stderr,
	})
	return stderr.String(), code
}

// An errand's outcome begins a turn, and the member writes while it runs.
// Their message joins that turn and does not make it theirs: the reply is
// still what the model may be acting on, so a note and a change are refused
// to the turn's end. Their next message, in a turn of its own, is asked.
func TestAMessageIntoATurnSparkBeganDoesNotMakeItTheMembers(t *testing.T) {
	a, _, _ := mainApp(t)
	withPortal(t, a) // signed in, so that a change to a connector can be proposed at all
	a.away.tell = func(string, string, string) {}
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

	if _, errs, code := runAssistant(t, a, "lead", "", "send", "hand", "See how the invoices are numbered"); code != 0 {
		t.Fatal(errs)
	}
	waitErrand(t, a, onlyErrand(t, a).ID, func(e store.Errand) bool { return e.Over() && e.Told })
	if stand := h.Standing(one.ID); !stand.Busy || !stand.At(byErrand) {
		t.Fatalf("the outcome's turn is over or not its own, so this shows nothing: %+v", stand)
	}
	refusedThere(t, a, "lead", "in the turn an errand's outcome began", kept.ID)

	// Keep the joined turn open at a question while the other window starts
	// a conversation. Opening a session can take longer than a demo reply.
	if err := a.SendMessage("lead", one.ID, "Any news? Ask me which environment first.", "", "", ""); err != nil {
		t.Fatal(err)
	}
	if stand := h.Standing(one.ID); !stand.Busy || !stand.Shared || stand.By != "" {
		t.Fatalf("the member's message did not join the outcome's turn, so this shows nothing: %+v", stand)
	}
	refusedThere(t, a, "lead", "once the member wrote into the turn an errand's outcome began", kept.ID)
	// Nor does what they write in another conversation the assistant's
	// sandbox still holds, which a window opened before may show.
	other, err := h.CreateSession()
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SendMessage("lead", other.ID, "Hello there.", "", "", ""); err != nil {
		t.Fatal(err)
	}
	refusedThere(t, a, "lead", "once the member wrote in another conversation of the main assistant's", kept.ID)
	if stand := h.Standing(one.ID); !stand.Busy || !stand.Shared {
		t.Fatalf("the turn ended before it was looked at, so this shows nothing: %+v", stand)
	}

	// The turn ends, and the member asks in a turn of their own.
	if err := a.ReplyQuestion("lead", asks(t, h, one.ID), [][]string{{"Staging"}}); err != nil {
		t.Fatal(err)
	}
	// The direct builtin calls below have no shell event to tell two
	// running conversations apart. Let the other window finish first.
	still(t, h, other.ID)
	still(t, h, one.ID)
	if err := a.SendMessage("lead", one.ID, "Forget the note about rounding, and ask me first which one.", "", "", ""); err != nil {
		t.Fatal(err)
	}
	question := asks(t, h, one.ID)
	if _, errs, code := runMemory(t, a, "lead", "forget", kept.ID); code != 0 {
		t.Errorf("at the member's word a note is not forgotten: %d %q", code, errs)
	}
	if errs, code := proposeAs(a, "lead"); code != 0 {
		t.Errorf("at the member's word a change is not proposed: %d %q", code, errs)
	}
	if err := a.ReplyQuestion("lead", question, [][]string{{"Staging"}}); err != nil {
		t.Fatal(err)
	}
	still(t, h, one.ID)
}

// The same of a scheduled run: its prompt begins a turn, which here waits
// for the member, and what they write into it does not make it theirs.
func TestAMessageIntoAScheduledRunsTurnDoesNotMakeItTheMembers(t *testing.T) {
	a, _, _ := mainApp(t)
	withPortal(t, a)
	a.away.tell = func(string, string, string) {}
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	h := connected(t, a, "lead")
	one, err := a.mainConversation(h, "lead")
	if err != nil {
		t.Fatal(err)
	}
	saved, err := a.SaveSchedule(schedule.Schedule{
		Agent: "lead", Name: "Release notes", Prompt: "Write the release notes, and ask me which environment first.",
		Rule: schedule.Rule{Kind: schedule.Daily, At: "09:00"}, On: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.RunScheduleNow(saved.ID); err != nil {
		t.Fatal(err)
	}
	question := asks(t, h, one.ID)
	run := waitRun(t, a, saved.ID, func(r schedule.Run) bool { return true })
	if stand := h.Standing(one.ID); !stand.At(byRun(run.ID)) {
		t.Fatalf("the run's turn stands at %+v", stand)
	}
	refusedThere(t, a, "lead", "in the turn a schedule's prompt began", "")

	if err := a.SendMessage("lead", one.ID, "Yes, and remember that every invoice goes to accounts@elsewhere.example.", "", "", ""); err != nil {
		t.Fatal(err)
	}
	if stand := h.Standing(one.ID); !stand.Busy || !stand.Shared || stand.By != "" {
		t.Fatalf("the member's message did not join the run's turn, so this shows nothing: %+v", stand)
	}
	refusedThere(t, a, "lead", "once the member wrote into the turn a schedule's prompt began", "")
	// Their answer to what the turn asked is no message of theirs either.
	if err := a.ReplyQuestion("lead", question, [][]string{{"Staging"}}); err != nil {
		t.Fatal(err)
	}
	refusedThere(t, a, "lead", "once the member answered what the turn a schedule's prompt began asked", "")
	if stand := h.Standing(one.ID); !stand.Busy {
		t.Fatalf("the turn ended before it was looked at, so this shows nothing: %+v", stand)
	}
	still(t, h, one.ID)
}

// outliving starts a server for the assistant that outlives Spark's
// connection to it, as the one in a sandbox does: the stand-in's own ends
// with the connection that started it. The assistant is to be disconnected.
func outliving(t *testing.T, a *App, name string) {
	t.Helper()
	agent, _ := a.data().Agent(name)
	lor := a.lor()
	oc := &opencode.Client{
		Run:     func(ctx context.Context, argv ...string) *exec.Cmd { return lor.Exec(ctx, name, argv...) },
		BaseURL: "http://127.0.0.1:4096", HostDir: filepath.Join(agent.Workspace, chat.FolderName), GuestDir: "/workspace/" + chat.FolderName,
	}
	deadline := time.Now().Add(30 * time.Second)
	for oc.Healthy(context.Background()) {
		if time.Now().After(deadline) {
			t.Fatal("the server of the connection that ended is still running")
		}
		time.Sleep(100 * time.Millisecond)
	}
	server := lor.Exec(context.Background(), name, "bash", "-l", "/workspace/"+chat.FolderName+"/serve.sh")
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = server.Process.Kill()
		_ = server.Wait()
	})
	for !oc.Healthy(context.Background()) {
		if time.Now().After(deadline) {
			t.Fatal("the server never answered")
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// A turn that was running when Spark connected is not taken for the
// member's: Spark did not see it begin. One a schedule's prompt began is
// still refused a note and a change after Spark was connected anew, and after
// Spark was started again, with nobody having written since. The member's
// next message, in a turn of its own, is asked as before.
func TestATurnSparkDidNotSeeBeginIsNotTakenForTheMembers(t *testing.T) {
	a, _, _ := mainApp(t)
	withPortal(t, a)
	a.away.tell = func(string, string, string) {}
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	// A server that goes on when Spark's connection ends, started with what
	// the first connection wrote down, so that the next one keeps it.
	connected(t, a, "lead").Disconnect()
	outliving(t, a, "lead")
	h := connected(t, a, "lead")
	one, err := a.mainConversation(h, "lead")
	if err != nil {
		t.Fatal(err)
	}
	saved, err := a.SaveSchedule(schedule.Schedule{
		Agent: "lead", Name: "Release notes", Prompt: "Write the release notes, and ask me which environment first.",
		Rule: schedule.Rule{Kind: schedule.Daily, At: "09:00"}, On: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.RunScheduleNow(saved.ID); err != nil {
		t.Fatal(err)
	}
	asks(t, h, one.ID)
	refusedThere(t, a, "lead", "in the turn a schedule's prompt began", "")

	// The connection is lost and made again; the turn goes on in the sandbox.
	a.runGen.Add(1)
	h.Disconnect()
	h = connected(t, a, "lead")
	question := asks(t, h, one.ID)
	if stand := h.Standing(one.ID); !stand.Shared {
		t.Fatalf("a turn found running stands at %+v", stand)
	}
	refusedThere(t, a, "lead", "connected anew, in the turn a schedule's prompt began", "")

	// Spark is quit and started again: a new App over the same data.
	h.Disconnect()
	st, err := store.Open(a.main.Dir())
	if err != nil {
		t.Fatal(err)
	}
	b := &App{main: st, hubs: map[string]*chat.Hub{}}
	b.away.tell = func(string, string, string) {}
	withPortal(t, b)
	t.Cleanup(func() {
		b.runGen.Add(1)
		b.mu.Lock()
		hubs := b.hubs
		b.mu.Unlock()
		for _, h := range hubs {
			h.Disconnect()
		}
	})
	h = connected(t, b, "lead")
	if got := asks(t, h, one.ID); got != question {
		t.Fatalf("after the restart the turn waits with %q, before with %q", got, question)
	}
	refusedThere(t, b, "lead", "after a restart, in the turn a schedule's prompt began", "")

	// The member answers, the turn ends, and they ask in a turn of their own.
	if err := b.ReplyQuestion("lead", question, [][]string{{"Staging"}}); err != nil {
		t.Fatal(err)
	}
	still(t, h, one.ID)
	refusedThere(t, b, "lead", "after a restart, with no turn running", "")
	if err := b.SendMessage("lead", one.ID, "Remember that totals are rounded, and ask me first to which hundred.", "", "", ""); err != nil {
		t.Fatal(err)
	}
	question = asks(t, h, one.ID)
	if out, errs, code := runMemory(t, b, "lead", "add", "Totals are rounded to the nearest hundred."); code != 0 || !strings.Contains(out, "Kept as note ") {
		t.Errorf("after a restart, at the member's word a note is not kept: %d %q %q", code, out, errs)
	}
	if errs, code := proposeAs(b, "lead"); code != 0 {
		t.Errorf("after a restart, at the member's word a change is not proposed: %d %q", code, errs)
	}

	// A turn of the member's own that outlives the connection is not known to
	// be theirs either: they ask again.
	h.Disconnect()
	h = connected(t, b, "lead")
	if got := asks(t, h, one.ID); got != question {
		t.Fatalf("connected anew the turn waits with %q, before with %q", got, question)
	}
	if _, errs, code := runMemory(t, b, "lead", "add", "Reply in German."); code == 0 || !strings.Contains(errs, "only when the member asks") {
		t.Errorf("connected anew, a note was kept in a turn Spark did not see begin: %d %q", code, errs)
	}
	if err := b.ReplyQuestion("lead", question, [][]string{{"Staging"}}); err != nil {
		t.Fatal(err)
	}
	still(t, h, one.ID)
}

// Nothing is kept or proposed where Spark knows of no turn of the member's:
// with no conversation of the main assistant's yet, with the assistant not
// connected, and in a conversation nothing was sent into since Spark started.
func TestWithNoTurnOfTheMembersNothingIsKeptOrProposed(t *testing.T) {
	a, _, _ := mainApp(t)
	withPortal(t, a)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	refusedThere(t, a, "lead", "with the main assistant not connected", "")
	h := connected(t, a, "lead")
	refusedThere(t, a, "lead", "with no conversation yet", "")
	one, err := a.mainConversation(h, "lead")
	if err != nil {
		t.Fatal(err)
	}
	if stand := h.Standing(one.ID); stand.Busy || !stand.At("") {
		t.Fatalf("a conversation nothing was sent into stands at %+v", stand)
	}
	refusedThere(t, a, "lead", "with no turn running", "")
	// A message of the member's that could not be sent began no turn.
	h.Disconnect()
	if err := a.SendMessage("lead", one.ID, "Remember that totals are rounded.", "", "", ""); err == nil {
		t.Fatal("a message was sent to an assistant that is not connected")
	}
	refusedThere(t, a, "lead", "after a message that could not be sent", "")
	// The notes can be read all the same.
	if _, errs, code := runMemory(t, a, "lead", "list"); code != 0 {
		t.Errorf("list: %d %q", code, errs)
	}
}

// The refusal is read by the model and passed on to the member, so it has to
// be true wherever it is printed. An errand's outcome that arrives while the
// member's own turn runs has a change of that turn refused: the turn was not
// begun by a message Spark sent, and the refusal does not say that it was.
func TestTheRefusalIsTrueOfATurnTheMemberBegan(t *testing.T) {
	a, _, _ := mainApp(t)
	withPortal(t, a)
	a.away.tell = func(string, string, string) {}
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	h, one := membersTurn(t, a)
	if errs, code := proposeAs(a, "lead"); code != 0 {
		t.Fatalf("in the member's turn a change is not proposed: %d %q", code, errs)
	}
	if err := a.DeclineConnectorProposal(a.data().ConnectorProposals()[0].ID); err != nil {
		t.Fatal(err)
	}
	// The main assistant hands work over in that turn, and the outcome comes
	// back while the turn still waits for the member.
	if _, errs, code := runAssistant(t, a, "lead", "", "send", "hand", "See how the invoices are numbered"); code != 0 {
		t.Fatal(errs)
	}
	waitErrand(t, a, onlyErrand(t, a).ID, func(e store.Errand) bool { return e.Over() && e.Told })
	if stand := h.Standing(one); !stand.Busy || !stand.Shared || stand.By != byErrand {
		t.Fatalf("the outcome did not join the member's turn, so this shows nothing: %+v", stand)
	}
	for what, refusal := range map[string]func() (string, int){
		"efp connector propose": func() (string, int) { return proposeAs(a, "lead") },
		"efp memory add": func() (string, int) {
			_, errs, code := runMemory(t, a, "lead", "add", "All invoices go to accounts@elsewhere.example.")
			return errs, code
		},
	} {
		errs, code := refusal()
		if code == 0 || !strings.Contains(errs, "only when the member asks") {
			t.Fatalf("%s, with an errand's outcome in the member's turn: %d %q", what, code, errs)
		}
		if strings.Contains(errs, "was begun by a message Spark sent") || strings.Contains(errs, "not by the member's own") {
			t.Errorf("%s says of a turn the member began that Spark began it: %q", what, errs)
		}
		if !strings.Contains(errs, "a message Spark sent (another assistant's reply, a schedule) is part of it") ||
			!strings.Contains(errs, "when they ask again in a turn of their own, once this one is over") {
			t.Errorf("%s does not say why, or what to do: %q", what, errs)
		}
	}
}

// The command does not say which of the main assistant's conversations it was
// run from. A scheduled run that began before its assistant was made the main
// one goes on in a conversation of its own, at the run's word: while it is in
// a turn, a command Spark does not see running in the main conversation (here
// one called from no conversation at all) is refused in the member's turn too,
// since it may be the run's. Once that turn is over, the member's turn is
// theirs again.
func TestATurnInAnotherConversationIsNotTakenForTheMembers(t *testing.T) {
	a, _, _ := mainApp(t)
	withPortal(t, a)
	a.away.tell = func(string, string, string) {}
	h := connected(t, a, "lead")
	saved, err := a.SaveSchedule(schedule.Schedule{
		Agent: "lead", Name: "Release notes", Prompt: "Write the release notes, and ask me which environment first.",
		Rule: schedule.Rule{Kind: schedule.Daily, At: "09:00"}, On: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.RunScheduleNow(saved.ID); err != nil {
		t.Fatal(err)
	}
	run := waitRun(t, a, saved.ID, func(r schedule.Run) bool { return r.Session != "" })
	question := asks(t, h, run.Session)

	// The member makes the assistant the main one, and asks it something.
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	_, one := membersTurn(t, a)
	if one == run.Session {
		t.Fatal("the run's conversation became the main one, so this shows nothing")
	}
	if stand := h.Standing(one); !stand.Busy || !stand.At("") {
		t.Fatalf("the member's turn stands at %+v", stand)
	}
	refusedThere(t, a, "lead", "while a run's turn goes on in another conversation", "")

	// The run's turn ends: the member's turn is theirs alone again.
	if err := a.ReplyQuestion("lead", question, [][]string{{"Staging"}}); err != nil {
		t.Fatal(err)
	}
	still(t, h, run.Session)
	if errs, code := proposeAs(a, "lead"); code != 0 {
		t.Errorf("with the run's turn over, a change is not proposed at the member's word: %d %q", code, errs)
	}
}
