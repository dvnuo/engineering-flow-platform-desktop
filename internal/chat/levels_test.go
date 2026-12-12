package chat

import (
	"context"
	"strings"
	"testing"

	"engineering-flow-platform-spark/internal/opencode"
)

func r(permission, pattern, action string) opencode.Rule {
	return opencode.Rule{Permission: permission, Pattern: pattern, Action: action}
}

func TestWildcardIsOpenCodes(t *testing.T) {
	for _, c := range []struct {
		s, pattern string
		want       bool
	}{
		{"git push origin main", "git push *", true},
		{"git push", "git push *", true}, // " *" at the end may match nothing
		{"git pushx", "git push *", false},
		{"ls", "ls *", true},
		{"GIT Status --short", "git status*", true},
		{`C:\work\a.go`, "C:/work/*", true},
		{"cat a > b", "*>*", true},
		{"rm -rf /", "ls *", false},
		{"a.md", "?.md", true},
		{"src/a.go", ".opencode/plans/*.md", false},
		{"x\ny", "x*", true},
	} {
		if got := Wildcard(c.s, c.pattern); got != c.want {
			t.Errorf("Wildcard(%q, %q) = %v", c.s, c.pattern, got)
		}
	}
}

// company stands for a company's configuration: everything allowed, some
// commands asked for, one denied.
var company = []opencode.Rule{
	r("*", "*", "allow"),
	r("bash", "git push *", "ask"), r("bash", "rm *", "ask"), r("bash", "aws *", "deny"),
}

var companyPlan = append(append([]opencode.Rule{}, company...), r("edit", "*", "deny"), r("edit", ".opencode/plans/*.md", "allow"))

func TestEachLevelDoesWhatItSays(t *testing.T) {
	type check struct{ permission, pattern, want string }
	for _, c := range []struct {
		level  Level
		checks []check
	}{
		{LevelPlan, []check{
			{"edit", "src/a.go", "deny"}, {"edit", ".opencode/plans/p.md", "allow"},
			{"bash", "ls -la", "allow"}, {"bash", "git status", "allow"}, {"bash", "npm test", "ask"},
			{"bash", "cat a > b", "ask"}, {"bash", "find . -delete", "ask"}, {"task", "general", "deny"}, {"webfetch", "https://x", "ask"},
			{"external_directory", "/home/agent/.local/share/opencode/plans/*", "allow"}, {"external_directory", "/etc/*", "ask"},
		}},
		{LevelAsk, []check{
			{"edit", "src/a.go", "ask"}, {"bash", "git diff", "allow"}, {"bash", "npm test", "ask"},
			{"webfetch", "https://x", "ask"}, {"external_directory", "/tmp/*", "ask"}, {"task", "general", "deny"},
		}},
		{LevelEdits, []check{
			{"edit", "src/a.go", "allow"}, {"bash", "npm test", "ask"}, {"bash", "head -5 a.txt", "allow"}, {"task", "general", "deny"},
		}},
		{LevelAuto, []check{
			{"edit", "src/a.go", "allow"}, {"bash", "npm test", "ask"}, {"bash", "rg foo", "allow"},
			{"webfetch", "https://x", "allow"}, {"external_directory", "/tmp/*", "ask"}, {"task", "general", "deny"},
		}},
		{LevelBypass, []check{
			{"edit", "src/a.go", "allow"}, {"bash", "npm test", "allow"}, {"webfetch", "https://x", "allow"},
			{"external_directory", "/tmp/*", "allow"}, {"task", "general", "allow"},
		}},
	} {
		base := company
		if c.level == LevelPlan {
			base = companyPlan
		}
		rules := RulesFor(c.level, base, nil, nil)
		// The company's rules hold at every level, bypass too.
		checks := append(c.checks, check{"bash", "git push origin main", "ask"}, check{"bash", "aws s3 ls", "deny"},
			check{"bash", "rm -rf build", "ask"}, check{"bash", "ls && git push", "allow"})
		for _, k := range checks {
			if got := Evaluate(k.permission, k.pattern, base, rules); got != k.want {
				t.Errorf("%s: %s %q = %s, want %s", c.level, k.permission, k.pattern, got, k.want)
			}
		}
	}
}

