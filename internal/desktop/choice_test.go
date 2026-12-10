package desktop

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/bridge"
	"engineering-flow-platform-spark/internal/chat"
	"engineering-flow-platform-spark/internal/store"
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
	started := make(chan bridge.Spec, 1)
	exit := make(chan struct{})
	b, err := bridge.New(a, bridge.Options{Start: func(spec bridge.Spec) (int, func(), error) {
		started <- spec
		return 0, func() { <-exit }, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	a.bridge.Store(b)
	defer close(exit)
	defer b.Close()

	if err := b.Open(bridge.Target{Agent: "demo", Session: "ses_1"}, t.TempDir(), ""); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	w := bridge.NewClient(<-started)
	heard := make(chan [2]string, 16)
	go w.Listen(ctx, func(name string, data []byte) { heard <- [2]string{name, string(data)} }, func() {})
	deadline := time.Now().Add(5 * time.Second)
	for len(b.List().Open) == 0 && time.Now().Before(deadline) {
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

	if _, err := w.Call(ctx, "SetAgentEffort", raw("demo", " high ")); err != nil {
		t.Fatal(err)
	}
	if got := next("the level"); got != `{"name":"demo","effort":"high"}` {
		t.Fatalf("the level: %s", got)
	}
	if _, err := w.Call(ctx, "SetAgentModel", raw("demo", "p/b")); err != nil {
		t.Fatal(err)
	}
	if got := next("the model"); got != `{"name":"demo","model":"p/b"}` {
		t.Fatalf("the model: %s", got)
	}
	if agent, _ := st.Agent("demo"); agent.Model != "p/b" || agent.Effort != "high" {
		t.Fatalf("stored: %+v", agent)
	}
	// Back to the default: an empty level is told as such, not left out.
	if _, err := w.Call(ctx, "SetAgentEffort", raw("demo", "")); err != nil {
		t.Fatal(err)
	}
	if got := next("the default level"); got != `{"name":"demo","effort":""}` {
		t.Fatalf("the default level: %s", got)
	}
	if _, err := w.Call(ctx, "SetAgentEffort", raw("nobody", "low")); err == nil {
		t.Fatal("a level for an agent that does not exist was taken")
	}
	// A display name is told the same way, and so is going back to the name.
	if _, err := w.Call(ctx, "SetAgentTitle", raw("demo", " 账单助手 ")); err != nil {
		t.Fatal(err)
	}
	if got := next("the display name"); got != `{"name":"demo","title":"账单助手"}` {
		t.Fatalf("the display name: %s", got)
	}
	if _, err := w.Call(ctx, "SetAgentTitle", raw("demo", "")); err != nil {
		t.Fatal(err)
	}
	if got := next("the name again"); got != `{"name":"demo","title":""}` {
		t.Fatalf("the name again: %s", got)
	}
	if agent, _ := st.Agent("demo"); agent.Title != "" || agent.Model != "p/b" || len(agent.Titles) != 1 {
		t.Fatalf("stored: %+v", agent)
	}
}

// raw is values in JSON, as a page passes arguments.
func raw(values ...any) []json.RawMessage {
	out := []json.RawMessage{}
	for _, v := range values {
		data, _ := json.Marshal(v)
		out = append(out, data)
	}
	return out
}
