package desktop

// What a save of a proposed change to a connector does when a step of it does
// not go as the others: the Portal's answer of a level that is no success, a
// step that fails after another took hold, and settings of the member's own
// that the Portal brings back.

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"engineering-flow-platform-spark/internal/chat"
	"engineering-flow-platform-spark/internal/demo/fakeportal"
	"engineering-flow-platform-spark/internal/store"
	"engineering-flow-platform-spark/internal/usage"
)

// heldPortal stands between the app and the stand-in Portal: it keeps what
// the app sent to change a connector, and a test may answer such a request in
// the Portal's place or change what the Portal answered.
type heldPortal struct {
	next http.Handler

	mu sync.Mutex
	// instead answers a change in the Portal's place when it returns true.
	instead func(w http.ResponseWriter, r *http.Request) bool
	// answered may change the answer to a change the Portal stored.
	answered func(r *http.Request, answer map[string]any)
	sent     []string // each change as "PUT /path body"
}

func (h *heldPortal) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !strings.HasPrefix(r.URL.Path, "/api/desktop/connectors/") || r.Method == http.MethodGet {
		h.next.ServeHTTP(w, r)
		return
	}
	body, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(body))
	h.mu.Lock()
	h.sent = append(h.sent, r.Method+" "+r.URL.Path+" "+string(body))
	instead, answered := h.instead, h.answered
	h.mu.Unlock()
	if instead != nil && instead(w, r) {
		return
	}
	rec := httptest.NewRecorder()
	h.next.ServeHTTP(rec, r)
	out := rec.Body.Bytes()
	if answered != nil && rec.Code == http.StatusOK {
		answer := map[string]any{}
		if json.Unmarshal(out, &answer) == nil {
			answered(r, answer)
			out, _ = json.Marshal(answer)
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(rec.Code)
	_, _ = w.Write(out)
}

func (h *heldPortal) set(instead func(http.ResponseWriter, *http.Request) bool, answered func(*http.Request, map[string]any)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.instead, h.answered = instead, answered
}

// changes are the changes the app sent since the last call.
func (h *heldPortal) changes() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := h.sent
	h.sent = nil
	return out
}

// refusing answers the changes that match with a refusal of the Portal's.
func refusing(match func(*http.Request) bool, status int, detail string) func(http.ResponseWriter, *http.Request) bool {
	return func(w http.ResponseWriter, r *http.Request) bool {
		if !match(r) {
			return false
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]string{"detail": detail})
		return true
	}
}

