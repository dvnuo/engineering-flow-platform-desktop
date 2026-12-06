package chat

import (
	"strings"
	"testing"
	"time"

	"engineering-flow-platform-desktop/internal/opencode"
	"engineering-flow-platform-desktop/internal/store"
)

// ask sends one message and waits for the turn to end.
func (f *fixture) ask(t *testing.T, sessionID, message string) {
	t.Helper()
	from := f.rec.count()
	if err := f.hub.Send(sessionID, message, "", ""); err != nil {
		t.Fatal(err)
	}
	f.rec.wait(t, from, "the turn to end", idle(sessionID))
}

// revertOf reads where the server says the conversation is rolled back to.
func (f *fixture) revertOf(t *testing.T, sessionID string) string {
	t.Helper()
	list, live := f.hub.Sessions()
	if !live {
		t.Fatal("sessions should come from the server")
	}
	for _, s := range list {
		if s.ID == sessionID {
			return s.Revert
		}
	}
	t.Fatalf("session %s is not listed", sessionID)
	return ""
}

func users(list []opencode.Message) []opencode.Message {
	var out []opencode.Message
	for _, m := range list {
		if m.Role == "user" {
			out = append(out, m)
		}
	}
	return out
}

func TestUndoAndRedo(t *testing.T) {
	f := setup(t)
	s, err := f.hub.CreateSession()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.hub.Undo(s.ID); err != ErrNothingToUndo {
		t.Fatalf("Undo in an empty conversation: %v", err)
	}
	f.ask(t, s.ID, "first question")
	f.ask(t, s.ID, "second question")
	tr, _ := f.hub.Transcript(s.ID)
	asked := users(tr.Messages)
	if len(tr.Messages) != 4 || len(asked) != 2 {
		t.Fatalf("transcript before undo: %d messages, %d of the user", len(tr.Messages), len(asked))
	}

	// Each undo takes one more of the user's messages back and hands its text over.
	from := f.rec.count()
	got, err := f.hub.Undo(s.ID)
	if err != nil || got != "second question" {
		t.Fatalf("first Undo: %q, %v", got, err)
	}
	if at := f.revertOf(t, s.ID); at != asked[1].ID {
		t.Errorf("rolled back to %q, want the second question %q", at, asked[1].ID)
	}
	// The page hears of it at once, not only when the event stream says so.
	f.rec.wait(t, from, "the session update", func(name string, payload any) bool {
		u, ok := payload.(SessionUpdate)
		return name == EvSession && ok && u.Session.ID == s.ID && u.Session.Revert == asked[1].ID
	})
	if got, err = f.hub.Undo(s.ID); err != nil || got != "first question" {
		t.Fatalf("second Undo: %q, %v", got, err)
	}
	if at := f.revertOf(t, s.ID); at != asked[0].ID {
		t.Errorf("rolled back to %q, want the first question %q", at, asked[0].ID)
	}
	if _, err := f.hub.Undo(s.ID); err != ErrNothingToUndo {
		t.Errorf("third Undo: %v", err)
	}

	// Redo goes forward the same way and ends with nothing rolled back.
	if err := f.hub.Redo(s.ID); err != nil {
		t.Fatal(err)
	}
	if at := f.revertOf(t, s.ID); at != asked[1].ID {
		t.Errorf("after one Redo rolled back to %q, want %q", at, asked[1].ID)
	}
	if err := f.hub.Redo(s.ID); err != nil {
		t.Fatal(err)
	}
	if at := f.revertOf(t, s.ID); at != "" {
		t.Errorf("after two Redos still rolled back to %q", at)
	}
	if err := f.hub.Redo(s.ID); err != ErrNothingToRedo {
		t.Errorf("third Redo: %v", err)
	}
	if tr, _ = f.hub.Transcript(s.ID); len(tr.Messages) != 4 {
		t.Errorf("redo should leave all 4 messages, got %d", len(tr.Messages))
	}

	// A new message after an undo replaces what was taken back.
	if _, err := f.hub.Undo(s.ID); err != nil {
		t.Fatal(err)
	}
	f.ask(t, s.ID, "another second question")
	tr, _ = f.hub.Transcript(s.ID)
	asked = users(tr.Messages)
	if len(tr.Messages) != 4 || len(asked) != 2 || text(asked[0]) != "first question" || text(asked[1]) != "another second question" {
		t.Errorf("transcript after undo and a new message: %d messages, user said %q", len(tr.Messages), []string{text(asked[0]), text(asked[len(asked)-1])})
	}
	if at := f.revertOf(t, s.ID); at != "" {
		t.Errorf("still rolled back to %q after a new message", at)
	}
}

