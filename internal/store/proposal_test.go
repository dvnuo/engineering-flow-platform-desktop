package store

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

func proposalsOf(s *Store, agent, state string) (out []ConnectorProposal) {
	for _, p := range s.ConnectorProposals() {
		if (agent == "" || p.Agent == agent) && (state == "" || p.State == state) {
			out = append(out, p)
		}
	}
	return out
}

// A proposed change that waits is never dropped for another of the same
// assistant, and every new card is a proposal of its own: so how many of an
// assistant's may wait has a limit, and one more is refused. One that takes
// the place of one that waits is no more than before, and is taken.
func TestAsManyProposalsWaitAsMayAndNoMore(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	waits := func(agent, card string) ConnectorProposal {
		return ConnectorProposal{ID: agent + "-" + card, Agent: agent, Session: "ses", Connector: "jira", List: "jira", Card: card, CardDo: "add", State: ProposalWaiting, Made: time.Now()}
	}
	for i := 0; i < MaxWaitingProposals; i++ {
		if _, err := s.PutConnectorProposal(waits("main", fmt.Sprintf("card%d", i))); err != nil {
			t.Fatalf("proposal %d: %v", i+1, err)
		}
	}
	if _, err := s.PutConnectorProposal(waits("main", "one-more")); !errors.Is(err, ErrProposalsFull) {
		t.Fatalf("one more than may wait: %v", err)
	}
	if kept := proposalsOf(s, "", ""); len(kept) != MaxWaitingProposals {
		t.Fatalf("%d are kept after one was refused", len(kept))
	}
	// In the place of one that waits: taken, and no more wait than before.
	again := waits("main", "card3")
	again.ID = "main-card3-again"
	replaced, err := s.PutConnectorProposal(again)
	if err != nil || len(replaced) != 1 || replaced[0].ID != "main-card3" || len(proposalsOf(s, "main", ProposalWaiting)) != MaxWaitingProposals {
		t.Fatalf("in the place of one that waits: %+v %v, %d wait", replaced, err, len(proposalsOf(s, "main", ProposalWaiting)))
	}
	// Another assistant's are not counted with these.
	if _, err := s.PutConnectorProposal(waits("other", "card0")); err != nil {
		t.Fatalf("another assistant's proposal: %v", err)
	}
	// One the member answered makes room for one.
	if _, _, err := s.UpdateConnectorProposal("main-card0", func(p *ConnectorProposal) bool { p.State = ProposalDeclined; return true }); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PutConnectorProposal(waits("main", "after-an-answer")); err != nil {
		t.Fatalf("after one was answered: %v", err)
	}
	if _, err := s.PutConnectorProposal(waits("main", "and-one-more")); !errors.Is(err, ErrProposalsFull) {
		t.Fatalf("one more than may wait, after one was answered: %v", err)
	}
}

// The file holds a hundred proposals. The answered ones go first, the oldest
// of them, and no proposal of the assistant that proposes is dropped while it
// waits; when the ones that wait are too many by themselves, which takes
// several assistants that each were the main one, the oldest of another
// assistant go.
func TestTheProposalsFileHoldsAHundred(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	put := func(agent, card, state string) {
		t.Helper()
		p := ConnectorProposal{ID: agent + "-" + card, Agent: agent, Connector: "jira", List: "jira", Card: card, State: state, Made: time.Now()}
		if _, err := s.PutConnectorProposal(p); err != nil {
			t.Fatalf("%s %s: %v", agent, card, err)
		}
	}
	for i := 0; i < 5; i++ {
		put("main", fmt.Sprintf("waits%d", i), ProposalWaiting)
	}
	for i := 0; i < 120; i++ {
		put("main", fmt.Sprintf("saved%03d", i), ProposalSaved)
	}
	kept := proposalsOf(s, "", "")
	if len(kept) != maxProposals || len(proposalsOf(s, "main", ProposalWaiting)) != 5 || kept[5].ID != "main-saved025" {
		t.Fatalf("%d kept, %d of them waiting, the oldest answered %s", len(kept), len(proposalsOf(s, "main", ProposalWaiting)), kept[5].ID)
	}

	// Six assistants, each the main one in its time, each with as many waiting as may.
	s, err = Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for n := 1; n <= 6; n++ {
		for i := 0; i < MaxWaitingProposals; i++ {
			put(fmt.Sprintf("main%d", n), fmt.Sprintf("card%02d", i), ProposalWaiting)
		}
	}
	kept = proposalsOf(s, "", "")
	if len(kept) != maxProposals || len(proposalsOf(s, "main6", ProposalWaiting)) != MaxWaitingProposals || len(proposalsOf(s, "main1", "")) != 0 || kept[0].ID != "main2-card00" {
		t.Fatalf("%d kept, %d of the last assistant, %d of the first, the oldest %s", len(kept), len(proposalsOf(s, "main6", ProposalWaiting)), len(proposalsOf(s, "main1", "")), kept[0].ID)
	}
}
