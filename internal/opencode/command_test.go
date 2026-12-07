package opencode

import (
	"strings"
	"testing"
)

func TestTheUsersWordsGoIntoATemplateAsOpenCodePutsThem(t *testing.T) {
	for _, c := range []struct {
		template, args string
		appendWords    bool
		want           string
	}{
		{"Review $ARGUMENTS now", "the parser", true, "Review the parser now"},
		{"From $1 to $2", `a "b c" d`, true, "From a to b c d"}, // the last takes the rest, quotes dropped
		{"Only $1 and $3", "x", true, "Only x and"},
		{"# Skill\n\nDo it.", "main.go", true, "# Skill\n\nDo it.\n\nmain.go"},
		{"# Skill\n\nDo it.", "main.go", false, "# Skill\n\nDo it."},
		{"# Skill\n\nDo it.\n\n", "", true, "# Skill\n\nDo it."},
	} {
		if got := ExpandTemplate(c.template, c.args, c.appendWords); got != c.want {
			t.Errorf("%q with %q: %q, want %q", c.template, c.args, got, c.want)
		}
	}
}

func TestALeadTellsACommandsMessageFromTheUsersOwn(t *testing.T) {
	long := "You are a code reviewer. Review the uncommitted changes in this project"
	for _, c := range []struct {
		template, want string
		words          bool
	}{
		{"\n  " + long + " for: $ARGUMENTS\n", long + " for:", true},
		{long + "\n\n", long, true}, // the words are added after it
		{long + " for: $ARGUMENTS, then fix them", long + " for:", false},
		{long + " then run !`git diff` and $1", long + " then run", false},
		{"Short: $ARGUMENTS", "", false}, // too short to tell
		{"", "", false},
	} {
		if got, words := leadOf(c.template); got != c.want || words != c.words {
			t.Errorf("%q: lead %q %v, want %q %v", c.template, got, words, c.want, c.words)
		}
	}
	// What OpenCode makes of the template begins with the lead, words or none,
	// and what follows it is the words.
	for _, template := range []string{long + " for: $ARGUMENTS", long} {
		for _, args := range []string{"", "the parser"} {
			lead, _ := leadOf(template)
			msg := ExpandTemplate(template, args, true)
			if !strings.HasPrefix(msg, lead) || strings.TrimSpace(msg[len(lead):]) != args {
				t.Errorf("%q: lead %q", msg, lead)
			}
		}
	}
	if lead, words := leadOf(strings.Repeat("长", 400)); len(lead) > 300 || words || !strings.HasPrefix(strings.Repeat("长", 400), lead) {
		t.Errorf("a long lead: %d bytes, words %v", len(lead), words)
	}
	if !RunsShell("Run !`git status` first") || RunsShell("Use `git status`") {
		t.Error("shell commands of a template")
	}
}

func TestASkillsMessageShowsWhatWasTypedAndFoldsTheSkill(t *testing.T) {
	parts := SkillParts("pptx", "# PowerPoint\n\nMake decks.", "做一份季度汇报", "/pptx 做一份季度汇报")
	if len(parts) != 2 || parts[0]["synthetic"] != true || parts[1]["text"] != "/pptx 做一份季度汇报" {
		t.Fatalf("parts: %+v", parts)
	}
	// As OpenCode gives the message back.
	msg := ParseMessage(obj{
		"info": obj{"id": "msg_1", "role": "user"},
		"parts": []any{
			obj{"id": "prt_1", "type": "text", "text": parts[0]["text"], "synthetic": true, "metadata": obj{SkillMeta: "pptx"}},
			obj{"id": "prt_2", "type": "text", "text": parts[1]["text"]},
			obj{"id": "prt_3", "type": "text", "text": "a note of OpenCode's", "synthetic": true},
		},
	})
	if len(msg.Parts) != 2 || msg.Parts[0].Type != "skill" || msg.Parts[0].Title != "pptx" || msg.Parts[0].Text != "# PowerPoint\n\nMake decks." ||
		msg.Parts[1].Type != "text" || msg.Parts[1].Text != "/pptx 做一份季度汇报" {
		t.Fatalf("parsed: %+v", msg.Parts)
	}

	list := ParseCommands([]any{
		obj{"name": "review", "source": "command", "template": "You are a code reviewer. Review the uncommitted changes: $ARGUMENTS"},
		obj{"name": "jira-prompt", "source": "mcp", "template": obj{}}, // made on use
	})
	if list[1].Name != "review" || list[1].Template == "" || list[1].Lead != "You are a code reviewer. Review the uncommitted changes:" || !list[1].Words ||
		list[0].Template != "" || list[0].Lead != "" {
		t.Fatalf("commands: %+v", list)
	}
}
