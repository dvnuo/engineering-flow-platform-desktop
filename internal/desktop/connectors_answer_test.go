package desktop

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/chat"
	"engineering-flow-platform-spark/internal/demo/fakeportal"
	"engineering-flow-platform-spark/internal/store"
	"engineering-flow-platform-spark/internal/usage"
)

// gatedPortal is the stand-in Portal with each change to a connector held
// until the test lets it through, as a slow Portal holds it.
type gatedPortal struct {
	next    http.Handler
	arrived chan string   // a change has come, by its path
	pass    chan struct{} // closed: the changes go through
	changes atomic.Int32
}

func (g *gatedPortal) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/desktop/connectors/") && r.Method != http.MethodGet {
		g.changes.Add(1)
		g.arrived <- r.Method + " " + r.URL.Path
		<-g.pass
	}
	g.next.ServeHTTP(w, r)
}

// gatedConnectorApp is connectorApp with its Portal's changes held.
func gatedConnectorApp(t *testing.T) (*App, *gatedPortal) {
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
	gate := &gatedPortal{next: portal, arrived: make(chan string, 8), pass: make(chan struct{})}
	srv := httptest.NewServer(gate)
	// Last: what is held goes before the server waits for it.
	t.Cleanup(srv.Close)
	t.Cleanup(func() {
		select {
		case <-gate.pass:
		default:
			close(gate.pass)
		}
	})
	a.demoPortalURL = srv.URL
	if err := a.data().PutAgent(store.Agent{Name: "demo", Workspace: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.PortalSignIn(); err != nil {
		t.Fatal(err)
	}
	if ok, err := a.data().SetMain("demo", "ses_main"); err != nil || !ok {
		t.Fatalf("the main assistant: %v %v", ok, err)
	}
	return a, gate
}

// A save that is still with the Portal holds its proposal: a second save
// (the card shown in a second window, or shown again) and a decline are
// refused, and the change goes to the Portal once.
func TestAProposalIsSavedOnceWhileItsSaveIsWithThePortal(t *testing.T) {
	a, gate := gatedConnectorApp(t)
	if _, errs, code := runConnector(t, a, "propose", "jira", "--card", "main", "url=https://jira.new.example"); code != 0 {
		t.Fatal(errs)
	}
	list := waiting(a)
	if len(list) != 1 {
		t.Fatalf("the proposals: %+v", a.ListConnectorProposals())
	}
	id := list[0].ID

	type result struct {
		view ConnectorProposalView
		err  error
	}
	first, second := make(chan result, 1), make(chan result, 1)
	go func() {
		v, err := a.SaveConnectorProposal(id, nil)
		first <- result{v, err}
	}()
	select {
	case <-gate.arrived:
	case <-time.After(30 * time.Second):
		t.Fatal("the first save did not reach the Portal")
	}

	go func() {
		v, err := a.SaveConnectorProposal(id, nil)
		second <- result{v, err}
	}()
	select {
	case r := <-second:
		if !errors.Is(r.err, errProposalAnswering) {
			t.Errorf("a second save while the first is with the Portal: %+v %v", r.view.State, r.err)
		}
	case path := <-gate.arrived:
		t.Errorf("a second save went to the Portal while the first was there: %s", path)
	case <-time.After(10 * time.Second):
		t.Error("the second save neither was refused nor reached the Portal")
	}
	if err := a.DeclineConnectorProposal(id); !errors.Is(err, errProposalAnswering) {
		t.Errorf("a decline while the save is with the Portal: %v", err)
	}

	close(gate.pass)
	r := <-first
	if r.err != nil || r.view.State != store.ProposalSaved {
		t.Fatalf("the first save: %+v %v", r.view, r.err)
	}
	if n := gate.changes.Load(); n != 1 {
		t.Errorf("the change went to the Portal %d times", n)
	}
	if got := cardOf(t, formOf(t, a, "jira"), "main").Values["url"]; got != "https://jira.new.example" {
		t.Errorf("the card after the save: %v", got)
	}
	// Answered, the proposal is no longer held: a save says it is answered,
	// and a decline changes nothing.
	if _, err := a.SaveConnectorProposal(id, nil); err == nil || errors.Is(err, errProposalAnswering) {
		t.Errorf("a save of the saved proposal: %v", err)
	}
	if err := a.DeclineConnectorProposal(id); errors.Is(err, errProposalAnswering) {
		t.Errorf("a decline of the saved proposal: %v", err)
	}
	if p, _ := a.data().ConnectorProposal(id); p.State != store.ProposalSaved {
		t.Errorf("the proposal after all: %s", p.State)
	}
}
