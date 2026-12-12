package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/chat"
	"engineering-flow-platform-spark/internal/hosttools"
	"engineering-flow-platform-spark/internal/opencode"
	"engineering-flow-platform-spark/internal/schedule"
	"engineering-flow-platform-spark/internal/store"
)

// mainApp is an app on the stand-ins with two running assistants, each over a
// project folder of its own: "lead", which the tests make the main one, and
// "hand". The errands are followed until the test ends.
func mainApp(t *testing.T) (a *App, lead, hand string) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	lead, hand = t.TempDir(), t.TempDir()
	// In this order every time: the list of assistants is in the order they were made.
	for _, agent := range []store.Agent{{Name: "lead", Workspace: lead}, {Name: "hand", Workspace: hand}} {
		if err := st.PutAgent(agent); err != nil {
			t.Fatal(err)
		}
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SaveSettings(store.Settings{LorPath: self}); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	t.Setenv(mockEnv, "1") // what this test starts as lor is the stand-in
	t.Setenv("MOCKLOR_HOME", home)
	state, _ := json.Marshal(map[string]any{"sandboxes": map[string]any{
		"lead": map[string]any{"workspace": lead, "state": "running"},
		"hand": map[string]any{"workspace": hand, "state": "running"},
	}})
	if err := os.WriteFile(filepath.Join(home, "state.json"), state, 0o600); err != nil {
		t.Fatal(err)
	}
	a = &App{main: st, hubs: map[string]*chat.Hub{}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		a.watchErrands(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
		a.runGen.Add(1)
		// A successful send returns before startErrand has even acquired
		// its hub. Let registered starts finish before disconnecting the
		// hubs, or a late start can write .spark while TempDir removes it.
		deadline := time.Now().Add(90 * time.Second)
		for {
			a.errandMu.Lock()
			starting := len(a.errandStarts)
			a.errandMu.Unlock()
			if starting == 0 {
				break
			}
			if time.Now().After(deadline) {
				t.Errorf("%d errands still starting during cleanup", starting)
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		a.mu.Lock()
		hubs := a.hubs
		a.mu.Unlock()
		for _, h := range hubs {
			h.Disconnect()
		}
	})
	return a, lead, hand
}

// runAssistant runs efp assistant as the named assistant would, from its project.
func runAssistant(t *testing.T, a *App, as, stdin string, args ...string) (string, string, int) {
	t.Helper()
	agent, _ := a.data().Agent(as)
	var out, errs bytes.Buffer
	call := hosttools.BuiltinCall{Args: args, Dir: agent.Workspace, Workspace: agent.Workspace, Stdout: &out, Stderr: &errs}
	if stdin != "" {
		call.Stdin = strings.NewReader(stdin)
	}
	code := a.assistantBuiltin(as).Run(context.Background(), call)
	return out.String(), errs.String(), code
}

// connected starts an assistant and waits until it is ready.
func connected(t *testing.T, a *App, name string) *chat.Hub {
	t.Helper()
	h, err := a.hub(name)
	if err != nil {
		t.Fatal(err)
	}
	if err := hubReady(context.Background(), h); err != nil {
		t.Fatal(err)
	}
	return h
}

// waitErrand waits for an errand to be as wanted.
func waitErrand(t *testing.T, a *App, id string, as func(store.Errand) bool) store.Errand {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	var last store.Errand
	for time.Now().Before(deadline) {
		if e, ok := a.data().Errand(id); ok {
			last = e
			if as(e) {
				return e
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("the errand did not get there: %+v", last)
	return last
}

func onlyErrand(t *testing.T, a *App) store.Errand {
	t.Helper()
	list := a.data().Errands()
	if len(list) != 1 {
		t.Fatalf("%d errands: %+v", len(list), list)
	}
	return list[0]
}

// said is the text of the member's side of a conversation: what was sent into it.
func said(t *testing.T, a *App, agent, session string) string {
	t.Helper()
	tr, err := a.GetTranscript(agent, session)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, m := range tr.Messages {
		if m.Role != "user" {
			continue
		}
		for _, p := range m.Parts {
			b.WriteString(p.Text)
			b.WriteString("\n")
		}
	}
	return b.String()
}

func TestOnlyTheMainAssistantHandsWorkOver(t *testing.T) {
	a, lead, _ := mainApp(t)
	if a.assistantBuiltin("lead").Listed() {
		t.Fatal("efp assistant is listed with no main assistant")
	}
	if _, errs, code := runAssistant(t, a, "lead", "", "list"); code == 0 || !strings.Contains(errs, "main assistant") {
		t.Fatalf("an assistant that is not the main one listed the others: %d %q", code, errs)
	}
	connected(t, a, "lead")
	tools := filepath.Join(lead, chat.FolderName, hosttools.ToolsFile)
	if note, _ := os.ReadFile(tools); strings.Contains(string(note), "efp assistant") || strings.Contains(string(note), "main assistant") {
		t.Fatalf("an assistant that is not the main one is told of it:\n%s", note)
	}

	if _, err := a.SetMainAssistant("nobody", ""); err == nil {
		t.Fatal("an assistant that is not there was made the main one")
	}
	view, err := a.SetMainAssistant("lead", "")
	if err != nil || view.Name != "lead" || view.Session != "" {
		t.Fatalf("made the main one as %+v, %v", view, err)
	}
	if !a.assistantBuiltin("lead").Listed() || a.assistantBuiltin("hand").Listed() {
		t.Fatal("efp assistant is not the main assistant's alone")
	}
	// A connected assistant is told at once: the file is read on every turn.
	note, _ := os.ReadFile(tools)
	if !strings.Contains(string(note), "`efp assistant`") || !strings.Contains(string(note), "# You are the member's main assistant") {
		t.Fatalf("the main assistant is not told of its part:\n%s", note)
	}
	out, errs, code := runAssistant(t, a, "lead", "", "list")
	if code != 0 || !strings.Contains(out, "hand  ") || strings.Contains(out, "lead  ") {
		t.Fatalf("list: %d %q %q", code, out, errs)
	}
	if list := a.ListAgents(); len(list.Agents) < 2 || !list.Agents[0].Main || list.Agents[1].Main {
		t.Fatalf("the list of assistants marks %+v", list.Agents)
	}

	// Another assistant made the main one takes the part over.
	if _, err := a.SetMainAssistant("hand", ""); err != nil {
		t.Fatal(err)
	}
	if a.assistantBuiltin("lead").Listed() || !a.isMain("hand") || a.isMain("lead") {
		t.Fatal("two main assistants, or the wrong one")
	}
	if note, _ := os.ReadFile(tools); strings.Contains(string(note), "main assistant") {
		t.Fatalf("an assistant that was the main one is still told so:\n%s", note)
	}
	if view, err := a.SetMainAssistant("", ""); err != nil || view.Name != "" || a.isMain("hand") {
		t.Fatalf("leaving none: %+v, %v", view, err)
	}
}

// The note names the other assistants, so that the main assistant does not
// have to run a command to learn that there is one for a project the member
// speaks of; and it follows the list of assistants.
func TestTheMainAssistantIsToldWhoTheOthersAre(t *testing.T) {
	a, lead, hand := mainApp(t)
	if err := os.WriteFile(filepath.Join(hand, "README.md"), []byte("# Billing `service`\n\nInvoices.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "lead")
	tools := filepath.Join(lead, chat.FolderName, hosttools.ToolsFile)
	told := func() string {
		note, err := os.ReadFile(tools)
		if err != nil {
			t.Fatal(err)
		}
		_, others, _ := strings.Cut(string(note), "## The member's other assistants")
		return others
	}
	others := told()
	// The part on the other assistants is the last: the paragraph on Spark's
	// folder comes before the main assistant's part.
	if note, _ := os.ReadFile(tools); strings.Contains(others, "# Spark's own folder") ||
		strings.Index(string(note), "# Spark's own folder") > strings.Index(string(note), "# You are the member's main assistant") {
		t.Errorf("the paragraph on Spark's folder is not before the main assistant's part:\n%s", note)
	}
	// The other assistant by its name, its folder and what its README says, in that project's own words and no code of them.
	for _, want := range []string{"- `hand`, for the project folder " + hand, "(its README begins “Billing 'service': Invoices.”)", "is one of theirs"} {
		if !strings.Contains(others, want) {
			t.Errorf("the main assistant is not told %q in:\n%s", want, others)
		}
	}
	if strings.Contains(others, "`lead`") {
		t.Errorf("the main assistant is listed among the others:\n%s", others)
	}
	// It is not told of another assistant's part.
	connected(t, a, "hand")
	if note, _ := os.ReadFile(filepath.Join(hand, chat.FolderName, hosttools.ToolsFile)); strings.Contains(string(note), "## The member's other assistants") {
		t.Errorf("an assistant that is not the main one is told of the others:\n%s", note)
	}
	// An assistant that goes, goes from the note at once.
	if err := a.RemoveAgent("hand", false); err != nil {
		t.Fatal(err)
	}
	if others := told(); strings.Contains(others, "`hand`") || !strings.Contains(others, "There is none yet") {
		t.Errorf("with no other assistant left the main one is told:\n%s", others)
	}
}

func TestAnErrandComesBackToTheMainConversation(t *testing.T) {
	a, lead, hand := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "lead")
	if err := os.MkdirAll(filepath.Join(lead, "notes"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lead, "notes", "brief.md"), []byte("what the member wants"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hand, "README.md"), []byte("# Billing service\n\nInvoices.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, _, _ := runAssistant(t, a, "lead", "", "list"); !strings.Contains(out, "its README begins: Billing service") ||
		!strings.Contains(out, "stopped: Spark starts it") {
		t.Fatalf("list: %q", out)
	}

	out, errs, code := runAssistant(t, a, "lead", "", "send", "hand", "Look at how the invoices are numbered\nand say where.",
		"--title", "Invoice numbers", "--file", "notes/brief.md")
	if code != 0 {
		t.Fatalf("send: %d %s", code, errs)
	}
	e := onlyErrand(t, a)
	if e.From != "lead" || e.Agent != "hand" || e.Title != "Invoice numbers" || e.Turns != 1 || e.Told {
		t.Fatalf("handed over as %+v", e)
	}
	if !strings.Contains(out, e.ID) || !strings.Contains(out, "do not wait") {
		t.Fatalf("the main assistant was told %q", out)
	}

	e = waitErrand(t, a, e.ID, func(e store.Errand) bool { return e.Told })
	if e.State != store.ErrandDone || e.Session == "" || e.Reply == "" || e.Ended.IsZero() {
		t.Fatalf("the errand ended as %+v", e)
	}
	// The other assistant got the words, whose they are, and the file in its own project.
	if data, err := os.ReadFile(filepath.Join(hand, "uploads", "brief.md")); err != nil || string(data) != "what the member wants" {
		t.Fatalf("the file in the other assistant's project: %q, %v", data, err)
	}
	theirs := said(t, a, "hand", e.Session)
	for _, want := range []string{"Look at how the invoices are numbered", "main assistant “lead”", "/workspace/uploads/brief.md"} {
		if !strings.Contains(theirs, want) {
			t.Errorf("the other assistant was not sent %q in:\n%s", want, theirs)
		}
	}
	list, err := a.ListSessions("hand")
	if err != nil {
		t.Fatal(err)
	}
	title := ""
	for _, s := range list.Sessions {
		if s.ID == e.Session {
			title = s.Title
		}
	}
	if title != "lead · Invoice numbers" {
		t.Fatalf("the errand's conversation is called %q", title)
	}

	// The reply came into the main assistant's one conversation, marked.
	main := a.MainAssistant()
	if main.Session == "" {
		t.Fatal("the main assistant got no conversation for the reply")
	}
	ours := said(t, a, "lead", main.Session)
	for _, want := range []string{"Errand " + e.ID + " “Invoice numbers” is done", e.Reply[:40], "Sent by Spark for the assistant “hand”", "efp assistant fetch " + e.ID} {
		if !strings.Contains(ours, want) {
			t.Errorf("the main assistant was not told %q in:\n%s", want, ours)
		}
	}
	// What the other assistant said is folded under that message, under its
	// name: the message itself is the one line of what came of it.
	tr, err := a.GetTranscript("lead", main.Session)
	if err != nil {
		t.Fatal(err)
	}
	var shown, folded, called string
	var marked *opencode.ErrandMark
	for _, m := range tr.Messages {
		for _, p := range m.Parts {
			switch {
			case m.Role == "user" && p.Type == "text":
				shown += p.Text
				if p.Errand != nil {
					marked = p.Errand
				}
			case m.Role == "user" && p.Type == "note":
				folded += p.Text
				called = p.Title
			}
		}
	}
	if strings.Contains(shown, e.Reply[:40]) || !strings.Contains(folded, e.Reply[:40]) || called != "What hand replied" {
		t.Fatalf("the reply is not folded under the message: shown %q, folded %q under %q", shown, folded, called)
	}
	// And the message is marked as what came of the errand, for the
	// conversation to draw it as that and not as the member's words.
	if want := (opencode.ErrandMark{ID: e.ID, Agent: "hand", Title: "Invoice numbers", State: "done"}); marked == nil || *marked != want {
		t.Fatalf("the message is marked %+v, want %+v", marked, want)
	}
	if out, _, _ := runAssistant(t, a, "lead", "", "status"); !strings.Contains(out, e.ID+"  Invoice numbers") || !strings.Contains(out, "; done") {
		t.Fatalf("status: %q", out)
	}
	if out, _, _ := runAssistant(t, a, "lead", "", "show", e.ID); !strings.Contains(out, "reply:") {
		t.Fatalf("show: %q", out)
	}

	// What the other assistant made is copied over on request, and nothing from outside its project.
	if err := os.MkdirAll(filepath.Join(hand, "out"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hand, "out", "numbers.md"), []byte("INV-1"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, errs, code = runAssistant(t, a, "lead", "", "fetch", e.ID, "/workspace/out/numbers.md", "out")
	if code != 0 || !strings.Contains(out, "/workspace/uploads/numbers.md\n") || !strings.Contains(out, "/workspace/uploads/out/\n") {
		t.Fatalf("fetch: %d %q %q", code, out, errs)
	}
	if data, _ := os.ReadFile(filepath.Join(lead, "uploads", "numbers.md")); string(data) != "INV-1" {
		t.Fatalf("fetched %q", data)
	}
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("not theirs"), 0o600); err != nil {
		t.Fatal(err)
	}
	bad := []string{"/workspace/../x", "../x", "/etc/passwd", "/workspace/gone.md", "/workspace"}
	if runtime.GOOS != "windows" {
		if err := os.Symlink(outside, filepath.Join(hand, "out", "link.txt")); err != nil {
			t.Fatal(err)
		}
		bad = append(bad, "out/link.txt")
	}
	for _, path := range bad {
		if out, _, code := runAssistant(t, a, "lead", "", "fetch", e.ID, path); code == 0 {
			t.Errorf("fetch took %q: %s", path, out)
		}
	}

	// It goes on in the same conversation, which keeps what was said.
	if _, errs, code := runAssistant(t, a, "lead", "", "send", "--to", e.ID, "And who changed them last?"); code != 0 {
		t.Fatalf("going on: %d %s", code, errs)
	}
	again := waitErrand(t, a, e.ID, func(x store.Errand) bool { return x.Told && x.Turns == 2 })
	if again.Session != e.Session || again.State != store.ErrandDone {
		t.Fatalf("it went on as %+v", again)
	}
	if theirs := said(t, a, "hand", e.Session); !strings.Contains(theirs, "And who changed them last?") {
		t.Fatalf("the follow-up is not in the errand's conversation:\n%s", theirs)
	}
	if n := len(a.data().Errands()); n != 1 {
		t.Fatalf("going on made %d errands", n)
	}
}

func TestWhatAnErrandRefuses(t *testing.T) {
	a, lead, _ := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("not the sandbox's"), 0o600); err != nil {
		t.Fatal(err)
	}
	bad := [][]string{
		{"send"},
		{"send", "hand"},
		{"send", "lead", "Do it yourself"},
		{"send", "nobody", "Do it"},
		{"send", "hand", "Do", "it"},
		{"send", "hand", "Do it", "--file", "/etc/passwd"},
		{"send", "hand", "Do it", "--file", "gone.md"},
		{"send", "hand", "Do it", "--title", strings.Repeat("long ", 30)},
		{"send", "hand", "Do it", "--urgent"},
		{"send", "--to", "000000", "Go on"},
		{"show", "000000"},
		{"stop"},
		{"fetch", "000000", "x"},
		{"wait", "000000"},
	}
	if runtime.GOOS != "windows" {
		// What the sandbox linked out of its project is not handed on.
		if err := os.Symlink(outside, filepath.Join(lead, "link.txt")); err != nil {
			t.Fatal(err)
		}
		bad = append(bad, []string{"send", "hand", "Do it", "--file", "link.txt"})
	}
	for _, args := range bad {
		if out, errs, code := runAssistant(t, a, "lead", "", args...); code == 0 {
			t.Errorf("%q was taken: %s", args, out)
		} else if errs == "" {
			t.Errorf("%q failed without a word", args)
		}
	}
	if n := len(a.data().Errands()); n != 0 {
		t.Fatalf("refused commands left %d errands", n)
	}
	// As many as run at once, and no more.
	st := a.data()
	for i := range maxErrandsGoing {
		if err := st.PutErrand(store.Errand{ID: string(rune('a' + i)), From: "lead", Agent: "hand", State: store.ErrandWorking, Sent: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	if _, errs, code := runAssistant(t, a, "lead", "", "send", "hand", "One more"); code == 0 || !strings.Contains(errs, "under way") {
		t.Fatalf("one errand too many: %d %q", code, errs)
	}
}

func TestAnErrandThatWaitsIsStopped(t *testing.T) {
	a, _, _ := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "lead")
	a.away.tell = func(string, string, string) {}
	// The stand-in asks a question when told to: the errand waits for the member.
	if _, errs, code := runAssistant(t, a, "lead", "Write the release notes, and ask me which environment first.\n", "send", "hand", "-"); code != 0 {
		t.Fatalf("send: %d %s", code, errs)
	}
	e := onlyErrand(t, a)
	if e.Title != "Write the release notes, and ask me which environment first." {
		t.Fatalf("titled %q", e.Title)
	}
	e = waitErrand(t, a, e.ID, func(e store.Errand) bool { return e.State == store.ErrandWaiting })
	if e.Told {
		t.Fatal("the main assistant was told of an errand that only waits")
	}
	if out, _, _ := runAssistant(t, a, "lead", "", "status"); !strings.Contains(out, "waits for the member") {
		t.Fatalf("status: %q", out)
	}
	if _, errs, code := runAssistant(t, a, "lead", "", "send", "--to", e.ID, "Hurry"); code == 0 || !strings.Contains(errs, "still under way") {
		t.Fatalf("going on with an errand under way: %d %q", code, errs)
	}

	out, errs, code := runAssistant(t, a, "lead", "", "stop", e.ID)
	if code != 0 || !strings.Contains(out, "Stopped errand "+e.ID) {
		t.Fatalf("stop: %d %q %q", code, out, errs)
	}
	e, _ = a.data().Errand(e.ID)
	if e.State != store.ErrandStopped || !e.Told || e.Ended.IsZero() {
		t.Fatalf("stopped as %+v", e)
	}
	// The other assistant's turn ended with it.
	h := connected(t, a, "hand")
	deadline := time.Now().Add(30 * time.Second)
	for h.Standing(e.Session).Busy || h.Standing(e.Session).Waiting() {
		if time.Now().After(deadline) {
			t.Fatalf("the stopped errand's conversation goes on: %+v", h.Standing(e.Session))
		}
		time.Sleep(100 * time.Millisecond)
	}
	// Nothing of it reached the main assistant: it stopped it itself.
	time.Sleep(3 * followEvery)
	if main := a.MainAssistant(); main.Session != "" {
		t.Fatalf("a stopped errand was told of in %q:\n%s", main.Session, said(t, a, "lead", main.Session))
	}
	if out, _, _ := runAssistant(t, a, "lead", "", "stop", e.ID); !strings.Contains(out, "over already") {
		t.Fatalf("stopping it twice: %q", out)
	}
}

// When the model side pushes back, OpenCode asks the model again by itself,
// and an errand is late with nothing wrong with it. The main assistant is
// told so where it looks, in OpenCode's words, and told not to stop it or
// send it again to hurry it: one that takes a late errand for a stuck one
// does, and so adds to what the model is asked.
func TestAnErrandWhoseModelIsRetriedSaysSo(t *testing.T) {
	a, _, _ := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "lead")
	// The stand-in's model pushes back for a few seconds when told to.
	if _, errs, code := runAssistant(t, a, "lead", "Simulate retry, and say what came of it.\n", "send", "hand", "--title", "Slow model", "-"); code != 0 {
		t.Fatalf("send: %d %s", code, errs)
	}
	e := onlyErrand(t, a)
	// says waits, while the errand is under way, for efp assistant to answer
	// a command as wanted, and returns the answer: the stand-in's model is
	// retried a moment after the turn began.
	says := func(what string, as func(string) bool, args ...string) string {
		t.Helper()
		out := ""
		for deadline := time.Now().Add(60 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
			now, _ := a.data().Errand(e.ID)
			if out, _, _ = runAssistant(t, a, "lead", "", args...); as(out) {
				return out
			}
			if now.Over() {
				break
			}
		}
		t.Fatalf("efp assistant %s did not come to say %s; it said last:\n%s", args[0], what, out)
		return ""
	}
	const why = `reported as "Provider is overloaded"`
	retried := func(out string) bool { return strings.Contains(out, why) }
	late := says("that the model is being retried", retried, "status")
	for _, want := range []string{"; hand works on it, but its model answers late", "retried by itself, " + why + "\n",
		"Nothing of it is lost", "Do not stop it or send it again to hurry it", "tell the member; otherwise wait"} {
		if !strings.Contains(late, want) {
			t.Errorf("the status of an errand whose model is retried does not say %q:\n%s", want, late)
		}
	}
	if out := says("that the model is being retried", retried, "show", e.ID); !strings.Contains(out, "otherwise wait") {
		t.Errorf("show, while the model is retried: %q", out)
	}
	says("in how many of its errands the model is being retried", func(out string) bool {
		return strings.Contains(out, "    your errands with it: 1 under way\n    in 1 of them the call to its model is being retried by itself")
	}, "list")

	// One try after another is one wait to the main assistant, which looks
	// once: from the first of them until the model answers, every look says
	// that the model is retried. Between two tries the call is made again and
	// the turn is busy as in any call; "works on it" then would be read as
	// the model's answer.
	h := connected(t, a, "hand")
	e, _ = a.data().Errand(e.ID) // with its conversation, which it had none of when it was sent
	for deadline, answered := time.Now().Add(60*time.Second), false; h.Standing(e.Session).Reply == ""; time.Sleep(10 * time.Millisecond) {
		out, _, _ := runAssistant(t, a, "lead", "", "status")
		if retried(out) && answered {
			t.Fatalf("status said that hand works on the errand, and then that its model is retried once more:\n%s", out)
		}
		if answered = answered || !retried(out); time.Now().After(deadline) {
			t.Fatalf("the model of the errand did not answer; status said last:\n%s", out)
		}
	}

	// The model answers at last: the errand is worked on as any other, and
	// comes back done.
	if out, _, _ := runAssistant(t, a, "lead", "", "status"); !strings.HasSuffix(out, "; hand works on it\n") {
		t.Fatalf("status, once the model answered: %q", out)
	}
	// The list counts it as under way still, and not as one whose model is retried.
	if out, _, _ := runAssistant(t, a, "lead", "", "list"); !strings.Contains(out, "    your errands with it: 1 under way\n") || strings.Contains(out, "retried by itself") {
		t.Fatalf("list, once the model answered: %q", out)
	}
	e = waitErrand(t, a, e.ID, func(e store.Errand) bool { return e.Told })
	if e.State != store.ErrandDone || !strings.Contains(e.Reply, "third retry") {
		t.Fatalf("the errand whose model was retried ended as %+v", e)
	}
	if out, _, _ := runAssistant(t, a, "lead", "", "status"); !strings.HasSuffix(out, "; done\n") || strings.Contains(out, "retried") {
		t.Fatalf("status, with the errand done: %q", out)
	}
	if out, _, _ := runAssistant(t, a, "lead", "", "list"); strings.Contains(out, "retried by itself") {
		t.Fatalf("list, with the errand done: %q", out)
	}

	// An assistant that is not connected has no turn Spark knows of: what
	// was last heard of its model is not passed on as how the errand stands.
	if _, errs, code := runAssistant(t, a, "lead", "", "send", "--to", e.ID, "Simulate retry once more."); code != 0 {
		t.Fatalf("going on: %d %s", code, errs)
	}
	says("that the model is being retried again", retried, "status")
	h.Disconnect()
	if out, _, _ := runAssistant(t, a, "lead", "", "status"); !strings.HasSuffix(out, "; hand works on it\n") {
		t.Fatalf("status of an errand whose assistant is not connected: %q", out)
	}
}

// What OpenCode says of a retry is a provider's error, which may be a page
// of JSON: the main assistant is given the beginning of it, on one line.
func TestWhatARetrySaysIsCutToALine(t *testing.T) {
	e := store.Errand{ID: "abc123", Agent: "hand", Title: "Slow model", State: store.ErrandWorking, Sent: time.Now()}
	said := describeErrand(e, chat.Standing{Retry: "429 Too Many Requests\n{\"error\":\n  \"" + strings.Repeat("slow down ", 100) + "\"}"}, false)
	lines := strings.Split(said, "\n")
	if len(lines) != 3 {
		t.Fatalf("a long retry is told of in %d lines:\n%s", len(lines), said)
	}
	_, quoted, _ := strings.Cut(lines[1], "reported as ")
	words, err := strconv.Unquote(quoted)
	if err != nil || !strings.HasPrefix(words, `429 Too Many Requests {"error": "slow down slow down`) ||
		!strings.HasSuffix(words, "…") || len(words) > maxErrandRetry+len("…") {
		t.Fatalf("a long retry is told of as %q (%v) in:\n%s", words, err, said)
	}
	// Nothing is said of a retry that is not there, or of an errand that is not being worked on.
	if said := describeErrand(e, chat.Standing{Retry: " \n", RetryNext: time.Now().Add(time.Hour)}, false); !strings.HasSuffix(said, "; hand works on it") {
		t.Errorf("an errand with no retry is told of as:\n%s", said)
	}
	e.State = store.ErrandWaiting
	if said := describeErrand(e, chat.Standing{Retry: "Provider is overloaded"}, false); strings.Contains(said, "retried") || strings.Contains(said, "overloaded") {
		t.Errorf("an errand that waits for the member is told of as:\n%s", said)
	}
}

// OpenCode reports a limit that was reached the way it reports a service
// that is busy, and waits for as long as the model service says: hours, or
// days. Such an errand is not called late, and the main assistant is not told
// to wait: it is told when the next try is, and to tell the member, whose
// limit it is.
func TestAnErrandWhoseModelIsNotTriedAgainSoonSaysWhen(t *testing.T) {
	e := store.Errand{ID: "abc123", Agent: "hand", Title: "Slow model", State: store.ErrandWorking, Sent: time.Now()}
	// OpenCode's words for a plan's limit (session/retry.ts, GoUsageLimitError).
	const limit = "Weekly usage limit reached. It will reset in 2 days 3 hours. To continue using this model now, enable usage from your available balance - https://opencode.ai/workspace/wrk_1/go"
	next := time.Now().Add(51 * time.Hour)
	said := describeErrand(e, chat.Standing{Retry: limit, RetryNext: next}, false)
	for _, want := range []string{"; hand works on it, but its model does not answer: the call to it is retried by itself, next at " +
		next.In(schedule.Zone).Format("2006-01-02 15:04") + `, reported as "Weekly usage limit reached. It will reset in 2 days 3 hours.`,
		"The errand stands still until then, and nothing of it is lost", "Sending it again does not hurry it",
		"Tell the member what is reported and when the next try is", "efp assistant stop abc123"} {
		if !strings.Contains(said, want) {
			t.Errorf("an errand whose model is tried again in two days does not say %q:\n%s", want, said)
		}
	}
	for _, not := range []string{"answers late", "otherwise wait"} {
		if strings.Contains(said, not) {
			t.Errorf("an errand whose model is tried again in two days says %q:\n%s", not, said)
		}
	}
	// A try that is seconds away, one whose time OpenCode did not say and one
	// that is being made are waits like any other. What is reported may still
	// be the member's to deal with, and the main assistant is told to look.
	for _, next := range []time.Time{time.Now().Add(30 * time.Second), {}, time.Now().Add(-time.Second)} {
		said := describeErrand(e, chat.Standing{Retry: "Free usage exceeded, subscribe to Go", RetryNext: next}, false)
		if !strings.Contains(said, `its model answers late: the call to it is being retried by itself, reported as "Free usage exceeded, subscribe to Go"`) ||
			!strings.Contains(said, "If what is reported names a limit that was reached or something the member has to do, tell the member") ||
			strings.Contains(said, "next at") || strings.Contains(said, "nothing to do but wait") {
			t.Errorf("an errand whose model is tried again at %v is told of as:\n%s", next, said)
		}
	}
}

func TestErrandsLeftBehindAreSettled(t *testing.T) {
	a, _, _ := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	st := a.data()
	now := time.Now()
	for _, e := range []store.Errand{
		// Spark ended while this one was on its way.
		{ID: "aaaaaa", From: "lead", Agent: "hand", Title: "Left on its way", State: store.ErrandStarting, Started: now, Sent: now, Turns: 1},
		// Its assistant was removed meanwhile.
		{ID: "bbbbbb", From: "lead", Agent: "gone", Title: "Its assistant is gone", Session: "ses_x", State: store.ErrandWorking, Started: now, Sent: now, Turns: 1},
		// An earlier main assistant's: nobody is left to hear of it.
		{ID: "cccccc", From: "before", Agent: "hand", Title: "Of an earlier one", Session: "ses_y", State: store.ErrandDone, Reply: "Done.", Started: now, Sent: now, Ended: now, Turns: 1},
	} {
		if err := st.PutErrand(e); err != nil {
			t.Fatal(err)
		}
	}
	// With the main assistant not running, the outcomes wait for it.
	waitErrand(t, a, "aaaaaa", func(e store.Errand) bool { return e.State == store.ErrandFailed && strings.Contains(e.Error, "closed") })
	waitErrand(t, a, "bbbbbb", func(e store.Errand) bool {
		return e.State == store.ErrandFailed && strings.Contains(e.Error, "removed")
	})
	waitErrand(t, a, "cccccc", func(e store.Errand) bool { return e.Told })
	time.Sleep(2 * followEvery)
	if e, _ := st.Errand("aaaaaa"); e.Told {
		t.Fatal("a main assistant that is not running was told")
	}
	connected(t, a, "lead")
	waitErrand(t, a, "aaaaaa", func(e store.Errand) bool { return e.Told })
	waitErrand(t, a, "bbbbbb", func(e store.Errand) bool { return e.Told })
	ours := said(t, a, "lead", a.MainAssistant().Session)
	for _, want := range []string{"Errand aaaaaa “Left on its way” failed with hand", "Errand bbbbbb “Its assistant is gone” failed with gone", "removed from Spark"} {
		if !strings.Contains(ours, want) {
			t.Errorf("the main assistant was not told %q in:\n%s", want, ours)
		}
	}
	if strings.Contains(ours, "cccccc") {
		t.Errorf("the main assistant was told of another's errand:\n%s", ours)
	}
}

func TestTheMainAssistantHasOneConversation(t *testing.T) {
	a, _, _ := mainApp(t)
	connected(t, a, "lead")
	// It had two conversations before; the one named stays its one.
	first, err := a.CreateSession("lead")
	if err != nil {
		t.Fatal(err)
	}
	second, err := a.CreateSession("lead")
	if err != nil || second.ID == first.ID {
		t.Fatalf("a second conversation: %+v, %v", second, err)
	}
	view, err := a.SetMainAssistant("lead", second.ID)
	if err != nil || view.Session != second.ID {
		t.Fatalf("made the main one as %+v, %v", view, err)
	}
	for range 2 {
		got, err := a.CreateSession("lead")
		if err != nil || got.ID != second.ID {
			t.Fatalf("asked for another conversation, the main assistant gave %+v, %v", got, err)
		}
	}
	list, err := a.ListSessions("lead")
	if err != nil || len(list.Sessions) != 1 || list.Sessions[0].ID != second.ID {
		t.Fatalf("its conversations: %+v, %v", list.Sessions, err)
	}
	if _, err := a.ForkSession("lead", second.ID, ""); err == nil {
		t.Fatal("the main assistant's conversation was forked")
	}
	if err := a.DeleteSession("lead", second.ID); err == nil {
		t.Fatal("the main assistant's conversation was deleted")
	}
	// An app hands its work to the other assistants.
	offered, err := appAssistants{a}.List(context.Background())
	if err != nil || len(offered) != 1 || offered[0].Name != "hand" {
		t.Fatalf("apps are offered %+v, %v", offered, err)
	}
	// A scheduled run replies in the one conversation, whatever it was set up to do.
	saved, err := a.SaveSchedule(schedule.Schedule{
		Agent: "lead", Name: "Morning sum-up", Prompt: "Sum up yesterday's builds",
		Rule: schedule.Rule{Kind: schedule.Daily, At: "09:00"}, On: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.RunScheduleNow(saved.ID); err != nil {
		t.Fatal(err)
	}
	run := waitRun(t, a, saved.ID, func(r schedule.Run) bool { return r.Over() })
	if run.Outcome != schedule.Done || run.Session != second.ID {
		t.Fatalf("the run ended as %+v", run)
	}

	// No longer the main one, it has its conversations again.
	if _, err := a.SetMainAssistant("", ""); err != nil {
		t.Fatal(err)
	}
	list, err = a.ListSessions("lead")
	if err != nil || len(list.Sessions) != 2 {
		t.Fatalf("its conversations afterwards: %+v, %v", list.Sessions, err)
	}
	if third, err := a.CreateSession("lead"); err != nil || third.ID == second.ID || third.ID == first.ID {
		t.Fatalf("a conversation afterwards: %+v, %v", third, err)
	}

	// With no conversation named, the first message makes it, once.
	if _, err := a.SetMainAssistant("hand", "not-a-conversation"); err != nil {
		t.Fatal(err)
	}
	if view := a.MainAssistant(); view.Name != "hand" || view.Session != "" {
		t.Fatalf("a conversation that is not there was taken: %+v", view)
	}
	connected(t, a, "hand")
	var made opencode.Session
	for range 2 {
		got, err := a.CreateSession("hand")
		if err != nil || (made.ID != "" && got.ID != made.ID) {
			t.Fatalf("the main assistant's conversation: %+v after %+v, %v", got, made, err)
		}
		made = got
	}
	if view := a.MainAssistant(); view.Session != made.ID || made.Title != "hand" {
		t.Fatalf("its conversation is %+v, written down as %+v", made, view)
	}
}

// replies is the text of the assistant's side of a conversation.
func replies(t *testing.T, a *App, agent, session string) string {
	t.Helper()
	tr, err := a.GetTranscript(agent, session)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, m := range tr.Messages {
		if m.Role != "assistant" {
			continue
		}
		for _, p := range m.Parts {
			if p.Type == "text" {
				b.WriteString(p.Text)
				b.WriteString("\n")
			}
		}
	}
	return b.String()
}

// The whole way, as the demo mode shows it: the member asks the main
// assistant, which runs efp assistant in its sandbox; the other assistant
// works in a conversation of its own; its reply comes back, and the main
// assistant passes it on.
func TestTheDemoMainAssistantHandsWorkOver(t *testing.T) {
	a, _, _ := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "lead")
	one, err := a.CreateSession("lead")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SendMessage("lead", one.ID, "Hand this over: see how the invoices are numbered", "", "", ""); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(90 * time.Second)
	for len(a.data().Errands()) == 0 {
		if time.Now().After(deadline) {
			t.Fatalf("the main assistant handed nothing over:\n%s", replies(t, a, "lead", one.ID))
		}
		time.Sleep(100 * time.Millisecond)
	}
	e := waitErrand(t, a, onlyErrand(t, a).ID, func(e store.Errand) bool { return e.Told })
	if e.Agent != "hand" || e.State != store.ErrandDone {
		t.Fatalf("the errand ended as %+v", e)
	}
	for !strings.Contains(replies(t, a, "lead", one.ID), "is back with a result") {
		if time.Now().After(deadline) {
			t.Fatalf("the main assistant did not pass the outcome on:\n%s", replies(t, a, "lead", one.ID))
		}
		time.Sleep(200 * time.Millisecond)
	}
	if got := replies(t, a, "lead", one.ID); !strings.Contains(got, "I handed this to **hand**") {
		t.Fatalf("the main assistant said:\n%s", got)
	}
	// An assistant that is not the main one cannot.
	two, err := a.CreateSession("hand")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SendMessage("hand", two.ID, "Delegate this to someone", "", "", ""); err != nil {
		t.Fatal(err)
	}
	for !strings.Contains(replies(t, a, "hand", two.ID), "could not be handed over") {
		if time.Now().After(deadline) {
			t.Fatalf("an assistant that is not the main one answered:\n%s", replies(t, a, "hand", two.ID))
		}
		time.Sleep(200 * time.Millisecond)
	}
	if n := len(a.data().Errands()); n != 1 {
		t.Fatalf("%d errands after an assistant that is not the main one tried", n)
	}
}

// The main assistant's one conversation has rules of its own (no subagents of
// OpenCode's own): one it had before it was made the main assistant is given
// them, one made for it is made with them, and they are taken away again
// when it is the main assistant's no longer.
func TestTheMainConversationHasItsRules(t *testing.T) {
	a, _, _ := mainApp(t)
	connected(t, a, "lead")
	ruled := func(name string) string {
		agent, _ := a.data().Agent(name)
		return agent.MainRuled
	}
	had, err := a.CreateSession("lead")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.SetMainAssistant("lead", had.ID); err != nil {
		t.Fatal(err)
	}
	if ruled("lead") != had.ID {
		t.Fatalf("the conversation it had has the rules of %q, not its own", ruled("lead"))
	}
	// An assistant that is not connected is settled when it is; its
	// conversation is then made with the rules.
	if _, err := a.SetMainAssistant("hand", ""); err != nil {
		t.Fatal(err)
	}
	if ruled("lead") != "" {
		t.Errorf("no longer the main assistant, lead's conversation still has the rules (%q)", ruled("lead"))
	}
	if ruled("hand") != "" {
		t.Errorf("hand has no conversation yet, and rules for %q", ruled("hand"))
	}
	connected(t, a, "hand")
	made, err := a.CreateSession("hand")
	if err != nil {
		t.Fatal(err)
	}
	if ruled("hand") != made.ID {
		t.Errorf("the conversation made for the main assistant has the rules of %q", ruled("hand"))
	}
	if _, err := a.SetMainAssistant("", ""); err != nil {
		t.Fatal(err)
	}
	if ruled("hand") != "" {
		t.Errorf("with no main assistant, hand's conversation still has the rules (%q)", ruled("hand"))
	}
}

func TestWhatAProjectSaysOfItself(t *testing.T) {
	for readme, want := range map[string]string{
		"# Billing service\n\nInvoices, prices and payments.\n": "Billing service: Invoices, prices and payments.",
		"# Billing service\n": "Billing service",
		"# Billing\n\n[![build](https://x/b.svg)](https://x)\n\n<p align=\"center\">\n\nWhat we bill.\n": "Billing: What we bill.",
		"# Billing\n\n## Install\n\nRun make.\n":                                                         "Billing",
		"Billing service\n===============\n\nInvoices and prices.\n":                                     "Billing service",
		"What we bill, and how.\n\nMore.\n":                                                              "What we bill, and how.",
		"# Billing.\n\nInvoices.\n":                                                                      "Billing. Invoices.",
		"# Billing\n\n```\nmake run\n```\n\nInvoices.\n":                                                 "Billing: Invoices.",
		"# 账单服务\n\n发票、价格和付款。\n":                                                                          "账单服务: 发票、价格和付款。",
		"\n\n": "",
		"# " + strings.Repeat("long ", 60) + "\n": strings.Repeat("long ", 40) + "…",
	} {
		if got := aboutOf(readme); got != want {
			t.Errorf("of %q the roster has %q, not %q", readme, got, want)
		}
	}
}
