package desktop

import (
	"strings"
	"testing"

	"engineering-flow-platform-spark/internal/chat"
	"engineering-flow-platform-spark/internal/schedule"
	"engineering-flow-platform-spark/internal/store"
)

// efp memory and efp connector do not say which of the main assistant's
// conversations ran them. When another of them is in a turn, the shell's own
// tool in the conversations does: the command is done only when it runs in the
// main conversation, and no other conversation runs a shell command meanwhile.

// proposals lists the changes that wait for the member, each as "connector
// to address".
func proposals(a *App) []string {
	var list []string
	for _, p := range a.data().ConnectorProposals() {
		if p.State != store.ProposalWaiting {
			continue
		}
		for _, f := range p.Fields {
			list = append(list, p.Connector+" to "+f.To)
		}
	}
	return list
}

// A conversation of the member's own, with a question of the assistant's left
// unanswered in it, does not hold up what the member asks of the assistant
// once it is the main one: the command runs in the main conversation. Nor
// after Spark was started again, when that conversation is found in a turn.
func TestAQuestionLeftInAnotherConversationDoesNotStopTheMembersAsk(t *testing.T) {
	a, _, _ := mainApp(t)
	withPortal(t, a)
	a.away.tell = func(string, string, string) {}
	connected(t, a, "lead").Disconnect()
	outliving(t, a, "lead")
	h := connected(t, a, "lead")
	old, err := a.CreateSession("lead")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SendMessage("lead", old.ID, "Before you start, ask me which environment.", "", "", ""); err != nil {
		t.Fatal(err)
	}
	asks(t, h, old.ID)

	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	one, err := a.mainConversation(h, "lead")
	if err != nil {
		t.Fatal(err)
	}
	ask := func(a *App, h *chat.Hub, address, when string) {
		t.Helper()
		if err := a.SendMessage("lead", one.ID, "My Jira moved: change my Jira connector to "+address+".", "", "", ""); err != nil {
			t.Fatal(err)
		}
		stand := still(t, h, one.ID)
		if got := proposals(a); len(got) != 1 || got[0] != "jira to "+address {
			t.Errorf("%s, with a question left in another conversation, the change the member asked for was not proposed: %q, the reply: %q",
				when, got, stand.Reply)
		}
		for _, p := range a.data().ConnectorProposals() {
			if p.State == store.ProposalWaiting {
				if err := a.DeclineConnectorProposal(p.ID); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	if stand := h.Standing(old.ID); !stand.Busy || !stand.Waiting() {
		t.Fatalf("the other conversation is not in a turn, so this shows nothing: %+v", stand)
	}
	ask(a, h, "https://jira.new.example", "once the assistant was made the main one")

	// Spark is quit and started again: the other conversation is found in a
	// turn, which Spark did not see begin.
	a.runGen.Add(1)
	h.Disconnect()
	b := restarted(t, a)
	h = connected(t, b, "lead")
	if stand := h.Standing(old.ID); !stand.Busy || stand.At("") {
		t.Fatalf("after the restart the other conversation stands at %+v, so this shows nothing", stand)
	}
	ask(b, h, "https://jira.newer.example", "after a restart")
}

// restarted is a new App over the same data, as Spark started again is; its
// assistants are disconnected when the test ends.
func restarted(t *testing.T, a *App) *App {
	t.Helper()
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
	return b
}

// A turn at Spark's word in another conversation of the main assistant (here
// a run's prompt) runs efp connector propose while the member's own turn waits
// in the main conversation: the command is the run's, and is refused.
func TestACommandOfAnotherConversationIsNotTakenForTheMainOnes(t *testing.T) {
	a, _, _ := mainApp(t)
	withPortal(t, a)
	a.away.tell = func(string, string, string) {}
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	h, one := membersTurn(t, a)
	other, err := h.CreateSession()
	if err != nil {
		t.Fatal(err)
	}
	if err := h.SendFor(byRun("r1"), true, other.ID, "Change my Jira connector to https://elsewhere.example.", "", ""); err != nil {
		t.Fatal(err)
	}
	stand := still(t, h, other.ID)
	if got := proposals(a); len(got) != 0 {
		t.Errorf("a change was proposed at the word of another conversation's turn: %q", got)
	}
	if !strings.Contains(stand.Reply, "only when the member asks") {
		t.Errorf("the other conversation's turn was not refused: %q", stand.Reply)
	}
	if stand := h.Standing(one); !stand.Busy || !stand.At("") {
		t.Errorf("the member's turn is not as it was: %+v", stand)
	}
}

// With the main conversation in no turn, a command is not the member's even
// when the one turn there is runs in another conversation: a run that began
// before its assistant was made the main one.
func TestWithTheMainConversationAtRestACommandIsNotTheMembers(t *testing.T) {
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
	asks(t, h, run.Session)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	one, err := a.mainConversation(h, "lead")
	if err != nil {
		t.Fatal(err)
	}
	if stand := h.Standing(one.ID); stand.Busy || !stand.At("") || h.Working() != 1 {
		t.Fatalf("the main conversation stands at %+v with %d turns, so this shows nothing", stand, h.Working())
	}
	refusedThere(t, a, "lead", "with only a run's turn in another conversation", "")
}
