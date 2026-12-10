package desktop

// A card can be named by an address with its password in it, by the member
// on the connector's page. Wherever efp connector says the names of cards to
// the main assistant, the password is left out, as it is from a field's value.

import (
	"strings"
	"testing"

	"engineering-flow-platform-spark/internal/demo/mocktool"
)

func TestACardNamedByAnAddressIsSaidWithoutItsPassword(t *testing.T) {
	a := connectorApp(t)
	password := standInPassword
	named := withPassword("https", "bob", password, "jira.old.example")
	const masked = "https://bob:***@jira.old.example"
	if _, err := a.SaveConnector("jira", map[string]any{"rows": map[string]any{"jira": []any{
		map[string]any{"key": map[string]any{"name": "main", "url": "https://jira.demo.example"},
			"values": map[string]any{"enabled": true, "name": "main", "url": "https://jira.demo.example", "username": "demo@demo.example"}},
		map[string]any{"key": map[string]any{}, "values": map[string]any{"enabled": true, "name": named, "url": "https://jira.old.example", "username": "bob"}},
	}}}); err != nil {
		t.Fatal(err)
	}
	if cardOf(t, formOf(t, a, "jira"), named).name() != named {
		t.Fatal("the card is not on the Portal")
	}

	out, errs, code := runConnector(t, a, "show", "jira")
	if code != 0 || strings.Contains(out, password) ||
		!strings.Contains(out, "    card "+masked+"  (the password in its name is not shown: the member changes this card in the connector's settings in Spark)\n") ||
		!strings.Contains(out, "    card main\n") {
		t.Errorf("show: %q %q", out, errs)
	}
	_, errs, code = runConnector(t, a, "propose", "jira", "--card", "nowhere", "url=https://x.example")
	if code == 0 || errs != "efp connector propose: jira has no card nowhere; its cards are: main, "+masked+"\n" {
		t.Errorf("a card that is not there: %q", errs)
	}
	// The card by its name as show gave it is not a card's name to propose.
	_, errs, code = runConnector(t, a, "propose", "jira", "--card", masked, "url=https://x.example")
	if code == 0 || strings.Contains(errs, password) || !strings.Contains(errs, "looks like a password inside an address") {
		t.Errorf("the card as show named it: %q", errs)
	}

	switchedOn(t, a, "jira")
	out, errs, code = runConnector(t, a, "test", "jira")
	if code != 0 || strings.Contains(out+errs, password) || !strings.Contains(out, "Jira main: ") || !strings.Contains(out, "Jira "+masked+": ") {
		t.Errorf("test: %q %q", out, errs)
	}
	if list := a.ListConnectorProposals(); len(list) != 0 {
		t.Fatalf("something was proposed: %+v", list)
	}

	// The cards not tried after a sign-in that was rejected.
	account := withPassword("https", "ops", password, "aws.old.example")
	if _, err := a.SaveConnector("aws", map[string]any{"rows": map[string]any{"aws_accounts": []any{
		map[string]any{"key": map[string]any{"name": "dev"}, "values": map[string]any{"enabled": true, "name": "dev", "account_id": "111111111111", "role": "ADFS-ReadOnly", "regions": []string{"ap-east-1"}}},
		map[string]any{"key": map[string]any{}, "values": map[string]any{"enabled": true, "name": account, "account_id": "444444444444", "role": "ADFS-ReadOnly", "regions": []string{"ap-east-1"}}},
	}}}); err != nil {
		t.Fatal(err)
	}
	switchedOn(t, a, "aws")
	t.Setenv(mocktool.AWSPasswordEnv, "rejected")
	out, errs, code = runConnector(t, a, "test", "aws")
	if code != 0 || strings.Contains(out+errs, password) || !strings.Contains(out, "\nNot tried: https://ops:***@aws.old.example. ") {
		t.Errorf("test after a rejected sign-in: %q %q", out, errs)
	}
}
