package desktop

// What efp connector propose makes of what the main assistant gives it: what
// the card warns of whichever options were chosen, what looks like a
// credential in a place that is not a credential's, and how many proposals
// may wait.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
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
	// The assistant is made the main one again with another conversation:
	// the cards of the one before are not there for the member to answer, and
	// they do not hold back the proposals of the one it has now. The member's
	// turn in the one before ends first, and their message begins one in the
	// new one (membersTurn): a command is the member's only there.
	before := a.MainAssistant().Session
	h := connected(t, a, "demo")
	if err := h.Abort(before); err != nil {
		t.Fatal(err)
	}
	still(t, h, before)
	if ok, err := a.data().SetMain("demo", ""); err != nil || !ok {
		t.Fatalf("the main assistant again: %v %v", ok, err)
	}
	if _, now := membersTurn(t, a); now == before {
		t.Fatalf("the main assistant again has the conversation it had: %s", now)
	}
	if out, errs, code := add(100); code != 0 || !strings.HasPrefix(out, "Proposed (") {
		t.Fatalf("in the conversation the main assistant has now: %q %q", out, errs)
	}
}

// An address can carry a password (https://user:password@host), and the
// field of an address is no credential's by the form. Such a value is not
// taken in a command, the same as any other that has the shape of a
// credential, and not kept as a note. One the member stored on the Portal
// themselves is shown to the main assistant, kept with a proposal and sent to
// the page without the password.
func TestAPasswordInsideAnAddressIsACredential(t *testing.T) {
	for _, text := range []string{
		withPassword("https", "bob", standInPassword, "jira.new.example"),
		withPassword("https", "deploy", standInPassword, "nexus.corp.example/"),
		"Our Jira is at " + withPassword("https", "bob", standInPassword, "jira.new.example") + " from now on.",
		withPassword("postgres", "report", "x", "db.internal:5432/sales"),
		withPassword("redis", "", standInPassword, "cache.internal:6379"),
		withPassword("HTTPS", "Bob", "x@y:z", "jira.new.example/browse"),
	} {
		if what := secretIn(text); what != "a password inside an address" {
			t.Errorf("%q is taken for %q", text, what)
		}
	}
	for _, text := range []string{
		"https://jira.new.example:8443/browse/X-1",
		"See https://host:8443/a and write to bob@demo.example",
		"https://bob@jira.new.example",
		"http://[::1]:8080/",
		"https://jira.new.example/browse?assignee=bob:x@demo.example",
		"ssh://git@github.example:22/team/repo.git",
		"Write to demo@demo.example; the wiki is at https://wiki.demo.example:8443",
		"at 10:30 mail a:b@demo.example",
	} {
		if what := secretIn(text); what != "" {
			t.Errorf("%q is taken for %s", text, what)
		}
	}

	a := connectorApp(t)
	password := standInPassword
	for _, args := range [][]string{
		{"propose", "jira", "--card", "main", "url=" + withPassword("https", "bob", password, "jira.new.example")},
		{"propose", "jira", "--add", "ops", "url=" + withPassword("https", "bob", password, "ops.demo.example")},
		{"propose", "github", "github_base_url=" + withPassword("https", "bob", password, "ghe.demo.example")},
	} {
		out, errs, code := runConnector(t, a, args...)
		if code == 0 || !strings.Contains(errs, "looks like a password inside an address, and a credential is never part of a command") ||
			!strings.Contains(errs, "Nothing was proposed") || strings.Contains(out+errs, password) {
			t.Errorf("%v: %q %q %d", args, out, errs, code)
		}
	}
	if list := a.ListConnectorProposals(); len(list) != 0 {
		t.Fatalf("something was proposed: %+v", list)
	}
	if _, err := a.AddNote("Our Jira is at https://bob:" + password + "@jira.new.example from now on."); err == nil ||
		!strings.Contains(err.Error(), "looks like a password inside an address") || strings.Contains(err.Error(), password) || len(a.ListNotes()) != 0 {
		t.Fatalf("the note: %v, %+v", err, a.ListNotes())
	}

	// The member stored such an address on the connector's own page.
	if _, err := a.SaveConnector("jira", map[string]any{"rows": map[string]any{"jira": []any{map[string]any{
		"key":    map[string]any{"name": "main", "url": "https://jira.demo.example"},
		"values": map[string]any{"enabled": true, "name": "main", "url": "https://bob:" + password + "@jira.old.example", "username": "demo@demo.example"},
	}}}}); err != nil {
		t.Fatal(err)
	}
	out, errs, code := runConnector(t, a, "show", "jira")
	if code != 0 || !strings.Contains(out, "      url = https://bob:***@jira.old.example  (URL; the password in it is not shown)\n") || strings.Contains(out, password) {
		t.Fatalf("show: %q %q", out, errs)
	}
	// As show gave it, it is no value to propose: the stars would be stored as the password.
	if _, errs, code := runConnector(t, a, "propose", "jira", "--card", "main", "username=bob", "url=https://bob:***@jira.old.example"); code == 0 || !strings.Contains(errs, "a password inside an address") {
		t.Errorf("the address as show gave it: %q %d", errs, code)
	}
	// A new address: what it was is told, kept and sent to the page without the password.
	out, errs, code = runConnector(t, a, "propose", "jira", "--card", "main", "url=https://jira.new.example")
	if code != 0 || !strings.Contains(out, `URL from "https://bob:***@jira.old.example" to "https://jira.new.example"`) || strings.Contains(out+errs, password) {
		t.Fatalf("propose: %q %q", out, errs)
	}
	kept, _ := json.Marshal(a.data().ConnectorProposals())
	page, _ := json.Marshal(a.ListConnectorProposals())
	file, _ := os.ReadFile(filepath.Join(a.data().Dir(), "connector-proposals.json"))
	if strings.Contains(string(kept)+string(page)+string(file), password) || !strings.Contains(string(file), `https://bob:***@jira.old.example`) {
		t.Fatalf("the password is kept with the proposal:\n%s\n%s\n%s", kept, page, file)
	}
	if out, _, _ := runConnector(t, a, "list"); strings.Contains(out, password) || !strings.Contains(out, "Waiting for the member") {
		t.Errorf("list: %q", out)
	}
	// The save sends the Portal the new address, and the other card values as they are.
	if _, err := a.SaveConnectorProposal(waiting(a)[0].ID, nil); err != nil {
		t.Fatal(err)
	}
	if card := cardOf(t, formOf(t, a, "jira"), "main"); card.Values["url"] != "https://jira.new.example" || !card.Set["token"] {
		t.Fatalf("the card after the save: %+v", card)
	}
	// The same address again is as it is already, compared as it is stored.
	if _, err := a.SaveConnector("jira", map[string]any{"rows": map[string]any{"jira": []any{map[string]any{
		"key":    map[string]any{"name": "main", "url": "https://jira.new.example"},
		"values": map[string]any{"enabled": true, "name": "main", "url": "https://bob:" + password + "@jira.old.example", "username": "demo@demo.example"},
	}}}}); err != nil {
		t.Fatal(err)
	}
	p := proposed(t, a, "jira", "--card", "main", "username=bob")
	if len(p.Fields) != 1 || p.Fields[0].Name != "username" {
		t.Fatalf("a proposal that leaves the address alone: %+v", p)
	}
	if _, err := a.SaveConnectorProposal(p.ID, nil); err != nil {
		t.Fatal(err)
	}
	// What the member stored is still there whole: only what is shown lacks the password.
	raw, err := a.ConnectorForm("jira")
	if err != nil || !strings.Contains(string(raw), "https://bob:"+password+"@jira.old.example") || !strings.Contains(string(raw), `"username":"bob"`) {
		t.Fatalf("the address on the Portal after another field was saved: %s %v", raw, err)
	}
}

