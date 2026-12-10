package chat

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/hosttools"
	"engineering-flow-platform-spark/internal/opencode"
)

// stubTools is a member with one tool, jira, and a switch for it.
type stubTools struct {
	mu  sync.Mutex
	on  bool
	log []hosttools.Record
}

func (s *stubTools) set(on bool) {
	s.mu.Lock()
	s.on = on
	s.mu.Unlock()
}

func (s *stubTools) Commands() []hosttools.Command {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.on {
		return nil
	}
	return []hosttools.Command{{Name: "jira", About: "Jira issues"}}
}

func (s *stubTools) Lookup(tool string) (hosttools.Launch, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if tool != "jira" || !s.on {
		return hosttools.Launch{}, errors.New(tool + " is switched off. The member can switch the Jira connector on in Spark, under Connectors")
	}
	self, _ := os.Executable()
	return hosttools.Launch{Path: self, Env: append(os.Environ(), "EFP_TEST_MOCKTOOL=jira")}, nil
}

func (s *stubTools) Log(rec hosttools.Record) {
	s.mu.Lock()
	s.log = append(s.log, rec)
	s.mu.Unlock()
}

func (s *stubTools) records() []hosttools.Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]hosttools.Record(nil), s.log...)
}

// toolCall returns the shell call of the last answer, and the answer's text.
func toolCall(t *testing.T, list []opencode.Message) (output, answer string) {
	t.Helper()
	last := list[len(list)-1]
	for _, part := range last.Parts {
		if part.Type == "tool" && part.Tool == "bash" {
			output = part.Output
		}
	}
	return output, text(last)
}

// reconnect connects the fixture's agent again, with tools this time.
func (f *fixture) reconnect(t *testing.T, tools Tools) {
	t.Helper()
	f.hub.Disconnect()
	f.hub.Tools = tools
	if err := f.hub.Connect(); err != nil {
		t.Fatal(err)
	}
}

func TestAgentRunsToolOnThisMachine(t *testing.T) {
	f := setup(t)
	tools := &stubTools{on: true}
	f.reconnect(t, tools)

	folder := filepath.Join(f.hub.workspace, FolderName)
	for _, name := range []string{"bin/efp", "bin/jira", "TOOLS.md", "opencode.json", "serve.sh", "server.gen"} {
		if _, err := os.Stat(filepath.Join(folder, filepath.FromSlash(name))); err != nil {
			t.Errorf("%s was not written: %v", name, err)
		}
	}
	if note, _ := os.ReadFile(filepath.Join(folder, "TOOLS.md")); !strings.Contains(string(note), "`jira`") {
		t.Errorf("the note does not list jira:\n%s", note)
	}

	session, err := f.hub.CreateSession()
	if err != nil {
		t.Fatal(err)
	}
	f.ask(t, session.ID, "用本机的工具查一下 Jira")
	transcript, err := f.hub.Transcript(session.ID)
	if err != nil {
		t.Fatal(err)
	}
	output, answer := toolCall(t, transcript.Messages)
	if !strings.Contains(output, `"ok": true`) || !strings.Contains(output, "DEMO-128") {
		t.Fatalf("the tool's output did not come back:\n%s", output)
	}
	if !strings.Contains(answer, "DEMO-131") {
		t.Fatalf("answer:\n%s", answer)
	}
	if log := tools.records(); len(log) != 1 || log[0].Tool != "jira" || log[0].Exit != 0 || log[0].Agent != "demo" {
		t.Fatalf("log = %+v", log)
	}

	// Switched off while connected: the command goes, and a call is refused in words.
	tools.set(false)
	f.hub.RefreshTools()
	if _, err := os.Stat(filepath.Join(folder, "bin", "jira")); !os.IsNotExist(err) {
		t.Errorf("the jira command is still there (%v)", err)
	}
	f.ask(t, session.ID, "再用本机的工具查一次")
	transcript, _ = f.hub.Transcript(session.ID)
	output, answer = toolCall(t, transcript.Messages)
	if !strings.Contains(output, "switched off") || !strings.Contains(answer, "switched off") {
		t.Fatalf("output:\n%s\nanswer:\n%s", output, answer)
	}
}

