package desktop

// efp recall: what was said earlier in the main assistant's one conversation.
//
// A conversation that goes on for months is shortened again and again:
// OpenCode compacts it when the model's window fills, and the model then has
// a summary in place of what was said. What the member asked to have kept is
// in their notes (memory.go) and holds; everything else is only as good as
// the summary. But OpenCode keeps the messages themselves, and Spark shows
// them: efp recall has the main assistant look there too, so that "what did
// we say about the offsite" is answered from the record and not from a
// summary of it.
//
// It only reads, and only the main assistant's own conversation: what the
// member said, what it said, and what Spark sent with an errand's outcome.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"engineering-flow-platform-spark/internal/chat"
	"engineering-flow-platform-spark/internal/hosttools"
	"engineering-flow-platform-spark/internal/opencode"
	"engineering-flow-platform-spark/internal/schedule"
)

const recallHelp = `efp recall: what was said earlier in this conversation. When the conversation
gets long it is shortened, and you then have a summary in place of the older
messages. They are all still kept, and this finds them.

  efp recall "<words>"
      the messages that have those words, newest first: when, who said it,
      and the passage around the words. Few words find more: a name, a
      number, the thing itself, in the language it was said in.
  efp recall --near <n>
      message n (the number a message is found under) with the ones said
      just before and after it

It reads what the member said, what you said, and what other assistants
replied to errands. It does not read files or another assistant's
conversation: what the member keeps in files (a list, their notes, their
contacts) is in your project folder, and is looked for there first. What the member asked you to remember (efp memory) you are
shown on every turn, and need not look for.`

const (
	recallHits    = 6   // messages shown for a search
	recallPassage = 700 // characters of a message shown for a hit
	recallBefore  = 200 // of those, before the first word found
	recallNear    = 2   // messages shown before and after the one asked for
	recallWhole   = 1500
)

// recallBuiltin is efp recall: the main assistant's alone.
func (a *App) recallBuiltin(agent string) hosttools.Builtin {
	return hosttools.Builtin{
		Command: hosttools.Command{
			Name: "recall", ViaEntry: true,
			About: "find what was said earlier in this conversation and is no longer before you; it finds nothing that is in a file (`efp recall \"<words>\"`)",
		},
		Off: func() bool { return !a.isMain(agent) },
		Run: func(ctx context.Context, call hosttools.BuiltinCall) int {
			if len(call.Args) == 0 || call.Args[0] == "help" || call.Args[0] == "--help" || call.Args[0] == "-h" {
				_, _ = io.WriteString(call.Stdout, recallHelp+"\n")
				return 0
			}
			out, err := a.recallCommand(agent, call.Args)
			if out != "" {
				_, _ = io.WriteString(call.Stdout, strings.TrimRight(out, "\n")+"\n")
			}
			if err != nil {
				fmt.Fprintf(call.Stderr, "efp recall: %v\n", err)
				return 1
			}
			return 0
		},
	}
}

// recalled is one message of the conversation as recall reads it.
type recalled struct {
	n     int // its place among the messages that say something, from 1
	when  int64
	who   string
	text  string
	lower string
}

func (a *App) recallCommand(agent string, args []string) (string, error) {
	if err := a.mainOnly(agent, "only the member's main assistant has one conversation to look back in"); err != nil {
		return "", err
	}
	info, _ := a.data().Agent(agent)
	if info.MainSession == "" {
		return "", errors.New("the conversation has not begun")
	}
	h, err := a.hub(agent)
	if err != nil {
		return "", err
	}
	// The whole conversation or none of it: a part read for the whole would
	// have what it lacks told to the member as never said.
	// A conversation the server does not have will not be there on a second
	// try either.
	t, err := h.Whole(info.MainSession)
	switch {
	case opencode.IsStatus(err, 404):
		return "", errors.New("the conversation could not be read (the server does not have it): what was said earlier cannot be looked up now")
	case err != nil:
		return "", fmt.Errorf("the conversation could not be read just now (%v): try again in a moment", err)
	}
	return recall(recallable(t.Messages), args)
}

