package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"engineering-flow-platform-spark/internal/apps"
	"engineering-flow-platform-spark/internal/chat"
	"engineering-flow-platform-spark/internal/hosttools"
	"engineering-flow-platform-spark/internal/lorica"
	"engineering-flow-platform-spark/internal/opencode"
	"engineering-flow-platform-spark/internal/platform"
	"engineering-flow-platform-spark/internal/selfupdate"
	"engineering-flow-platform-spark/internal/browser"
	"engineering-flow-platform-spark/internal/store"
	"engineering-flow-platform-spark/internal/usage"
	"engineering-flow-platform-spark/internal/version"
)

// Version of the app.
const Version = version.Number

// mockEnv makes this executable behave as the lor command line; the demo mode
// uses it in place of Lorica.
const mockEnv = "EFP_DESKTOP_MOCKLOR"

// App is what the UI calls. Every exported method is bound into the page.
type App struct {
	ctx  context.Context
	main *store.Store // settings and the real agents

	mu   sync.Mutex
	demo *store.Store // the demo mode's agents and history, kept apart
	hubs map[string]*chat.Hub

	tools         *hosttools.Manager // the member's connectors and tools; see tools.go
	demoPortalURL string             // the stand-in Portal of the demo mode, once started
	demoGitHubAPI string             // and the stand-in GitHub its apps are published to

	publishing map[string]bool // the apps being published now, by draft (under mu); see appmake.go

	update    *selfupdate.Updater // the app's own builds; see update.go
	tooOldFor string              // the Portal that refused this version, once it was looked into

	bridgeMu sync.Mutex
	bridge   atomic.Pointer[bridge] // the windows of one conversation, once one was opened; see bridge.go

	choiceMu sync.Mutex // picks of a model or level are stored and told in one order

	appsMu    sync.Mutex
	apps      *appHost            // Spark apps, once one was listed or opened; see apps.go
	localApps map[string]localApp // apps opened from a folder, by id (under apps.mu)

	trial trialState // the app being made, tried beside its assistant's conversation; see appdev.go

	termMu    sync.Mutex
	terms     map[string]*openTerminal // the terminals, by assistant; see terminal.go
	termCount int                      // terminals started, for their ids

	used *usage.Recorder // what was used, until the Portal has it; see usage.go

	web *browser.Manager // the browser beside each conversation, once one was asked for (under browserMu); see browser.go
}

// NewApp opens the app's data folder.
func NewApp() (*App, error) {
	st, err := store.Open(store.DefaultDir())
	if err != nil {
		return nil, err
	}
	return &App{main: st, hubs: map[string]*chat.Hub{}, used: usage.Open(st.Dir(), Version, platform.Name())}, nil
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	go a.toolbox() // asks the Portal what there is, so the page has it when opened
	go a.watchTools(ctx)
	go a.watchUpdates(ctx)
	go a.watchUsage(ctx)
}

func (a *App) shutdown(context.Context) {
	a.appsMu.Lock()
	if a.apps != nil {
		// Open apps end, and their tools with them; the server stays for the
		// next mode (this is also a switch of the demo mode or of lor).
		a.apps.server.EndAll()
		a.apps.mu.Lock()
		a.apps.sessions = map[string]*apps.Dispatcher{}
		a.apps.mu.Unlock()
	}
	a.appsMu.Unlock()
	if b := a.bridge.Load(); b != nil {
		b.close() // its windows end with it
	}
	a.endTerminals()
	browserMu.Lock()
	web := a.web
	browserMu.Unlock()
	if web != nil {
		web.CloseAll() // the assistants they were for belong to the mode that ends
	}
	a.mu.Lock()
	hubs := a.hubs
	a.hubs = map[string]*chat.Hub{}
	a.mu.Unlock()
	// Each waits a moment for what its connection started: all at once.
	var ending sync.WaitGroup
	for _, h := range hubs {
		ending.Go(h.Disconnect)
	}
	ending.Wait()
	a.resetTools()
	if a.used != nil {
		_ = a.used.Save()
	}
}

