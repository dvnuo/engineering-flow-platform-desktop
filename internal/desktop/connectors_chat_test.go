package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/chat"
	"engineering-flow-platform-spark/internal/demo/mocktool"
	"engineering-flow-platform-spark/internal/hosttools"
	"engineering-flow-platform-spark/internal/store"
)

// connectorApp is the demo's app, signed in to the stand-in Portal, whose one
// assistant is the member's main one, in a turn the member's own message
// began: what efp connector proposes there is at their word (membersTurn).
func connectorApp(t *testing.T) *App {
	t.Helper()
	a, _ := demoApp(t)
	demoInMembersTurn(t, a)
	return a
}

// demoInMembersTurn makes the demo's assistant the member's main one, with
// its sandbox running on the demo's stand-in for lor, in a turn the member's
// own message began (membersTurn). It returns the hub and the conversation.
func demoInMembersTurn(t *testing.T, a *App) (*chat.Hub, string) {
	t.Helper()
	agent, ok := a.data().Agent("demo")
	if !ok {
		t.Fatal("there is no demo assistant")
	}
	if ok, err := a.data().SetMain("demo", ""); err != nil || !ok {
		t.Fatalf("the main assistant: %v %v", ok, err)
	}
	home := filepath.Join(a.demoDir(), "lor")
	state, _ := json.Marshal(map[string]any{"sandboxes": map[string]any{"demo": map[string]any{"workspace": agent.Workspace, "state": "running"}}})
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "state.json"), state, 0o600); err != nil {
		t.Fatal(err)
	}
	return membersTurn(t, a)
}

// runConnector runs efp connector as the main assistant would.
func runConnector(t *testing.T, a *App, args ...string) (string, string, int) {
	t.Helper()
	var out, errs bytes.Buffer
	agent, _ := a.data().Agent("demo")
	code := a.connectorBuiltin("demo").Run(context.Background(), hosttools.BuiltinCall{
		Args: args, Dir: agent.Workspace, Workspace: agent.Workspace, Stdout: &out, Stderr: &errs,
	})
	return out.String(), errs.String(), code
}

