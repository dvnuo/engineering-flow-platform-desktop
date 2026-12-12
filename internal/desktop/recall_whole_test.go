package desktop

import (
	"context"
	"strings"
	"sync"
	"testing"
)

// efp recall reads the whole conversation or says it could not: a model that
// looks for two things at once, in the first turn after Spark connected
// again, has both looked for in all of it, not one in all of it and the other
// in what arrived as events while the first was fetching.
func TestRecallsAtOnceAfterAReconnectReadTheWholeConversation(t *testing.T) {
	a, _, _ := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	h := connected(t, a, "lead")
	one, err := a.mainConversation(h, "lead")
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"The offsite is in Lisbon, 12 to 14 May.", "Thanks, that is all for now."} {
		if err := a.SendMessage("lead", one.ID, text, "", "", ""); err != nil {
			t.Fatal(err)
		}
		still(t, h, one.ID)
	}
	const rounds, together = 5, 3
	missed := 0
	for round := range rounds {
		if err := h.Reconnect(); err != nil {
			t.Fatal(err)
		}
		if err := hubReady(context.Background(), h); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		outs := make([]string, together)
		for i := range together {
			wg.Add(1)
			go func() {
				defer wg.Done()
				out, err := a.recallCommand("lead", []string{"Lisbon"})
				if err != nil {
					out = "error: " + err.Error()
				}
				outs[i] = out
			}()
		}
		wg.Wait()
		for _, out := range outs {
			if !strings.Contains(out, "The offsite is in Lisbon") {
				missed++
				if missed == 1 {
					t.Logf("round %d: %s", round, out)
				}
			}
		}
	}
	if missed > 0 {
		t.Errorf("of %d searches made %d at a time, %d did not find what was said", rounds*together, together, missed)
	}
}

// A conversation that cannot be read is said to be so: recall does not search
// what it has instead and call that nothing said.
func TestRecallSaysSoWhenTheConversationCannotBeRead(t *testing.T) {
	a, _, _ := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "lead")
	// The main conversation as Spark has it written down, which the
	// assistant's server does not have.
	agent, _ := a.data().Agent("lead")
	agent.MainSession = "ses_notontheserver"
	if err := a.data().PutAgent(agent); err != nil {
		t.Fatal(err)
	}
	out, err := a.recallCommand("lead", []string{"Lisbon"})
	if err == nil || strings.Contains(out, "Nothing said earlier") || !strings.Contains(err.Error(), "could not be read") {
		t.Errorf("a conversation that cannot be read: %q, %v", out, err)
	}
}
