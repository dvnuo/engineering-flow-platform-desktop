package desktop

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"engineering-flow-platform-spark/internal/store"
)

// Display names: what the member calls an assistant, shown wherever Spark
// shows it to them. An assistant's name is fixed once it is made: it is the
// name of its Lorica sandbox, what everything kept of it is kept under
// (schedules, errands, settings, the page's own lists), and what a model
// writes in a command. A display name changes at any time and changes none
// of that.

const (
	maxTitle        = 64 // characters of a display name
	maxFormerTitles = 5  // display names an assistant had before, kept to tell a model what one is now
)

// shownName is what the member sees an assistant called: its display name,
// else its name.
func shownName(agent store.Agent) string {
	if agent.Title != "" {
		return agent.Title
	}
	return agent.Name
}

// shownNameOf is that of the assistant called name; the name itself for one
// Spark does not have.
func (a *App) shownNameOf(name string) string {
	if agent, ok := a.data().Agent(name); ok {
		return shownName(agent)
	}
	return name
}

// nameKey is what names and display names are compared by. Two that differ
// only in case, in width (ｏｐｓ and ops), in how Unicode writes a letter (é
// as one character or as e and an accent) or by a character that shows
// nothing look alike in a list, and are one name: NFKC, without what blank
// finds, in lower case one character at a time. The page compares by the
// same key (nameKey in frontend/src/names.ts).
func nameKey(s string) string {
	return strings.Map(func(r rune) rune {
		if blank(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, norm.NFKC.String(s))
}

// sameName says whether two names are one by nameKey.
func sameName(x, y string) bool { return nameKey(x) == nameKey(y) }

// blank says whether a character shows nothing: a format character (a
// zero-width space or joiner, a mark of direction, a soft hyphen, a byte
// order mark), a filler of Hangul or of Braille, or a mark that picks a
// variant of the character before it.
func blank(r rune) bool {
	switch {
	case unicode.Is(unicode.Cf, r):
		return true
	case r == 0x034F, r == 0x115F, r == 0x1160, r == 0x17B4, r == 0x17B5, r == 0x2800, r == 0x3164, r == 0xFFA0:
		return true
	case 0x180B <= r && r <= 0x180F, 0xFE00 <= r && r <= 0xFE0F, 0xE0100 <= r && r <= 0xE01EF:
		return true
	}
	return false
}

// visible says whether a character shows: a letter, a digit, a punctuation
// mark or a symbol that is not blank.
func visible(r rune) bool {
	return !blank(r) && unicode.In(r, unicode.L, unicode.N, unicode.P, unicode.S)
}

// cleanTitle is a display name as it is kept: trimmed, on one line, not too
// long, without a character that shows nothing in it, and with one that
// shows.
func cleanTitle(title string) (string, error) {
	title = strings.TrimSpace(title)
	switch {
	case !utf8.ValidString(title):
		return "", errors.New("the display name is not text")
	case utf8.RuneCountInString(title) > maxTitle:
		return "", fmt.Errorf("a display name is at most %d characters", maxTitle)
	case strings.ContainsFunc(title, func(r rune) bool { return unicode.IsControl(r) || r == '\u2028' || r == '\u2029' }):
		return "", errors.New("a display name is one line, without control characters")
	case strings.ContainsFunc(title, func(r rune) bool { return unicode.Is(unicode.Cf, r) }):
		return "", errors.New("a display name has no characters that show nothing (a zero-width space or joiner, a mark of direction, a soft hyphen)")
	case title != "" && !strings.ContainsFunc(title, visible):
		return "", errors.New("a display name needs a letter, a digit or a sign that shows")
	}
	return title, nil
}

// titleTaken says why title cannot be the display name of the assistant
// called name: another assistant has it as its name or its display name, or
// a sandbox lor lists (sandboxes) has it as its name, as nameKey compares
// them. "" when none has.
func titleTaken(agents []store.Agent, sandboxes []string, name, title string) string {
	for _, other := range agents {
		switch {
		case other.Name == name:
		case sameName(title, other.Name):
			return fmt.Sprintf("%q is the name of another assistant; choose another display name", other.Name)
		case other.Title != "" && sameName(title, other.Title):
			return fmt.Sprintf("another assistant is shown as %q; choose another display name", other.Title)
		}
	}
	for _, sandbox := range sandboxes {
		if sandbox != name && sameName(title, sandbox) {
			return fmt.Sprintf("there is a sandbox named %q that Spark does not manage; choose another display name", sandbox)
		}
	}
	return ""
}

// sandboxNames are the names of the sandboxes lor lists now; none when lor
// is not set or cannot say, and then a display name is checked against
// Spark's assistants only.
func (a *App) sandboxNames() []string {
	lor := a.lor()
	if lor.Path == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	list, err := lor.List(ctx)
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(list))
	for _, sb := range list {
		names = append(names, sb.Name)
	}
	return names
}

// formerTitles are the display names an assistant had before, once it is
// called now instead of was: was first, each once, none that is now, at most
// maxFormerTitles.
func formerTitles(was, now string, before []string) []string {
	out := []string{}
	for _, title := range append([]string{was}, before...) {
		same := func(x string) bool { return sameName(x, title) }
		if title == "" || sameName(title, now) || slices.ContainsFunc(out, same) {
			continue
		}
		out = append(out, title)
		if len(out) == maxFormerTitles {
			break
		}
	}
	return out
}

// SetAgentTitle gives an assistant a display name, which every page shows in
// place of its name; an empty one shows it by its name again. The name stays
// what it is: Spark and the assistant's sandbox know it by that name. A title
// another assistant has as its name or its display name, or that a sandbox
// lor lists has as its name, is refused.
func (a *App) SetAgentTitle(name, title string) (AgentView, error) {
	title, err := cleanTitle(title)
	if err != nil {
		return AgentView{}, err
	}
	if title == name {
		title = ""
	}
	var sandboxes []string
	if title != "" {
		sandboxes = a.sandboxNames()
	}
	// Stored and told in one order with the picks of a model or a level.
	a.choiceMu.Lock()
	was := ""
	agent, ok, err := a.data().UpdateAgentChecked(name, func(agent *store.Agent, all []store.Agent) error {
		if title != "" {
			if why := titleTaken(all, sandboxes, name, title); why != "" {
				return errors.New(why)
			}
		}
		was = agent.Title
		if was != title {
			agent.Titles = formerTitles(was, title, agent.Titles)
		}
		agent.Title = title
		return nil
	})
	if !ok && err == nil {
		err = fmt.Errorf("no assistant named %q", name)
	}
	if err == nil {
		a.emit(evAgentChoice, AgentChoice{Name: name, Title: &title})
	}
	a.choiceMu.Unlock()
	if err != nil {
		return AgentView{}, err
	}
	// The main assistant is told what the others are called, and what the
	// member calls it.
	a.refreshMainNote()
	if agent.Main && was != title {
		a.retitleMainConversation(agent)
	}
	return a.viewOf(agent), nil
}

// retitleMainConversation calls the main assistant's one conversation as
// the assistant is called now, when Spark named it after the assistant (as
// mainConversation does): by its name or by a display name it had before,
// which it was given while the assistant was not connected too. A name the
// member gave the conversation stays. Nothing is done while the assistant is
// not connected: it is done when it is (retitleOnConnect).
func (a *App) retitleMainConversation(agent store.Agent) {
	if agent.MainSession == "" {
		return
	}
	h, _ := a.mainReady()
	if h == nil {
		return
	}
	spark := func(title string) bool {
		return title == agent.Name || (agent.Title != "" && sameName(title, agent.Title)) ||
			slices.ContainsFunc(agent.Titles, func(x string) bool { return sameName(x, title) })
	}
	list, live := h.Sessions()
	if !live {
		return
	}
	for _, s := range list {
		if s.ID == agent.MainSession && s.Title != shownName(agent) && spark(s.Title) {
			_ = h.RenameSession(s.ID, shownName(agent))
		}
	}
}

// retitleOnConnect calls the main assistant's conversation as the assistant
// is called now once it is connected: it may have been renamed while it was
// not. One look at its list, on its own goroutine.
func (a *App) retitleOnConnect(name string) {
	go func() {
		if agent, ok := a.data().Agent(name); ok && agent.Main {
			a.retitleMainConversation(agent)
		}
	}()
}

// modelQuote takes out of what goes between “ and ” in what a model is told
// the characters that would end the quote early or start code: a display
// name is the member's words, and a README's first line its writer's.
var modelQuote = strings.NewReplacer("`", "'", "”", "'", "“", "'")

// calledNote is how a model is told what the member calls an assistant,
// after its name; "" for one shown by its name.
func calledNote(agent store.Agent) string {
	if agent.Title == "" {
		return ""
	}
	return " (the member calls it “" + modelQuote.Replace(agent.Title) + "”)"
}

// eitherName is what goes with a list of assistants some of which have a
// display name: which name a command takes, and what to do with a name that
// is neither. example is the name of one of them. Without the last two
// sentences both real models handed what the member asked of a "财务助手"
// they do not have to the "账单助手"; with them the larger one tried the
// name and asked the member, the smaller one still did not (see "Not
// verified yet" in the README).
func eitherName(example string) string {
	return "The member may call an assistant by either name: in commands write the first, as in `efp assistant send " + example + "`. " +
		"A name they use that is neither, write as they said it: Spark knows what they called each assistant before. " +
		"When Spark refuses it, tell the member that no assistant has that name and ask which one they mean: do not hand the work to the one that seems closest."
}

// titledAmong is the name of the first of the assistants, but main, that has
// a display name; "" when none has.
func titledAmong(agents []store.Agent, main string) string {
	for _, agent := range agents {
		if agent.Name != main && agent.Title != "" {
			return agent.Name
		}
	}
	return ""
}

// assistantCalled finds the assistant the main assistant means by word: the
// one with that name, else the one the member calls so now, else the one
// whose name it is but for case. Spaces around it, case and what nameKey
// puts aside do not count. A display name an assistant had before means
// none, not another whose name it is but for case: notCalled says what that
// one is called now.
func assistantCalled(agents []store.Agent, word string) (store.Agent, bool) {
	word = strings.TrimSpace(word)
	if word == "" {
		return store.Agent{}, false
	}
	for _, agent := range agents {
		if agent.Name == word {
			return agent, true
		}
	}
	for _, agent := range agents {
		if agent.Title != "" && sameName(agent.Title, word) {
			return agent, true
		}
	}
	if formerlyCalled(agents, word) != nil {
		return store.Agent{}, false
	}
	var found []store.Agent
	for _, agent := range agents {
		if sameName(agent.Name, word) {
			found = append(found, agent)
		}
	}
	if len(found) == 1 {
		return found[0], true
	}
	return store.Agent{}, false
}

// formerlyCalled is the assistant the member called word before; nil for
// none.
func formerlyCalled(agents []store.Agent, word string) *store.Agent {
	for i, agent := range agents {
		if slices.ContainsFunc(agent.Titles, func(x string) bool { return sameName(x, word) }) {
			return &agents[i]
		}
	}
	return nil
}

// notCalled is why word names none of the assistants, for the main assistant
// called main: what the member called one before, with what it is called
// now, or who there is.
func notCalled(agents []store.Agent, main, word string) error {
	word = strings.TrimSpace(word)
	if agent := formerlyCalled(agents, word); agent != nil {
		said := modelQuote.Replace(word)
		if agent.Title == "" {
			return fmt.Errorf("“%s” is what the member called the assistant %s before; now they call it by its name. "+
				"In commands write it: efp assistant send %s <<'WORDS'", said, agent.Name, agent.Name)
		}
		return fmt.Errorf("“%s” is what the member called the assistant %s before; they call it “%s” now. "+
			"In commands write its name: efp assistant send %s <<'WORDS'", said, agent.Name, modelQuote.Replace(agent.Title), agent.Name)
	}
	var names []string
	for _, agent := range agents {
		if agent.Name == main {
			continue
		}
		if len(names) == maxRosterNoted {
			names = append(names, "and more")
			break
		}
		names = append(names, agent.Name+calledNote(agent))
	}
	if len(names) == 0 {
		return fmt.Errorf("the member has no assistant named %q; efp assistant list shows them", word)
	}
	return fmt.Errorf("the member has no assistant named %q; they have %s. "+
		"If that is what the member called it, tell them that no assistant has that name and ask which one they mean, rather than choose one yourself. "+
		"efp assistant list says more of each", word, strings.Join(names, ", "))
}
