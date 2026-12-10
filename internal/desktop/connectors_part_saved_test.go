package desktop

// A save done in part, whose switch on this computer is what is left: the
// line it ends as names the card it was about, as the line of a save done
// whole does, and the page can test that card.

import (
	"testing"

	"engineering-flow-platform-spark/internal/store"
)

func TestASaveDoneInPartEndsAsTheLineOfItsCard(t *testing.T) {
	a, _ := heldConnectorApp(t)
	// The page's Test, as ConnectorNote in Proposal.tsx has it.
	testable := func(p ConnectorProposalView) bool {
		card := p.Card
		if p.Test == "whole" {
			card = ""
		}
		return p.Test != "" && p.CardDo != "remove" && (p.Test == "whole" || (card != "" && p.List == p.Test))
	}

	// Nexus is not set up while its own Enabled is off, so the switch fails.
	p := proposed(t, a, "nexus", "--add", "main", "url=https://nexus.demo.example", "username=demo", "--switch", "on")
	if _, err := a.SaveConnectorProposal(p.ID, map[string]string{"password": "typed-on-the-card"}); err == nil {
		t.Fatal("the switch was turned")
	}
	if left := waiting(a); len(left) != 1 || left[0].Card != "main" || left[0].List != "nexus" || left[0].CardDo != "" ||
		proposalWords(left[0].ConnectorProposal) != "Nexus: its switch on this computer turned on" {
		t.Fatalf("what waits: %+v", left)
	}
	if _, err := a.SaveConnector("nexus", map[string]any{"values": map[string]any{"nexus_enabled": true}}); err != nil {
		t.Fatal(err)
	}
	saved, err := a.SaveConnectorProposal(p.ID, nil)
	if err != nil || saved.State != store.ProposalSaved || saved.Card != "main" || saved.List != "nexus" || saved.Test != "nexus" || !testable(saved) {
		t.Fatalf("the line it ends as: %+v %v", saved, err)
	}
	switchedOn(t, a, "nexus") // switched on by the save; its tools are fetched
	if got, err := a.TestConnectorCard("nexus", saved.Card); err != nil || !got.OK {
		t.Fatalf("the Test of the line: %+v %v", got, err)
	}

	// A card taken away is not named by what is left, and has no Test.
	if _, err := a.SaveConnector("nexus", map[string]any{"values": map[string]any{"nexus_enabled": false}}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SetToolConnector("nexus", false); err != nil {
		t.Fatal(err)
	}
	p = proposed(t, a, "nexus", "--remove", "main", "--switch", "on")
	if _, err := a.SaveConnectorProposal(p.ID, nil); err == nil {
		t.Fatal("the switch was turned")
	}
	if left := waiting(a); len(left) != 1 || left[0].Card != "" || left[0].List != "" || left[0].CardDo != "" || testable(left[0]) {
		t.Fatalf("what waits of a card taken away: %+v", left)
	}
}
