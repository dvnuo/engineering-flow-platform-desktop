package main

import (
	"context"
	"net/http"
	"testing"
	"time"

	"engineering-flow-platform-desktop/internal/chat"
	"engineering-flow-platform-desktop/internal/store"
)

// A model or thinking level picked in a window of one conversation is told to
// every page, the main window's included, and the other choice of the agent
// is kept.
func TestAChoiceMadeInAWindowReachesEveryPage(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := st.PutAgent(store.Agent{Name: "demo", Workspace: t.TempDir(), Model: "p/a"}); err != nil {
		t.Fatal(err)
	}
	a := &App{main: st, hubs: map[string]*chat.Hub{}}
	b, err := newBridge(a, func(WindowsOpen) {})
	if err != nil {
		t.Fatal(err)
	}
	a.bridge.Store(b)
	started := make(chan windowSpec, 1)
	exit := make(chan struct{})
	b.start = func(spec windowSpec) (int, func(), error) {
		started <- spec
		return 0, func() { <-exit }, nil
	}
	defer close(exit)
	defer b.close()

	if err := b.open(WindowTarget{Agent: "demo", Session: "ses_1"}, t.TempDir(), ""); err != nil {
		t.Fatal(err)
	}
	spec := <-started
	heard := make(chan [2]string, 16)
	go func() {
		req, _ := http.NewRequest(http.MethodGet, spec.Bridge+"/events?id="+spec.ID, nil)
		req.Header.Set("Authorization", "Bearer "+spec.Secret)
		res, err := http.DefaultClient.Do(req)
		if err != nil || res.StatusCode != http.StatusOK {
			return
		}
		defer res.Body.Close()
		readEvents(res.Body, func(name string, data []byte) bool {
			heard <- [2]string{name, string(data)}
			return name != evWindowQuit
		})
	}()
	deadline := time.Now().Add(5 * time.Second)
	for len(b.list().Open) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	next := func(what string) string {
		t.Helper()
		for {
			select {
			case e := <-heard:
				if e[0] == evAgentChoice {
					return e[1]
				}
			case <-time.After(5 * time.Second):
				t.Fatalf("not told of %s", what)
			}
		}
	}

	w := &Window{ctx: context.Background(), spec: spec, http: &http.Client{}}
	if _, err := w.forward("SetAgentEffort", raw("demo", " high ")); err != nil {
		t.Fatal(err)
	}
	if got := next("the level"); got != `{"name":"demo","effort":"high"}` {
		t.Fatalf("the level: %s", got)
	}
	if _, err := w.forward("SetAgentModel", raw("demo", "p/b")); err != nil {
		t.Fatal(err)
	}
	if got := next("the model"); got != `{"name":"demo","model":"p/b"}` {
		t.Fatalf("the model: %s", got)
	}
	if agent, _ := st.Agent("demo"); agent.Model != "p/b" || agent.Effort != "high" {
		t.Fatalf("stored: %+v", agent)
	}
	// Back to the default: an empty level is told as such, not left out.
	if _, err := w.forward("SetAgentEffort", raw("demo", "")); err != nil {
		t.Fatal(err)
	}
	if got := next("the default level"); got != `{"name":"demo","effort":""}` {
		t.Fatalf("the default level: %s", got)
	}
	if _, err := w.forward("SetAgentEffort", raw("nobody", "low")); err == nil {
		t.Fatal("a level for an agent that does not exist was taken")
	}
}