// Editing a message, or asking for another reply, rolls the conversation back
// to that message; what is sent next takes the place of the rest.
func TestRewindToAMessage(t *testing.T) {
	f := setup(t)
	s, _ := f.hub.CreateSession()
	f.ask(t, s.ID, "first question")
	f.ask(t, s.ID, "second question")
	f.ask(t, s.ID, "third question")
	tr, _ := f.hub.Transcript(s.ID)
	asked := users(tr.Messages)

	if err := f.hub.Rewind(s.ID, tr.Messages[1].ID); err != ErrNotAMessage {
		t.Errorf("rewinding to a reply: %v", err)
	}
	if err := f.hub.Rewind(s.ID, "msg_nope"); err != ErrNotAMessage {
		t.Errorf("rewinding to a message that is not there: %v", err)
	}
	if at := f.revertOf(t, s.ID); at != "" {
		t.Fatalf("a refused rewind rolled back to %q", at)
	}

	// Back to the second of three, past the last.
	if err := f.hub.Rewind(s.ID, asked[1].ID); err != nil {
		t.Fatal(err)
	}
	if at := f.revertOf(t, s.ID); at != asked[1].ID {
		t.Errorf("rolled back to %q, want the second question %q", at, asked[1].ID)
	}
	f.ask(t, s.ID, "the second question, put better")
	tr, _ = f.hub.Transcript(s.ID)
	asked = users(tr.Messages)
	if len(tr.Messages) != 4 || len(asked) != 2 || text(asked[1]) != "the second question, put better" {
		t.Errorf("after the edit: %d messages, the user said %q", len(tr.Messages), text(asked[len(asked)-1]))
	}

	// A turn that is running is stopped first.
	from := f.rec.count()
	if err := f.hub.Send(s.ID, "write a long answer", "", ""); err != nil {
		t.Fatal(err)
	}
	f.rec.wait(t, from, "the turn to start", func(name string, p any) bool {
		st, ok := p.(SessionStatus)
		return name == EvStatus && ok && st.SessionID == s.ID && st.Busy
	})
	if err := f.hub.Rewind(s.ID, asked[1].ID); err != nil {
		t.Fatal(err)
	}
	f.rec.wait(t, from, "the turn to end", idle(s.ID))
	if at := f.revertOf(t, s.ID); at != asked[1].ID {
		t.Errorf("rolled back to %q during a turn, want %q", at, asked[1].ID)
	}
}

func TestCompactWritesASummary(t *testing.T) {
	f := setup(t)
	s, _ := f.hub.CreateSession()
	f.ask(t, s.ID, "hello there")

	from := f.rec.count()
	if err := f.hub.Compact(s.ID, ""); err != nil {
		t.Fatal(err)
	}
	f.rec.wait(t, from, "the summary to be written", idle(s.ID))
	tr, _ := f.hub.Transcript(s.ID)
	last := tr.Messages[len(tr.Messages)-1]
	if len(tr.Messages) != 3 || last.Role != "assistant" || !strings.Contains(text(last), "So far") {
		t.Errorf("after compacting: %d messages, last %s %q", len(tr.Messages), last.Role, text(last))
	}
	if tr.Busy {
		t.Error("the conversation should be idle after the summary")
	}
}