func (a *App) emit(event string, payload any) {
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, event, payload)
	}
	if b := a.bridge.Load(); b != nil {
		b.publish(event, payload) // the windows of one conversation hear it too
	}
}

// --- settings and environment ---

// Environment is what the UI needs to know before it shows anything.
type Environment struct {
	Version       string         `json:"version"`
	Settings      store.Settings `json:"settings"`
	LorPath       string         `json:"lorPath"` // the lor in use; empty when none was found
	LorVersion    string         `json:"lorVersion"`
	LorError      string         `json:"lorError"`
	WorkspaceRoot string         `json:"workspaceRoot"` // where new project folders go
	PortalDefault string         `json:"portalDefault"` // the Portal this build uses when the settings name none
	Browser       bool           `json:"browser"`       // this computer has the engine the browser beside a conversation needs
}

func (a *App) demoDir() string { return filepath.Join(a.main.Dir(), "demo") }

// data is the store for agents and history: the demo mode has its own.
func (a *App) data() *store.Store {
	if !a.main.Settings().Demo {
		return a.main
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.demo == nil {
		st, err := store.Open(a.demoDir())
		if err != nil {
			return a.main
		}
		a.demo = st
	}
	return a.demo
}

// lorPath finds lor: the configured path, or lor on PATH.
func lorPath(s store.Settings) string {
	if s.LorPath != "" {
		return s.LorPath
	}
	if found, err := exec.LookPath("lor"); err == nil {
		if abs, err := filepath.Abs(found); err == nil {
			return abs
		}
	}
	return ""
}

func (a *App) lor() *lorica.Client {
	s := a.main.Settings()
	if s.Demo {
		self, _ := os.Executable()
		return &lorica.Client{Path: self, Env: []string{mockEnv + "=1", "MOCKLOR_HOME=" + filepath.Join(a.demoDir(), "lor")}}
	}
	return &lorica.Client{Path: lorPath(s)}
}

func (a *App) workspaceRoot() string {
	s := a.main.Settings()
	if s.Demo {
		return filepath.Join(a.demoDir(), "workspace")
	}
	return s.WorkspaceRoot
}

// Environment reports the settings and whether lor works.
func (a *App) Environment() Environment {
	s := a.main.Settings()
	env := Environment{Version: Version, Settings: s, WorkspaceRoot: a.workspaceRoot(), Browser: browserSupported()}
	env.PortalDefault, _ = hosttools.NormalizePortal(PortalURL)
	lor := a.lor()
	if lor.Path == "" {
		env.LorError = "lor was not found"
		return env
	}
	env.LorPath = lor.Path
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	version, err := lor.Version(ctx)
	if err != nil {
		env.LorError = err.Error()
	}
	env.LorVersion = version
	return env
}

// SaveSettings stores the settings. A change of lor or of the demo switch
// drops every connection, since they belong to the old lor.
func (a *App) SaveSettings(s store.Settings) (Environment, error) {
	s.LorPath = strings.TrimSpace(s.LorPath)
	s.WorkspaceRoot = strings.TrimSpace(s.WorkspaceRoot)
	portal, err := hosttools.NormalizePortal(s.PortalURL)
	if err != nil {
		return a.Environment(), err
	}
	s.PortalURL = portal
	if s.LorPath != "" {
		if info, err := os.Stat(s.LorPath); err != nil || info.IsDir() || !filepath.IsAbs(s.LorPath) {
			return a.Environment(), fmt.Errorf("%s is not a file", s.LorPath)
		}
	}
	before := a.main.Settings()
	if err := a.main.SaveSettings(s); err != nil {
		return a.Environment(), err
	}
	if before.Demo != s.Demo || before.LorPath != s.LorPath {
		a.shutdown(context.Background())
	} else if before.PortalURL != s.PortalURL && !s.Demo {
		a.toolbox().SetPortal(a.portalAddress()) // a sign-in belongs to one Portal: this ends it
	}
	if before.PortalURL != s.PortalURL && a.used != nil {
		a.used.Drop() // what was used is the old Portal's to know
	}
	if before.PortalURL != s.PortalURL {
		go a.checkForUpdate() // another Portal may offer another build
	}
	if before.NoBrowser != s.NoBrowser {
		a.browserSwitched(s.NoBrowser)
	}
	if s.Demo {
		a.seedDemo()
	}
	return a.Environment(), nil
}

// seedDemo gives the demo mode one agent to start with.
func (a *App) seedDemo() {
	st := a.data()
	if len(st.Agents()) > 0 {
		return
	}
	workspace := filepath.Join(a.workspaceRoot(), "demo-project")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		return
	}
	readme := filepath.Join(workspace, "README.md")
	if _, err := os.Stat(readme); err != nil {
		_ = os.WriteFile(readme, []byte("# Demo project\n\nA folder for trying Spark without Lorica.\n"), 0o644)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	lor := a.lor()
	if list, err := lor.List(ctx); err == nil {
		for _, sb := range list {
			if sb.Name == "demo-project" {
				_ = st.PutAgent(store.Agent{Name: sb.Name, Workspace: workspace})
				return
			}
		}
	}
	if _, err := lor.Create(ctx, lorica.CreateOptions{Name: "demo-project", Workspace: workspace}); err == nil {
		_ = st.PutAgent(store.Agent{Name: "demo-project", Workspace: workspace})
	}
}

// PickLor asks the user for lor: lor.exe on Windows, and the program named
// lor anywhere else, where a program's name has no ending to filter by.
func (a *App) PickLor() (string, error) { return pickLor(a.ctx) }

// PickFolder asks the user for a folder, starting at start when it exists.
func (a *App) PickFolder(title, start string) (string, error) { return pickFolder(a.ctx, title, start) }

// The dialogs belong to the window that asks: the main window, or a window of
// one conversation (window.go), which runs them itself.

func pickLor(ctx context.Context) (string, error) {
	if !platform.IsWindows(platform.Name()) {
		return runtime.OpenFileDialog(ctx, runtime.OpenDialogOptions{Title: "lor"})
	}
	return runtime.OpenFileDialog(ctx, runtime.OpenDialogOptions{
		Title:   "lor.exe",
		Filters: []runtime.FileFilter{{DisplayName: "lor (*.exe)", Pattern: "*.exe"}},
	})
}

func pickFolder(ctx context.Context, title, start string) (string, error) {
	if folder := smokePick(); folder != "" {
		return folder, nil
	}
	opts := runtime.OpenDialogOptions{Title: title, CanCreateDirectories: true}
	if info, err := os.Stat(start); err == nil && info.IsDir() {
		opts.DefaultDirectory = start
	}
	return runtime.OpenDirectoryDialog(ctx, opts)
}

func saveText(ctx context.Context, name, text string) (string, error) {
	path, err := runtime.SaveFileDialog(ctx, runtime.SaveDialogOptions{
		DefaultFilename: name,
		Filters:         []runtime.FileFilter{{DisplayName: "Markdown (*.md)", Pattern: "*.md"}},
	})
	if err != nil || path == "" {
		return "", err
	}
	return path, os.WriteFile(path, []byte(text), 0o644)
}

func pickFiles(ctx context.Context) ([]string, error) {
	return runtime.OpenMultipleFilesDialog(ctx, runtime.OpenDialogOptions{})
}

func openExternal(ctx context.Context, url string) {
	if strings.HasPrefix(url, "https://") || strings.HasPrefix(url, "http://") {
		runtime.BrowserOpenURL(ctx, url)
	}
}

// --- agents ---

// AgentView is one row of the agent list.
type AgentView struct {
	Name      string            `json:"name"`
	Workspace string            `json:"workspace"`
	Model     string            `json:"model"`
	Effort    string            `json:"effort"`  // the thinking level picked; empty for the model's default
	Kit       store.KitChoice   `json:"kit"`     // where its instructions and skills come from
	Managed   bool              `json:"managed"` // in this app's list; false for a sandbox lor has that the app does not know
	Sandbox   string            `json:"sandbox"` // running, stopped, unknown or missing
	State     string            `json:"state"`   // the connection: stopped, starting, ready or error
	Detail    string            `json:"detail"`
	Fields    map[string]string `json:"fields"` // the row lor printed, for sandboxes not managed yet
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
	h.Builtins = []hosttools.Builtin{a.appBuiltin(agent.Name), a.browserBuiltin(agent.Name)}
	h.Kit = a.kitSource(agent.Name)
	h.Usage = a.recordCall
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
	workspace = filepath.Clean(strings.TrimSpace(workspace))
	if !filepath.IsAbs(workspace) {
		return "", errors.New("the project folder must be a full path")
	}
	root := a.workspaceRoot()
	if root != "" && (!within(root, workspace) || strings.EqualFold(filepath.Clean(root), workspace)) {
		return "", fmt.Errorf("the project folder must be inside %s", root)
	}
	return workspace, nil
}

// CreateCommand is the command line that creates the sandbox, for the user to
// run in a terminal when lor will not create it for the app.
func (a *App) CreateCommand(name, workspace string) string {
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
	return st.RemoveAgent(name)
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

// --- conversations ---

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
	return SessionList{Sessions: list, Live: live}, nil
}

// CreateSession starts a conversation.
func (a *App) CreateSession(agent string) (opencode.Session, error) {
	h, err := a.hub(agent)
	if err != nil {
		return opencode.Session{}, err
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
	return h.DeleteSession(id)
}

// SearchChats finds an agent's conversations by their titles and by what was
// said in them.
func (a *App) SearchChats(agent, query string) (chat.SearchResult, error) {
	h, err := a.hub(agent)
	if err != nil {
		return chat.SearchResult{Agent: agent, Query: query, Hits: []chat.SearchHit{}}, err
	}
	return h.Search(query), nil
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
// thinking level (empty for the defaults); the reply arrives as events.
func (a *App) SendMessage(agent, sessionID, text, model, effort string) error {
	if strings.TrimSpace(text) == "" {
		return errors.New("the message is empty")
	}
	h, err := a.hub(agent)
	if err != nil {
		return err
	}
	return h.Send(sessionID, text, model, effort)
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

// ListModels returns the models the sandbox offers.
func (a *App) ListModels(agent string) (opencode.Models, error) {
	h, err := a.hub(agent)
	if err != nil {
		return opencode.Models{Items: []opencode.Model{}}, err
	}
	return h.Models()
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
	return h.Fork(id, before)
}

// SaveText asks where to save a text file, with name as the suggestion, and
// writes it there. It returns the path, empty when the user cancelled.
func (a *App) SaveText(name, text string) (string, error) { return saveText(a.ctx, name, text) }

// --- files ---

// Attachment is a file the agent can read, by its path inside the sandbox.
type Attachment struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// AttachFiles lets the user pick files and puts them where the agent can read
// them: a file outside the project folder is copied into its uploads folder.
func (a *App) AttachFiles(agent string) ([]Attachment, error) {
	if _, ok := a.data().Agent(agent); !ok {
		return nil, fmt.Errorf("no assistant named %q", agent)
	}
	picked, err := pickFiles(a.ctx)
	if err != nil {
		return nil, err
	}
	return a.AttachPaths(agent, picked)
}

// AttachFolder lets the user pick a folder, titling the dialog with title, and
// puts it where the agent can read it as AttachPaths does. It returns nothing
// when the user cancelled.
func (a *App) AttachFolder(agent, title string) ([]Attachment, error) {
	if _, ok := a.data().Agent(agent); !ok {
		return nil, fmt.Errorf("no assistant named %q", agent)
	}
	folder, err := pickFolder(a.ctx, title, "")
	if err != nil || folder == "" {
		return []Attachment{}, err
	}
	return a.AttachPaths(agent, []string{folder})
}

// AttachPaths does what AttachFiles does for files and folders the user
// dropped on the window or picked: one inside the project folder is named by
// its path there, one outside is copied into the project's uploads folder.
// A folder's path ends in a slash, which tells the agent and the page what it
// is.
func (a *App) AttachPaths(agent string, paths []string) ([]Attachment, error) {
	info, ok := a.data().Agent(agent)
	if !ok {
		return nil, fmt.Errorf("no assistant named %q", agent)
	}
	uploads := filepath.Join(info.Workspace, "uploads")
	out := []Attachment{}
	for _, path := range paths {
		path = filepath.Clean(path)
		st, err := os.Stat(path)
		if err != nil {
			return out, err
		}
		slash := ""
		if st.IsDir() {
			slash = "/"
		}
		if within(info.Workspace, path) {
			rel, _ := filepath.Rel(info.Workspace, path)
			inside := "/workspace"
			if rel != "." {
				inside += "/" + filepath.ToSlash(rel)
			}
			out = append(out, Attachment{Name: filepath.Base(path), Path: inside + slash})
			continue
		}
		var name string
		if st.IsDir() {
			name, err = copyFolderInto(uploads, path)
		} else {
			name, err = copyInto(uploads, path)
		}
		if err != nil {
			return out, err
		}
		out = append(out, Attachment{Name: name, Path: "/workspace/uploads/" + name + slash})
	}
	return out, nil
}

// The most a folder copied into a project may hold. What a copy leaves out
// does not count. Tests lower them.
var (
	maxFolderBytes int64 = 500 << 20
	maxFolderItems       = 20000
)

// leftOut are what a folder copy leaves out: large, and made again from the rest.
var leftOut = map[string]bool{".git": true, "node_modules": true}

// copyFolderInto copies the folder source into dir under a name that is not
// taken yet. It leaves out .git, node_modules, links and anything else that
// is neither a file nor a folder, and it refuses a folder over the limits
// before it copies anything.
func copyFolderInto(dir, source string) (string, error) {
	if real, err := filepath.EvalSymlinks(source); err == nil {
		source = real
	}
	base := filepath.Base(source)
	if filepath.Dir(source) == source {
		return "", errors.New("a whole drive cannot be attached; choose a folder on it")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(dir); err == nil && within(source, real) {
		return "", fmt.Errorf("%s holds the project folder, so it cannot be copied into it", base)
	}
	if err := walkCopy(source, func(string, fs.DirEntry) error { return nil }); err != nil {
		return "", fmt.Errorf("%s: %w", base, err)
	}
	name := ""
	for n := 1; n < 1000 && name == ""; n++ {
		try := base
		if n > 1 {
			try = fmt.Sprintf("%s-%d", base, n)
		}
		err := os.Mkdir(filepath.Join(dir, try), 0o755)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		name = try
	}
	if name == "" {
		return "", fmt.Errorf("too many folders named %s", base)
	}
	target := filepath.Join(dir, name)
	err := walkCopy(source, func(rel string, d fs.DirEntry) error {
		if d.IsDir() {
			return os.Mkdir(filepath.Join(target, rel), 0o755)
		}
		return copyFile(filepath.Join(source, rel), filepath.Join(target, rel))
	})
	if err != nil {
		_ = os.RemoveAll(target)
		return "", fmt.Errorf("%s: %w", base, err)
	}
	return name, nil
}

// walkCopy visits what copyFolderInto copies, by its path relative to source
// and a folder before what it holds. It stops with an error once the folder
// is over the limits.
func walkCopy(source string, visit func(rel string, d fs.DirEntry) error) error {
	items, size := 0, int64(0)
	return filepath.WalkDir(source, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == source {
			return nil
		}
		// A link, a junction or a device is not followed, nor copied.
		if leftOut[d.Name()] || (d.Type() != 0 && d.Type() != fs.ModeDir) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if items++; items > maxFolderItems {
			return fmt.Errorf("it holds more than %d files and folders, not counting .git and node_modules; choose a smaller folder", maxFolderItems)
		}
		if !d.IsDir() {
			info, err := d.Info()
			if err != nil {
				return err
			}
			if size += info.Size(); size > maxFolderBytes {
				return fmt.Errorf("it is larger than %d MB, not counting .git and node_modules; choose a smaller folder", maxFolderBytes>>20)
			}
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		return visit(rel, d)
	})
}

// copyFile copies a file to a new path.
func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	return err
}

// maxPasted is the most AttachData takes: what is pasted passes through the
// page as text.
const maxPasted = 25 << 20

// AttachData puts what the user pasted (a screenshot, a copied file) into the
// project's uploads folder: data is the file's content in base64.
func (a *App) AttachData(agent, name, data string) (Attachment, error) {
	info, ok := a.data().Agent(agent)
	if !ok {
		return Attachment{}, fmt.Errorf("no assistant named %q", agent)
	}
	if base64.StdEncoding.DecodedLen(len(data)) > maxPasted+3 {
		return Attachment{}, fmt.Errorf("what was pasted is larger than %d MB; attach it as a file instead", maxPasted>>20)
	}
	content, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return Attachment{}, fmt.Errorf("what was pasted could not be read: %w", err)
	}
	name = pastedName(name)
	saved, err := writeInto(filepath.Join(info.Workspace, "uploads"), name, bytes.NewReader(content))
	if err != nil {
		return Attachment{}, err
	}
	return Attachment{Name: saved, Path: "/workspace/uploads/" + saved}, nil
}

// pastedName makes a name the browser gave a pasted file safe to use as a
// file name; a screenshot has none of its own.
func pastedName(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '-'
		}
		return r
	}, strings.TrimSpace(name))
	name = strings.Trim(name, ". ")
	if runes := []rune(name); len(runes) > 120 {
		ext := filepath.Ext(name)
		if len([]rune(ext)) > 16 {
			ext = ""
		}
		name = strings.TrimRight(string(runes[:120-len([]rune(ext))]), ". ") + ext
	}
	if name == "" || name == "-" {
		name = "pasted"
	}
	// A browser calls every pasted picture image.png.
	if strings.EqualFold(name, "image.png") {
		name = "screenshot-" + time.Now().Format("20060102-150405") + ".png"
	}
	return name
}

