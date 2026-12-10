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