// recall answers efp recall over what can be looked back at.
func recall(list []recalled, args []string) (string, error) {
	if args[0] == "--near" {
		if len(args) != 2 {
			return "", errors.New("name one message: efp recall --near <n>")
		}
		n, err := strconv.Atoi(strings.TrimPrefix(args[1], "#"))
		if err != nil || n < 1 || n > len(list) {
			return "", fmt.Errorf("there is no message %s: a search gives each message it finds a number", args[1])
		}
		var b strings.Builder
		for _, m := range list[max(0, n-1-recallNear):min(len(list), n+recallNear)] {
			fmt.Fprintf(&b, "#%d  %s  %s\n    %s\n", m.n, day(m.when), m.who, cut(m.text, recallWhole))
		}
		return b.String(), nil
	}
	if strings.HasPrefix(args[0], "--") {
		return "", fmt.Errorf("there is no efp recall %s: efp recall --help", args[0])
	}
	words := recallWords(strings.Join(args, " "))
	if len(words) == 0 {
		return "", errors.New(`say what to look for: efp recall "<words>"`)
	}
	// Every word, or failing that as many of them as any message has: a model
	// asks in a sentence more often than in a name.
	best, found := 0, []recalled(nil)
	for _, m := range list {
		score := 0
		for _, w := range words {
			if strings.Contains(m.lower, w) {
				score++
			}
		}
		switch {
		case score == 0 || score < best:
		case score > best:
			best, found = score, []recalled{m}
		default:
			found = append(found, m)
		}
	}
	if best == 0 {
		return "Nothing said earlier in this conversation has any of those words. That only means it was not said here. What the member keeps in " +
			"files is in your project folder: look there. What is in another assistant's project is asked of that assistant. " +
			"If it was to be something said here, try the name or the number itself, in the language it was said in; " +
			"and if it is nowhere, tell the member that you have no record of it, and do not guess.", nil
	}
	var b strings.Builder
	if best < len(words) {
		fmt.Fprintf(&b, "No message has all of those words. These have the most of them (%d of %d):\n", best, len(words))
	}
	slices.Reverse(found) // newest first
	for _, m := range found[:min(len(found), recallHits)] {
		fmt.Fprintf(&b, "#%d  %s  %s\n    %s\n", m.n, day(m.when), m.who, passage(m, words))
	}
	if more := len(found) - recallHits; more > 0 {
		fmt.Fprintf(&b, "%d older messages have them too: add a word to narrow it.\n", more)
	}
	b.WriteString("`efp recall --near <n>` shows what was said around one. What is found is what was said then: it may have been changed later.\n")
	return b.String(), nil
}

// recallable is what can be looked back at: the messages that say something,
// up to the turn under way (efp recall runs in one, and the member's question
// of now is not what they are asking after).
func recallable(messages []opencode.Message) []recalled {
	last := -1
	for i, m := range messages {
		if m.Role == "user" {
			last = i
		}
	}
	var list []recalled
	for i, m := range messages {
		if last >= 0 && i >= last {
			break
		}
		text := chat.Said(m)
		if text == "" || m.Summary {
			continue // a compaction's summary is the model's words of what was said, not what was
		}
		who := "you"
		if m.Role == "user" {
			who = sentBy(m)
		}
		list = append(list, recalled{n: len(list) + 1, when: m.Created, who: who, text: text, lower: recallLower(text)})
	}
	return list
}

// sentBy says who a message of the user's side is from. Spark's own carry
// the word they were sent at (opencode.SentMeta); a message sent before Spark
// marked them is the member's, unless it carries another assistant's reply.
func sentBy(m opencode.Message) string {
	by := ""
	for _, p := range m.Parts {
		if p.Type == "note" {
			return "Spark, with another assistant's reply"
		}
		if p.By != "" {
			by = p.By
		}
	}
	switch {
	case by == "":
		return "the member"
	case strings.HasPrefix(by, "run:"):
		return "Spark, for a schedule"
	case by == byErrand:
		return "Spark, of an errand"
	}
	return "Spark"
}

// recallWords are the words looked for: in lower case, each once, without
// the marks around them and without single letters.
func recallWords(query string) []string {
	var words []string
	for _, w := range strings.Fields(recallLower(query)) {
		w = strings.TrimFunc(w, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
		if w == "" || len(w) == 1 || slices.Contains(words, w) {
			continue
		}
		words = append(words, w)
	}
	return words
}

// recallLower is s in lower case with as many characters as s, so that a
// place found in it is the same place in s.
func recallLower(s string) string { return strings.Map(unicode.ToLower, s) }

// passage is the piece of a message around the first of the words in it.
func passage(m recalled, words []string) string {
	at := -1
	for _, w := range words {
		if i := strings.Index(m.lower, w); i >= 0 && (at < 0 || i < at) {
			at = i
		}
	}
	text := []rune(m.text)
	if len(text) <= recallPassage {
		return m.text
	}
	pos := 0
	if at > 0 {
		pos = len([]rune(m.lower[:at]))
	}
	start := max(0, pos-recallBefore)
	end := min(len(text), start+recallPassage)
	piece := strings.TrimSpace(string(text[start:end]))
	if start > 0 {
		piece = "…" + piece
	}
	if end < len(text) {
		piece += "…"
	}
	return piece
}

func cut(text string, length int) string {
	r := []rune(text)
	if len(r) <= length {
		return text
	}
	return string(r[:length]) + "…"
}

func day(ms int64) string {
	if ms <= 0 {
		return "earlier"
	}
	return time.UnixMilli(ms).In(schedule.Zone).Format("2006-01-02 15:04")
}
