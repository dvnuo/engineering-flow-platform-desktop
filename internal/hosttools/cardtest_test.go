package hosttools_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/hosttools"
)

func TestACardIsTestedOnThisComputerWithTheConnectorsOwnTool(t *testing.T) {
	d := newDesk(t)
	d.signIn()
	ctx := context.Background()
	if _, err := d.m.TestCard(ctx, "jira", "main"); err == nil || !strings.Contains(err.Error(), "switched off") {
		t.Fatalf("before switching on: %v", err)
	}
	d.switchOn("jira")

	got, err := d.m.TestCard(ctx, "jira", " main ")
	if err != nil || !got.OK || got.Who != "Demo Member" || got.Message != "" {
		t.Fatalf("the saved instance: %+v %v", got, err)
	}
	// A name the settings lack is the tool's own answer; one that starts with a dash is still a name.
	got, err = d.m.TestCard(ctx, "jira", "-elsewhere")
	if err != nil || got.OK || got.Message != "No jira instance is named -elsewhere." || got.Hint != "Run jira auth list --json." {
		t.Fatalf("an unknown instance: %+v %v", got, err)
	}
	// A tool that ends without an answer says what it printed.
	got, err = d.m.TestCard(ctx, "jira", "garbled")
	if err != nil || got.OK || got.Message != "panic: something broke" {
		t.Fatalf("a broken tool: %+v %v", got, err)
	}

	// A connector that is one sign-in has no cards; one with cards is tested by a card's name; one Spark does not know is not tested.
	for _, refused := range [][2]string{{"github", "x"}, {"heet", "x"}, {"aws", ""}, {"proxy", ""}, {"jira", " "}, {"jira", "a\nb"}, {"jira", strings.Repeat("x", 201)}} {
		if _, err := d.m.TestCard(ctx, refused[0], refused[1]); err == nil {
			t.Errorf("tested %q of %s", refused[1], refused[0])
		}
	}

	// Each test that ran is in the record of what ran, with no credential.
	log, err := os.ReadFile(filepath.Join(d.data, "logs", "tools.log"))
	if err != nil || strings.Count(string(log), `"agent":"spark:test"`) != 3 || strings.Contains(string(log), "made-up") {
		t.Fatalf("log (%v):\n%s", err, log)
	}
}