// heldConnectorApp is connectorApp with the stand-in Portal in the test's hands.
func heldConnectorApp(t *testing.T) (*App, *heldPortal) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := st.Settings()
	s.Demo = true
	if err := st.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	a := &App{main: st, hubs: map[string]*chat.Hub{}, used: usage.Open(st.Dir(), Version, "windows-amd64")}
	t.Cleanup(a.resetTools)
	portal := fakeportal.New()
	portal.Keep = true
	held := &heldPortal{next: portal}
	srv := httptest.NewServer(held)
	t.Cleanup(srv.Close)
	a.demoPortalURL = srv.URL // the demo's Portal, before the first use of it
	if err := a.data().PutAgent(store.Agent{Name: "demo", Workspace: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.PortalSignIn(); err != nil {
		t.Fatal(err)
	}
	if ok, err := a.data().SetMain("demo", "ses_main"); err != nil || !ok {
		t.Fatalf("the main assistant: %v %v", ok, err)
	}
	return a, held
}

// proposed runs efp connector propose and returns the one proposal that waits.
func proposed(t *testing.T, a *App, args ...string) ConnectorProposalView {
	t.Helper()
	out, errs, code := runConnector(t, a, append([]string{"propose"}, args...)...)
	if code != 0 {
		t.Fatalf("propose %v: %q %q", args, out, errs)
	}
	list := waiting(a)
	if len(list) != 1 {
		t.Fatalf("propose %v: %d proposals wait: %+v", args, len(list), list)
	}
	return list[0]
}

func connectorOn(a *App, id string) bool {
	for _, c := range a.ToolsStatus().Connectors {
		if c.ID == id {
			return c.On
		}
	}
	return false
}

// The Portal answers a change it stored with a level: "error" is a change it
// stored and could not hand to its own assistants, and "warning" one that
// some of them did not take. Both are saved, and the proposal says so with
// the Portal's words; the switch on this computer is turned all the same.
func TestAnAnswerOfLevelErrorIsAChangeThePortalStored(t *testing.T) {
	a, portal := heldConnectorApp(t)
	const failed = "Saved, but handing the change to your assistants failed. Save again to retry."
	portal.set(nil, func(r *http.Request, answer map[string]any) {
		if r.Method == http.MethodPut {
			answer["level"], answer["message"] = "error", failed
		}
	})
	p := proposed(t, a, "jira", "--add", "ops", "url=https://ops.demo.example", "username=ops@demo.example", "--switch", "on")
	saved, err := a.SaveConnectorProposal(p.ID, map[string]string{"token": "typed-on-the-card"})
	if err != nil {
		t.Fatalf("a change the Portal stored was taken as one it refused: %v", err)
	}
	if saved.State != store.ProposalSaved || saved.Level != "error" || saved.Message != failed || saved.Card != "ops" || saved.Test != "jira" {
		t.Fatalf("saved as %+v", saved)
	}
	if card := cardOf(t, formOf(t, a, "jira"), "ops"); card.Values["url"] != "https://ops.demo.example" || !card.Set["token"] {
		t.Fatalf("the card on the Portal: %+v", card)
	}
	if len(waiting(a)) != 0 || !connectorOn(a, "jira") {
		t.Fatalf("after the save: %d wait, switched on %v", len(waiting(a)), connectorOn(a, "jira"))
	}
	if kept, _ := json.Marshal(a.data().ConnectorProposals()); strings.Contains(string(kept), "typed-on-the-card") {
		t.Fatalf("the credential was kept with the proposal: %s", kept)
	}

	// A warning of the switch to the group's settings, and a plain success.
	if _, err := a.SetConnectorMode("confluence", "custom"); err != nil {
		t.Fatal(err)
	}
	portal.set(nil, func(r *http.Request, answer map[string]any) {
		answer["level"], answer["message"] = "warning", "Restart failed for 1 assistant; restart it yourself."
	})
	p = proposed(t, a, "confluence", "--mode", "system")
	if saved, err = a.SaveConnectorProposal(p.ID, nil); err != nil || saved.State != store.ProposalSaved || saved.Level != "warning" ||
		saved.Message != "Restart failed for 1 assistant; restart it yourself." || formOf(t, a, "confluence").Mode != "system" {
		t.Fatalf("the group's settings again, with a warning: %+v %v", saved, err)
	}
	portal.set(nil, nil)
	p = proposed(t, a, "jira", "--card", "ops", "username=ops2@demo.example")
	if saved, err = a.SaveConnectorProposal(p.ID, nil); err != nil || saved.Level != "success" || saved.Message != "Saved." {
		t.Fatalf("a plain save: %+v %v", saved, err)
	}
	// The switch on this computer alone is no business of the Portal's.
	p = proposed(t, a, "jira", "--switch", "off")
	if saved, err = a.SaveConnectorProposal(p.ID, nil); err != nil || saved.Level != "success" || saved.Message != "" || connectorOn(a, "jira") {
		t.Fatalf("the switch alone: %+v %v", saved, err)
	}
}

// A change is saved in steps, and a step that fails after another took hold
// leaves a proposal that says what is left, not one that says all of it
// waits. Here the card and its password are on the Portal and the switch is
// not turned, since the stand-in's Nexus is not set up while its own Enabled
// is off: what waits is the switch, and a second Save sends the Portal
// nothing.
func TestASaveDoneInPartLeavesWhatIsLeft(t *testing.T) {
	a, portal := heldConnectorApp(t)
	p := proposed(t, a, "nexus", "--add", "main", "url=https://nexus.demo.example", "username=demo", "--switch", "on")
	portal.changes()
	_, err := a.SaveConnectorProposal(p.ID, map[string]string{"password": "typed-on-the-card"})
	if err == nil || err.Error() != "the change is saved on the EFP Portal, but the switch on this computer was not turned on: Nexus is not set up on the EFP Portal yet" {
		t.Fatalf("the save whose switch failed: %v", err)
	}
	if card := cardOf(t, formOf(t, a, "nexus"), "main"); card.Values["url"] != "https://nexus.demo.example" || !card.Set["password"] {
		t.Fatalf("the card on the Portal: %+v", card)
	}
	if sent := portal.changes(); len(sent) != 1 || !strings.HasPrefix(sent[0], "PUT /api/desktop/connectors/nexus ") {
		t.Fatalf("the Portal was sent %q", sent)
	}
	left := waiting(a)
	if len(left) != 1 || left[0].ID != p.ID || left[0].Switch != "on" || left[0].Card != "" || left[0].List != "" || left[0].CardDo != "" ||
		len(left[0].Fields) != 0 || len(left[0].Asks) != 0 || left[0].Mode != "" || left[0].Message != "Saved." || left[0].Level != "success" ||
		proposalWords(left[0].ConnectorProposal) != "Nexus: its switch on this computer turned on" {
		t.Fatalf("what is left of the proposal: %+v", left)
	}
	out, _, _ := runConnector(t, a, "show", "nexus")
	if !strings.Contains(out, "card main") || !strings.Contains(out, "Waiting for the member to save it on its card ("+p.ID+"): Nexus: its switch on this computer turned on\n") {
		t.Errorf("show after the save in part:\n%s", out)
	}
	// Saved again: the switch alone, with its own reason, and nothing out of date.
	if _, err := a.SaveConnectorProposal(p.ID, map[string]string{"password": "typed-on-the-card"}); err == nil || err.Error() != "Nexus is not set up on the EFP Portal yet" {
		t.Fatalf("the second save: %v", err)
	}
	if sent := portal.changes(); len(sent) != 0 {
		t.Fatalf("the second save sent the Portal %q", sent)
	}
	// Declined: what is turned down is the switch, and the card stays.
	if err := a.DeclineConnectorProposal(p.ID); err != nil {
		t.Fatal(err)
	}
	if rows := formOf(t, a, "nexus").lists()[0].Rows; len(rows) != 1 || len(waiting(a)) != 0 {
		t.Fatalf("after declining what was left: %d cards, %d wait", len(rows), len(waiting(a)))
	}

	// Once more with another card; then the member sets Nexus up, and the switch that waits is saved.
	p = proposed(t, a, "nexus", "--add", "second", "url=https://nexus2.demo.example", "--switch", "on")
	if _, err := a.SaveConnectorProposal(p.ID, map[string]string{"password": "typed-again"}); err == nil || !strings.Contains(err.Error(), "saved on the EFP Portal") {
		t.Fatalf("the save whose switch failed: %v", err)
	}
	if _, err := a.SaveConnector("nexus", map[string]any{"values": map[string]any{"nexus_enabled": true}}); err != nil {
		t.Fatal(err)
	}
	portal.changes()
	saved, err := a.SaveConnectorProposal(p.ID, nil)
	if err != nil || saved.State != store.ProposalSaved || saved.Switch != "on" || saved.Message != "Saved." || saved.Level != "success" || !connectorOn(a, "nexus") {
		t.Fatalf("the switch that was left, saved: %+v %v", saved, err)
	}
	if sent := portal.changes(); len(sent) != 0 || len(formOf(t, a, "nexus").lists()[0].Rows) != 2 {
		t.Fatalf("the save of the switch sent the Portal %q", sent)
	}
	if kept, _ := json.Marshal(a.data().ConnectorProposals()); strings.Contains(string(kept), "typed-") {
		t.Fatalf("a credential was kept with a proposal: %s", kept)
	}

	// A switch that fails with nothing before it leaves the proposal as it was.
	if _, err := a.SetToolConnector("nexus", false); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SaveConnector("nexus", map[string]any{"values": map[string]any{"nexus_enabled": false}}); err != nil {
		t.Fatal(err)
	}
	p = proposed(t, a, "nexus", "--switch", "on")
	if _, err := a.SaveConnectorProposal(p.ID, nil); err == nil || err.Error() != "Nexus is not set up on the EFP Portal yet" || len(waiting(a)) != 1 || waiting(a)[0].Switch != "on" {
		t.Fatalf("a switch alone that cannot be turned: %v, %+v", err, waiting(a))
	}
}

// Whose settings a connector uses and its form are two calls to the Portal.
// When the form does not follow the first, the first is put back: the member
// reads why nothing was saved, and nothing was. Before, Confluence was left on
// the member's own settings, the card went on waiting and Decline left it so.
func TestSettingsMadeTheMembersOwnArePutBackWhenTheFormIsRefused(t *testing.T) {
	a, portal := heldConnectorApp(t)
	mode := func() string { return formOf(t, a, "confluence").Mode }
	source := func() string {
		for _, c := range a.ToolsStatus().Connectors {
			if c.ID == "confluence" {
				return c.Source
			}
		}
		return ""
	}
	// A card with no name is what the Portal turns down.
	p := proposed(t, a, "confluence", "--mode", "custom", "--card", "wiki", "name=")
	portal.changes()
	if _, err := a.SaveConnectorProposal(p.ID, nil); err == nil || err.Error() != "Confluence instance 1 needs a name." {
		t.Fatalf("the save the Portal turned down: %v", err)
	}
	sent := portal.changes()
	if len(sent) != 3 || sent[0] != `POST /api/desktop/connectors/confluence/mode {"mode":"custom"}` || !strings.HasPrefix(sent[1], "PUT ") ||
		sent[2] != `POST /api/desktop/connectors/confluence/mode {"mode":"system"}` {
		t.Fatalf("the Portal was sent %q", sent)
	}
	if mode() != "system" || source() != "group" {
		t.Fatalf("after the refused save Confluence is %q, of the %s", mode(), source())
	}
	if left := waiting(a); len(left) != 1 || left[0].Mode != "custom" || left[0].Card != "wiki" || len(left[0].Fields) != 1 {
		t.Fatalf("the proposal after the refused save: %+v", left)
	}
	// One that is out of date after the switch is put back as well.
	p = proposed(t, a, "confluence", "--mode", "custom", "--card", "wiki", "url=https://wiki.new.example")
	stale := p.ConnectorProposal
	stale.ID, stale.Card, stale.Fields = "cstale", "gone", p.Fields
	if _, err := a.data().PutConnectorProposal(stale); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SaveConnectorProposal("cstale", nil); err == nil || !strings.Contains(err.Error(), "the card gone is no longer there") || mode() != "system" {
		t.Fatalf("the save that was out of date: %v, Confluence %q", err, mode())
	}
	if err := a.DeclineConnectorProposal("cstale"); err != nil {
		t.Fatal(err)
	}

	// The Portal takes the first and then neither the form nor the way back:
	// the member is told whose settings Confluence uses now.
	portal.set(refusing(func(r *http.Request) bool {
		return r.Method == http.MethodPut || portalSaid(portal, `{"mode":"system"}`)
	}, http.StatusBadGateway, ""), nil)
	_, err := a.SaveConnectorProposal(p.ID, nil)
	if err == nil || !strings.Contains(err.Error(), "the change was not saved (the EFP Portal answered 502 Bad Gateway), but Confluence uses your own settings now and not your group's defaults: putting that back failed.") {
		t.Fatalf("the save with no way back: %v", err)
	}
	if mode() != "custom" || len(waiting(a)) != 1 {
		t.Fatalf("after the save with no way back: Confluence %q, %d wait", mode(), len(waiting(a)))
	}
}

// portalSaid says whether the change the Portal was sent last has this body.
func portalSaid(h *heldPortal, body string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.sent) > 0 && strings.HasSuffix(h.sent[len(h.sent)-1], " "+body)
}