func TestALevelSetLaterDecidesOverAnEarlierOne(t *testing.T) {
	for _, from := range Levels {
		for _, to := range Levels {
			base := company
			if to == LevelPlan {
				base = companyPlan
			}
			both := append(RulesFor(from, company, nil, nil), RulesFor(to, base, nil, nil)...)
			alone := RulesFor(to, base, nil, nil)
			for _, k := range [][2]string{{"edit", "a.go"}, {"bash", "npm test"}, {"bash", "ls"}, {"webfetch", "u"},
				{"websearch", "q"}, {"external_directory", "/x/*"}, {"task", "general"}} {
				if a, b := Evaluate(k[0], k[1], base, both), Evaluate(k[0], k[1], base, alone); a != b {
					t.Errorf("%s then %s: %s %q = %s, alone %s", from, to, k[0], k[1], a, b)
				}
			}
		}
	}
}

func TestNoLevelLoosensTheCompanysRules(t *testing.T) {
	strict := []opencode.Rule{r("*", "*", "allow"), r("webfetch", "*", "deny"), r("edit", "*", "ask"), r("task", "*", "deny")}
	always := []opencode.Rule{r("bash", "git push *", "allow"), r("webfetch", "*", "allow"), r("bash", "npm *", "allow")}
	for _, l := range Levels {
		rules := RulesFor(l, strict, always, nil)
		for _, k := range [][3]string{{"webfetch", "https://x", "deny"}, {"task", "general", "deny"}} {
			if got := Evaluate(k[0], k[1], strict, rules); got != k[2] {
				t.Errorf("%s: %s = %s, want %s", l, k[0], got, k[2])
			}
		}
		if got := Evaluate("edit", "a.go", strict, rules); got == "allow" {
			t.Errorf("%s lets an edit through that the company asks for", l)
		}
		if got := Evaluate("bash", "git push origin", company, RulesFor(l, company, always, nil)); got != "ask" {
			t.Errorf("%s: always lets a push through the company asks for: %s", l, got)
		}
	}
	// What the member allowed always holds where the company allows it.
	if got := Evaluate("bash", "npm test", company, RulesFor(LevelAsk, company, always, nil)); got != "allow" {
		t.Errorf("always npm *: %s", got)
	}
	// The main assistant's own rules come last, at bypass too.
	if got := Evaluate("task", "general", company, RulesFor(LevelBypass, company, nil, []opencode.Rule{r("task", "*", "deny")})); got != "deny" {
		t.Errorf("main assistant at bypass: task %s", got)
	}
	// At bypass the company's own allowances hold even where it asks for the rest.
	careful := []opencode.Rule{r("*", "*", "ask"), r("bash", "npm test*", "allow")}
	rules := RulesFor(LevelBypass, careful, nil, nil)
	if a, b := Evaluate("bash", "npm test", careful, rules), Evaluate("bash", "make", careful, rules); a != "allow" || b != "ask" {
		t.Errorf("bypass under a careful company: npm test %s, make %s", a, b)
	}
}

func TestAskedByTheCompany(t *testing.T) {
	if !Asked(opencode.Permission{Tool: "bash", Patterns: []string{"ls", "git push origin"}}, company) {
		t.Error("a push the company asks for")
	}
	if Asked(opencode.Permission{Tool: "bash", Patterns: []string{"npm test"}}, company) {
		t.Error("npm test is the level's question, not the company's")
	}
	if !Asked(opencode.Permission{Tool: "doom_loop"}, nil) {
		t.Error("with no rules OpenCode asks")
	}
}

func TestParseVerdict(t *testing.T) {
	for in, want := range map[string]string{
		`{"decision":"allow","reason":"tests"}`:         "allow",
		"Sure.\n```json\n{\"decision\":\"block\"}\n```": "block",
		`{"decision":"maybe"}`:                          "ask",
		"I cannot tell":                                 "ask",
		`{"decision":"allow"} and {"decision":"block"}`: "ask",
	} {
		if got := parseVerdict(in).Decision; got != want {
			t.Errorf("parseVerdict(%q) = %s, want %s", in, got, want)
		}
	}
}

