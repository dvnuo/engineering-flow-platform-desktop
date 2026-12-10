package desktop

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"engineering-flow-platform-spark/internal/chat"
	"engineering-flow-platform-spark/internal/hosttools"
	"engineering-flow-platform-spark/internal/lorica"
	"engineering-flow-platform-spark/internal/store"
)

// The assistants: each an OpenCode agent in a Lorica sandbox over a
// project folder.

// AgentView is one row of the agent list.
type AgentView struct {
	Name      string          `json:"name"`
	Workspace string          `json:"workspace"`
	Model     string          `json:"model"`
	Effort    string          `json:"effort"`  // the thinking level picked; empty for the model's default
	Kit       store.KitChoice `json:"kit"`     // where its instructions and skills come from
	Managed   bool            `json:"managed"` // in this app's list; false for a sandbox lor has that the app does not know
	// Main marks the member's main assistant, and MainSession is its one
	// conversation, empty until its first message (mainassistant.go).
	Main        bool              `json:"main"`
	MainSession string            `json:"mainSession"`
	Sandbox     string            `json:"sandbox"` // running, stopped, unknown or missing
	State       string            `json:"state"`   // the connection: stopped, starting, ready or error
	Detail      string            `json:"detail"`
	Fields      map[string]string `json:"fields"` // the row lor printed, for sandboxes not managed yet
}

// AgentList is the agents plus the reason the sandbox states are unknown, if they are.
type AgentList struct {
	Agents []AgentView `json:"agents"`
	Error  string      `json:"error"`
}

func (a *App) hub(name string) (*chat.Hub, error) {
	st := a.data()
	tools := a.toolbox()
	a.mu.Lock()
	defer a.mu.Unlock()
	if h := a.hubs[name]; h != nil {
		return h, nil
	}
	agent, ok := st.Agent(name)
	if !ok {
		return nil, fmt.Errorf("no assistant named %q", name)
	}
	lor := a.lor()
	if lor.Path == "" {
		return nil, errors.New("lor was not found; set its path in Settings")
	}
	h := chat.New(agent.Name, agent.Workspace, lor, st, a.emit)
	h.Tools = tools
	h.Builtins = []hosttools.Builtin{a.appDev().Builtin(agent.Name), a.browserBuiltin(agent.Name), a.scheduleBuiltin(agent.Name), a.phoneBuiltin(agent.Name),
		a.assistantBuiltin(agent.Name), a.memoryBuiltin(agent.Name), a.recallBuiltin(agent.Name), a.connectorBuiltin(agent.Name)}
	// Who the member is, for every assistant, then the main assistant's own
	// part, which ends with the other assistants on purpose (mainNote).
	h.Note = func() string {
		return strings.TrimSpace(hosttools.MemberNote(tools.Member()) + "\n" + a.mainNote(agent.Name))
	}
	h.Kit = a.kitSource(agent.Name)
	h.Usage = a.recordCall
	// An errand's conversation has rules of its own, and what the member
	// allows there is allowed that once (errandsConversation).
	h.Once = func(session string) bool { return errandsConversation(st, agent.Name, session) }
	a.hubs[name] = h
	return h, nil
}

// ListAgents merges the app's own list with what lor reports.
func (a *App) ListAgents() AgentList {
	st := a.data()
	out := AgentList{Agents: []AgentView{}}
	var sandboxes []lorica.Sandbox
	known := false
	if lor := a.lor(); lor.Path == "" {
		out.Error = "lor was not found"
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		list, err := lor.List(ctx)
		cancel()
		if err != nil {
			out.Error = err.Error()
		} else {
			sandboxes, known = list, true
		}
	}
	state := map[string]lorica.Sandbox{}
	for _, sb := range sandboxes {
		state[sb.Name] = sb
	}
	managed := map[string]bool{}
	for _, agent := range st.Agents() {
		managed[agent.Name] = true
		view := AgentView{Name: agent.Name, Workspace: agent.Workspace, Model: agent.Model, Effort: agent.Effort, Kit: agent.Kit, Managed: true,
			Main: agent.Main, MainSession: agent.MainSession,
			Sandbox: "unknown", State: chat.StateStopped, Fields: map[string]string{}}
		if sb, ok := state[agent.Name]; ok {
			view.Sandbox = sb.State
		} else if known {
			view.Sandbox = "missing"
		}
		a.mu.Lock()
		h := a.hubs[agent.Name]
		a.mu.Unlock()
		if h != nil {
			status := h.Status()
			view.State, view.Detail = status.State, status.Detail
		}
		out.Agents = append(out.Agents, view)
	}
	for _, sb := range sandboxes {
		if !managed[sb.Name] {
			out.Agents = append(out.Agents, AgentView{Name: sb.Name, Sandbox: sb.State, State: chat.StateStopped, Fields: sb.Fields})
		}
	}
	return out
}