// copyInto copies a file into dir under a name that is not taken yet.
func copyInto(dir, source string) (string, error) {
	in, err := os.Open(source)
	if err != nil {
		return "", err
	}
	defer in.Close()
	return writeInto(dir, filepath.Base(source), in)
}

// writeInto writes content into dir as base, or under a numbered name when
// base is taken.
func writeInto(dir, base string, content io.Reader) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	for n := 1; n < 1000; n++ {
		name := base
		if n > 1 {
			name = fmt.Sprintf("%s-%d%s", stem, n, ext)
		}
		out, err := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		_, err = io.Copy(out, content)
		if closeErr := out.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			_ = os.Remove(filepath.Join(dir, name))
			return "", err
		}
		return name, nil
	}
	return "", fmt.Errorf("too many files named %s", base)
}

// OpenWorkspace shows an agent's project folder in the file manager.
func (a *App) OpenWorkspace(agent string) error {
	info, ok := a.data().Agent(agent)
	if !ok {
		return fmt.Errorf("no assistant named %q", agent)
	}
	show := append(platform.FileManager(platform.Name()), info.Workspace)
	return exec.Command(show[0], show[1:]...).Start()
}

// Attention asks for the user's eye while the window is behind others: an
// agent finished or waits for an answer. On Windows the taskbar button
// flashes until the window is brought forward; elsewhere nothing happens yet.
func (a *App) Attention() {
	attention()
}

// OpenExternal opens a web link in the user's browser.
func (a *App) OpenExternal(url string) { openExternal(a.ctx, url) }