// The name of a new card is a value the main assistant gives, as a field's
// is: one with the shape of a credential is not kept as a card's name, in
// the file, on the page and then on the Portal, and the refusal does not say
// it back. The same word given for a card that is not there is not said back
// either.
func TestACardIsNotNamedByACredential(t *testing.T) {
	a := connectorApp(t)
	token := standInToken
	for _, args := range [][]string{
		{"--add", token, "url=https://ops.demo.example"},
		{"--add", "jira/" + token, "url=https://ops.demo.example"},
		{"--add", token, "name=" + token, "url=https://ops.demo.example"},
		{"--add", withPassword("https", "bob", standInPassword, "ops.demo.example")},
		{"--card", token, "url=https://ops.demo.example"},
		{"--remove", token},
	} {
		out, errs, code := runConnector(t, a, append([]string{"propose", "jira"}, args...)...)
		if code == 0 || !strings.Contains(errs, "card's name looks like a") || !strings.Contains(errs, "a credential is never part of a command") ||
			!strings.Contains(errs, "Nothing was proposed") || strings.Contains(out+errs, "ghp_") || strings.Contains(out+errs, standInPassword) {
			t.Errorf("%v: %q %q %d", args, out, errs, code)
		}
	}
	if list := a.ListConnectorProposals(); len(list) != 0 {
		t.Fatalf("something was proposed: %+v", list)
	}
	// A name that is a name, and a card that is not there by a plain name.
	if p := proposed(t, a, "jira", "--add", "ops", "url=https://ops.demo.example"); p.Card != "ops" || p.CardDo != "add" {
		t.Fatalf("a new card: %+v", p)
	}
	if _, errs, code := runConnector(t, a, "propose", "jira", "--card", "nowhere", "url=https://x.example"); code == 0 || !strings.Contains(errs, "jira has no card nowhere; its cards are: main") {
		t.Errorf("a card that is not there: %q", errs)
	}
	// A card the member named so on the Portal is a card like any other.
	if _, err := a.SaveConnector("jira", map[string]any{"rows": map[string]any{"jira": []any{map[string]any{
		"key": map[string]any{}, "values": map[string]any{"enabled": true, "name": standInAccessKey, "url": "https://odd.demo.example", "username": ""},
	}}}}); err != nil {
		t.Fatal(err)
	}
	if p := proposed(t, a, "jira", "--card", standInAccessKey, "url=https://odd2.demo.example"); p.Card != standInAccessKey || len(p.Fields) != 1 {
		t.Fatalf("a card of the Portal's by its name: %+v", p)
	}
}
