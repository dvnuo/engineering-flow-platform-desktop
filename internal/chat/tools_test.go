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

	"engineering-flow-platform-desktop/internal/hosttools"
	"engineering-flow-platform-desktop/internal/opencode"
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
		return hosttools.Launch{}, errors.New(tool + " is switched off. The member can switch the Jira connector on in EFP Desktop, under Connectors")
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
