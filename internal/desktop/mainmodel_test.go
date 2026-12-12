package desktop

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/opencode"
	"engineering-flow-platform-spark/internal/store"
)

func TestWhichOfTheNamedModelsASandboxOffers(t *testing.T) {
	models := opencode.Models{Default: "p/small", Items: []opencode.Model{
		{ID: "o/large"}, {ID: "o/only"}, {ID: "p/small"}, {ID: "p/large"}, {ID: "q/large"}, {ID: "r/s/deep"}, {ID: "bare"}}}
	for _, c := range []struct {
		named []string
		want  string
	}{
		{nil, ""},
		{[]string{"p/large"}, "p/large"},
		{[]string{"p/newer", "q/large", "p/large"}, "q/large"}, // the first there is, in the order they were named
		{[]string{"p/newer"}, ""},
		// A model alone: whichever provider has it, the platform default's
		// provider before one that comes earlier in the menu.
		{[]string{"large"}, "p/large"},
		{[]string{"only"}, "o/only"},
		{[]string{"newer", "only"}, "o/only"},
		{[]string{"newer"}, ""},
		{[]string{"LARGE"}, "p/large"}, // as the sandbox spells it
		{[]string{"P/Large"}, "p/large"},
		{[]string{"q/newer", "large"}, "p/large"},
		// The model is all that follows the provider: a part of it is no name for it.
		{[]string{"deep"}, ""},
		{[]string{"s/deep"}, ""},
		{[]string{"r/s/deep"}, "r/s/deep"},
		{[]string{"p"}, ""},    // a provider is no model
		{[]string{"bare"}, ""}, // and an id without a provider names none
	} {
		if got := mainModelOf(models, c.named); got != c.want {
			t.Errorf("of %q: %q, want %q", c.named, got, c.want)
		}
	}
	// With no default to say which provider is the platform's: the menu's order.
	models.Default = ""
	if got := mainModelOf(models, []string{"large"}); got != "o/large" {
		t.Errorf("with no default: %q", got)
	}
}

// A build that names no model has GPT-6.1 Sol, and "none" is how a build
// says that a main assistant has the platform's default.
func TestWhatABuildNamesForTheMainAssistant(t *testing.T) {
	for build, want := range map[string]string{
		"":                             "gpt-6.1-sol",
		"  ":                           "gpt-6.1-sol",
		"none":                         "",
		" None ":                       "",
		"google-vertex/gemini-3.7-pro": "google-vertex/gemini-3.7-pro",
		"a/b,c":                        "a/b,c",
	} {
		if got := namedMainModel(build); got != want {
			t.Errorf("a build that names %q: %q, want %q", build, got, want)
		}
	}
	if DefaultMainModel != "gpt-6.1-sol" {
		t.Errorf("the default is %q", DefaultMainModel)
	}
	// The platform serves it through GitHub Copilot, and a sandbox that has
	// it from two providers gives the main assistant the platform's.
	const copilot, other = "github-copilot/gpt-6.1-sol", "openai/gpt-6.1-sol"
	menu := opencode.Models{Default: "github-copilot/gpt-6-luna", Items: []opencode.Model{{ID: other}, {ID: "github-copilot/gpt-6-luna"}, {ID: copilot}}}
	if got := mainModelOf(menu, []string{DefaultMainModel}); got != copilot {
		t.Errorf("the default in a sandbox of the platform's: %q", got)
	}
	menu.Default = "openai/gpt-6-luna"
	if got := mainModelOf(menu, []string{DefaultMainModel}); got != other {
		t.Errorf("the default in a sandbox whose default is another provider's: %q", got)
	}
	menu.Items = menu.Items[1:2]
	if got := mainModelOf(menu, []string{DefaultMainModel}); got != "" {
		t.Errorf("the default in a sandbox without it: %q", got)
	}
}