// A card saved in the app is the tool's to test at once; one switched off is
// not handed to the tool, as on the Portal.
func TestACardSavedInTheAppCanBeTestedAtOnce(t *testing.T) {
	d := newDesk(t)
	d.signIn()
	d.switchOn("jira")
	ctx := context.Background()
	raw, err := d.m.Portal().ConnectorForm(ctx, "jira")
	if err != nil {
		t.Fatal(err)
	}
	main := readForm(t, raw).Items[1].Rows[0]
	card := func(name, address string, on bool) map[string]any {
		return map[string]any{"values": map[string]any{"enabled": on, "name": name, "url": address, "username": "", "token": "made-up-" + name + "-token"}}
	}
	saved, err := d.m.SaveConnector(ctx, "jira", map[string]any{"rows": map[string]any{"jira": []any{
		map[string]any{"key": main.Key, "values": main.Values},
		card("second", "https://jira2.demo.example", true),
		card("asleep", "https://jira3.demo.example", false),
	}}})
	if err != nil || saved.Level != "success" {
		t.Fatalf("saved: %+v %v", saved, err)
	}
	for name, works := range map[string]bool{"main": true, "second": true, "asleep": false} {
		got, err := d.m.TestCard(ctx, "jira", name)
		if err != nil || got.OK != works {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
}

// The connectors that are one sign-in are tried as a whole, each with its own
// tool; an AWS account is tried by signing in to it. The status says which
// way, so the page draws the button where it belongs.
func TestEveryConnectorIsTriedTheWayItsToolSignsIn(t *testing.T) {
	d := newDesk(t)
	d.signIn()
	ctx := context.Background()
	want := map[string]string{"jira": "jira", "confluence": "confluence", "jenkins": "jenkins", "nexus": "nexus", "splunk": "splunk", "pgsql": "pgsql",
		"image_analysis": "whole", "github": "whole", "heet": "whole", "browserstack": "whole", "aws": "aws_accounts"}
	for _, c := range d.m.Status().Connectors {
		if c.Test != want[c.ID] {
			t.Errorf("%s is tested as %q, want %q", c.ID, c.Test, want[c.ID])
		}
		delete(want, c.ID)
	}
	if len(want) > 0 {
		t.Errorf("not among the connectors: %v", want)
	}

	if _, err := d.m.TestCard(ctx, "github", ""); err == nil || !strings.Contains(err.Error(), "switched off") {
		t.Fatalf("before switching on: %v", err)
	}
	for _, id := range []string{"github", "heet", "browserstack", "aws"} {
		d.switchOn(id)
	}
	// GitHub says whose the token is; gh's sign-in lasts only for the run.
	got, err := d.m.TestCard(ctx, "github", "")
	if err != nil || !got.OK || got.Who != "demo-member" {
		t.Fatalf("github: %+v %v", got, err)
	}
	if left, _ := os.ReadDir(filepath.Join(d.data, "tools", "gh")); len(left) > 0 {
		t.Errorf("gh's sign-in of the test was left behind: %v", left)
	}
	for _, id := range []string{"heet", "browserstack"} {
		if got, err := d.m.TestCard(ctx, id, ""); err != nil || !got.OK || got.Who != "" || got.Anonymous {
			t.Errorf("%s: %+v %v", id, got, err)
		}
	}
	// An AWS account: the role AWS says was taken; an account the settings lack; credentials AWS takes for another account, or does not take.
	got, err = d.m.TestCard(ctx, "aws", "dev")
	if err != nil || !got.OK || got.Who != "arn:aws:sts::111111111111:assumed-role/ADFS-ReadOnly/demo" {
		t.Fatalf("aws dev: %+v %v", got, err)
	}
	for account, says := range map[string]string{
		"nowhere":  "No AWS account is named nowhere.",
		"stranger": "credentials belong to account 999999999999, expected 111111111111",
		"silent":   "AWS did not confirm the sign-in.",
	} {
		if got, err := d.m.TestCard(ctx, "aws", account); err != nil || got.OK || got.Message != says {
			t.Errorf("aws %s: %+v %v", account, got, err)
		}
	}

	log, err := os.ReadFile(filepath.Join(d.data, "logs", "tools.log"))
	if err != nil || strings.Contains(string(log), "made-up") {
		t.Fatalf("log (%v):\n%s", err, log)
	}
	for _, ran := range []string{`"tool":"gh","args":["api","user","--jq",".login"]`, `"tool":"heet","args":["--json","auth","test"]`,
		`"tool":"mobile-auto","args":["--json","auth","test"]`, `"tool":"aws-auth","args":["login","--account=dev","--json"]`} {
		if !strings.Contains(string(log), ran) {
			t.Errorf("not in the record of what ran: %s\n%s", ran, log)
		}
	}
}

// BrowserStack's connector may be only the phones of this computer: with no
// account there is nothing to sign in to, and no test is offered.
func TestBrowserStackWithoutAnAccountHasNoTest(t *testing.T) {
	with := hosttools.Connector{ID: "browserstack", Config: []byte(`{"mobile-auto":{"default_provider":"browserstack","browserstack":{"username":"demo","access_key":"${EFPD_S1}"}}}`)}
	without := hosttools.Connector{ID: "browserstack", Config: []byte(`{"mobile-auto":{"default_provider":"local","local_devices":{"enabled":true}}}`)}
	if got := hosttools.HowTested(with); got != hosttools.TestWhole {
		t.Errorf("with an account: %q", got)
	}
	if got := hosttools.HowTested(without); got != "" {
		t.Errorf("without an account: %q", got)
	}
	if got := hosttools.HowTested(hosttools.Connector{ID: "proxy"}); got != "" {
		t.Errorf("a connector Spark has no tool for: %q", got)
	}
}

// A test that signs in (an AWS account's) writes files the next one would
// write too: the second waits its turn, and says so when it waited too long.
// The turn may be another test's or an assistant's sign-in, and it says both.
func TestSignInTestsRunOneAtATime(t *testing.T) {
	d := newDesk(t)
	d.signIn()
	d.switchOn("aws")
	release := hosttools.HoldSignIn()
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	got, err := d.m.TestCard(ctx, "aws", "dev")
	cancel()
	if err != nil || got.OK || got.Message != "Another test, or an assistant, was still signing in. Try this one again." {
		t.Errorf("while another signs in: %+v %v", got, err)
	}
	// One that does not sign in does not wait.
	d.switchOn("heet")
	if got, err := d.m.TestCard(context.Background(), "heet", ""); err != nil || !got.OK {
		t.Errorf("heet meanwhile: %+v %v", got, err)
	}
	release()
	if got, err := d.m.TestCard(context.Background(), "aws", "dev"); err != nil || !got.OK {
		t.Errorf("after its turn came: %+v %v", got, err)
	}
}