// formOf reads a connector's form from the stand-in Portal.
func formOf(t *testing.T, a *App, id string) connectorForm {
	t.Helper()
	form, err := a.readForm(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return form
}

// cardOf is a card of a form by its name.
func cardOf(t *testing.T, form connectorForm, name string) formCard {
	t.Helper()
	for _, list := range form.lists() {
		for _, card := range list.Rows {
			if card.name() == name {
				return card
			}
		}
	}
	t.Fatalf("no card %s in %+v", name, form)
	return formCard{}
}

func waiting(a *App) []ConnectorProposalView {
	var out []ConnectorProposalView
	for _, p := range a.ListConnectorProposals() {
		if p.State == store.ProposalWaiting {
			out = append(out, p)
		}
	}
	return out
}

// switchedOn switches a connector on and waits for its tools.
func switchedOn(t *testing.T, a *App, id string) {
	t.Helper()
	if _, err := a.SetToolConnector(id, true); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(30 * time.Second)
	for {
		for _, c := range a.ToolsStatus().Connectors {
			if c.ID == id && c.State == "ready" {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s is not ready: %+v", id, a.ToolsStatus().Connectors)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestTheMainAssistantSeesTheConnectorsWithoutTheirCredentials(t *testing.T) {
	a := connectorApp(t)
	out, errs, code := runConnector(t, a, "list")
	if code != 0 || !strings.Contains(out, "jira  Jira") || !strings.Contains(out, "confluence") {
		t.Fatalf("list: %q %q %d", out, errs, code)
	}
	out, errs, code = runConnector(t, a, "show", "jira")
	if code != 0 {
		t.Fatalf("show: %q %d", errs, code)
	}
	for _, want := range []string{"card main", "url = https://jira.demo.example", "username = demo@demo.example", "token: a credential, stored", "jira_enabled = true"} {
		if !strings.Contains(out, want) {
			t.Errorf("show lacks %q:\n%s", want, out)
		}
	}
	// Every connector the app can show, by id and by title: no stored
	// credential of the stand-in Portal is in what the assistant reads.
	for _, id := range []string{"jira", "Confluence", "github", "aws", "heet", "browserstack", "image_analysis", "nexus"} {
		out, errs, code := runConnector(t, a, "show", id)
		if code != 0 {
			t.Errorf("show %s: %q", id, errs)
		}
		if strings.Contains(out, "made-up") {
			t.Errorf("show %s gives a credential away:\n%s", id, out)
		}
	}
	// One the Portal does not let the app change.
	if _, errs, code := runConnector(t, a, "show", "splunk"); code == 0 || !strings.Contains(errs, "Connectors page") {
		t.Errorf("a connector without a form: %q %d", errs, code)
	}
	if _, errs, code := runConnector(t, a, "show", "nothing"); code == 0 || !strings.Contains(errs, "they are: ") {
		t.Errorf("an unknown connector: %q %d", errs, code)
	}

	// Another assistant has no such command.
	if err := a.data().PutAgent(store.Agent{Name: "other", Workspace: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if b := a.connectorBuiltin("other"); b.Listed() {
		t.Error("an assistant that is not the main one is offered efp connector")
	}
	if _, err := a.connectorCommand(context.Background(), "other", []string{"list"}); err == nil {
		t.Error("an assistant that is not the main one listed the connectors")
	}
}

func TestAProposedChangeChangesNothingUntilTheMemberSavesIt(t *testing.T) {
	a := connectorApp(t)
	out, errs, code := runConnector(t, a, "propose", "jira", "--card", "main", "url=https://jira.new.example", "username=demo@demo.example")
	if code != 0 || !strings.Contains(out, "Nothing has changed") || !strings.Contains(out, `URL from "https://jira.demo.example" to "https://jira.new.example"`) ||
		!strings.Contains(out, "would be used with the new address") {
		t.Fatalf("propose: %q %q %d", out, errs, code)
	}
	list := waiting(a)
	if len(list) != 1 {
		t.Fatalf("the proposals: %+v", a.ListConnectorProposals())
	}
	p := list[0]
	// The address is the one field that changes: the e-mail is as it was.
	if p.Session == "" || p.Session != a.MainAssistant().Session || p.Agent != "demo" || p.Connector != "jira" || p.Card != "main" || p.List != "jira" || !p.KeepsSecret ||
		len(p.Fields) != 1 || p.Fields[0].Name != "url" || p.Fields[0].Label != "URL" || len(p.Asks) != 0 {
		t.Fatalf("the proposal: %+v", p)
	}
	if got := cardOf(t, formOf(t, a, "jira"), "main").Values["url"]; got != "https://jira.demo.example" {
		t.Fatalf("the address changed before the member saved: %v", got)
	}
	// Proposed again, otherwise: the new one takes the place of the one waiting.
	if out, errs, code := runConnector(t, a, "propose", "jira", "--card", "main", "url=https://jira2.new.example"); code != 0 ||
		!strings.Contains(out, "It takes the place of "+p.ID) {
		t.Fatalf("the second proposal: %q %q", out, errs)
	}
	if list = waiting(a); len(list) != 1 || list[0].Fields[0].To != "https://jira2.new.example" {
		t.Fatalf("after the second proposal: %+v", list)
	}
	out, _, _ = runConnector(t, a, "show", "jira")
	if !strings.Contains(out, "Waiting for the member to save it on its card") {
		t.Errorf("show does not say what waits:\n%s", out)
	}

	saved, err := a.SaveConnectorProposal(list[0].ID, nil)
	if err != nil || saved.State != store.ProposalSaved || saved.Message == "" || saved.Test != "jira" {
		t.Fatalf("saved: %+v %v", saved, err)
	}
	card := cardOf(t, formOf(t, a, "jira"), "main")
	if card.Values["url"] != "https://jira2.new.example" || !card.Set["token"] || card.Values["username"] != "demo@demo.example" {
		t.Fatalf("the card after the save: %+v", card)
	}
	if len(waiting(a)) != 0 {
		t.Error("the proposal still waits")
	}
	if _, err := a.SaveConnectorProposal(list[0].ID, nil); err == nil {
		t.Error("a proposal was saved twice")
	}
	// As it is now: nothing to propose.
	if out, _, code := runConnector(t, a, "propose", "jira", "--card", "main", "url=https://jira2.new.example"); code != 0 || !strings.Contains(out, "Nothing was proposed") || len(waiting(a)) != 0 {
		t.Errorf("a change that changes nothing: %q %d", out, code)
	}

	// Turned down: nothing changes.
	if _, errs, code := runConnector(t, a, "propose", "jira", "jira_enabled=false"); code != 0 {
		t.Fatal(errs)
	}
	list = waiting(a)
	if len(list) != 1 || list[0].Card != "" || list[0].Fields[0].Was != "on" || list[0].Fields[0].To != "off" || list[0].Fields[0].Value != false {
		t.Fatalf("the switch's proposal: %+v", list)
	}
	if err := a.DeclineConnectorProposal(list[0].ID); err != nil {
		t.Fatal(err)
	}
	if form := formOf(t, a, "jira"); form.Items[0].Value != true || len(waiting(a)) != 0 {
		t.Errorf("after turning it down: %+v", form.Items[0])
	}
}

func TestACredentialIsNeverPartOfACommand(t *testing.T) {
	a := connectorApp(t)
	for _, args := range [][]string{
		{"propose", "jira", "--card", "main", "token=" + standInPassword},
		{"propose", "github", "github_api_token=" + standInToken},
		{"propose", "jira", "--card", "main", "username=" + standInToken},
		{"propose", "jira", "--add", "ops", "url=https://ops.demo.example", "token=" + standInPassword},
	} {
		_, errs, code := runConnector(t, a, args...)
		if code == 0 || !strings.Contains(errs, "never part of a command") || strings.Contains(errs, standInPassword) || strings.Contains(errs, "ghp_") {
			t.Errorf("%v: %q %d", args, errs, code)
		}
	}
	if list := a.ListConnectorProposals(); len(list) != 0 {
		t.Fatalf("something was proposed: %+v", list)
	}

	// A new card: its credential is the member's to type on the card.
	switchedOn(t, a, "jira")
	out, errs, code := runConnector(t, a, "propose", "jira", "--add", "ops", "url=https://ops.demo.example", "username=ops@demo.example")
	if code != 0 || !strings.Contains(out, "They type API token on that card") {
		t.Fatalf("propose: %q %q %d", out, errs, code)
	}
	p := waiting(a)[0]
	if p.CardDo != "add" || p.Card != "ops" || len(p.Asks) != 1 || p.Asks[0].Name != "token" || p.Asks[0].Value != nil || p.KeepsSecret {
		t.Fatalf("the proposal: %+v", p)
	}
	if _, err := a.SaveConnectorProposal(p.ID, map[string]string{"token": "typed-on-the-card"}); err != nil {
		t.Fatal(err)
	}
	card := cardOf(t, formOf(t, a, "jira"), "ops")
	if card.Values["url"] != "https://ops.demo.example" || card.Values["enabled"] != true || !card.Set["token"] || card.Values["token"] != "" {
		t.Fatalf("the new card: %+v", card)
	}
	// What was typed is in the proposal nowhere, and the tool signs in with it.
	kept, _ := json.Marshal(a.data().ConnectorProposals())
	if strings.Contains(string(kept), "typed-on-the-card") {
		t.Fatalf("the credential was kept with the proposal: %s", kept)
	}
	out, errs, code = runConnector(t, a, "test", "jira", "ops")
	if code != 0 || !strings.Contains(out, "Jira ops: signed in") {
		t.Fatalf("test: %q %q %d", out, errs, code)
	}
	// Every card, when none is named.
	out, _, code = runConnector(t, a, "test", "jira")
	if code != 0 || !strings.Contains(out, "Jira main: signed in") || !strings.Contains(out, "Jira ops: signed in") {
		t.Errorf("test of every card: %q %d", out, code)
	}

	// A credential that is stored: asked for anew, and the member may leave it.
	// Left, it would be used with the new address, which the card is to say.
	if _, errs, code := runConnector(t, a, "propose", "jira", "--card", "ops", "--ask", "token", "url=https://ops2.demo.example"); code != 0 {
		t.Fatal(errs)
	}
	p = waiting(a)[0]
	if len(p.Asks) != 1 || !p.Asks[0].Stored || !p.KeepsSecret {
		t.Fatalf("the proposal that asks for the token again: %+v", p)
	}
	if _, err := a.SaveConnectorProposal(p.ID, map[string]string{"token": "  "}); err != nil {
		t.Fatal(err)
	}
	if card := cardOf(t, formOf(t, a, "jira"), "ops"); card.Values["url"] != "https://ops2.demo.example" || !card.Set["token"] {
		t.Fatalf("the card with its token left alone: %+v", card)
	}
	if _, errs, code := runConnector(t, a, "propose", "jira", "--card", "ops", "--ask", "url"); code == 0 || !strings.Contains(errs, "not one") {
		t.Errorf("--ask of a field that is no credential: %q", errs)
	}

	// The card goes, the other stays with its credential.
	if _, errs, code := runConnector(t, a, "propose", "jira", "--remove", "ops"); code != 0 {
		t.Fatal(errs)
	}
	if _, err := a.SaveConnectorProposal(waiting(a)[0].ID, nil); err != nil {
		t.Fatal(err)
	}
	form := formOf(t, a, "jira")
	if rows := form.lists()[0].Rows; len(rows) != 1 || rows[0].name() != "main" || !rows[0].Set["token"] {
		t.Fatalf("after the card was taken away: %+v", rows)
	}
}

// The main assistant's test of the AWS connector signs in to each account
// with the one password. A sign-in the directory rejects ends the test of the
// cards after it, and the test asked for again is not run: each would be one
// more failed sign-in at the member's directory account. The Test the member
// presses is run all the same, and once it passes so is the assistant's.
func TestTheMainAssistantsTestOfAWSStopsAtARejectedSignIn(t *testing.T) {
	a := connectorApp(t)
	switchedOn(t, a, "aws")
	// ran is how many sign-ins were run, by the record of what ran: one that
	// was not run is there with exit code 126.
	ran := func() int {
		log, _ := os.ReadFile(filepath.Join(a.demoDir(), "logs", "tools.log"))
		return strings.Count(string(log), `"tool":"aws-auth","args":["login",`) - strings.Count(string(log), `"exit":126,`)
	}

	t.Setenv(mocktool.AWSPasswordEnv, "rejected")
	out, errs, code := runConnector(t, a, "test", "aws")
	if code != 0 || !strings.HasPrefix(out, "AWS dev: failed: Error: Invalid username or password\nNot tried: stage, prod. ") ||
		!strings.Contains(out, "one more failed sign-in at the member's directory account. Tell the member to check them in Spark, under Connectors") || ran() != 1 {
		t.Fatalf("the test of every account while the directory rejects the password ran %d sign-ins: %q %q %d", ran(), out, errs, code)
	}
	// Asked for again, the account or all of them, nothing is run.
	out, errs, code = runConnector(t, a, "test", "aws", "dev")
	if code != 0 || !strings.HasPrefix(out, `AWS dev: failed: Spark did not run the test, which signs in to the account: the sign-in to AWS account "dev" was rejected at `) ||
		!strings.Contains(out, "Nothing was changed. Do not try again: tell the member") || ran() != 1 {
		t.Fatalf("the test of the rejected account, asked for again, ran %d sign-ins: %q %q %d", ran(), out, errs, code)
	}
	out, errs, code = runConnector(t, a, "test", "aws")
	if code != 0 || !strings.HasPrefix(out, "AWS dev: failed: Spark did not run the test") || !strings.Contains(out, "\nNot tried: stage, prod. ") || ran() != 1 {
		t.Fatalf("the test of every account, asked for again, ran %d sign-ins: %q %q %d", ran(), out, errs, code)
	}

	// The Test the member presses is run, and one that passes ends it.
	if got, err := a.TestConnectorCard("aws", "dev"); err != nil || got.OK || got.Message != "Error: Invalid username or password" || ran() != 2 {
		t.Fatalf("the member's test while the directory rejects the password: %+v %v, %d sign-ins", got, err, ran())
	}
	t.Setenv(mocktool.AWSPasswordEnv, "")
	if got, err := a.TestConnectorCard("aws", "dev"); err != nil || !got.OK {
		t.Fatalf("the member's test once the directory takes the password: %+v %v", got, err)
	}
	out, errs, code = runConnector(t, a, "test", "aws")
	if code != 0 || strings.Count(out, ": signed in as arn:aws:sts::") != 3 || strings.Contains(out, "Not tried") || ran() != 6 {
		t.Fatalf("the test of every account after the member's passed ran %d sign-ins: %q %q %d", ran(), out, errs, code)
	}
}

func TestWhatAProposalMayBe(t *testing.T) {
	a := connectorApp(t)
	refused := func(want string, args ...string) {
		t.Helper()
		_, errs, code := runConnector(t, a, append([]string{"propose"}, args...)...)
		if code == 0 || !strings.Contains(errs, want) {
			t.Errorf("%v: %q %d, want %q", args, errs, code, want)
		}
	}
	refused("name the connector")
	refused("no card nowhere", "jira", "--card", "nowhere", "url=https://x.example")
	refused("its cards are: main", "jira", "--card", "nowhere", "url=https://x.example")
	refused("has a card main already", "jira", "--add", "main")
	refused("no field link", "jira", "--card", "main", "link=https://x.example")
	refused("A card's fields go with --card", "jira", "url=https://x.example")
	refused("<field>=<value>", "jira", "--card", "main", "url")
	refused("not as an option", "jira", "--card", "main", "--url", "https://x.example")
	refused("one of --card, --add and --remove", "jira", "--card", "main", "--remove", "main")
	refused("is a switch", "jira", "jira_enabled=maybe")
	refused("one of gpt-5.4, gpt-6-luna", "image_analysis", "image_analysis_model=gpt-9")
	refused("from 30 to 300", "browserstack", "mobile_idle_timeout_seconds=5")
	refused("with commas between", "aws", "--card", "dev", "regions=mars-1")
	refused("--switch takes on or off", "jira", "--switch", "maybe")
	refused("no group defaults", "github", "--mode", "custom")
	// Confluence follows the group's defaults: its fields are not the member's.
	refused("--mode custom", "confluence", "--card", "wiki", "url=https://wiki.new.example")
	if len(a.ListConnectorProposals()) != 0 {
		t.Fatalf("something was proposed: %+v", a.ListConnectorProposals())
	}

	// The member's own from now on, and a field of it, in one proposal.
	// The main assistant is to say that the group's defaults are left: a
	// smaller model told the member of the address alone.
	if out, errs, code := runConnector(t, a, "propose", "confluence", "--mode", "custom", "--card", "wiki", "url=https://wiki.new.example"); code != 0 ||
		!strings.Contains(out, "the member's own settings in place of their group's defaults") ||
		!strings.Contains(out, "no longer their group's defaults: say that as well") {
		t.Fatalf("propose: %q %q", out, errs)
	}
	if _, err := a.SaveConnectorProposal(waiting(a)[0].ID, nil); err != nil {
		t.Fatal(err)
	}
	form := formOf(t, a, "confluence")
	if form.Mode != "custom" || cardOf(t, form, "wiki").Values["url"] != "https://wiki.new.example" || !cardOf(t, form, "wiki").Set["token"] {
		t.Fatalf("confluence, the member's own: %+v", form)
	}

	// A new card's name once more is the same card; another name is not.
	refused("the new card's name is what --add names", "jira", "--add", "ops", "name=other", "url=https://ops-jira.example")
	if out, errs, code := runConnector(t, a, "propose", "jira", "--add", "ops", "name=ops", "url=https://ops-jira.example"); code != 0 ||
		!strings.Contains(out, "a new card ops") {
		t.Fatalf("a new card named twice: %q %q", out, errs)
	}
	if err := a.DeclineConnectorProposal(waiting(a)[0].ID); err != nil {
		t.Fatal(err)
	}

	// A choice by its label, several choices, a number, and the switch on this computer.
	for _, args := range [][]string{
		{"browserstack", "mobile_default_platform=iOS", "mobile_idle_timeout_seconds=120"},
		{"aws", "--card", "dev", "regions=eu-west-1, us-east-1"},
		{"github", "--switch", "on"},
	} {
		if _, errs, code := runConnector(t, a, append([]string{"propose"}, args...)...); code != 0 {
			t.Fatalf("%v: %q", args, errs)
		}
	}
	list := waiting(a)
	if len(list) != 3 || list[0].Fields[0].Value != "ios" || list[0].Fields[0].To != "iOS" || list[0].Fields[0].Was != "Android" ||
		list[1].Fields[0].To != "eu-west-1, us-east-1" || list[2].Switch != "on" {
		t.Fatalf("the proposals: %+v", list)
	}
	for _, p := range list {
		if _, err := a.SaveConnectorProposal(p.ID, nil); err != nil {
			t.Fatalf("%s: %v", proposalWords(p.ConnectorProposal), err)
		}
	}
	bs := formOf(t, a, "browserstack")
	values := map[string]any{}
	for _, it := range bs.Items {
		values[it.Name] = it.Value
	}
	if values["mobile_default_platform"] != "ios" || values["mobile_idle_timeout_seconds"] != "120" || values["mobile_video"] != true {
		t.Errorf("browserstack after the save: %+v", values)
	}
	if got := valueText(cardOf(t, formOf(t, a, "aws"), "dev").Values["regions"]); got != "eu-west-1, us-east-1" {
		t.Errorf("the regions: %q", got)
	}
	on := false
	for _, c := range a.ToolsStatus().Connectors {
		on = on || (c.ID == "github" && c.On)
	}
	if !on {
		t.Error("GitHub is not switched on")
	}
	// In a turn that is not the member's alone nothing is proposed: turns_test.go, membersword_test.go.
}

// The demo's main assistant proposes a change when the member asks for one:
// the stand-in for a model runs efp connector from its shell, and the card
// that the page shows comes from there.
func TestTheDemosMainAssistantProposesAChangeToAConnector(t *testing.T) {
	a := scheduleApp(t) // a sandbox with the stand-in for OpenCode in it
	withPortal(t, a)
	h, err := a.hub("demo")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Connect(); err != nil {
		t.Fatal(err)
	}
	session, err := a.CreateSession("demo")
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := a.data().SetMain("demo", session.ID); err != nil || !ok {
		t.Fatalf("the main assistant: %v %v", ok, err)
	}
	asked := func(words string) store.ConnectorProposal {
		t.Helper()
		// The newest one: a second proposal to a card takes the first one's place.
		newest := func() string {
			if list := a.data().ConnectorProposals(); len(list) > 0 {
				return list[len(list)-1].ID
			}
			return ""
		}
		before := newest()
		if err := a.SendMessage("demo", session.ID, words, "", "", ""); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(60 * time.Second)
		for newest() == before && time.Now().Before(deadline) {
			time.Sleep(100 * time.Millisecond)
		}
		list := a.data().ConnectorProposals()
		if newest() == before {
			tr, _ := a.GetTranscript("demo", session.ID)
			for _, m := range tr.Messages {
				for _, p := range m.Parts {
					t.Logf("%s %s %s %s %s", m.Role, p.Type, p.Status, p.Summary, p.Text)
				}
			}
			t.Fatalf("%q: nothing was proposed", words)
		}
		// The turn is to be over before the next message goes in.
		for until := time.Now().Add(30 * time.Second); h.Standing(session.ID).Busy && time.Now().Before(until); {
			time.Sleep(50 * time.Millisecond)
		}
		return list[len(list)-1]
	}

	moved := asked("我们的 Jira 搬了，新地址是 https://jira.new.example。帮我把连接器改一下。")
	if moved.Connector != "jira" || moved.Card != "main" || moved.Session != session.ID || moved.State != store.ProposalWaiting ||
		len(moved.Fields) != 1 || moved.Fields[0].To != "https://jira.new.example" || !moved.KeepsSecret {
		t.Fatalf("proposed as %+v", moved)
	}
	if got := cardOf(t, formOf(t, a, "jira"), "main").Values["url"]; got != "https://jira.demo.example" {
		t.Fatalf("the address changed before the member saved it: %v", got)
	}

	// A token is asked for on the card: what the member wrote is in no proposal.
	token := asked("My Jira connector needs a new token: jtok-8842-zzkq-0091-mmxw.")
	if len(token.Asks) != 1 || token.Asks[0].Name != "token" || len(token.Fields) != 0 {
		t.Fatalf("proposed as %+v", token)
	}
	if kept, _ := json.Marshal(a.data().ConnectorProposals()); strings.Contains(string(kept), "jtok-8842") {
		t.Fatalf("the token is in a proposal: %s", kept)
	}
	// One proposal to a card: the second took the first one's place.
	if list := waiting(a); len(list) != 1 || list[0].ID != token.ID {
		t.Fatalf("waiting: %+v", list)
	}
}
