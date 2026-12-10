package desktop

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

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

// cleanTitle is a display name as it is kept: trimmed, on one line, and not
// too long.
func cleanTitle(title string) (string, error) {
	title = strings.TrimSpace(title)
	switch {
	case !utf8.ValidString(title):
		return "", errors.New("the display name is not text")
	case utf8.RuneCountInString(title) > maxTitle:
		return "", fmt.Errorf("a display name is at most %d characters", maxTitle)
	case strings.ContainsFunc(title, func(r rune) bool { return unicode.IsControl(r) || r == ' ' || r == ' ' }):
		return "", errors.New("a display name is one line, without control characters")
	}
	return title, nil
}

// titleTaken says why title cannot be the display name of the assistant
// called name: another assistant has it as its name or its display name,
// case aside. "" when none has.
func titleTaken(agents []store.Agent, name, title string) string {
	for _, other := range agents {
		switch {
		case other.Name == name:
		case strings.EqualFold(title, other.Name):
			return fmt.Sprintf("%q is the name of another assistant; choose another display name", other.Name)
		case other.Title != "" && strings.EqualFold(title, other.Title):
			return fmt.Sprintf("another assistant is shown as %q; choose another display name", other.Title)
		}
	}
	return ""
}

// formerTitles are the display names an assistant had before, once it is
// called now instead of was: was first, each once, none that is now, at most
// maxFormerTitles.
func formerTitles(was, now string, before []string) []string {
	out := []string{}
	for _, title := range append([]string{was}, before...) {
		same := func(x string) bool { return strings.EqualFold(x, title) }
		if title == "" || strings.EqualFold(title, now) || slices.ContainsFunc(out, same) {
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
// another assistant has as its name or its display name is refused.
func (a *App) SetAgentTitle(name, title string) (AgentView, error) {
	title, err := cleanTitle(title)
	if err != nil {
		return AgentView{}, err
	}
	if title == name {
		title = ""
	}
	// Stored and told in one order with the picks of a model or a level.
	a.choiceMu.Lock()
	was := ""
	agent, ok, err := a.data().UpdateAgentChecked(name, func(agent *store.Agent, all []store.Agent) error {
		if title != "" {
			if why := titleTaken(all, name, title); why != "" {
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
		a.retitleMainConversation(agent, was)
	}
	return a.viewOf(agent), nil
}

// retitleMainConversation calls the main assistant's one conversation as
// the assistant is called now, when Spark named it after the assistant (as
// mainConversation does) and the assistant is connected. A name the member
// gave the conversation stays.
func (a *App) retitleMainConversation(agent store.Agent, was string) {
	if agent.MainSession == "" {
		return
	}
	h, _ := a.mainReady()
	if h == nil {
		return
	}
	list, _ := h.Sessions()
	for _, s := range list {
		if s.ID == agent.MainSession && (s.Title == agent.Name || (was != "" && s.Title == was)) && s.Title != shownName(agent) {
			_ = h.RenameSession(s.ID, shownName(agent))
		}
	}
}

// calledNote is how a model is told what the member calls an assistant,
// after its name; "" for one shown by its name.
func calledNote(agent store.Agent) string {
	if agent.Title == "" {
		return ""
	}
	return " (the member calls it “" + agent.Title + "”)"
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
// whose name it is but for case. Spaces around it and case do not count.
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
		if agent.Title != "" && strings.EqualFold(agent.Title, word) {
			return agent, true
		}
	}
	var found []store.Agent
	for _, agent := range agents {
		if strings.EqualFold(agent.Name, word) {
			found = append(found, agent)
		}
	}
	if len(found) == 1 {
		return found[0], true
	}
	return store.Agent{}, false
}

// notCalled is why word names none of the assistants, for the main assistant
// called main: what the member called one before, with what it is called
// now, or who there is.
func notCalled(agents []store.Agent, main, word string) error {
	word = strings.TrimSpace(word)
	for _, agent := range agents {
		if !slices.ContainsFunc(agent.Titles, func(x string) bool { return strings.EqualFold(x, word) }) {
			continue
		}
		if agent.Title == "" {
			return fmt.Errorf("“%s” is what the member called the assistant %s before; now they call it by its name. "+
				"In commands write it: efp assistant send %s <<'WORDS'", word, agent.Name, agent.Name)
		}
		return fmt.Errorf("“%s” is what the member called the assistant %s before; they call it “%s” now. "+
			"In commands write its name: efp assistant send %s <<'WORDS'", word, agent.Name, agent.Title, agent.Name)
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