func TestForkCopiesAConversation(t *testing.T) {
	f := setup(t)
	s, _ := f.hub.CreateSession()
	f.ask(t, s.ID, "hello there")

	copied, err := f.hub.Fork(s.ID, "")
	if err != nil || copied.ID == "" || copied.ID == s.ID {
		t.Fatalf("Fork: %+v, %v", copied, err)
	}
	tr, _ := f.hub.Transcript(copied.ID)
	if len(tr.Messages) != 2 || text(tr.Messages[0]) != "hello there" {
		t.Errorf("the copy: %d messages", len(tr.Messages))
	}
	// The two go their own ways.
	f.ask(t, copied.ID, "only in the copy")
	if tr, _ = f.hub.Transcript(s.ID); len(tr.Messages) != 2 {
		t.Errorf("the original changed: %d messages", len(tr.Messages))
	}
	if list, _ := f.hub.Sessions(); len(list) != 2 {
		t.Errorf("sessions after a fork: %d", len(list))
	}
}

func TestForkFromAMessage(t *testing.T) {
	f := setup(t)
	s, _ := f.hub.CreateSession()
	f.ask(t, s.ID, "first question")
	f.ask(t, s.ID, "second question")
	tr, _ := f.hub.Transcript(s.ID)
	asked := users(tr.Messages)

	// From a message: what came before it, without it.
	copied, err := f.hub.Fork(s.ID, asked[1].ID)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := f.hub.Transcript(copied.ID); len(got.Messages) != 2 || text(got.Messages[0]) != "first question" {
		t.Errorf("forked before the second question: %d messages", len(got.Messages))
	}

	// After an undo, a whole copy leaves out what the undo hid.
	if _, err := f.hub.Undo(s.ID); err != nil {
		t.Fatal(err)
	}
	if at := f.revertOf(t, s.ID); at != asked[1].ID {
		t.Fatalf("rolled back to %q", at)
	}
	whole, err := f.hub.Fork(s.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := f.hub.Transcript(whole.ID); len(got.Messages) != 2 || len(users(got.Messages)) != 1 {
		t.Errorf("forked after an undo: %d messages", len(got.Messages))
	}
	if tr, _ = f.hub.Transcript(s.ID); len(tr.Messages) != 4 {
		t.Errorf("the original changed: %d messages", len(tr.Messages))
	}
}

func statusOf(list []opencode.McpServer, name string) string {
	for _, s := range list {
		if s.Name == name {
			return s.Status
		}
	}
	return ""
}

// An MCP server the user switched off stays off when the server in the
// sandbox is started again, which by itself would connect all of them.
func TestMcpSwitchIsRemembered(t *testing.T) {
	f := setup(t)
	if err := f.st.PutAgent(store.Agent{Name: "demo", Workspace: f.hub.workspace}); err != nil {
		t.Fatal(err)
	}
	list, err := f.hub.Mcp()
	if err != nil || statusOf(list, "mcp-jira") != "connected" || statusOf(list, "mcp-confluence") != "connected" {
		t.Fatalf("at the start: %+v, %v", list, err)
	}

	list, err = f.hub.SetMcp("mcp-jira", false)
	if err != nil || statusOf(list, "mcp-jira") != "disabled" || statusOf(list, "mcp-confluence") != "connected" {
		t.Fatalf("after switching Jira off: %+v, %v", list, err)
	}
	if a, _ := f.st.Agent("demo"); len(a.McpOff) != 1 || a.McpOff[0] != "mcp-jira" {
		t.Errorf("remembered as off: %v", a.McpOff)
	}
	if _, err := f.hub.SetMcp("no-such-server", false); err == nil {
		t.Error("switching an unknown server should fail")
	}
	if a, _ := f.st.Agent("demo"); len(a.McpOff) != 1 {
		t.Errorf("a failed switch must not be remembered: %v", a.McpOff)
	}

	f.hub.Disconnect()
	time.Sleep(200 * time.Millisecond)
	if err := f.hub.Connect(); err != nil {
		t.Fatal(err)
	}
	if list, err = f.hub.Mcp(); err != nil || statusOf(list, "mcp-jira") != "disabled" || statusOf(list, "mcp-confluence") != "connected" {
		t.Errorf("after the server started again: %+v, %v", list, err)
	}

	if list, err = f.hub.SetMcp("mcp-jira", true); err != nil || statusOf(list, "mcp-jira") != "connected" {
		t.Errorf("after switching Jira on again: %+v, %v", list, err)
	}
	if a, _ := f.st.Agent("demo"); len(a.McpOff) != 0 {
		t.Errorf("still remembered as off: %v", a.McpOff)
	}
}
