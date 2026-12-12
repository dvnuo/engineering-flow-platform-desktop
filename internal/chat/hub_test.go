package chat

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"engineering-flow-platform-spark/internal/demo/mocklor"
	"engineering-flow-platform-spark/internal/demo/mocktool"
	"engineering-flow-platform-spark/internal/lorica"
	"engineering-flow-platform-spark/internal/opencode"
	"engineering-flow-platform-spark/internal/store"
)

// The test binary doubles as the lor executable: started with this variable
// set, it behaves as the mock and never reaches the tests.
func TestMain(m *testing.M) {
	if os.Getenv("EFP_TEST_MOCKLOR") == "1" {
		os.Exit(mocklor.Main(os.Args[1:], os.Stdout, os.Stderr))
	}
	if name := os.Getenv("EFP_TEST_MOCKTOOL"); name != "" { // and as a tool the app runs for an agent
		os.Exit(mocktool.Main(name, os.Args[1:], os.Stdout, os.Stderr))
	}
	if dir := os.Getenv("EFP_TEST_CLOSING_APP"); dir != "" { // and as an app that is closed right after connecting
		os.Exit(closingApp(dir))
	}
	os.Exit(m.Run())
}

// testLor is the stand-in lor of a test's folder.
func testLor(dir string, env ...string) *lorica.Client {
	self, _ := os.Executable()
	lor := &lorica.Client{Path: self, Env: []string{
		"EFP_TEST_MOCKLOR=1", "MOCKLOR_HOME=" + filepath.Join(dir, "lor"), "MOCKLOR_PACE_MS=1",
		"MOCKLOR_NEED_CONSOLE=1"}} // like the real lor, `run` wants a console
	lor.Env = append(lor.Env, env...)
	return lor
}