// A connector that follows the group's defaults shows the group's settings,
// and a proposal that makes it the member's own and changes a card of it is
// read against those. The Portal makes it the member's own from the group's
// values, or from settings the member had of their own before: those are
// not what the card shows, so the change is not laid over them and the
// group's are put back. Before, the new address went into the member's
// older card of the same name, whose other values and credential the card
// had not shown, or the save stopped as "out of date" with Confluence left
// on the older settings.
func TestSettingsOfTheMembersOwnFromBeforeAreNotChangedUnseen(t *testing.T) {
	a, portal := heldConnectorApp(t)
	mode := func() string { return formOf(t, a, "confluence").Mode }
	// ownOfBefore gives the member settings of their own for Confluence, one
	// card, and has it follow the group's again.
	ownOfBefore := func(card map[string]any) {
		t.Helper()
		if _, err := a.SetConnectorMode("confluence", "custom"); err != nil {
			t.Fatal(err)
		}
		body := map[string]any{"rows": map[string]any{"confluence": []any{map[string]any{"key": map[string]any{}, "values": card}}}}
		if _, err := a.SaveConnector("confluence", body); err != nil {
			t.Fatal(err)
		}
		if _, err := a.SetConnectorMode("confluence", "system"); err != nil {
			t.Fatal(err)
		}
	}
	const refused = "Confluence has your own settings from before, and they are not the group's that this card shows. " +
		"Nothing was changed. Open its settings to make it yours there"
	notChanged := func(what string, p ConnectorProposalView) {
		t.Helper()
		portal.changes()
		if _, err := a.SaveConnectorProposal(p.ID, nil); err == nil || err.Error() != refused {
			t.Fatalf("%s: the save: %v", what, err)
		}
		// Made the member's own and put back, and no form between the two.
		if sent := portal.changes(); len(sent) != 2 || !strings.HasSuffix(sent[0], `/mode {"mode":"custom"}`) || !strings.HasSuffix(sent[1], `/mode {"mode":"system"}`) {
			t.Fatalf("%s: the Portal was sent %q", what, sent)
		}
		if left := waiting(a); mode() != "system" || len(left) != 1 || left[0].Mode != "custom" {
			t.Fatalf("%s: Confluence is %q, and what waits is %+v", what, mode(), left)
		}
	}

	// The member's own card of before has another name.
	ownOfBefore(map[string]any{"enabled": true, "name": "docs", "url": "https://docs.old.example", "username": ""})
	p := proposed(t, a, "confluence", "--mode", "custom", "--card", "wiki", "url=https://wiki.new.example")
	if p.Fields[0].Was != "https://wiki.demo.example" || !p.KeepsSecret {
		t.Fatalf("read against the group's settings: %+v", p)
	}
	notChanged("another card", p)

	// It has the same name, and an address, a name to sign in with and a
	// token that are not the group's.
	ownOfBefore(map[string]any{"enabled": true, "name": "wiki", "url": "https://wiki.old.example", "username": "me@old.example", "token": "my-own-token"})
	notChanged("a card of the same name", p)
	if _, err := a.SetConnectorMode("confluence", "custom"); err != nil {
		t.Fatal(err)
	}
	if card := cardOf(t, formOf(t, a, "confluence"), "wiki"); card.Values["url"] != "https://wiki.old.example" || card.Values["username"] != "me@old.example" {
		t.Fatalf("the member's own card of before was changed: %+v", card)
	}

	// Confluence is the member's own by now: the proposal says otherwise.
	portal.changes()
	if _, err := a.SaveConnectorProposal(p.ID, nil); err == nil || err.Error() != "Confluence uses your own settings already: the proposal is out of date" {
		t.Fatalf("the save of a connector that is the member's own already: %v", err)
	}
	if sent := portal.changes(); len(sent) != 0 || mode() != "custom" {
		t.Fatalf("the Portal was sent %q, and Confluence is %q", sent, mode())
	}
	if err := a.DeclineConnectorProposal(p.ID); err != nil {
		t.Fatal(err)
	}

	// Made the member's own with nothing else changed: theirs of before come
	// back, as with Customize on the connector's page, and that is saved.
	if _, err := a.SetConnectorMode("confluence", "system"); err != nil {
		t.Fatal(err)
	}
	p = proposed(t, a, "confluence", "--mode", "custom")
	if saved, err := a.SaveConnectorProposal(p.ID, nil); err != nil || saved.State != store.ProposalSaved || mode() != "custom" ||
		cardOf(t, formOf(t, a, "confluence"), "wiki").Values["url"] != "https://wiki.old.example" {
		t.Fatalf("made the member's own alone: %+v %v", saved, err)
	}
}

// With no settings of their own from before, the group's values are what the
// member's own start from, and the change is laid over them.
func TestSettingsMadeTheMembersOwnStartFromTheGroups(t *testing.T) {
	a, portal := heldConnectorApp(t)
	p := proposed(t, a, "confluence", "--mode", "custom", "--card", "wiki", "url=https://wiki.new.example")
	portal.changes()
	saved, err := a.SaveConnectorProposal(p.ID, nil)
	if err != nil || saved.State != store.ProposalSaved || saved.Mode != "custom" || saved.Card != "wiki" {
		t.Fatalf("saved: %+v %v", saved, err)
	}
	if sent := portal.changes(); len(sent) != 2 || !strings.HasSuffix(sent[0], `/mode {"mode":"custom"}`) || !strings.HasPrefix(sent[1], "PUT ") {
		t.Fatalf("the Portal was sent %q", sent)
	}
	form := formOf(t, a, "confluence")
	if card := cardOf(t, form, "wiki"); form.Mode != "custom" || card.Values["url"] != "https://wiki.new.example" || !card.Set["token"] {
		t.Fatalf("Confluence, the member's own: %q %+v", form.Mode, card)
	}
}
