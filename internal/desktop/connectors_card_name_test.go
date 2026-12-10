package desktop

// What propose says when the name of a card has the shape of a credential:
// nothing of the name, and what the main assistant can do next, which for a
// new card and for one that is not there are not the same.

import (
	"strings"
	"testing"
)

func TestARefusedCardNameSaysWhatToDoNext(t *testing.T) {
	a := connectorApp(t)
	// Put together here: a whole one in a file is taken for a real token.
	token := "gh" + "p_" + "abcdefghijklmnopqrstuvwxyz0123"
	password := "Winter" + "2024!"
	newCard := func(what string) string {
		return "efp connector propose: what was given as the new card's name looks like " + what + ", and a credential is never part of a command. " +
			"Nothing was proposed. The member names a card in the connector's settings in Spark\n"
	}
	noCard := func(what string) string {
		return "efp connector propose: what was given as the card's name looks like " + what + ", and a credential is never part of a command. " +
			"Nothing was proposed. efp connector show jira lists its cards\n"
	}
	for _, c := range []struct {
		args []string
		errs string
	}{
		{[]string{"--add", token, "url=https://ops.demo.example"}, newCard("an access token")},
		{[]string{"--add", "jira/" + token, "url=https://ops.demo.example"}, newCard("an access token")},
		{[]string{"--add", token, "name=" + token}, newCard("an access token")},
		{[]string{"--add", "https://bob:" + password + "@ops.demo.example"}, newCard("a password inside an address")},
		{[]string{"--card", token, "url=https://ops.demo.example"}, noCard("an access token")},
		{[]string{"--card", "jira/" + token, "username=ops"}, noCard("an access token")},
		{[]string{"--remove", token}, noCard("an access token")},
		{[]string{"--remove", "https://bob:" + password + "@jira.demo.example"}, noCard("a password inside an address")},
	} {
		out, errs, code := runConnector(t, a, append([]string{"propose", "jira"}, c.args...)...)
		if code != 1 || out != "" || errs != c.errs {
			t.Errorf("%v: %q %q %d", c.args, out, errs, code)
		}
		if strings.Contains(errs, token) || strings.Contains(errs, password) {
			t.Errorf("%v: the name is said back: %q", c.args, errs)
		}
	}
	if list := a.ListConnectorProposals(); len(list) != 0 {
		t.Fatalf("something was proposed: %+v", list)
	}
}
