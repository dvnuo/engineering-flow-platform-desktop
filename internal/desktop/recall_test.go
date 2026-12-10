package desktop

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/hosttools"
	"engineering-flow-platform-spark/internal/opencode"
)

func heardMessage(role string, at time.Time, parts ...opencode.Part) opencode.Message {
	return opencode.Message{Role: role, Created: at.UnixMilli(), Parts: parts}
}

func textPart(text string) opencode.Part { return opencode.Part{Type: "text", Text: text} }

// What efp recall finds in a conversation, and what it says when it finds
// nothing: the member's words, the assistant's and another assistant's reply,
// newest first, and not the question the member is asking now.
func TestWhatIsSaidEarlierIsFound(t *testing.T) {
	at := time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC)
	long := strings.Repeat("We went through the budget line by line. ", 40)
	list := recallable([]opencode.Message{
		heardMessage("user", at, textPart("The offsite is in **Lisbon**, 12 to 14 May. Nothing to do with it yet.")),
		heardMessage("assistant", at.Add(time.Minute), textPart("Noted: Lisbon, 12–14 May.")),
		heardMessage("user", at.Add(time.Hour), textPart("发票号的格式是什么？")),
		heardMessage("assistant", at.Add(time.Hour+time.Minute), opencode.Part{Type: "tool", Tool: "bash", Output: "offsite offsite offsite"}),
		heardMessage("user", at.Add(2*time.Hour), textPart("Errand 1a2b3c “Invoice numbers” is done: billing has replied."),
			opencode.Part{Type: "note", Title: "billing", Text: "Invoice numbers are INV-YYYY-NNNN, counted per year."}),
		heardMessage("assistant", at.Add(2*time.Hour+time.Minute), textPart(long+"The travel budget for the offsite is 4,000 EUR. "+long)),
		heardMessage("user", at.Add(3*time.Hour), textPart("Where did we say the offsite is?")),
		heardMessage("assistant", at.Add(3*time.Hour+time.Second), textPart("Let me look.")),
	})
	if len(list) != 5 {
		t.Fatalf("%d messages can be looked back at, not the 5 that say something before the member's question of now: %+v", len(list), list)
	}
	find := func(args ...string) string {
		t.Helper()
		out, err := recall(list, args)
		if err != nil {
			t.Fatalf("efp recall %v: %v", args, err)
		}
		return out
	}

	// Every word, newest first; a long message is shown around the word.
	out := find("offsite")
	budget, lisbon := strings.Index(out, "travel budget for the offsite"), strings.Index(out, "The offsite is in Lisbon")
	if budget < 0 || lisbon < 0 || budget > lisbon {
		t.Errorf("offsite:\n%s", out)
	}
	if strings.Contains(out, "Where did we say") || strings.Contains(out, "offsite offsite") {
		t.Errorf("the question of now, or a command's output, is found:\n%s", out)
	}
	if len(out) > 2500 || !strings.Contains(out, "…") {
		t.Errorf("a long message is not shown as a passage (%d characters):\n%s", len(out), out)
	}
	if !strings.Contains(out, "#1  2026-11-03") || !strings.Contains(out, "the member") || !strings.Contains(out, "  you\n") {
		t.Errorf("a hit does not say when and who:\n%s", out)
	}
	// Any case, and the marks of markdown are not in the way.
	if out := find("LISBON", "may"); !strings.Contains(out, "The offsite is in Lisbon, 12 to 14 May") {
		t.Errorf("LISBON may:\n%s", out)
	}
	// What another assistant replied, as Spark sent it.
	if out := find("INV-YYYY"); !strings.Contains(out, "INV-YYYY-NNNN") || !strings.Contains(out, "another assistant's reply") {
		t.Errorf("an errand's reply:\n%s", out)
	}
	// Chinese has no spaces between its words.
	if out := find("发票号"); !strings.Contains(out, "发票号的格式是什么") {
		t.Errorf("Chinese:\n%s", out)
	}
	// A question in a sentence: the messages that have most of its words.
	out = find("where", "is", "the", "offsite", "in", "lisbon?")
	if !strings.Contains(out, "No message has all of those words") || !strings.Contains(out, "The offsite is in Lisbon") || strings.Contains(out, "travel budget") {
		t.Errorf("a sentence:\n%s", out)
	}
	if out := find("zanzibar"); !strings.Contains(out, "Nothing said earlier") || !strings.Contains(out, "do not guess") {
		t.Errorf("nothing found:\n%s", out)
	}
	// Around a message: the ones before and after, whole.
	out = find("--near", "#5")
	if !strings.Contains(out, "#3 ") || !strings.Contains(out, "#4 ") || !strings.Contains(out, "#5 ") || strings.Contains(out, "#2 ") {
		t.Errorf("near 5:\n%s", out)
	}
	for _, bad := range [][]string{{"--near"}, {"--near", "9"}, {"--near", "x"}, {"--all", "x"}, {"?", "a"}} {
		if out, err := recall(list, bad); err == nil {
			t.Errorf("efp recall %v is taken: %q", bad, out)
		}
	}
	// More than are shown: the newest, and how many more there are.
	var many []opencode.Message
	for i := 0; i < 9; i++ {
		many = append(many, heardMessage("user", at.Add(time.Duration(i)*time.Hour), textPart("The rota changed again.")))
	}
	many = append(many, heardMessage("user", at.Add(24*time.Hour), textPart("now")))
	out, _ = recall(recallable(many), []string{"rota"})
	if strings.Count(out, "The rota changed") != recallHits || !strings.Contains(out, "#9 ") || strings.Contains(out, "#3 ") || !strings.Contains(out, "3 older messages") {
		t.Errorf("nine hits:\n%s", out)
	}
}

// Only the main assistant looks back, and only in its one conversation.
func TestOnlyTheMainAssistantLooksBack(t *testing.T) {
	a, _, _ := mainApp(t)
	run := func(as string, args ...string) (string, string, int) {
		var out, errs bytes.Buffer
		code := a.recallBuiltin(as).Run(context.Background(), hosttools.BuiltinCall{Args: args, Stdout: &out, Stderr: &errs})
		return out.String(), errs.String(), code
	}
	if a.recallBuiltin("lead").Listed() {
		t.Fatal("efp recall is listed with no main assistant")
	}
	if _, errs, code := run("lead", "offsite"); code == 0 || !strings.Contains(errs, "main assistant") {
		t.Fatalf("an assistant that is not the main one looked back: %d %q", code, errs)
	}
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	if !a.recallBuiltin("lead").Listed() || a.recallBuiltin("hand").Listed() {
		t.Error("efp recall is not the main assistant's alone")
	}
	if out, _, code := run("lead"); code != 0 || !strings.Contains(out, "efp recall --near") {
		t.Errorf("no words: %d %q", code, out)
	}
	connected(t, a, "lead")
	session, err := a.CreateSession("lead")
	if err != nil {
		t.Fatal(err)
	}
	if out, errs, code := run("lead", "offsite"); code != 0 || !strings.Contains(out, "Nothing said earlier") {
		t.Errorf("a conversation with nothing said (%s): %d %q %q", session.ID, code, out, errs)
	}
}