// closingApp connects to the sandbox of dir, disconnects and exits at once,
// as Spark does when its window is closed.
func closingApp(dir string) int {
	st, err := store.Open(filepath.Join(dir, "store"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	hub := New("demo", filepath.Join(dir, "project"), testLor(dir), st, func(string, any) {})
	if err := hub.Connect(); err != nil {
		fmt.Fprintln(os.Stderr, "connect:", err)
		return 1
	}
	hub.Disconnect()
	return 0
}

type recorder struct {
	mu     sync.Mutex
	events []recorded
	wake   chan struct{}
	used   []opencode.Usage // what the hub said each model request used
}

func (r *recorder) use(u opencode.Usage) {
	r.mu.Lock()
	r.used = append(r.used, u)
	r.mu.Unlock()
}

type recorded struct {
	name    string
	payload any
}

func (r *recorder) emit(name string, payload any) {
	r.mu.Lock()
	r.events = append(r.events, recorded{name, payload})
	r.mu.Unlock()
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// wait returns the first event from index `from` on that match accepts, and
// the index after it.
func (r *recorder) wait(t *testing.T, from int, what string, accept func(name string, payload any) bool) (any, int) {
	t.Helper()
	deadline := time.After(30 * time.Second)
	for {
		r.mu.Lock()
		for i := from; i < len(r.events); i++ {
			if accept(r.events[i].name, r.events[i].payload) {
				payload := r.events[i].payload
				r.mu.Unlock()
				return payload, i + 1
			}
		}
		r.mu.Unlock()
		select {
		case <-r.wake:
		case <-time.After(50 * time.Millisecond):
		case <-deadline:
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

func (r *recorder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.events)
}

func idle(sessionID string) func(string, any) bool {
	return func(name string, payload any) bool {
		s, ok := payload.(SessionStatus)
		return name == EvStatus && ok && s.SessionID == sessionID && !s.Busy
	}
}

type fixture struct {
	hub *Hub
	rec *recorder
	lor *lorica.Client
	st  *store.Store
}

func setup(t *testing.T, env ...string) *fixture {
	t.Helper()
	dir := t.TempDir()
	workspace := filepath.Join(dir, "project")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}
	lor := testLor(dir, env...)
	if _, err := lor.Create(context.Background(), lorica.CreateOptions{Name: "demo", Workspace: workspace}); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(dir, "store"))
	if err != nil {
		t.Fatal(err)
	}
	rec := &recorder{wake: make(chan struct{}, 1)}
	hub := New("demo", workspace, lor, st, rec.emit)
	hub.FlushEvery = 10 * time.Millisecond
	hub.Usage = rec.use
	if len(env) > 0 {
		hub.ReconcileEvery, hub.QuietAfter = 100*time.Millisecond, 200*time.Millisecond
	}
	t.Cleanup(func() {
		hub.Disconnect()
		time.Sleep(150 * time.Millisecond) // let the killed children release the temp folder
	})
	if err := hub.Connect(); err != nil {
		t.Fatal(err)
	}
	if got := hub.Status().State; got != StateReady {
		t.Fatalf("state after Connect: %s", got)
	}
	return &fixture{hub: hub, rec: rec, lor: lor, st: st}
}

func text(m opencode.Message) string {
	var b strings.Builder
	for _, p := range m.Parts {
		if p.Type == "text" {
			b.WriteString(p.Text)
		}
	}
	return b.String()
}

func TestConversation(t *testing.T) {
	f := setup(t)

	if _, err := os.Stat(filepath.Join(f.hub.workspace, FolderName, ".gitignore")); err != nil {
		t.Errorf("the app's folder should ignore itself in git: %v", err)
	}
	s, err := f.hub.CreateSession()
	if err != nil || s.ID == "" {
		t.Fatalf("CreateSession: %+v, %v", s, err)
	}
	if err := f.hub.Send(s.ID, "hello there", "", ""); err != nil {
		t.Fatal(err)
	}
	f.rec.wait(t, 0, "the turn to end", idle(s.ID))

	// The reply arrives piece by piece: remember the last streamed state of each part.
	built := map[string]opencode.Part{}
	updates := 0
	f.rec.mu.Lock()
	for _, e := range f.rec.events {
		if p, ok := e.payload.(MessageUpdate); ok {
			updates++
			for _, part := range p.Message.Parts {
				if before, seen := built[part.ID]; seen && !strings.HasPrefix(part.Text, before.Text) {
					t.Errorf("part %s went backwards: %q then %q", part.ID, before.Text, part.Text)
				}
				built[part.ID] = part
			}
		}
	}
	f.rec.mu.Unlock()
	if updates < 5 {
		t.Errorf("expected the reply to arrive in several updates, got %d", updates)
	}

	tr, err := f.hub.Transcript(s.ID)
	if err != nil || !tr.Live || tr.Busy {
		t.Fatalf("Transcript: live=%v busy=%v err=%v", tr.Live, tr.Busy, err)
	}
	if len(tr.Messages) != 2 {
		t.Fatalf("got %d messages", len(tr.Messages))
	}
	user, reply := tr.Messages[0], tr.Messages[1]
	if user.Role != "user" || text(user) != "hello there" {
		t.Errorf("user message: %+v", user)
	}
	if reply.Role != "assistant" || reply.Completed == 0 || reply.Error != "" || reply.Model != "google-vertex/gemini-3.7-flash" {
		t.Errorf("reply header: %+v", reply)
	}
	if !strings.Contains(text(reply), "hello there") || !strings.Contains(text(reply), "```go") {
		t.Errorf("reply text: %q", text(reply))
	}
	kinds := ""
	for _, p := range reply.Parts {
		kinds += p.Type + " "
		if p.Type == "tool" && p.Status != "completed" {
			t.Errorf("tool not completed: %+v", p)
		}
		// The whole transcript follows the stream, so the stream may stop a little short of the end.
		if streamed, ok := built[p.ID]; !ok || streamed.Type != p.Type || !strings.HasPrefix(p.Text, streamed.Text) || (p.Text != "" && streamed.Text == "") {
			t.Errorf("part %s: streamed %+v, final %+v", p.ID, streamed, p)
		}
	}
	if kinds != "reasoning tool tool text " {
		t.Errorf("parts: %s", kinds)
	}

	// The first message names the conversation.
	list, live := f.hub.Sessions()
	if !live || len(list) != 1 || list[0].Title != "hello there" {
		t.Errorf("sessions: %+v live=%v", list, live)
	}

	// A second turn with a chosen model and thinking level.
	from := f.rec.count()
	if err := f.hub.Send(s.ID, "再来一次", "github-copilot/gpt-5.5", "xhigh"); err != nil {
		t.Fatal(err)
	}
	f.rec.wait(t, from, "the second turn to end", idle(s.ID))
	tr, _ = f.hub.Transcript(s.ID)
	if len(tr.Messages) != 4 || tr.Messages[3].Model != "github-copilot/gpt-5.5" || !strings.Contains(text(tr.Messages[3]), "演示模式") {
		t.Errorf("second turn: %d messages, last %+v", len(tr.Messages), tr.Messages[len(tr.Messages)-1])
	} else if tr.Messages[2].Variant != "xhigh" || tr.Messages[3].Variant != "xhigh" || tr.Messages[1].Variant != "" {
		t.Errorf("thinking levels: %q %q %q", tr.Messages[1].Variant, tr.Messages[2].Variant, tr.Messages[3].Variant)
	}
	if models, err := f.hub.Models(); err != nil {
		t.Error(err)
	} else {
		for _, m := range models.Items {
			if m.ID == "github-copilot/gpt-5.5" && strings.Join(m.Variants, ",") != "none,low,medium,high,xhigh" {
				t.Errorf("gpt-5.5 levels: %v", m.Variants)
			}
		}
	}

	// No request body is left in the project folder.
	if left, _ := filepath.Glob(filepath.Join(f.hub.workspace, FolderName, "req-*.json")); len(left) != 0 {
		t.Errorf("request files left behind: %v", left)
	}
}

// Each model request's figures go to Usage once it has ended, with the turn
// it belongs to; loading the conversation again tells them again.
func TestUsageOfEachRequest(t *testing.T) {
	f := setup(t)
	s, err := f.hub.CreateSession()
	if err != nil {
		t.Fatal(err)
	}
	if err := f.hub.Send(s.ID, "hello there", "", ""); err != nil {
		t.Fatal(err)
	}
	f.rec.wait(t, 0, "the turn to end", idle(s.ID))
	tr, err := f.hub.Transcript(s.ID)
	if err != nil || len(tr.Messages) != 2 {
		t.Fatalf("Transcript: %d messages, %v", len(tr.Messages), err)
	}
	user, reply := tr.Messages[0], tr.Messages[1]

	deadline := time.Now().Add(10 * time.Second)
	for {
		f.rec.mu.Lock()
		used := append([]opencode.Usage{}, f.rec.used...)
		f.rec.mu.Unlock()
		seen := 0
		for _, u := range used {
			if u.MessageID != reply.ID {
				t.Fatalf("only the reply used anything: %+v", u)
			}
			if u.Turn != user.ID || u.Model != "google-vertex/gemini-3.7-flash" || u.Input != 5210 || u.Output != 386 || u.Reasoning != 92 || u.Failed || u.Completed == 0 {
				t.Fatalf("usage: %+v", u)
			}
			seen++
		}
		if seen >= 2 { // the event, and the copy loaded when the turn ended
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("usage told %d times", seen)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// A message sent while the agent works joins its turn: it is kept at once,
// answered before the turn ends, and the turn does not end in between.
func TestAMessageSentMidTurnJoinsTheTurn(t *testing.T) {
	f := setup(t)
	s, err := f.hub.CreateSession()
	if err != nil {
		t.Fatal(err)
	}
	if err := f.hub.Send(s.ID, "hello there", "", ""); err != nil {
		t.Fatal(err)
	}
	_, from := f.rec.wait(t, 0, "the reply to start", func(name string, payload any) bool {
		u, ok := payload.(MessageUpdate)
		return ok && u.Message.Role == "assistant" && len(u.Message.Parts) > 0
	})
	if err := f.hub.Send(s.ID, "and keep it short", "", ""); err != nil {
		t.Fatal(err)
	}
	f.rec.wait(t, from, "the second message to be kept", func(name string, payload any) bool {
		u, ok := payload.(MessageUpdate)
		return ok && u.Message.Role == "user" && text(u.Message) == "and keep it short"
	})
	_, end := f.rec.wait(t, from, "the turn to end", idle(s.ID))

	f.rec.mu.Lock()
	for _, e := range f.rec.events[:end-1] {
		if st, ok := e.payload.(SessionStatus); ok && st.SessionID == s.ID && !st.Busy {
			t.Errorf("the turn ended before the message sent during it was answered")
		}
	}
	f.rec.mu.Unlock()

	tr, err := f.hub.Transcript(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	roles := ""
	for _, m := range tr.Messages {
		roles += m.Role + " "
	}
	if roles != "user assistant user assistant " {
		t.Fatalf("messages: %s", roles)
	}
	if last := tr.Messages[3]; !strings.Contains(text(last), "keep it short") || last.Error != "" {
		t.Errorf("the second reply: %q %q", text(last), last.Error)
	}
	// Each reply says how full the context is, and it grows.
	if a, b := tr.Messages[1].Context, tr.Messages[3].Context; a <= 0 || b <= a {
		t.Errorf("context use: %d then %d", a, b)
	}
}

func TestPermission(t *testing.T) {
	f := setup(t)
	s, _ := f.hub.CreateSession()

	for _, c := range []struct{ answer, status, says string }{
		{"once", "completed", "Pushed"},
		{"reject", "error", "nothing was pushed"},
	} {
		from := f.rec.count()
		if err := f.hub.Send(s.ID, "please push this", "", ""); err != nil {
			t.Fatal(err)
		}
		payload, _ := f.rec.wait(t, from, "a permission request", func(name string, _ any) bool { return name == EvPermission })
		req := payload.(PermissionRequest)
		if req.SessionID != s.ID || req.Permission.Tool != "bash" || req.Permission.Detail != "git push origin HEAD" {
			t.Fatalf("request: %+v", req)
		}
		if tr, _ := f.hub.Transcript(s.ID); len(tr.Permissions) != 1 || !tr.Busy {
			t.Errorf("while waiting: %d requests, busy=%v", len(tr.Permissions), tr.Busy)
		}
		if err := f.hub.ReplyPermission(req.Permission.ID, "sometimes"); err == nil {
			t.Error("an unknown answer should be refused")
		}
		if err := f.hub.ReplyPermission(req.Permission.ID, c.answer); err != nil {
			t.Fatal(err)
		}
		f.rec.wait(t, from, "the request to resolve", func(name string, p any) bool {
			r, ok := p.(PermissionResolved)
			return name == EvPermissionResolved && ok && r.ID == req.Permission.ID
		})
		f.rec.wait(t, from, "the turn to end", idle(s.ID))
		tr, _ := f.hub.Transcript(s.ID)
		last := tr.Messages[len(tr.Messages)-1]
		var push opencode.Part
		for _, p := range last.Parts {
			if p.Type == "tool" && p.Summary == "git push origin HEAD" {
				push = p
			}
		}
		if push.Status != c.status || !strings.Contains(text(last), c.says) || len(tr.Permissions) != 0 {
			t.Errorf("answer %s: tool %+v, text %q, waiting %d", c.answer, push, text(last), len(tr.Permissions))
		}
		if err := f.hub.ReplyPermission(req.Permission.ID, "once"); err == nil {
			t.Error("answering twice should fail")
		}
	}
}

func TestSlashCommandAndAbort(t *testing.T) {
	f := setup(t)
	s, _ := f.hub.CreateSession()

	commands, err := f.hub.Commands()
	if err != nil || len(commands) == 0 {
		t.Fatalf("Commands: %v, %v", commands, err)
	}
	if err := f.hub.Send(s.ID, "/explain-code main.go", "", ""); err != nil {
		t.Fatal(err)
	}
	f.rec.wait(t, 0, "the command to end", idle(s.ID))
	tr, _ := f.hub.Transcript(s.ID)
	if len(tr.Messages) != 2 || !strings.Contains(text(tr.Messages[1]), "explain-code") {
		t.Fatalf("command turn: %+v", tr.Messages)
	}
	// A skill: the message is what was typed, and the skill goes with it
	// unseen, shown as a part of its own.
	asked := tr.Messages[0]
	if text(asked) != "/explain-code main.go" || len(asked.Parts) != 2 || asked.Parts[0].Type != "skill" ||
		asked.Parts[0].Title != "explain-code" || !strings.HasPrefix(asked.Parts[0].Text, "# Explain code") {
		t.Fatalf("the skill's message: %+v", asked)
	}

	// Another command is OpenCode's to run: its message is its template, which
	// the list says how to tell.
	var review opencode.Command
	for _, c := range commands {
		if c.Name == "review" {
			review = c
		}
	}
	from := f.rec.count()
	if err := f.hub.Send(s.ID, "/review the parser", "", ""); err != nil {
		t.Fatal(err)
	}
	f.rec.wait(t, from, "the command to end", idle(s.ID))
	tr, _ = f.hub.Transcript(s.ID)
	if review.Lead == "" || len(tr.Messages) != 4 || !strings.HasPrefix(text(tr.Messages[2]), review.Lead) ||
		!strings.HasSuffix(text(tr.Messages[2]), "Focus on: the parser") {
		t.Fatalf("review: %+v, %+v", review, tr.Messages)
	}

	// An unknown /word is ordinary text.
	from = f.rec.count()
	if err := f.hub.Send(s.ID, "/etc/hosts 是什么", "", ""); err != nil {
		t.Fatal(err)
	}
	f.rec.wait(t, from, "the turn to end", idle(s.ID))

	// Stop a turn half way.
	from = f.rec.count()
	if err := f.hub.Send(s.ID, "write something long", "", ""); err != nil {
		t.Fatal(err)
	}
	f.rec.wait(t, from, "the reply to start", func(name string, p any) bool {
		u, ok := p.(MessageUpdate)
		return name == EvMessage && ok && u.Message.Role == "assistant"
	})
	if err := f.hub.Abort(s.ID); err != nil {
		t.Fatal(err)
	}
	f.rec.wait(t, from, "the stopped turn to end", idle(s.ID))
	tr, _ = f.hub.Transcript(s.ID)
	if last := tr.Messages[len(tr.Messages)-1]; last.Error != opencode.Aborted {
		t.Errorf("stopped turn: %+v", last)
	}
	for _, e := range f.rec.events[from:] {
		if e.name == EvError {
			t.Errorf("stopping is not an error: %+v", e.payload)
		}
	}

	// A failing turn is reported.
	from = f.rec.count()
	if err := f.hub.Send(s.ID, "simulate error", "", ""); err != nil {
		t.Fatal(err)
	}
	payload, _ := f.rec.wait(t, from, "the error", func(name string, _ any) bool { return name == EvError })
	if e := payload.(ChatError); e.SessionID != s.ID || !strings.Contains(e.Message, "503") {
		t.Errorf("error: %+v", e)
	}
	f.rec.wait(t, from, "the failed turn to end", idle(s.ID))
}

func TestHistorySurvivesDisconnect(t *testing.T) {
	f := setup(t)
	s, _ := f.hub.CreateSession()
	if err := f.hub.Send(s.ID, "remember this", "", ""); err != nil {
		t.Fatal(err)
	}
	f.rec.wait(t, 0, "the turn to end", idle(s.ID))
	if _, err := f.hub.Transcript(s.ID); err != nil {
		t.Fatal(err)
	}
	f.hub.Sessions()

	f.hub.Disconnect()
	if got := f.hub.Status().State; got != StateStopped {
		t.Fatalf("state after Disconnect: %s", got)
	}
	if err := f.hub.Send(s.ID, "x", "", ""); err != ErrNotConnected {
		t.Errorf("Send while disconnected: %v", err)
	}
	// History is readable from the copy on this machine.
	list, live := f.hub.Sessions()
	if live || len(list) != 1 || list[0].ID != s.ID {
		t.Errorf("offline sessions: %+v live=%v", list, live)
	}
	tr, _ := f.hub.Transcript(s.ID)
	if tr.Live || len(tr.Messages) != 2 || text(tr.Messages[0]) != "remember this" {
		t.Errorf("offline transcript: live=%v %+v", tr.Live, tr.Messages)
	}

	// Connecting again starts the server again and finds the conversation.
	time.Sleep(200 * time.Millisecond)
	if err := f.hub.Connect(); err != nil {
		t.Fatal(err)
	}
	list, live = f.hub.Sessions()
	if !live || len(list) != 1 {
		t.Errorf("sessions after reconnect: %+v live=%v", list, live)
	}
	tr, _ = f.hub.Transcript(s.ID)
	if !tr.Live || len(tr.Messages) != 2 {
		t.Errorf("transcript after reconnect: live=%v, %d messages", tr.Live, len(tr.Messages))
	}

	if err := f.hub.DeleteSession(s.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := f.hub.Sessions(); len(list) != 0 {
		t.Errorf("after delete: %+v", list)
	}
}

// An app that is closed right after its assistant connected leaves no server
// behind: the lor exec that runs it (here, the stand-in lor is the server
// itself) is stopped from a goroutine of os/exec once the connection ends,
// and an app that exited at once used to exit before it ran.
func TestAnAppClosedRightAfterConnectingLeavesNoServer(t *testing.T) {
	dir := t.TempDir()
	workspace := filepath.Join(dir, "project")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}
	lor := testLor(dir)
	if _, err := lor.Create(context.Background(), lorica.CreateOptions{Name: "demo", Workspace: workspace}); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(dir, "store"))
	if err != nil {
		t.Fatal(err)
	}
	// Whatever is left is stopped by the pid it wrote down, so that the
	// temporary folder can go.
	t.Cleanup(func() {
		_, _ = lor.ExecOutput(context.Background(), "demo", "bash", "-c", retireScript)
		time.Sleep(150 * time.Millisecond)
	})

	self, _ := os.Executable()
	running, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	app := exec.CommandContext(running, self)
	app.Env = append(os.Environ(), "EFP_TEST_CLOSING_APP="+dir)
	if out, err := app.CombinedOutput(); err != nil {
		t.Fatalf("the app: %v: %s", err, out)
	}

	probe := New("demo", workspace, lor, st, func(string, any) {})
	for until := time.Now().Add(2 * time.Second); probe.oc.Healthy(context.Background()); {
		if time.Now().After(until) {
			t.Fatal("the server the app started still answers after the app exited")
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// Disconnect waits only for what is still running: a second one returns at once.
func TestDisconnectWaitsOnlyForWhatRuns(t *testing.T) {
	f := setup(t)
	f.hub.Disconnect()
	if f.hub.oc.Healthy(context.Background()) {
		t.Fatal("the server still answers after Disconnect returned")
	}
	began := time.Now()
	f.hub.Disconnect()
	if took := time.Since(began); took > time.Second {
		t.Fatalf("a second Disconnect took %s", took)
	}
}

// A stopped sandbox is started by the app itself, in its own console, also
// when `lor exec` would not wake it: nobody has to run lor in a terminal first.
func TestConnectStartsAStoppedSandbox(t *testing.T) {
	f := setup(t)
	f.hub.Disconnect()
	time.Sleep(200 * time.Millisecond)
	if err := f.lor.Stop(context.Background(), "demo"); err != nil {
		t.Fatal(err)
	}
	f.lor.Env = append(f.lor.Env, "MOCKLOR_EXEC_NO_WAKE=1")
	if _, err := f.lor.ExecOutput(context.Background(), "demo", "true"); err == nil {
		t.Fatal("exec should not wake the stopped sandbox in this test")
	}

	if err := f.hub.Connect(); err != nil {
		t.Fatalf("connect to a stopped sandbox: %v", err)
	}
	if got := f.hub.Status().State; got != StateReady {
		t.Fatalf("state after Connect: %s", got)
	}
	s, err := f.hub.CreateSession()
	if err != nil {
		t.Fatal(err)
	}
	if err := f.hub.Send(s.ID, "hello", "", ""); err != nil {
		t.Fatal(err)
	}
	f.rec.wait(t, 0, "the turn to end", idle(s.ID))
}

func TestConnectFailsForUnknownSandbox(t *testing.T) {
	f := setup(t)
	rec := &recorder{wake: make(chan struct{}, 1)}
	hub := New("nobody", f.hub.workspace, f.lor, f.st, rec.emit)
	if err := hub.Connect(); err == nil {
		t.Fatal("expected an error")
	}
	if st := hub.Status(); st.State != StateError || !strings.Contains(st.Detail, "nobody") {
		t.Errorf("status: %+v", st)
	}
}

// If lor holds the event stream back, asking the server directly still gets
// the reply and the permission request to the UI.
func TestWorksWithoutLiveEvents(t *testing.T) {
	f := setup(t, "MOCKLOR_HOLD_STREAM=1")
	s, _ := f.hub.CreateSession()
	if err := f.hub.Send(s.ID, "please push this", "", ""); err != nil {
		t.Fatal(err)
	}
	payload, _ := f.rec.wait(t, 0, "a permission request", func(name string, _ any) bool { return name == EvPermission })
	if err := f.hub.ReplyPermission(payload.(PermissionRequest).Permission.ID, "once"); err != nil {
		t.Fatal(err)
	}
	f.rec.wait(t, 0, "the turn to end", idle(s.ID))
	tr, _ := f.hub.Transcript(s.ID)
	if len(tr.Messages) != 2 || !strings.Contains(text(tr.Messages[1]), "Pushed") || tr.Busy {
		t.Fatalf("transcript: busy=%v %+v", tr.Busy, tr.Messages)
	}
}

// A member writes while the background check is still in flight. The clock
// passes the former two-second cutoff before the sandbox answers. In the
// second case the old check fails and another has started when Send wakes.
func TestMemberTurnWaitsForTheSandboxToAnswer(t *testing.T) {
	for _, retry := range []bool{false, true} {
		name := "slow answer"
		if retry {
			name = "old failure then a fresh answer"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			synctest.Test(t, func(t *testing.T) {
				// Stop at the write of the request body, after begin recorded
				// whose turn it is. No server or process is needed.
				h := New("lead", dir, nil, nil, func(string, any) {})
				h.ctx, h.state = t.Context(), StateReady
				h.Once = func(string) bool { return true }
				h.looking = make(chan struct{})
				sent := make(chan error, 1)
				go func() { sent <- h.Send("main", "记住：我的分支名都以 jx/ 开头。", "stub/model", "") }()
				synctest.Wait()
				if retry {
					h.mu.Lock()
					close(h.looking)
					h.looking = make(chan struct{})
					h.mu.Unlock()
				}
				time.Sleep(4 * time.Second)
				h.mu.Lock()
				h.blind = false
				close(h.looking)
				h.looking = nil
				h.mu.Unlock()
				if err := <-sent; !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("expected the missing request folder, got %v", err)
				}
				if st := h.Standing("main"); !st.At("") {
					t.Fatalf("the member wrote before the check finished: %+v", st)
				}
			})
		})
	}
}

// The server still reports idle between begin and prompt_async reaching it.
// A poll then could settle the turn and take the busy event that follows
// for a turn that Spark did not see begin.
func TestAPromptInTransitIsNotPolledForItsEnd(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		began, release := make(chan struct{}), make(chan struct{})
		holdFirst := sync.OnceFunc(func() {
			close(began)
			<-release
		})
		h := New("lead", dir, nil, nil, func(event string, payload any) {
			if event == EvStatus && payload.(SessionStatus).Busy {
				holdFirst()
			}
		})
		h.ctx, h.state, h.blind = ctx, StateReady, false
		h.Once = func(string) bool { return true }
		polled := false
		h.oc.Run = func(ctx context.Context, args ...string) *exec.Cmd {
			if strings.HasSuffix(args[len(args)-1], "/session/status") {
				polled = true
			}
			// No server is needed. Record the poll without running a command.
			stopped, stop := context.WithCancel(ctx)
			stop()
			return exec.CommandContext(stopped, filepath.Join(dir, "unused"))
		}
		sent := make(chan error, 1)
		go func() { sent <- h.Send("main", "记住：我的分支名都以 jx/ 开头。", "stub/model", "") }()
		<-began
		go h.reconcileLoop(ctx)
		time.Sleep(4 * time.Second)
		synctest.Wait()
		if polled {
			t.Error("Spark polled for the turn's end before the prompt was sent")
		}
		close(release)
		if err := <-sent; !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("expected the missing request folder, got %v", err)
		}
		if h.Standing("main").Busy {
			t.Error("the failed send left the conversation busy")
		}
		// A later turn is followed as usual.
		if _, _, err := h.begin("main", "", true); err != nil {
			t.Fatal(err)
		}
		time.Sleep(4 * time.Second)
		synctest.Wait()
		if !polled {
			t.Error("the next turn was never polled")
		}
	})
}

// While the list of conversations gets no answer, the connection stays blind
// and the reconcile loop looks again; a look that waits out its time does not
// hold the loop up, which is all that follows a turn whose events lor does
// not pass through.
func TestATurnIsFollowedWhileTheListOfConversationsHangs(t *testing.T) {
	f := setup(t, "MOCKLOR_HOLD_STREAM=1", "MOCKLOR_CURL_HANGS=GET /session")
	f.hub.mu.Lock()
	blind := f.hub.blind
	f.hub.mu.Unlock()
	if !blind {
		t.Fatal("the list of conversations answered, so this shows nothing")
	}
	s, err := f.hub.CreateSession()
	if err != nil {
		t.Fatal(err)
	}
	if err := f.hub.Send(s.ID, "hello", "", ""); err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	for done := false; !done; {
		if time.Since(began) > 10*time.Second {
			t.Fatalf("the turn was not followed to its end within 10s while the list of conversations got no answer")
		}
		time.Sleep(50 * time.Millisecond)
		f.rec.mu.Lock()
		for _, e := range f.rec.events {
			done = done || idle(s.ID)(e.name, e.payload)
		}
		f.rec.mu.Unlock()
	}
	tr, _ := f.hub.Transcript(s.ID)
	if len(tr.Messages) != 2 || tr.Busy {
		t.Fatalf("transcript: busy=%v %+v", tr.Busy, tr.Messages)
	}
}

// A conversation can be started with permission rules of its own. A server
// that refuses them gives a plain conversation, and the caller is told.
func TestConversationWithRules(t *testing.T) {
	rules := []opencode.Rule{{Permission: "bash", Pattern: "rm *", Action: "ask"}}
	f := setup(t)
	s, kept, err := f.hub.CreateSessionWith(rules)
	if err != nil || s.ID == "" || !kept {
		t.Fatalf("CreateSessionWith: %+v, kept %v, %v", s, kept, err)
	}
	if has, known := f.hub.Has(s.ID); !known || !has {
		t.Errorf("the hub does not know the conversation it made")
	}

	old := setup(t, "MOCKLOR_NO_RULES=1")
	s, kept, err = old.hub.CreateSessionWith(rules)
	if err != nil || s.ID == "" || kept {
		t.Fatalf("on a server that refuses rules: %+v, kept %v, %v", s, kept, err)
	}
	if err := old.hub.Send(s.ID, "hello there", "", ""); err != nil {
		t.Errorf("the plain conversation takes no message: %v", err)
	}
}

// What Spark sends for a scheduled run starts a turn of its own or is not
// sent: while a turn runs, and while the conversation waits for the member,
// it is refused with nothing changed. And the conversation keeps whose word
// each message was, so a run knows the turns that are its own.
func TestAMessageThatStartsATurnOfItsOwn(t *testing.T) {
	f := setup(t)
	s, err := f.hub.CreateSession()
	if err != nil {
		t.Fatal(err)
	}
	if st := f.hub.Standing(s.ID); st.By != "" || st.Shared {
		t.Fatalf("a conversation nothing was sent into stands at %+v", st)
	}
	// Two of them at once: one begins the turn, the other is refused.
	from := f.rec.count()
	errs := make(chan error, 2)
	for _, by := range []string{"run:1", "run:2"} {
		go func() { errs <- f.hub.SendFor(by, true, s.ID, "hello there", "", "") }()
	}
	first, second := <-errs, <-errs
	if (first == nil) == (second == nil) || (first != nil && !errors.Is(first, ErrInTurn)) || (second != nil && !errors.Is(second, ErrInTurn)) {
		t.Fatalf("two messages that each start a turn, sent at once: %v and %v", first, second)
	}
	st := f.hub.Standing(s.ID)
	if !st.Busy || st.Shared || (st.By != "run:1" && st.By != "run:2") {
		t.Fatalf("the turn one of them began stands at %+v", st)
	}
	own := st.By
	f.rec.wait(t, from, "the reply to start", func(name string, payload any) bool {
		u, ok := payload.(MessageUpdate)
		return ok && u.Message.Role == "assistant" && len(u.Message.Parts) > 0
	})
	// While it runs another is refused, and the turn is still the first one's alone.
	if err := f.hub.SendFor("run:3", true, s.ID, "and me", "", ""); !errors.Is(err, ErrInTurn) {
		t.Fatalf("a message that starts a turn of its own, sent into one that runs: %v", err)
	}
	if st := f.hub.Standing(s.ID); !st.At(own) {
		t.Fatalf("after a message that was refused the turn stands at %+v", st)
	}
	// What comes at the same word joins it, and it stays that word's alone.
	if err := f.hub.SendNote(own, s.ID, nil, "A reply", "It is back.", "All went well.", "", ""); err != nil {
		t.Fatal(err)
	}
	if st := f.hub.Standing(s.ID); !st.At(own) {
		t.Fatalf("after a message at the same word the turn stands at %+v", st)
	}
	// The member speaks into it: the last word is theirs, and the turn is nobody's alone.
	if err := f.hub.Send(s.ID, "and keep it short", "", ""); err != nil {
		t.Fatal(err)
	}
	if st := f.hub.Standing(s.ID); st.By != "" || !st.Shared || st.At(own) || st.At("") {
		t.Fatalf("after the member spoke into it the turn stands at %+v", st)
	}
	f.rec.wait(t, from, "the turn to end", idle(s.ID))
	tr, err := f.hub.Transcript(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	hello := 0
	for _, m := range tr.Messages {
		if m.Role != "user" {
			continue
		}
		if strings.Contains(text(m), "and me") {
			t.Errorf("a message that was refused is in the conversation: %q", text(m))
		}
		if strings.Contains(text(m), "hello there") {
			hello++
		}
	}
	if hello != 1 {
		t.Errorf("of two messages sent at once %d are in the conversation", hello)
	}

	// The turn over, the next one is at one word again.
	from = f.rec.count()
	if err := f.hub.SendFor("run:3", true, s.ID, "hello again", "", ""); err != nil {
		t.Fatal(err)
	}
	if st := f.hub.Standing(s.ID); !st.At("run:3") {
		t.Fatalf("a new turn stands at %+v", st)
	}
	f.rec.wait(t, from, "the turn to end", idle(s.ID))

	// A conversation that waits for the member takes none either.
	from = f.rec.count()
	if err := f.hub.Send(s.ID, "please push this", "", ""); err != nil {
		t.Fatal(err)
	}
	payload, _ := f.rec.wait(t, from, "a permission request", func(name string, _ any) bool { return name == EvPermission })
	if err := f.hub.SendFor("run:4", true, s.ID, "is it done?", "", ""); !errors.Is(err, ErrInTurn) {
		t.Fatalf("sent into a conversation that waits for the member: %v", err)
	}
	if st := f.hub.Standing(s.ID); !st.At("") || len(st.Permissions) != 1 {
		t.Fatalf("the member's turn stands at %+v", st)
	}
	if err := f.hub.ReplyPermission(payload.(PermissionRequest).Permission.ID, "once"); err != nil {
		t.Fatal(err)
	}
	f.rec.wait(t, from, "the turn to end", idle(s.ID))
}

// When the model side pushes back, OpenCode asks the model again by itself
// and says why, and when. Whoever follows the conversation reads that off how
// it stands, from the first try that failed until something of a reply
// arrives or the turn ends, and no longer: a turn that is late is not one
// that hangs.
func TestStandingSaysTheModelIsBeingRetried(t *testing.T) {
	// At this pace the stand-in's model is retried for long enough to be looked at.
	f := setup(t, "MOCKLOR_PACE_MS=20")
	s, err := f.hub.CreateSession()
	if err != nil {
		t.Fatal(err)
	}
	retried := func(name string, payload any) bool {
		st, ok := payload.(SessionStatus)
		return name == EvStatus && ok && st.SessionID == s.ID && st.Retry != ""
	}
	from, began := f.rec.count(), time.Now()
	if err := f.hub.Send(s.ID, "simulate retry", "", ""); err != nil {
		t.Fatal(err)
	}
	payload, next := f.rec.wait(t, from, "the model to be retried", retried)
	why := payload.(SessionStatus).Retry
	st := f.hub.Standing(s.ID)
	if !st.Busy || st.Retry != why || why != "Provider is overloaded" {
		t.Fatalf("while the model is retried (%q) the conversation stands at %+v", why, st)
	}
	// OpenCode says when it makes the call again: the stand-in's is about a second away.
	if wait := st.RetryNext.Sub(began); wait <= 0 || wait > time.Minute {
		t.Fatalf("the model call is made again at %v, %v after the turn began", st.RetryNext, wait)
	}
	// The call is made again: the turn is busy, as in any call, and the page
	// is told so. Nothing of a reply has come, so the conversation still
	// stands as one whose model is retried: one look between two tries does
	// not take it for a turn that works.
	_, next = f.rec.wait(t, next, "the call to be made again", func(name string, payload any) bool {
		st, ok := payload.(SessionStatus)
		return name == EvStatus && ok && st.SessionID == s.ID && st.Busy && st.Retry == ""
	})
	if st := f.hub.Standing(s.ID); !st.Busy || st.Retry != why {
		t.Fatalf("while the model call is made again the conversation stands at %+v", st)
	}
	// The model answers at last: the turn goes on, and nothing is retried any more.
	f.rec.wait(t, next, "the model's answer", func(name string, payload any) bool {
		u, ok := payload.(MessageUpdate)
		return ok && u.SessionID == s.ID && u.Message.Role == "assistant" && text(u.Message) != ""
	})
	if st := f.hub.Standing(s.ID); st.Retry != "" {
		t.Fatalf("with the turn going on again the conversation stands at %+v", st)
	}
	f.rec.wait(t, next, "the turn to end", idle(s.ID))
	if st := f.hub.Standing(s.ID); st.Busy || st.Retry != "" || st.Error != "" || !strings.Contains(st.Reply, "third retry") {
		t.Fatalf("after a turn whose model was retried the conversation stands at %+v", st)
	}

	// A turn stopped while its model is retried takes the retry with it. Its
	// end is looked for after its own retry: a turn ends with two events,
	// and the second of the turn before may come after this one was sent.
	from = f.rec.count()
	if err := f.hub.Send(s.ID, "simulate retry", "", ""); err != nil {
		t.Fatal(err)
	}
	_, next = f.rec.wait(t, from, "the model to be retried again", retried)
	// A message that joins the turn meanwhile is the member's, and no sign
	// that the model answers: the conversation stands as retried still.
	if err := f.hub.Send(s.ID, "and keep it short", "", ""); err != nil {
		t.Fatal(err)
	}
	f.rec.wait(t, next, "the message that joins the turn to be kept", func(name string, payload any) bool {
		u, ok := payload.(MessageUpdate)
		return ok && u.SessionID == s.ID && u.Message.Role == "user" && text(u.Message) == "and keep it short"
	})
	if st := f.hub.Standing(s.ID); !st.Busy || st.Retry != why {
		t.Fatalf("with a message that joined a turn whose model is retried the conversation stands at %+v", st)
	}
	if err := f.hub.Abort(s.ID); err != nil {
		t.Fatal(err)
	}
	f.rec.wait(t, next, "the stopped turn to end", idle(s.ID))
	if st := f.hub.Standing(s.ID); st.Busy || st.Retry != "" {
		t.Fatalf("after a turn stopped while its model was retried the conversation stands at %+v", st)
	}
}
