package desktop

import (
	"errors"
	"strings"

	"engineering-flow-platform-spark/internal/chat"
	"engineering-flow-platform-spark/internal/opencode"
)

// The conversations with an assistant, and what is said in them.

// SessionList is an agent's conversations; Live is false when they come from
// the copy on this machine.
type SessionList struct {
	Sessions []opencode.Session `json:"sessions"`
	Live     bool               `json:"live"`
}

// ListSessions returns an agent's conversations.
func (a *App) ListSessions(agent string) (SessionList, error) {
	h, err := a.hub(agent)
	if err != nil {
		return SessionList{Sessions: []opencode.Session{}}, err
	}
	list, live := h.Sessions()
	if info, ok := a.data().Agent(agent); ok && info.Main {
		// The main assistant has one conversation; what else its sandbox
		// holds is shown again when it is no longer the main one.
		one := []opencode.Session{}
		for _, s := range list {
			if s.ID == info.MainSession {
				one = append(one, s)
			}
		}
		list = one
	}
	return SessionList{Sessions: list, Live: live}, nil
}

// CreateSession starts a conversation. The main assistant has one: asked for
// another, it gives that one, made now when there was none.
func (a *App) CreateSession(agent string) (opencode.Session, error) {
	h, err := a.hub(agent)
	if err != nil {
		return opencode.Session{}, err
	}
	if a.isMain(agent) {
		return a.mainConversation(h, agent)
	}
	return h.CreateSession()
}

// RenameSession changes a conversation's title.
func (a *App) RenameSession(agent, id, title string) error {
	h, err := a.hub(agent)
	if err != nil {
		return err
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return errors.New("the title is empty")
	}
	return h.RenameSession(id, title)
}

// DeleteSession removes a conversation.
func (a *App) DeleteSession(agent, id string) error {
	h, err := a.hub(agent)
	if err != nil {
		return err
	}
	if info, ok := a.data().Agent(agent); ok && info.Main && info.MainSession == id {
		return errors.New("this is the main assistant's one conversation; it goes when another assistant is made the main one")
	}
	if err := h.DeleteSession(id); err != nil {
		return err
	}
	a.removeSessionPlan(agent, id)
	return nil
}

// SearchChats finds an agent's conversations by their titles and by what was
// said in them.
func (a *App) SearchChats(agent, query string) (chat.SearchResult, error) {
	h, err := a.hub(agent)
	if err != nil {
		return chat.SearchResult{Agent: agent, Query: query, Hits: []chat.SearchHit{}}, err
	}
	found := h.Search(query)
	if info, ok := a.data().Agent(agent); ok && info.Main {
		hits := []chat.SearchHit{}
		for _, hit := range found.Hits {
			if hit.SessionID == info.MainSession {
				hits = append(hits, hit)
			}
		}
		found.Hits = hits
	}
	return found, nil
}

// GetTranscript returns a conversation.
func (a *App) GetTranscript(agent, id string) (chat.Transcript, error) {
	h, err := a.hub(agent)
	if err != nil {
		return chat.Transcript{Messages: []opencode.Message{}, Permissions: []opencode.Permission{}, Questions: []opencode.QuestionRequest{}}, err
	}
	return h.Transcript(id)
}

// SendMessage posts the user's message, to be answered with that model and
// thinking level (empty for the defaults); the reply arrives as events. With
// no model named, the main assistant's goes to the one named for it
// (modelFor): the page sends what the member picked, and they picked none.
func (a *App) SendMessage(agent, sessionID, text, model, effort, level string) error {
	if strings.TrimSpace(text) == "" {
		return errors.New("the message is empty")
	}
	h, err := a.hub(agent)
	if err != nil {
		return err
	}
	if a.isMain(agent) {
		if info, ok := a.data().Agent(agent); ok && model == "" {
			model = a.modelFor(info)
		}
	}
	return h.Send(sessionID, text, model, effort, level)
}

// SetLevel changes a conversation's permission level (chat.Level): plan,
// ask, edits, auto or bypass. It holds from the assistant's next step.
func (a *App) SetLevel(agent, sessionID, level string) error {
	h, err := a.hub(agent)
	if err != nil {
		return err
	}
	return h.SetLevel(sessionID, level)
}