// within reports whether path is root or inside it.
func within(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func (a *App) checkWorkspace(workspace string) (string, error) {
	return workspaceIn(a.workspaceRoot(), workspace)
}

// workspaceIn checks a project folder: a full path inside root (when root is
// known), not root itself.
func workspaceIn(root, workspace string) (string, error) {
	workspace = filepath.Clean(strings.TrimSpace(workspace))
	if !filepath.IsAbs(workspace) {
		return "", errors.New("the project folder must be a full path")
	}
	if root != "" && (!within(root, workspace) || strings.EqualFold(filepath.Clean(root), workspace)) {
		return "", fmt.Errorf("the project folder must be inside %s", root)
	}
	return workspace, nil
}

// caselessFolders says whether this system takes two names that differ only
// in case for one folder. Windows and macOS do, as they are set up when they
// come. A test puts the rule of another system in its place.
var caselessFolders = runtime.GOOS == "windows" || runtime.GOOS == "darwin"

// statPath asks the system what is at a path. A test answers in its place
// that nothing is there: a test cannot unplug a drive.
var statPath = os.Stat

// existingPart splits a path at the deepest part of it that exists: that part
// as the system has it, and what the path says below it. When nothing of the
// path is there, not even its drive, found is nil and rest is all of it.
func existingPart(path string) (found os.FileInfo, rest string) {
	path = filepath.Clean(path)
	for {
		if info, err := statPath(path); err == nil {
			return info, rest
		}
		parent := filepath.Dir(path)
		if parent == path {
			return nil, filepath.Join(path, rest)
		}
		path, rest = parent, filepath.Join(filepath.Base(path), rest)
	}
}

// sameFolder reports whether two paths lead to one folder, however they are
// written. For the part of each path that exists the system is asked, and it
// sees through a link or a junction, another case where case does not count,
// a short name, and the \\?\ and UNC ways of writing a Windows path. What a
// path says below that part does not exist yet, so there the names are
// compared, without regard to case when caseless says so: a folder made under
// either name is then the one made under the other.
func sameFolder(a, b string, caseless bool) bool {
	foundA, restA := existingPart(a)
	foundB, restB := existingPart(b)
	if restA != restB && !(caseless && strings.EqualFold(restA, restB)) {
		return false
	}
	// Nothing of a path is there when its drive is not plugged in or its
	// share cannot be reached, which is so on Windows only: elsewhere the
	// root is always there. Two such paths were compared whole just now and
	// are one folder. No folder can be made on such a drive, and no sandbox
	// added over a folder that is not there, so this decides two things
	// only: New agent says which assistant has the folder, not what the
	// system says of the drive, and offers no command for it.
	if foundA == nil || foundB == nil {
		return foundA == nil && foundB == nil
	}
	return os.SameFile(foundA, foundB)
}

// folderHolder finds the assistant that has folder as its project folder
// already, for the assistant called name that is to get it. An assistant that
// has the folder already keeps it, whoever else has it too: a list made
// before folders were checked may hold two assistants over one folder, and
// they go on as they were.
func folderHolder(agents []store.Agent, name, folder string, caseless bool) (holder store.Agent, taken bool) {
	for _, agent := range agents {
		if !sameFolder(agent.Workspace, folder, caseless) {
			continue
		}
		if agent.Name == name {
			return store.Agent{}, false
		}
		if !taken {
			holder, taken = agent, true
		}
	}
	return holder, taken
}

// folderFree refuses a project folder that another assistant has. Two
// assistants over one folder share its .spark: each answers the other's tool
// calls, so a call runs twice and as the wrong assistant, and each writes its
// commands, its instructions and the mark of its server over the other's. A
// folder inside another assistant's folder, or one that holds it, is not
// refused: there each has a .spark of its own, and what they share is the
// member's files, as two conversations of one assistant do.
func (a *App) folderFree(name, workspace string) error {
	if other, taken := folderHolder(a.data().Agents(), name, workspace, caselessFolders); taken {
		return fmt.Errorf("the assistant %q already has this project folder (%s); choose another folder, or remove that assistant first", other.Name, other.Workspace)
	}
	return nil
}

// CreateCommand is the command line that creates the sandbox, for the user to
// run in a terminal when lor will not create it for the app. There is none
// for a folder another assistant has: a sandbox made that way is refused when
// it is added.
func (a *App) CreateCommand(name, workspace string) string {
	if a.folderFree(name, workspace) != nil {
		return ""
	}
	args := lorica.CreateArgs(lorica.CreateOptions{Name: name, Workspace: filepath.Clean(workspace)})
	args = args[:len(args)-2] // without `-- --version`: in a terminal the agent may open
	parts := []string{"lor"}
	for _, arg := range args {
		if strings.ContainsAny(arg, " \t") {
			arg = `"` + arg + `"`
		}
		parts = append(parts, arg)
	}
	return strings.Join(parts, " ")
}

// CreateAgent makes a new sandbox for a project folder and starts it. choice
// says where its instructions and skills come from; they are put into the
// project folder when the agent starts.
func (a *App) CreateAgent(name, workspace string, choice store.KitChoice) (AgentView, error) {
	name = strings.TrimSpace(name)
	if !lorica.ValidName(name) {
		return AgentView{}, errors.New("the name may use letters, digits, - and _, at most 64 characters")
	}
	workspace, err := a.checkWorkspace(workspace)
	if err != nil {
		return AgentView{}, err
	}
	choice, err = a.checkKit(choice, store.KitChoice{})
	if err != nil {
		return AgentView{}, err
	}
	st := a.data()
	if _, exists := st.Agent(name); exists {
		return AgentView{}, fmt.Errorf("an assistant named %q already exists", name)
	}
	if err := a.folderFree(name, workspace); err != nil {
		return AgentView{}, err
	}
	lor := a.lor()
	if lor.Path == "" {
		return AgentView{}, errors.New("lor was not found; set its path in Settings")
	}
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		return AgentView{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	if _, err := lor.Create(ctx, lorica.CreateOptions{Name: name, Workspace: workspace}); err != nil {
		return AgentView{}, err
	}
	agent := store.Agent{Name: name, Workspace: workspace, Kit: choice}
	if err := st.PutAgent(agent); err != nil {
		return AgentView{}, err
	}
	a.refreshMainNote()
	_ = a.StartAgent(name)
	return AgentView{Name: name, Workspace: workspace, Kit: choice, Managed: true, Sandbox: "running", State: chat.StateStarting, Fields: map[string]string{}}, nil
}

// AdoptAgent takes over a sandbox that exists already. The folder the user
// names is checked against the sandbox: a file written there on this machine
// has to be readable at /workspace inside it.
func (a *App) AdoptAgent(name, workspace string) (AgentView, error) {
	name = strings.TrimSpace(name)
	if !lorica.ValidName(name) {
		return AgentView{}, errors.New("that is not a sandbox name")
	}
	workspace = filepath.Clean(strings.TrimSpace(workspace))
	if info, err := os.Stat(workspace); err != nil || !info.IsDir() || !filepath.IsAbs(workspace) {
		return AgentView{}, fmt.Errorf("%s is not a folder", workspace)
	}
	// Before the mark below is written: the folder may be another assistant's.
	if err := a.folderFree(name, workspace); err != nil {
		return AgentView{}, err
	}
	lor := a.lor()
	if lor.Path == "" {
		return AgentView{}, errors.New("lor was not found; set its path in Settings")
	}
	dir := filepath.Join(workspace, chat.FolderName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return AgentView{}, err
	}
	_ = os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("*\n"), 0o644)
	raw := make([]byte, 12)
	_, _ = rand.Read(raw)
	token := hex.EncodeToString(raw)
	marker := "marker-" + token[:8]
	if err := os.WriteFile(filepath.Join(dir, marker), []byte(token), 0o600); err != nil {
		return AgentView{}, err
	}
	defer os.Remove(filepath.Join(dir, marker))

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	seen, err := lor.ExecOutput(ctx, name, "cat", "/workspace/"+chat.FolderName+"/"+marker)
	if err != nil {
		var le *lorica.Error
		if errors.As(err, &le) && strings.Contains(le.Output, "No such file") {
			return AgentView{}, fmt.Errorf("%s is not the project folder of sandbox %s", workspace, name)
		}
		return AgentView{}, err
	}
	if strings.TrimSpace(seen) != token {
		return AgentView{}, fmt.Errorf("%s is not the project folder of sandbox %s", workspace, name)
	}
	if err := a.data().PutAgent(store.Agent{Name: name, Workspace: workspace}); err != nil {
		return AgentView{}, err
	}
	a.refreshMainNote()
	_ = a.StartAgent(name)
	return AgentView{Name: name, Workspace: workspace, Managed: true, Sandbox: "running", State: chat.StateStarting, Fields: map[string]string{}}, nil
}

// StartAgent connects to an agent, starting its sandbox and the server in it.
// It returns at once; progress and failure arrive as agent:status events.
func (a *App) StartAgent(name string) error {
	h, err := a.hub(name)
	if err != nil {
		return err
	}
	go func() { _ = h.Connect() }()
	return nil
}

// StopAgent disconnects and stops the sandbox. Its disk is kept.
func (a *App) StopAgent(name string) error {
	a.mu.Lock()
	h := a.hubs[name]
	a.mu.Unlock()
	if h != nil {
		h.Disconnect()
	}
	a.endTerminal(name)
	lor := a.lor()
	if lor.Path == "" {
		return errors.New("lor was not found; set its path in Settings")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	return lor.Stop(ctx, name)
}

// RemoveAgent takes an agent off the list. With deleteSandbox it also deletes
// the sandbox and everything in its home folder; the project folder is never
// touched. The UI has asked the user before calling this.
func (a *App) RemoveAgent(name string, deleteSandbox bool) error {
	st := a.data()
	a.mu.Lock()
	h := a.hubs[name]
	delete(a.hubs, name)
	a.mu.Unlock()
	if h != nil {
		h.Disconnect()
	}
	a.endTerminal(name)
	browserMu.Lock()
	web := a.web
	browserMu.Unlock()
	if web != nil {
		web.Close(name)
	}
	if deleteSandbox {
		lor := a.lor()
		if lor.Path == "" {
			return errors.New("lor was not found; set its path in Settings")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if err := lor.Remove(ctx, name); err != nil {
			return err
		}
	}
	// Its errands end with it (errands.go), and a main assistant that is
	// removed leaves none.
	wasMain := a.isMain(name)
	if err := st.RemoveAgent(name); err != nil {
		return err
	}
	if wasMain {
		a.refreshAllTools()
		a.emit(evMain, MainView{})
	} else {
		a.refreshMainNote()
	}
	return nil
}

// evAgentChoice tells every page, the main window's and those of the windows
// of one conversation, that the model or thinking level of an agent changed,
// whichever window changed it.
const evAgentChoice = "agent:choice"

// AgentChoice is what evAgentChoice says: the agent, and what changed; a
// field left out did not.
type AgentChoice struct {
	Name   string  `json:"name"`
	Model  *string `json:"model,omitempty"`
	Effort *string `json:"effort,omitempty"`
}

// SetAgentModel remembers the model the user picked for an agent.
func (a *App) SetAgentModel(name, model string) error {
	return a.setChoice(name, func(agent *store.Agent) { agent.Model = model },
		AgentChoice{Name: name, Model: &model})
}

// SetAgentEffort remembers the thinking level the user picked for an agent:
// an OpenCode variant name such as high, or empty for the model's default. It
// stays when the model changes; a model without that level gets the nearest
// one below it, which the page works out when it sends.
func (a *App) SetAgentEffort(name, effort string) error {
	effort = strings.TrimSpace(effort)
	return a.setChoice(name, func(agent *store.Agent) { agent.Effort = effort },
		AgentChoice{Name: name, Effort: &effort})
}

// setChoice stores a change of an agent's model or level and tells the pages.
// Pages are told in the order the picks were stored, so the last one they
// hear is the one kept.
func (a *App) setChoice(name string, change func(*store.Agent), told AgentChoice) error {
	a.choiceMu.Lock()
	defer a.choiceMu.Unlock()
	_, ok, err := a.data().UpdateAgent(name, change)
	if !ok && err == nil {
		err = fmt.Errorf("no assistant named %q", name)
	}
	if err != nil {
		return err
	}
	a.emit(evAgentChoice, told)
	return nil
}
