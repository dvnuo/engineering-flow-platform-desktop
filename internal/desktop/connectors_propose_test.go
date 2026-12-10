package desktop

// What efp connector propose makes of what the main assistant gives it: what
// the card warns of whichever options were chosen, what looks like a
// credential in a place that is not a credential's, and how many proposals
// may wait.

import (
	"fmt"
	"strings"
	"testing"

	"engineering-flow-platform-spark/internal/store"
)

// An address that changes while a credential is stored with it: the card
// says that the stored credential would be used with the new address. The
// main assistant picks the options, so the warning does not go away when it
// names the credential with --ask: the member may leave that field empty, and
// the stored one then stays.
func TestAnAddressThatChangesWarnsOfTheStoredCredentialAskedForOrNot(t *testing.T) {
	a := connectorApp(t)
	const plain = "The credential stored with it would be used with the new address; the card says so."
	const asked = "They type API token on that card. Left empty, the stored credential stays and would be used with the new address; the card says so."

	out, errs, code := runConnector(t, a, "propose", "jira", "--card", "main", "url=https://jira.new.example", "--ask", "token")
	if code != 0 || !strings.Contains(out, asked) || strings.Contains(out, plain) {
		t.Fatalf("the address with the stored token asked for: %q %q", out, errs)
	}
	p := waiting(a)[0]
	if !p.KeepsSecret || len(p.Asks) != 1 || !p.Asks[0].Stored {
		t.Fatalf("the proposal: %+v", p)
	}
	// What the page sends when the field was left empty.
	if _, err := a.SaveConnectorProposal(p.ID, map[string]string{}); err != nil {
		t.Fatal(err)
	}
	if card := cardOf(t, formOf(t, a, "jira"), "main"); card.Values["url"] != "https://jira.new.example" || !card.Set["token"] {
		t.Fatalf("the stored token stays with the new address, which is what the card warned of: %+v", card)
	}

	// The same for a connector's own fields.
	out, errs, code = runConnector(t, a, "propose", "github", "github_base_url=https://ghe.new.example", "--ask", "github_api_token")
	if code != 0 || !strings.Contains(out, "Left empty, the stored credential stays and would be used with the new address") || !waiting(a)[0].KeepsSecret {
		t.Fatalf("GitHub's address with its stored token asked for: %q %q", out, errs)
	}
	// Not asked for: as before.
	out, _, code = runConnector(t, a, "propose", "github", "github_base_url=https://ghe.new.example")
	if code != 0 || !strings.Contains(out, plain) || strings.Contains(out, "Left empty") || !waiting(a)[0].KeepsSecret {
		t.Fatalf("GitHub's address alone: %q", out)
	}
	if err := a.DeclineConnectorProposal(waiting(a)[0].ID); err != nil {
		t.Fatal(err)
	}

	// No address changes, or no credential is stored: nothing to warn of.
	out, _, code = runConnector(t, a, "propose", "jira", "--card", "main", "--ask", "token")
	if code != 0 || strings.Contains(out, "new address") || waiting(a)[0].KeepsSecret {
		t.Fatalf("the token alone: %q", out)
	}
	if err := a.DeclineConnectorProposal(waiting(a)[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, errs, code := runConnector(t, a, "propose", "jira", "--add", "bare", "url=https://bare.demo.example"); code != 0 {
		t.Fatal(errs)
	}
	if p = waiting(a)[0]; p.KeepsSecret {
		t.Fatalf("a new card has no stored credential: %+v", p)
	}
	if _, err := a.SaveConnectorProposal(p.ID, nil); err != nil {
		t.Fatal(err)
	}
	out, _, code = runConnector(t, a, "propose", "jira", "--card", "bare", "url=https://bare2.demo.example", "--ask", "token")
	if p = waiting(a)[0]; code != 0 || strings.Contains(out, "new address") || p.KeepsSecret || p.Asks[0].Stored || p.State != store.ProposalWaiting {
		t.Fatalf("a card with no token stored: %q %+v", out, p)
	}
}

// Every new card is a proposal of its own, and one that waits is never
// dropped for another: so no more than store.MaxWaitingProposals of the main
// assistant's wait. One more is refused in words that say what to do, and
// the cards the member has to answer stay as many as that.
func TestNoMoreProposalsWaitThanMay(t *testing.T) {
	a := connectorApp(t)
	add := func(n int) (string, string, int) {
		return runConnector(t, a, "propose", "jira", "--add", fmt.Sprintf("ops%d", n), fmt.Sprintf("url=https://ops%d.demo.example", n))
	}
	for n := 1; n <= store.MaxWaitingProposals; n++ {
		if _, errs, code := add(n); code != 0 {
			t.Fatalf("proposal %d: %q", n, errs)
		}
	}
	const refused = "efp connector propose: 20 changes already wait for the member on their cards, and no more may wait. Nothing was proposed. " +
		"Tell the member to save or decline some of them first; efp connector list shows them\n"
	for n := store.MaxWaitingProposals + 1; n <= store.MaxWaitingProposals+30; n++ {
		if out, errs, code := add(n); code == 0 || out != "" || errs != refused {
			t.Fatalf("proposal %d: %q %q %d", n, out, errs, code)
		}
	}
	if list := a.ListConnectorProposals(); len(waiting(a)) != store.MaxWaitingProposals || len(list) != store.MaxWaitingProposals {
		t.Fatalf("%d wait, %d are kept", len(waiting(a)), len(list))
	}
	if out, _, _ := runConnector(t, a, "list"); strings.Count(out, "Waiting for the member to save it on its card") != store.MaxWaitingProposals {
		t.Errorf("efp connector list:\n%s", out)
	}
	// Otherwise for a card that waits already: the new one is in its place.
	if out, errs, code := runConnector(t, a, "propose", "jira", "--add", "ops3", "url=https://ops3.other.example"); code != 0 || !strings.Contains(out, "It takes the place of ") {
		t.Fatalf("in the place of one that waits: %q %q", out, errs)
	}
	// The member answers one, and one more may wait.
	if err := a.DeclineConnectorProposal(waiting(a)[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, errs, code := add(99); code != 0 || len(waiting(a)) != store.MaxWaitingProposals {
		t.Fatalf("after the member answered one: %q, %d wait", errs, len(waiting(a)))
	}
}
