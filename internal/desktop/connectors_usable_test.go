package desktop

// Whether a saved change leaves something to test: the page offers Test on
// the line of a saved change only when the card the change is about is, after
// it, switched on and has its address. Which fields those are is read from the
// connector's form, not from their names: PostgreSQL's address is its host,
// and the Portal tells its cards by their name alone.

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestASavedChangeSaysWhetherItLeavesSomethingToTest(t *testing.T) {
	a := connectorApp(t)
	usable := func(args ...string) bool {
		t.Helper()
		out, errs, code := runConnector(t, a, append([]string{"propose"}, args...)...)
		if code != 0 || !strings.HasPrefix(out, "Proposed (") {
			t.Fatalf("%v: %q %q", args, out, errs)
		}
		list := waiting(a)
		p := list[len(list)-1]
		if err := a.DeclineConnectorProposal(p.ID); err != nil {
			t.Fatal(err)
		}
		return p.Usable
	}
	for _, c := range []struct {
		args []string
		want bool
	}{
		// PostgreSQL: the address is host.
		{[]string{"pgsql", "--card", "orders", "host="}, false},
		{[]string{"pgsql", "--card", "orders", "host=orders2.demo.example"}, true},
		{[]string{"pgsql", "--card", "orders", "port=5433"}, true},
		{[]string{"pgsql", "--card", "orders", "enabled=false"}, false},
		{[]string{"pgsql", "--add", "reports", "database=reports"}, false},
		{[]string{"pgsql", "--add", "reports", "host=reports.demo.example"}, true},
		{[]string{"pgsql", "--add", "reports", "host=reports.demo.example", "enabled=false"}, false},
		// Jira: the address is url, which the Portal tells a card by.
		{[]string{"jira", "--card", "main", "url="}, false},
		{[]string{"jira", "--card", "main", "username=ops@demo.example"}, true},
		{[]string{"jira", "--card", "main", "enabled=off"}, false},
		{[]string{"jira", "--add", "ops"}, false},
		// An AWS account has no address; its switch is all.
		{[]string{"aws", "--card", "dev", "role=ADFS-Admin"}, true},
		{[]string{"aws", "--card", "dev", "enabled=false"}, false},
		// A connector's own fields: its own switch, whatever the form calls it.
		{[]string{"browserstack", "mobile_video=false"}, true},
		{[]string{"browserstack", "mobile_enabled=false"}, false},
		{[]string{"heet", "heet_enabled=false"}, false},
	} {
		if got := usable(c.args...); got != c.want {
			t.Errorf("%v: usable %v, want %v", c.args, got, c.want)
		}
	}

	// The page reads it as usable, and a save says it too.
	if _, errs, code := runConnector(t, a, "propose", "pgsql", "--card", "orders", "host="); code != 0 {
		t.Fatal(errs)
	}
	p := waiting(a)[0]
	data, _ := json.Marshal(a.ListConnectorProposals())
	if !strings.Contains(string(data), `"usable":false`) {
		t.Fatalf("the page is not told: %s", data)
	}
	saved, err := a.SaveConnectorProposal(p.ID, nil)
	if err != nil || saved.Usable {
		t.Fatalf("saved: %+v %v", saved, err)
	}
	if card := cardOf(t, formOf(t, a, "pgsql"), "orders"); card.Values["host"] != "" {
		t.Fatalf("the host was not emptied: %+v", card)
	}
}
