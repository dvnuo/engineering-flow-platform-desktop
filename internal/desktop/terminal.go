package desktop

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"

	"engineering-flow-platform-spark/internal/attach"
	"engineering-flow-platform-spark/internal/chat"
	"engineering-flow-platform-spark/internal/terminal"
)

// The terminal panel: a shell inside an assistant's sandbox, in /workspace.
// One terminal per assistant; it keeps running while the panel is closed and
// every page that shows it, the main window's or a conversation's own window,
// draws the same one. See internal/terminal for how it reaches the sandbox.

const (
	evTerminalOutput = "terminal:output"
	evTerminalExit   = "terminal:exit"
)

// TerminalView is a terminal as a page opens it.
type TerminalView struct {
	ID      string `json:"id"` // changes when a new shell starts
	Running bool   `json:"running"`
	Drawn   string `json:"drawn"` // base64: the end of what it drew so far
	At      int64  `json:"at"`    // where in all it drew that ends
	Code    int    `json:"code"`
	Note    string `json:"note"` // why it ended, when it did not end by itself
}

// TerminalOutput is what a terminal drew: Data (base64) starts at From in
// all it drew.
type TerminalOutput struct {
	ID   string `json:"id"`
	Data string `json:"data"`
	From int64  `json:"from"`
}

// TerminalExit says that a terminal's shell ended.
type TerminalExit struct {
	ID   string `json:"id"`
	Code int    `json:"code"`
	Note string `json:"note"`
}

type openTerminal struct {
	id      string
	session *terminal.Session
}

// terminals are the open ones by assistant; the caller holds a.termMu.
func (a *App) terminals() map[string]*openTerminal {
	if a.terms == nil {
		a.terms = map[string]*openTerminal{}
	}
	return a.terms
}

func viewOf(t *openTerminal) TerminalView {
	st := t.session.State()
	return TerminalView{ID: t.id, Running: st.Running, Drawn: base64.StdEncoding.EncodeToString(st.Drawn), At: st.At, Code: st.Code, Note: st.Note}
}

// TerminalOpen gives the assistant's terminal as it is, starting one when it
// has none yet; one that ended stays as it ended until TerminalRestart.
func (a *App) TerminalOpen(agent string, cols, rows int) (TerminalView, error) {
	a.termMu.Lock()
	t := a.terminals()[agent]
	a.termMu.Unlock()
	if t != nil {
		return viewOf(t), nil
	}
	return a.startTerminal(agent, cols, rows)
}

// TerminalRestart ends the assistant's terminal replace, the one the page
// shows, and starts a new one. When another page has put a new terminal in
// its place already, that one is given instead: two windows that both ask for
// a new shell get the same one, and neither ends the other's.
func (a *App) TerminalRestart(agent, replace string, cols, rows int) (TerminalView, error) {
	a.termMu.Lock()
	t := a.terminals()[agent]
	if t != nil && t.id != replace {
		a.termMu.Unlock()
		return viewOf(t), nil
	}
	a.termMu.Unlock()
	if t != nil {
		a.endTerminalID(agent, t.id)
	}
	return a.startTerminal(agent, cols, rows)
}

// TerminalEnd ends the assistant's terminal; the next TerminalOpen starts a
// new one.
func (a *App) TerminalEnd(agent string) {
	a.endTerminal(agent)
}

// TerminalWrite passes what was typed or pasted, as text, to a terminal.
func (a *App) TerminalWrite(id, data string) error {
	t := a.terminalByID(id)
	if t == nil {
		return terminal.ErrEnded
	}
	return t.session.Write([]byte(data))
}

// TerminalResize tells a terminal its new size in characters.
func (a *App) TerminalResize(id string, cols, rows int) error {
	t := a.terminalByID(id)
	if t == nil {
		return terminal.ErrEnded
	}
	return t.session.Resize(cols, rows)
}

func (a *App) terminalByID(id string) *openTerminal {
	a.termMu.Lock()
	defer a.termMu.Unlock()
	for _, t := range a.terminals() {
		if t.id == id {
			return t
		}
	}
	return nil
}

func (a *App) startTerminal(agent string, cols, rows int) (TerminalView, error) {
	info, ok := a.data().Agent(agent)
	if !ok {
		return TerminalView{}, fmt.Errorf("no assistant named %q", agent)
	}
	lor := a.lor()
	if lor.Path == "" {
		return TerminalView{}, errors.New("lor was not found; set its path in Settings")
	}
	// The helper goes where the sandbox sees it: the app's own folder in the project.
	dir := filepath.Join(info.Workspace, chat.FolderName)
	if err := attach.RealFolder(dir); err != nil {
		return TerminalView{}, fmt.Errorf("the project's %s folder %w: remove it from the project folder, then open the terminal again", chat.FolderName, err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return TerminalView{}, fmt.Errorf("prepare %s in the project folder: %w", chat.FolderName, err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".gitignore")); errors.Is(err, os.ErrNotExist) {
		_ = os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("*\n"), 0o644)
	}
	if err := os.WriteFile(filepath.Join(dir, terminal.HelperName), terminal.Helper, 0o644); err != nil {
		return TerminalView{}, fmt.Errorf("prepare the terminal: %w", err)
	}

	a.termMu.Lock()
	if t := a.terminals()[agent]; t != nil { // another page started it meanwhile
		a.termMu.Unlock()
		return viewOf(t), nil
	}
	a.termCount++
	id := agent + "#" + strconv.Itoa(a.termCount)
	t := &openTerminal{id: id}
	guest := "/workspace/" + chat.FolderName + "/" + terminal.HelperName
	// What is typed goes through a folder of its own beside the helper:
	// lor exec passes the helper no standard input.
	inbox := terminal.InboxName()
	cmd := lor.Exec(context.Background(), agent, terminal.Argv(guest, "/workspace/"+chat.FolderName+"/"+terminal.InboxFolder+"/"+inbox, cols, rows)...)
	session, err := terminal.Start(cmd, filepath.Join(dir, terminal.InboxFolder, inbox), terminal.Events{
		Output: func(data []byte, from int64) {
			a.emit(evTerminalOutput, TerminalOutput{ID: id, Data: base64.StdEncoding.EncodeToString(data), From: from})
		},
		Exit: func(code int, note string) {
			a.emit(evTerminalExit, TerminalExit{ID: id, Code: code, Note: note})
		},
	})
	if err != nil {
		a.termMu.Unlock()
		return TerminalView{}, err
	}
	t.session = session
	a.terminals()[agent] = t
	a.termMu.Unlock()
	return viewOf(t), nil
}

func (a *App) endTerminal(agent string) {
	a.endTerminalID(agent, "")
}

// endTerminalID ends the assistant's terminal if it is the one with that id,
// or whichever it has when id is empty.
func (a *App) endTerminalID(agent, id string) {
	a.termMu.Lock()
	t := a.terminals()[agent]
	if t == nil || (id != "" && t.id != id) {
		a.termMu.Unlock()
		return
	}
	delete(a.terminals(), agent)
	a.termMu.Unlock()
	t.session.Close()
}

// endTerminals ends every terminal: the app is closing, or switching between
// the demo and real sandboxes.
func (a *App) endTerminals() {
	a.termMu.Lock()
	all := a.terms
	a.terms = nil
	a.termMu.Unlock()
	var ending sync.WaitGroup
	for _, t := range all {
		ending.Go(t.session.Close)
	}
	ending.Wait()
}
