package opencode

import (
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// A slash command, as OpenCode runs it (POST /session/{id}/command), becomes
// a user message whose text is the command's whole template with the user's
// words put in. For a skill that is the whole SKILL.md, and the conversation
// would show it as what the user wrote. Spark sends a skill itself instead,
// as Claude Code does: the message is what the user typed, and the skill goes
// with it in a part the conversation does not show (SkillParts).

// SkillMeta is the key of the metadata that marks the part holding a skill a
// message called; its value is the skill's name.
const SkillMeta = "sparkSkill"

// SkillParts is a user message that calls a skill: the skill's text with the
// user's words put in where it asks for them, in a synthetic part, which
// OpenCode sends to the model and no client shows, then what the user typed.
func SkillParts(name, template, arguments, typed string) []map[string]any {
	return []map[string]any{
		{"type": "text", "text": ExpandTemplate(template, arguments, false), "synthetic": true,
			"metadata": map[string]any{SkillMeta: name}},
		{"type": "text", "text": typed},
	}
}

// NoteMeta is the key of the metadata that marks the part holding what Spark
// sends with a message of its own, such as what an assistant replied to work
// handed to it; its value is what the conversation calls the part.
const NoteMeta = "sparkNote"

// SentMeta is the key of the metadata that marks the text of a message Spark
// sent at a word other than the member's own (chat.Standing.By: a scheduled
// run's, an errand's outcome); its value is that word. OpenCode keeps it with
// the message, so it still says, months later, that the member did not write
// the message.
const SentMeta = "sparkSent"

// MarkSent marks a message's parts as sent at the word by (SentMeta), on its
// first text that is not synthetic: the text the conversation shows. An empty
// by, the member's own, marks nothing.
func MarkSent(parts []map[string]any, by string) {
	if by == "" {
		return
	}
	for _, p := range parts {
		if synthetic, _ := p["synthetic"].(bool); p["type"] != "text" || synthetic {
			continue
		}
		meta, _ := p["metadata"].(map[string]any)
		if meta == nil {
			meta = map[string]any{}
		}
		meta[SentMeta] = by
		p["metadata"] = meta
		return
	}
}

// ErrandMeta is the key of the metadata that marks the message Spark sends
// into the main assistant's conversation when an errand ends: the
// conversation draws that message as an event of its own, not as words of the
// member's. The model reads the message's text, not its metadata.
const ErrandMeta = "sparkErrand"

// ErrandMark is what the conversation is told of the errand whose end a
// message tells.
type ErrandMark struct {
	ID    string `json:"id"`
	Agent string `json:"agent"` // the assistant it was handed to
	Title string `json:"title"`
	State string `json:"state"` // done, failed or stopped
	Error string `json:"error,omitempty"`
}

// ScheduleMeta is the key of the metadata that marks the message Spark sends
// for a scheduled run, its prompt or a watch's next check: the conversation
// draws that message as an event, not as words of the member's. The model
// reads the message's text, not its metadata.
const ScheduleMeta = "sparkSchedule"

// ScheduleMark says which schedule, and which of its runs, sent a message.
type ScheduleMark struct {
	ID   string `json:"id"`
	Run  string `json:"run"`
	Name string `json:"name"`
}

// MarkSchedule puts mark on the text a message shows: its last text part
// that is not synthetic. No text changes.
func MarkSchedule(parts []map[string]any, mark *ScheduleMark) []map[string]any {
	if mark == nil {
		return parts
	}
	for i := len(parts) - 1; i >= 0; i-- {
		p := parts[i]
		if synthetic, _ := p["synthetic"].(bool); p["type"] != "text" || synthetic {
			continue
		}
		meta, _ := p["metadata"].(map[string]any)
		if meta == nil {
			meta = map[string]any{}
		}
		meta[ScheduleMeta] = map[string]any{"id": mark.ID, "run": mark.Run, "name": mark.Name}
		p["metadata"] = meta
		break
	}
	return parts
}

// NoteParts is a message Spark sends that carries somebody's words: shown is
// the message as the conversation shows it, and body goes with it in a
// synthetic part, which the model reads and the conversation shows folded
// under the message, under title. Without a body it is the message alone.
// mark, when there is one, goes with shown and says which errand's end the
// message tells.
func NoteParts(title, shown, body string, mark *ErrandMark) []map[string]any {
	first := map[string]any{"type": "text", "text": shown}
	if mark != nil {
		first["metadata"] = map[string]any{ErrandMeta: map[string]any{
			"id": mark.ID, "agent": mark.Agent, "title": mark.Title, "state": mark.State, "error": mark.Error}}
	}
	parts := []map[string]any{first}
	if strings.TrimSpace(body) != "" {
		parts = append(parts, map[string]any{"type": "text", "text": body, "synthetic": true,
			"metadata": map[string]any{NoteMeta: title}})
	}
	return parts
}

// RunsShell says whether a template asks OpenCode to run a shell command when
// it is used (!`command`): only OpenCode's own command call does that.
func RunsShell(template string) bool { return shellRef.MatchString(template) }

var (
	// As OpenCode reads them (session/prompt.ts).
	shellRef    = regexp.MustCompile("!`([^`]+)`")
	argWords    = regexp.MustCompile(`(?i)(?:\[Image\s+\d+\]|"[^"]*"|'[^']*'|[^\s"']+)`)
	placeholder = regexp.MustCompile(`\$(\d+)`)
	quoteEnds   = regexp.MustCompile(`^["']|["']$`)
)

// ExpandTemplate puts the user's words into a command's template as OpenCode
// does: $1, $2… take one word each and the last of them the rest,
// $ARGUMENTS takes them all. With neither, OpenCode adds the words after
// the template; append says whether to, false when they go in a part of
// their own.
func ExpandTemplate(template, arguments string, appendWords bool) string {
	words := argWords.FindAllString(arguments, -1)
	for i, w := range words {
		words[i] = quoteEnds.ReplaceAllString(w, "")
	}
	found := placeholder.FindAllStringSubmatch(template, -1)
	last := 0
	for _, m := range found {
		if n, _ := strconv.Atoi(m[1]); n > last {
			last = n
		}
	}
	out := placeholder.ReplaceAllStringFunc(template, func(m string) string {
		n, _ := strconv.Atoi(m[1:])
		at := n - 1
		switch {
		case at < 0 || at >= len(words):
			return ""
		case n == last:
			return strings.Join(words[at:], " ")
		}
		return words[at]
	})
	usesAll := strings.Contains(template, "$ARGUMENTS")
	out = strings.ReplaceAll(out, "$ARGUMENTS", arguments)
	if appendWords && len(found) == 0 && !usesAll && strings.TrimSpace(arguments) != "" {
		out += "\n\n" + arguments
	}
	return strings.TrimSpace(out)
}

// minLead is how long the start of a template must be to tell its messages
// from the user's own.
const minLead = 40

// leadOf is how a message OpenCode makes of a template begins whatever the
// user's words: the template up to its first placeholder or shell command,
// trimmed as OpenCode trims the message, at most 300 bytes. words says that
// the rest of such a message is the user's words: the template takes them
// last ($ARGUMENTS at its end, or nothing, so that they are added after it).
func leadOf(template string) (lead string, words bool) {
	cut := len(template)
	for _, re := range []*regexp.Regexp{placeholder, shellRef} {
		if at := re.FindStringIndex(template); at != nil && at[0] < cut {
			cut = at[0]
		}
	}
	all := strings.Index(template, "$ARGUMENTS")
	if all >= 0 && all < cut {
		cut = all
	}
	words = !placeholder.MatchString(template) && !shellRef.MatchString(template) &&
		(all < 0 || (strings.Count(template, "$ARGUMENTS") == 1 && strings.TrimSpace(template[all+len("$ARGUMENTS"):]) == ""))
	// Trimmed at its end too: with no words, the message ends where it does.
	lead = strings.TrimSpace(template[:cut])
	if len(lead) > 300 {
		lead, words = lead[:300], false
		for !utf8.ValidString(lead) {
			lead = lead[:len(lead)-1]
		}
	}
	if utf8.RuneCountInString(lead) < minLead {
		return "", false
	}
	return lead, words
}