func (f *fixture) session(t *testing.T, id string) map[string]any {
	t.Helper()
	var out map[string]any
	if err := f.hub.oc.Do(context.Background(), "GET", "/session/"+id, nil, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func levelOf(info map[string]any) string {
	meta, _ := info["metadata"].(map[string]any)
	spark, _ := meta["spark"].(map[string]any)
	l, _ := spark["level"].(string)
	return l
}

func TestALevelIsKeptWithTheConversation(t *testing.T) {
	f := setup(t)
	s, _ := f.hub.CreateSession()
	if got := f.hub.LevelOf(s.ID); got != LevelAuto {
		t.Errorf("a new conversation's level: %s", got)
	}
	if err := f.hub.Send(s.ID, "hello there", "", "", "ask"); err != nil {
		t.Fatal(err)
	}
	info := f.session(t, s.ID)
	rules, _ := info["permission"].([]any)
	if levelOf(info) != "ask" || len(rules) == 0 {
		t.Fatalf("after a message at ask: level %q, %d rules", levelOf(info), len(rules))
	}
	f.rec.wait(t, 0, "the turn to end", idle(s.ID))
	if err := f.hub.Send(s.ID, "hello again", "", ""); err != nil {
		t.Fatal(err)
	}
	if again, _ := f.session(t, s.ID)["permission"].([]any); len(again) != len(rules) {
		t.Errorf("a message at the same level gave the rules again: %d, then %d", len(rules), len(again))
	}
	if err := f.hub.SetLevel(s.ID, "plan"); err != nil {
		t.Fatal(err)
	}
	if got := levelOf(f.session(t, s.ID)); got != "plan" {
		t.Errorf("after SetLevel: %q", got)
	}
	if err := f.hub.SetLevel(s.ID, "build"); err == nil {
		t.Error("an unknown level was taken")
	}
	// Read back from the server's list, as after Spark starts again.
	f.hub.Sessions()
	if got := f.hub.LevelOf(s.ID); got != LevelPlan {
		t.Errorf("read back: %s", got)
	}
	f.hub.Once = func(string) bool { return true }
	if err := f.hub.SetLevel(s.ID, "bypass"); err != ErrOwnRules {
		t.Errorf("a conversation with rules of its own: %v", err)
	}
	if got := f.hub.LevelOf(s.ID); got != "" {
		t.Errorf("a conversation with rules of its own has level %q", got)
	}
}

// waitTurn sends a message and waits for the turn to end or for a
// permission request to be shown; it returns the request, or the reply's
// last message.
func waitTurn(t *testing.T, f *fixture, sessionID, text, level string) (shown *PermissionRequest, last opencode.Message) {
	t.Helper()
	from := f.rec.count()
	if err := f.hub.Send(sessionID, text, "", "", level); err != nil {
		t.Fatal(err)
	}
	payload, _ := f.rec.wait(t, from, "a request or the end of the turn", func(name string, p any) bool {
		return name == EvPermission || idle(sessionID)(name, p)
	})
	if r, ok := payload.(PermissionRequest); ok {
		return &r, opencode.Message{}
	}
	tr, _ := f.hub.Transcript(sessionID)
	return nil, tr.Messages[len(tr.Messages)-1]
}

func pushPart(m opencode.Message) opencode.Part {
	for _, p := range m.Parts {
		if p.Type == "tool" && p.Summary == "git push origin HEAD" {
			return p
		}
	}
	return opencode.Part{}
}

func TestTheJudgeAnswersAtAuto(t *testing.T) {
	f := setup(t)
	s, _ := f.hub.CreateSession()

	shown, last := waitTurn(t, f, s.ID, "please push this judge-says-allow", "auto")
	if shown != nil || pushPart(last).Status != "completed" {
		t.Fatalf("allowed: shown %+v, push %+v", shown, pushPart(last))
	}
	var judged []string
	if err := f.hub.oc.Do(context.Background(), "GET", "/fake/judged", nil, &judged); err != nil || len(judged) != 1 {
		t.Fatalf("judged: %v, %v", judged, err)
	}
	if in := judged[0]; !strings.Contains(in, "please push this judge-says-allow") || !strings.Contains(in, "git push origin HEAD") ||
		!strings.Contains(in, "Write the reason in English.") ||
		strings.Contains(in, "src/server.go") {
		t.Errorf("the judge read: %s", in)
	}

	shown, last = waitTurn(t, f, s.ID, "please push this judge-says-block", "")
	if p := pushPart(last); shown != nil || p.Status != "error" || !strings.Contains(p.Output, "the fake judge read block") ||
		!strings.Contains(p.Output, "Spark's permission check stopped this action") {
		t.Fatalf("stopped: shown %+v, push %+v", shown, p)
	}

	for word, note := range map[string]string{"ask": "the fake judge read ask", "nothing": "no clear answer"} {
		shown, _ = waitTurn(t, f, s.ID, "please push this judge-says-"+word, "")
		if shown == nil || !strings.Contains(shown.Permission.Note, note) || shown.Permission.Verdict != "ask" || shown.Permission.Once {
			t.Fatalf("%s: shown %+v", word, shown)
		}
		before := f.rec.count()
		if err := f.hub.ReplyPermission(shown.Permission.ID, "reject"); err != nil {
			t.Fatal(err)
		}
		f.rec.wait(t, before, "the turn to end", idle(s.ID))
	}

	// After three stopped in a row, the member decides.
	f.hub.mu.Lock()
	f.hub.sess(s.ID).blocks = maxBlocks
	f.hub.mu.Unlock()
	shown, _ = waitTurn(t, f, s.ID, "please push this judge-says-block", "")
	if shown == nil {
		t.Fatal("the fourth request in a row was not put to the member")
	}
}

func TestTheCompanysQuestionsGoToTheMember(t *testing.T) {
	f := setup(t, "MOCKLOR_BASE_ASKS=git push *")
	for _, level := range []string{"auto", "bypass"} {
		s, _ := f.hub.CreateSession()
		shown, _ := waitTurn(t, f, s.ID, "please push this judge-says-allow", level)
		if shown == nil || !shown.Permission.ByBase || !shown.Permission.Once {
			t.Fatalf("%s: %+v", level, shown)
		}
		// "always" is answered once: OpenCode would keep it for every conversation.
		before := f.rec.count()
		if err := f.hub.ReplyPermission(shown.Permission.ID, "always"); err != nil {
			t.Fatal(err)
		}
		f.rec.wait(t, before, "the turn to end", idle(s.ID))
		again, _ := waitTurn(t, f, s.ID, "please push this judge-says-allow", "")
		if again == nil {
			t.Fatalf("%s: the second push was not asked about", level)
		}
		before = f.rec.count()
		if err := f.hub.ReplyPermission(again.Permission.ID, "reject"); err != nil {
			t.Fatal(err)
		}
		f.rec.wait(t, before, "the turn to end", idle(s.ID))
	}
	var judged []string
	_ = f.hub.oc.Do(context.Background(), "GET", "/fake/judged", nil, &judged)
	if len(judged) != 0 {
		t.Errorf("the judge was asked about the company's question: %v", judged)
	}
}

func TestAlwaysHoldsInTheConversationAlone(t *testing.T) {
	f := setup(t)
	s, _ := f.hub.CreateSession()
	shown, _ := waitTurn(t, f, s.ID, "please push this", "ask")
	if shown == nil || shown.Permission.Once {
		t.Fatalf("at ask: %+v", shown)
	}
	before := f.rec.count()
	if err := f.hub.ReplyPermission(shown.Permission.ID, "always"); err != nil {
		t.Fatal(err)
	}
	f.rec.wait(t, before, "the turn to end", idle(s.ID))
	if shown, last := waitTurn(t, f, s.ID, "please push this", ""); shown != nil || pushPart(last).Status != "completed" {
		t.Fatalf("the same conversation asked again: %+v", shown)
	}
	other, _ := f.hub.CreateSession()
	shown, _ = waitTurn(t, f, other.ID, "please push this", "ask")
	if shown == nil {
		t.Fatal("what was allowed always in one conversation held in another")
	}
	// A level that allows what waits answers it.
	from := f.rec.count()
	if err := f.hub.SetLevel(other.ID, "bypass"); err != nil {
		t.Fatal(err)
	}
	f.rec.wait(t, from, "the request to be answered", func(name string, p any) bool {
		r, ok := p.(PermissionResolved)
		return name == EvPermissionResolved && ok && r.ID == shown.Permission.ID
	})
	f.rec.wait(t, from, "the turn to end", idle(other.ID))
	tr, _ := f.hub.Transcript(other.ID)
	if p := pushPart(tr.Messages[len(tr.Messages)-1]); p.Status != "completed" {
		t.Errorf("after bypass: %+v", p)
	}
}

// OpenCode's plan_exit, approved, sends the next message to the build agent
// by itself: the conversation leaves the plan level. A switch to the plan
// agent made elsewhere takes it to the plan level.
func TestTheLevelFollowsOpenCodesOwnSwitch(t *testing.T) {
	f := setup(t)
	s, _ := f.hub.CreateSession()
	if _, last := waitTurn(t, f, s.ID, "hello there", "plan"); last.ID == "" {
		t.Fatal("no reply")
	}
	if got := f.hub.LevelOf(s.ID); got != LevelPlan {
		t.Fatalf("Spark's own message at plan changed the level to %s", got)
	}
	ctx := context.Background()
	for _, c := range []struct {
		agent string
		want  Level
	}{{"build", DefaultLevel}, {"plan", LevelPlan}} {
		from := f.rec.count()
		if err := f.hub.oc.PromptParts(ctx, s.ID, []map[string]any{{"type": "text", "text": "hello again"}}, "", "", c.agent); err != nil {
			t.Fatal(err)
		}
		f.rec.wait(t, from, "the level to follow "+c.agent, func(name string, p any) bool {
			u, ok := p.(SessionUpdate)
			return name == EvSession && ok && u.Session.ID == s.ID && u.Session.Level == string(c.want)
		})
		f.rec.wait(t, from, "the turn to end", idle(s.ID))
	}
}

func TestTheJudgesModel(t *testing.T) {
	offer := func(ids ...string) opencode.Models {
		var m opencode.Models
		for _, id := range ids {
			provider, _, _ := strings.Cut(id, "/")
			m.Items = append(m.Items, opencode.Model{ID: id, Provider: provider})
		}
		return m
	}
	openai := offer("openai/gpt-6.1-sol", "openai/gpt-5-luna", "openai/gpt-6-luna", "openai/gpt-6-luna-flex", "openai/gpt-6-mini", "google/gemini-3.7-flash", "copilot/gpt-6-luna")
	marked := offer("openai/gpt-6.1-sol", "openai/gpt-9-luna", "openai/gpt-10-luna")
	marked.Items[2].Latest = true
	for _, c := range []struct {
		name              string
		models            opencode.Models
		used, small, want string
	}{
		{"a GPT conversation is checked on its provider's newest luna", openai, "openai/gpt-6.1-sol", "", "openai/gpt-6-luna"},
		{"before the configuration's small model", openai, "openai/gpt-6.1-sol", "openai/gpt-6-mini", "openai/gpt-6-luna"},
		{"the newest OpenCode marks, whatever its name sorts as", marked, "openai/gpt-6.1-sol", "", "openai/gpt-10-luna"},
		{"luna of the conversation's own provider", openai, "copilot/gpt-5.5", "", "copilot/gpt-6-luna"},
		{"the server's default model counts when the conversation has none", opencode.Models{Default: "openai/gpt-6.1-sol", Items: openai.Items}, "", "", "openai/gpt-6-luna"},
		{"a GPT provider with no luna: the small model", offer("azure/gpt-6.1-sol", "azure/gpt-6-nano"), "azure/gpt-6.1-sol", "azure/gpt-6-nano", "azure/gpt-6-nano"},
		{"another model: the small model", openai, "google/gemini-3.7-pro", "openai/gpt-6-mini", "openai/gpt-6-mini"},
		{"another model, no small model: a small one of its provider", openai, "google/gemini-3.7-pro", "", "google/gemini-3.7-flash"},
		{"nothing smaller: the conversation's own", offer("anthropic/x-large"), "anthropic/x-large", "", "anthropic/x-large"},
	} {
		if got := pickJudgeModel(c.models, c.used, c.small); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