// What the pipelines let through as DESKTOP_MAIN_MODEL is what the app
// understands: the default itself, a model alone, "none", and nothing that
// could ride on the linker's command line.
func TestThePipelinesTakeWhatTheAppNames(t *testing.T) {
	jenkins, err := os.ReadFile(filepath.Join("..", "..", "Jenkinsfile"))
	if err != nil {
		t.Fatal(err)
	}
	mac, err := os.ReadFile(filepath.Join("..", "..", "tools", "mac", "release.sh"))
	if err != nil {
		t.Fatal(err)
	}
	// Jenkinsfile: if (!(model ==~ /<pattern>/)) {     release.sh: one='<pattern>'
	groovy := regexp.MustCompile(`model ==~ /(.+)/\)\) \{`).FindSubmatch(jenkins)
	one := regexp.MustCompile(`(?m)^  one='(.+)'$`).FindSubmatch(mac)
	if groovy == nil || one == nil {
		t.Fatalf("the pattern was not found: Jenkinsfile %v, release.sh %v", groovy != nil, one != nil)
	}
	patterns := map[string]*regexp.Regexp{
		"Jenkinsfile": regexp.MustCompile(`^(?:` + strings.ReplaceAll(string(groovy[1]), `\/`, `/`) + `)$`),
		"release.sh":  regexp.MustCompile(`^` + string(one[1]) + `(,` + string(one[1]) + `)*$`),
	}
	for name, pattern := range patterns {
		for _, ok := range []string{DefaultMainModel, noMainModel, "github-copilot/gpt-6.1-sol", "google-vertex/gemini-3.7-pro,gpt-6.1-sol", "openrouter/openai/gpt-6.1-sol", "a/b@2026:x"} {
			if !pattern.MatchString(ok) {
				t.Errorf("%s refuses %q", name, ok)
			}
		}
		for _, bad := range []string{"", "a b", "a/b -X main.PortalURL=x", `a/b"`, "a/b;c", "a/b,", ",a/b", "a/b$(c)", "/b", "a/"} {
			if pattern.MatchString(bad) {
				t.Errorf("%s takes %q", name, bad)
			}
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

	// A model alone is that model from whichever provider the sandbox has
	// it: of the two that offer Gemini 3.7 Pro, the platform default's; and
	// GPT-5.5, which only GitHub Copilot offers, from there.
	MainModel = "gemini-3.7-pro"
	if m := menu("lead"); m.Default != large || m.Platform != small {
		t.Fatalf("a model alone: %q, platform %q", m.Default, m.Platform)
	}
	if got := sent(); got != large {
		t.Fatalf("a model alone: Spark's own messages go to %q", got)
	}
	MainModel = "gpt-6.1-sol, gpt-5.5"
	if m := menu("lead"); m.Default != "github-copilot/gpt-5.5" || m.Platform != small {
		t.Fatalf("a model one provider has: %q, platform %q", m.Default, m.Platform)
	}
	if got := sent(); got != "github-copilot/gpt-5.5" {
		t.Fatalf("a model one provider has: Spark's own messages go to %q", got)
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

// The page sends a message with the model the member picked, and with none
// when they picked none: the main assistant's then goes to the model named
// for it, and another assistant's is left to the platform.
func TestTheMembersOwnMessageGoesToTheMainAssistantsModel(t *testing.T) {
	a, _, _ := mainApp(t)
	before := MainModel
	t.Cleanup(func() { MainModel = before })
	MainModel = "google-vertex/gemini-3.7-pro"
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "lead")
	connected(t, a, "hand")
	went := func(agent, picked string) string {
		t.Helper()
		made, err := a.CreateSession(agent)
		if err != nil {
			t.Fatal(err)
		}
		// The main assistant's conversation is the one it has: the message
		// looked for is the one that was not there before.
		mine := func() []string {
			var models []string
			if tr, err := a.GetTranscript(agent, made.ID); err == nil {
				for _, m := range tr.Messages {
					if m.Role == "user" {
						models = append(models, m.Model)
					}
				}
			}
			return models
		}
		before := len(mine())
		if err := a.SendMessage(agent, made.ID, "Say hello.", picked, "", ""); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(20 * time.Second)
		for {
			if now := mine(); len(now) > before {
				return now[len(now)-1]
			}
			if time.Now().After(deadline) {
				t.Fatalf("no message of the member's in %s's conversation", agent)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	if got := went("lead", ""); got != MainModel {
		t.Errorf("the member's message to the main assistant went to %q", got)
	}
	if got := went("lead", "github-copilot/gpt-5.5"); got != "github-copilot/gpt-5.5" {
		t.Errorf("with a model picked, it went to %q", got)
	}
	if got := went("hand", ""); got == MainModel {
		t.Errorf("another assistant's message went to the main assistant's model")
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
