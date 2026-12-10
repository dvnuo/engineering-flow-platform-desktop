package desktop

import (
	"testing"

	"engineering-flow-platform-spark/internal/opencode"
	"engineering-flow-platform-spark/internal/store"
)

func TestWhichOfTheNamedModelsASandboxOffers(t *testing.T) {
	models := opencode.Models{Default: "p/small", Items: []opencode.Model{{ID: "p/small"}, {ID: "p/large"}, {ID: "q/large"}}}
	for _, c := range []struct {
		named []string
		want  string
	}{
		{nil, ""},
		{[]string{"p/large"}, "p/large"},
		{[]string{"p/newer", "q/large", "p/large"}, "q/large"}, // the first there is, in the order they were named
		{[]string{"p/newer"}, ""},
		{[]string{"large"}, ""}, // an id is the provider and the model
	} {
		if got := mainModelOf(models, c.named); got != c.want {
			t.Errorf("of %q: %q, want %q", c.named, got, c.want)
		}
	}
}

// The stand-in sandbox offers google-vertex/gemini-3.7-flash, which is the
// platform's default, google-vertex/gemini-3.7-pro and some of GitHub Copilot's.
func TestTheMainAssistantWorksWithTheModelNamedForIt(t *testing.T) {
	a, _, _ := mainApp(t)
	before := MainModel
	t.Cleanup(func() { MainModel = before })
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "lead")
	connected(t, a, "hand")
	const small, large = "google-vertex/gemini-3.7-flash", "google-vertex/gemini-3.7-pro"
	menu := func(agent string) ModelMenu {
		t.Helper()
		m, err := a.ListModels(agent)
		if err != nil {
			t.Fatal(err)
		}
		if len(m.Items) == 0 {
			t.Fatalf("%s is offered no model", agent)
		}
		return m
	}
	sent := func() string {
		t.Helper()
		agent, _ := a.data().Agent("lead")
		return a.modelFor(agent)
	}

	// None named: the main assistant has the platform's default like any other.
	MainModel = ""
	if m := menu("lead"); m.Default != small || m.Platform != "" {
		t.Fatalf("with none named: %q, platform %q", m.Default, m.Platform)
	}
	if got := sent(); got != "" {
		t.Fatalf("with none named, Spark's own messages go to %q", got)
	}

	// Named: it is the main assistant's default, and nobody else's. One the
	// sandbox does not offer is passed over.
	MainModel = " nowhere/else , " + large + ",github-copilot/gpt-5.5"
	if m := menu("lead"); m.Default != large || m.Platform != small {
		t.Fatalf("named: %q, platform %q", m.Default, m.Platform)
	}
	if m := menu("hand"); m.Default != small || m.Platform != "" {
		t.Fatalf("another assistant: %q, platform %q", m.Default, m.Platform)
	}
	if got := sent(); got != large {
		t.Fatalf("Spark's own messages go to %q", got)
	}

	// The member's pick stays theirs.
	if err := a.SetAgentModel("lead", small); err != nil {
		t.Fatal(err)
	}
	if got := sent(); got != small {
		t.Fatalf("with a model picked, Spark's own messages go to %q", got)
	}
	if err := a.SetAgentModel("lead", ""); err != nil {
		t.Fatal(err)
	}

	// None of the named is offered: the platform's default.
	MainModel = "nowhere/else"
	if m := menu("lead"); m.Default != small || m.Platform != "" {
		t.Fatalf("with none offered: %q, platform %q", m.Default, m.Platform)
	}
	if got := sent(); got != "" {
		t.Fatalf("with none offered, Spark's own messages go to %q", got)
	}

	// The platform's default named: nothing to tell apart.
	MainModel = small
	if m := menu("lead"); m.Default != small || m.Platform != "" {
		t.Fatalf("the default named: %q, platform %q", m.Default, m.Platform)
	}

	// No longer the main assistant: the platform's default again.
	MainModel = large
	if _, err := a.SetMainAssistant("", ""); err != nil {
		t.Fatal(err)
	}
	if m := menu("lead"); m.Default != small || m.Platform != "" {
		t.Fatalf("no longer the main assistant: %q, platform %q", m.Default, m.Platform)
	}
	agent, _ := a.data().Agent("lead")
	if got := a.modelFor(agent); got != "" {
		t.Fatalf("no longer the main assistant, Spark's own messages go to %q", got)
	}
	if got := a.modelFor(store.Agent{Name: "hand", Model: "p/x"}); got != "p/x" {
		t.Fatalf("another assistant's pick: %q", got)
	}
}

// What another assistant replies is sent into the main conversation by Spark,
// not by the page: that message goes to the main assistant's model too.
func TestAnErrandsReplyGoesToTheMainAssistantsModel(t *testing.T) {
	a, _, _ := mainApp(t)
	before := MainModel
	t.Cleanup(func() { MainModel = before })
	MainModel = "google-vertex/gemini-3.7-pro"
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "lead")
	if _, errs, code := runAssistant(t, a, "lead", "Say how the invoices are numbered.", "send", "hand"); code != 0 {
		t.Fatalf("send: %d %s", code, errs)
	}
	e := onlyErrand(t, a)
	waitErrand(t, a, e.ID, func(e store.Errand) bool { return e.Told })
	tr, err := a.GetTranscript("lead", a.MainAssistant().Session)
	if err != nil {
		t.Fatal(err)
	}
	seen := false
	for _, m := range tr.Messages {
		if m.Role != "user" {
			continue
		}
		seen = true
		if m.Model != MainModel {
			t.Errorf("the reply was sent to %q", m.Model)
		}
	}
	if !seen {
		t.Fatal("no message came into the main conversation")
	}
	// The other assistant keeps the platform's default.
	theirs, err := a.GetTranscript("hand", e.Session)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range theirs.Messages {
		if m.Role == "user" && m.Model == MainModel {
			t.Errorf("the errand itself was sent to the main assistant's model")
		}
	}
}
