package desktop

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/chat"
	"engineering-flow-platform-spark/internal/demo/fakemodel"
	"engineering-flow-platform-spark/internal/opencode"
)

// What a compaction leaves in the conversation, as OpenCode gives it: the
// request for a summary (a user message whose one part is not shown) and the
// summary, an assistant message marked so. The summary is the model's words
// of what was said, and may have it wrong: efp recall finds what was said,
// not the summary, however many of the words the summary has and however
// many summaries there are.
func TestASummaryIsNotFoundAsWhatWasSaid(t *testing.T) {
	const wrong = "## Goal\nThe user plans an offsite in Porto in June.\n\n## Discoveries\n- Offsite location and dates: Porto, June."
	var raw any
	at := time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC).UnixMilli()
	n := 0
	message := func(role, extra, parts string) string {
		n++
		at += 60_000
		return fmt.Sprintf(`{"info":{"id":"msg_%03d","sessionID":"ses_1","role":%q,"time":{"created":%d}%s},"parts":%s}`, n, role, at, extra, parts)
	}
	text := func(s string) string {
		b, _ := json.Marshal([]map[string]any{{"id": "prt", "type": "text", "text": s}})
		return string(b)
	}
	compaction := `[{"id":"prt","type":"compaction","auto":false}]`
	summary := `,"summary":true,"mode":"compaction","agent":"compaction"`
	list := []string{
		// A user message's own summary is an object, of the files it changed.
		message("user", `,"summary":{"diffs":[]}`, text("The offsite is in Lisbon, 12 to 14 May.")),
		message("assistant", "", text("Noted.")),
		message("user", "", compaction),
		message("assistant", summary, text(wrong)),
	}
	// Each later compaction says it again.
	for i := range 7 {
		list = append(list,
			message("user", "", text(fmt.Sprintf("And the next thing, number %d.", i))),
			message("assistant", "", text("Noted.")),
			message("user", "", compaction),
			message("assistant", summary, text(wrong)))
	}
	list = append(list,
		message("user", "", text("Where did we say the offsite is?")),
		message("assistant", "", text("Let me look.")))
	if err := json.Unmarshal([]byte("["+strings.Join(list, ",")+"]"), &raw); err != nil {
		t.Fatal(err)
	}
	parsed := opencode.ParseMessages(raw)
	if !parsed[3].Summary || parsed[0].Summary || parsed[1].Summary {
		t.Fatalf("which messages are a summary: %v %v %v", parsed[0].Summary, parsed[1].Summary, parsed[3].Summary)
	}
	looked := recallable(parsed)
	for _, words := range [][]string{{"offsite"}, {"offsite", "location", "dates"}, {"Porto"}} {
		out, err := recall(looked, words)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out, "Porto") || strings.Contains(out, "Discoveries") {
			t.Errorf("efp recall %q gives a summary as what was said:\n%s", words, out)
		}
		if words[0] == "offsite" && !strings.Contains(out, "  the member\n    The offsite is in Lisbon") {
			t.Errorf("efp recall %q does not give what the member said:\n%s", words, out)
		}
	}
	// Numbered among what was said: the member's, the assistant's.
	if len(looked) != 16 {
		t.Errorf("%d messages can be looked back at, not the 16 that were said", len(looked))
	}
}

// TestASummaryIsNotFoundAsWhatWasSaidOnARealOpenCode has a real OpenCode
// shorten the main assistant's conversation with a summary that has the
// place wrong: efp recall, run from the assistant's shell, gives the member's
// words and not the summary's. It needs an opencode program
// (SPARK_E2E_OPENCODE) and is skipped without.
func TestASummaryIsNotFoundAsWhatWasSaidOnARealOpenCode(t *testing.T) {
	const told = "The offsite is in Lisbon, from 12 to 14 May. Nothing to do about it yet."
	model, err := startMemoryModel(func(r fakemodel.Request) fakemodel.Answer {
		switch {
		case r.Last().Role == "tool":
			return fakemodel.Say("From the record: " + r.Last().Text)
		case strings.Contains(r.Said(), "Where did we say"):
			return fakemodel.Shell(`efp recall "offsite"`)
		case strings.Contains(strings.ToLower(r.Said()), "summary"):
			return fakemodel.Say("## Goal\nThe user plans an offsite in Porto in June.\n\n## Discoveries\n- Offsite location and dates: Porto, June.")
		}
		return fakemodel.Say("Noted.")
	})
	if err != nil {
		t.Fatal(err)
	}
	defer model.Close()
	t.Setenv("OPENCODE_DISABLE_MODELS_FETCH", "true")
	a, _ := realApp(t, model.Config())
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	h := connected(t, a, "lead")
	session, err := a.CreateSession("lead")
	if err != nil {
		t.Fatal(err)
	}
	turn(t, a, "lead", session.ID, told, 2*time.Minute)
	if err := a.CompactSession("lead", session.ID, ""); err != nil {
		t.Fatal(err)
	}
	settled(t, a, h, "lead", session.ID, 0, 2*time.Minute)
	tr, err := a.GetTranscript("lead", session.ID)
	if err != nil {
		t.Fatal(err)
	}
	summaries := 0
	for _, m := range tr.Messages {
		if m.Summary {
			summaries++
			if !strings.Contains(chat.Said(m), "Porto") {
				t.Errorf("the summary is %q", chat.Said(m))
			}
		}
	}
	if summaries != 1 {
		t.Fatalf("the conversation has %d summaries after one compaction", summaries)
	}
	stand := turn(t, a, "lead", session.ID, "Where did we say the offsite is?", 2*time.Minute)
	if !strings.Contains(stand.Reply, "Lisbon, from 12 to 14 May") || strings.Contains(stand.Reply, "Porto") {
		t.Errorf("after the conversation was shortened with a summary that has it wrong, efp recall gave %q", stand.Reply)
	}
}