// Abort stops the running turn.
func (a *App) Abort(agent, sessionID string) error {
	h, err := a.hub(agent)
	if err != nil {
		return err
	}
	return h.Abort(sessionID)
}

// ReplyPermission answers a permission request: once, always or reject.
func (a *App) ReplyPermission(agent, permissionID, response string) error {
	h, err := a.hub(agent)
	if err != nil {
		return err
	}
	return h.ReplyPermission(permissionID, response)
}

// ReplyQuestion answers what the agent asked: for each question, in order,
// the options picked and whatever the user typed.
func (a *App) ReplyQuestion(agent, questionID string, answers [][]string) error {
	h, err := a.hub(agent)
	if err != nil {
		return err
	}
	return h.ReplyQuestion(questionID, answers)
}

// RejectQuestion dismisses what the agent asked; the agent stops there.
func (a *App) RejectQuestion(agent, questionID string) error {
	h, err := a.hub(agent)
	if err != nil {
		return err
	}
	return h.RejectQuestion(questionID)
}

// ListModels returns the models the sandbox offers, and which of them a
// message goes to when none is picked.
func (a *App) ListModels(agent string) (ModelMenu, error) {
	h, err := a.hub(agent)
	if err != nil {
		return ModelMenu{Items: []opencode.Model{}}, err
	}
	models, err := h.Models()
	return a.modelMenu(agent, models), err
}

// ListCommands returns the slash commands, which is where EFP skills appear.
func (a *App) ListCommands(agent string) ([]opencode.Command, error) {
	h, err := a.hub(agent)
	if err != nil {
		return []opencode.Command{}, err
	}
	return h.Commands()
}

// McpStatus returns the MCP servers of an agent and whether they are connected.
func (a *App) McpStatus(agent string) ([]opencode.McpServer, error) {
	h, err := a.hub(agent)
	if err != nil {
		return []opencode.McpServer{}, err
	}
	return h.Mcp()
}

// SetMcpEnabled switches one MCP server of an agent on or off and returns the
// servers as they are afterwards.
func (a *App) SetMcpEnabled(agent, name string, on bool) ([]opencode.McpServer, error) {
	h, err := a.hub(agent)
	if err != nil {
		return []opencode.McpServer{}, err
	}
	return h.SetMcp(name, on)
}

// CompactSession has the model summarise a conversation to free room in it.
func (a *App) CompactSession(agent, id, model string) error {
	h, err := a.hub(agent)
	if err != nil {
		return err
	}
	if info, ok := a.data().Agent(agent); ok && model == "" && info.Main {
		model = a.modelFor(info)
	}
	return h.Compact(id, model)
}

// UndoSession takes back the user's last message and what followed; it
// returns that message's text. An empty text with no error means there was
// nothing to take back.
func (a *App) UndoSession(agent, id string) (string, error) {
	h, err := a.hub(agent)
	if err != nil {
		return "", err
	}
	text, err := h.Undo(id)
	if errors.Is(err, chat.ErrNothingToUndo) {
		return "", nil
	}
	return text, err
}

// RewindSession takes back a message of the user and what followed it, to
// send it again changed or as it was.
func (a *App) RewindSession(agent, id, messageID string) error {
	h, err := a.hub(agent)
	if err != nil {
		return err
	}
	return h.Rewind(id, messageID)
}

// RedoSession brings back what UndoSession took away; false means there was
// nothing to bring back.
func (a *App) RedoSession(agent, id string) (bool, error) {
	h, err := a.hub(agent)
	if err != nil {
		return false, err
	}
	err = h.Redo(id)
	if errors.Is(err, chat.ErrNothingToRedo) {
		return false, nil
	}
	return err == nil, err
}

// ForkSession copies a conversation into a new one: the messages before
// `before`, or all that are shown when it is empty.
func (a *App) ForkSession(agent, id, before string) (opencode.Session, error) {
	h, err := a.hub(agent)
	if err != nil {
		return opencode.Session{}, err
	}
	if err := a.refuseSecond(agent); err != nil {
		return opencode.Session{}, err
	}
	return h.Fork(id, before)
}