func TestToolsStopAnsweringAfterDisconnect(t *testing.T) {
	f := setup(t)
	f.reconnect(t, &stubTools{on: true})
	folder := filepath.Join(f.hub.workspace, FolderName)
	time.Sleep(300 * time.Millisecond)
	if answer, err := hosttools.Call(context.Background(), folder, []string{"jira", "issue", "list"}, "/workspace", nil); err != nil || answer.Exit != 0 {
		t.Fatalf("while connected: %v %+v", err, answer)
	}
	f.hub.Disconnect()
	time.Sleep(300 * time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := hosttools.Call(ctx, folder, []string{"jira", "issue", "list"}, "/workspace", nil); err == nil {
		t.Fatal("a tool ran for an agent that is not connected")
	}
}

// A server that an earlier version of the app started does not have the tools
// on its PATH. It is replaced on connect, unless it is in the middle of a turn.
func TestServerFromAnEarlierVersionIsReplaced(t *testing.T) {
	f := setup(t)
	f.hub.Disconnect() // the server the fixture started goes with its connection
	gone := time.Now().Add(20 * time.Second)
	for f.hub.oc.Healthy(context.Background()) {
		if time.Now().After(gone) {
			t.Fatal("the fixture's server is still running")
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err := os.Remove(f.hub.genFile()); err != nil {
		t.Fatal(err)
	}
	old := f.lor.Exec(context.Background(), "demo", "bash", "-l", guestDir+"/serve.sh")
	if err := old.Start(); err != nil {
		t.Fatal(err)
	}
	stopped := make(chan struct{})
	go func() { _ = old.Wait(); close(stopped) }()
	t.Cleanup(func() { _ = old.Process.Kill() })
	deadline := time.Now().Add(20 * time.Second)
	for !f.hub.oc.Healthy(context.Background()) {
		if time.Now().After(deadline) {
			t.Fatal("the old server never answered")
		}
		time.Sleep(100 * time.Millisecond)
	}
	marker := f.hub.genFile()
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("a server the app did not start is marked as its own (%v)", err)
	}

	if err := f.hub.Connect(); err != nil {
		t.Fatal(err)
	}
	defer f.hub.Disconnect()
	select {
	case <-stopped:
	case <-time.After(10 * time.Second):
		t.Fatal("the old server is still running")
	}
	// The marker names the way the server was started and what it was started
	// with: its configuration, and no instructions or skills.
	data, _ := os.ReadFile(marker)
	if fields := strings.Fields(string(data)); len(fields) != 3 || fields[0] != serverGen || len(fields[1]) != 16 || fields[2] != "-" ||
		kitOf(string(data)) != "" {
		t.Fatalf("marker = %q", data)
	}
	if _, err := f.hub.CreateSession(); err != nil {
		t.Fatalf("the new server does not work: %v", err)
	}
}

// Every agent is told that the app's folder in its project is Spark's own and
// no part of the project, in the file its server is started with as
// instructions and reads again on every turn. Without it an agent that tidies
// a project offers the folder's files as clutter, or deletes its own commands.
// The file lists the tools too, so the test is of an agent that has none and
// no kit, and of one that has both.
func TestEveryAgentIsToldTheFolderIsSparks(t *testing.T) {
	f := setup(t)
	told := func(who string) string {
		t.Helper()
		if c := f.config(t); len(c.Instructions) == 0 || c.Instructions[0] != hosttools.InstructionsPath {
			t.Fatalf("%s: its server's instructions do not name the note: %v", who, c.Instructions)
		}
		data, err := os.ReadFile(f.own(hosttools.ToolsFile))
		if err != nil {
			t.Fatalf("%s has no note: %v", who, err)
		}
		note := string(data)
		for _, want := range []string{"/workspace/.spark here, is Spark's own", "not part of the member's project",
			"Leave it out of what you list, search, clean up or commit", "do not change or delete anything in it"} {
			if !strings.Contains(note, want) {
				t.Errorf("%s is not told %q:\n%s", who, want, note)
			}
		}
		return note
	}

	// No tool is switched on and there is no kit: the note says this alone.
	if note := told("an agent with no tool and no kit"); strings.Contains(note, "Tools that run") {
		t.Errorf("the note lists tools with none switched on:\n%s", note)
	}
	if exists(f.own("kit")) || exists(f.own(desktopNote)) {
		t.Fatal("the agent has a kit")
	}

	// A connector switched on and a kit with instructions: it says so still,
	// beside the tool, and is the first of the files the server is told of.
	tools := &stubTools{on: true}
	src := &source{}
	src.set(reviewerKit(t), nil)
	f.hub.Kit = src.get
	f.reconnect(t, tools)
	if note := told("an agent with a tool and a kit"); !strings.Contains(note, "`jira`") {
		t.Errorf("the note does not list jira:\n%s", note)
	}
	if c := f.config(t); len(c.Instructions) != 4 || !exists(f.own("kit/AGENTS.md")) || !exists(f.own(desktopNote)) {
		t.Fatalf("the agent has no kit: %v", c.Instructions)
	}

	// The connector switched off while connected: the tool goes from the note
	// at once, and what it says of the folder stays.
	tools.set(false)
	f.hub.RefreshTools()
	if note := told("an agent whose tool was switched off"); strings.Contains(note, "`jira`") {
		t.Errorf("the note still lists jira:\n%s", note)
	}
}
