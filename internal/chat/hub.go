// Package chat keeps one live connection per agent: it starts the OpenCode
// server inside the sandbox, follows its event stream, holds the conversation
// in memory and tells the UI what changed.
package chat

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"engineering-flow-platform-desktop/internal/hosttools"
	"engineering-flow-platform-desktop/internal/kit"
	"engineering-flow-platform-desktop/internal/lorica"
	"engineering-flow-platform-desktop/internal/opencode"
	"engineering-flow-platform-desktop/internal/store"
)

// Connection states of an agent.
const (
	StateStopped  = "stopped"
	StateStarting = "starting"
	StateReady    = "ready"
	StateError    = "error"
)

// Events sent to the UI.
const (
	EvAgent              = "agent:status"             // AgentStatus
	EvKit                = "agent:kit"                // KitStatus
	EvMessage            = "chat:message"             // MessageUpdate
	EvSnapshot           = "chat:snapshot"            // Transcript
	EvStatus             = "chat:status"              // SessionStatus
	EvSession            = "chat:session"             // SessionUpdate
	EvError              = "chat:error"               // ChatError
	EvPermission         = "chat:permission"          // PermissionRequest
	EvPermissionResolved = "chat:permission-resolved" // PermissionResolved
	EvQuestion           = "chat:question"            // QuestionAsked
	EvQuestionResolved   = "chat:question-resolved"   // QuestionResolved
)

// Where the app's folder and the server are, as the sandbox sees them.
const (
	FolderName = ".efp-desktop"
	guestDir   = "/workspace/" + FolderName
	serverURL  = "http://127.0.0.1:4096"
)

// serveScript starts the server this app talks to.
const serveScript = `#!/bin/bash
# Written by EFP Desktop; rewritten on every start.
cd /workspace || exit 1
home=/workspace/.efp-desktop
echo $$ > /tmp/efp-desktop-serve.pid 2>/dev/null

# The commands that reach the tools EFP Desktop runs on the member's PC. Where
# the shared folder does not let a file be run, copies inside the sandbox are
# used; a command switched on later then appears when the agent is restarted,
# and "efp <tool>" works in the meantime.
bin=$home/bin
if [ -f "$bin/efp" ] && [ ! -x "$bin/efp" ]; then
  mkdir -p /tmp/efp-desktop-bin && cp "$bin"/* /tmp/efp-desktop-bin/ 2>/dev/null &&
    chmod +x /tmp/efp-desktop-bin/* && bin=/tmp/efp-desktop-bin
fi
export PATH="$bin:$PATH"

# What the agent is told and the skills it gets, on top of the sandbox's own
# configuration: the note about those tools, and the instructions and skills
# EFP Desktop put into the project folder. OpenCode reads the files of the
# instructions again on every turn, so switching a connector takes effect at
# once; the skills it reads when it starts.
if [ -z "${OPENCODE_CONFIG_CONTENT:-}" ]; then
  export OPENCODE_CONFIG_CONTENT="$(cat "$home/opencode.json")"
elif [ -z "${OPENCODE_CONFIG:-}" ]; then
  export OPENCODE_CONFIG=$home/opencode.json
fi

exec opencode serve --hostname 127.0.0.1 --port 4096
`

// serverGen names the way serveScript starts the server. A server that an
// earlier version of the app started lacks what this one adds (the tools on
// its PATH, the instructions and skills in its configuration), so it is
// replaced when it is idle. Raise it whenever serveScript changes what the
// server is started with. What a server was started with is written down as
// this and a mark of its configuration, so a server is also replaced when
// the agent's instructions or skills have changed.
const serverGen = "3"

// desktopNote is the file that tells an agent with instructions from the
// Portal where those do not fit a member's own computer.
const desktopNote = "DESKTOP.md"

const desktopNoteText = `# Running in EFP Desktop

You are running in EFP Desktop: on the member's own computer, inside a sandbox.
Your other instructions may have been written for assistants that the EFP
Portal hosts. Where they differ from this note, this note is right.

- /workspace is the member's project folder: their own files, shared with this
  sandbox. Work on them directly.
- Your instructions and skills are in /workspace/.efp-desktop/kit. Read them
  there and do not change them: the folder is rewritten when the agent starts.
- The tools you have are the ones in your tool list: the sandbox's own (the
  shell, the file tools, the MCP servers it offers) and the commands listed in
  /workspace/.efp-desktop/TOOLS.md. A tool your instructions name that is not
  in your tool list does not exist here, such as a bridge to the member's
  browser, files or terminal, or the Portal's tools for tasks, workflows and
  delegation. When a task needs one, say so; do not try to call it.
- When you need a decision from the member, ask with the question tool. They
  answer in the app.
- What you make for the member goes into the project folder, where they can
  open it.
`

// KitSource finds the folder an agent's instructions and skills are read
// from, laid out as package kit describes. No folder and no error means the
// agent has none. A folder that comes with an error is the copy from last
// time, and the error says why there is no newer one. An error alone means
// there is nothing to read.
type KitSource func(ctx context.Context) (folder string, err error)

// KitStatus is what an agent has of instructions and skills.
type KitStatus struct {
	Agent        string      `json:"agent"`
	Agents       bool        `json:"agents"`       // an AGENTS.md
	Instructions []string    `json:"instructions"` // the files of its instructions folder
	Skills       []kit.Skill `json:"skills"`
	Skipped      []string    `json:"skipped"` // skills that were left out, and why
	Error        string      `json:"error"`   // why they are not what was asked for
	// Pending says the running server was started with other instructions or
	// skills, and was busy: these take effect when the agent is started again.
	Pending bool `json:"pending"`
}

// retireScript stops the running server: the one serveScript started, by the
// process id it wrote down; one from before that, by its command line. The
// bracket keeps the pattern from matching this script's own command line.
const retireScript = `pid=$(cat /tmp/efp-desktop-serve.pid 2>/dev/null)
if [ -n "$pid" ] && kill "$pid" 2>/dev/null; then exit 0; fi
pkill -f 'serve --hostname 127.0.0.1 --port 409[6]' 2>/dev/null
exit 0
`

// configFor is the OpenCode configuration the server is started with: the
// tools' note, and what the agent's kit holds.
func configFor(k kit.Summary) []byte {
	base := guestDir + "/" + kit.FolderName
	instructions := []string{hosttools.InstructionsPath}
	if k.Agents {
		instructions = append(instructions, base+"/"+kit.AgentsFile)
	}
	if len(k.Instructions) > 0 {
		// A path that is not relative may hold a pattern in its last part only.
		instructions = append(instructions, base+"/"+kit.InstructionsDir+"/*.md")
	}
	if k.Agents || len(k.Instructions) > 0 {
		instructions = append(instructions, guestDir+"/"+desktopNote) // last, so that it has the last word
	}
	config := map[string]any{"instructions": instructions}
	if len(k.Skills) > 0 {
		config["skills"] = map[string]any{"paths": []string{base + "/" + kit.SkillsDir}}
	}
	data, _ := json.MarshalIndent(config, "", "  ")
	return append(data, '\n')
}

// Tools is what an agent may run on this machine, outside its sandbox.
type Tools interface {
	Commands() []hosttools.Command
	Lookup(tool string) (hosttools.Launch, error)
	Log(hosttools.Record)
}

// AgentStatus is an agent's connection state.
type AgentStatus struct {
	Name   string `json:"name"`
	State  string `json:"state"`
	Detail string `json:"detail"` // the step while starting, the reason on error
}

// MessageUpdate carries a message's header and the parts that changed. Order
// lists every visible part of the message, so the UI can place and drop parts.
type MessageUpdate struct {
	Agent     string           `json:"agent"`
	SessionID string           `json:"sessionId"`
	Message   opencode.Message `json:"message"`
	Order     []string         `json:"order"`
}

// Transcript is a whole conversation.
type Transcript struct {
	Agent       string                     `json:"agent"`
	SessionID   string                     `json:"sessionId"`
	Messages    []opencode.Message         `json:"messages"`
	Busy        bool                       `json:"busy"`
	Permissions []opencode.Permission      `json:"permissions"`
	Questions   []opencode.QuestionRequest `json:"questions"`
	Live        bool                       `json:"live"` // false when read from the copy on this machine
}

// SessionStatus says whether a session is in the middle of a turn.
type SessionStatus struct {
	Agent     string `json:"agent"`
	SessionID string `json:"sessionId"`
	Busy      bool   `json:"busy"`
	Retry     string `json:"retry,omitempty"`
}

// SessionUpdate is a created, renamed or removed session.
type SessionUpdate struct {
	Agent   string           `json:"agent"`
	Session opencode.Session `json:"session"`
	Removed bool             `json:"removed"`
}

// ChatError is a failed turn or a failed request.
type ChatError struct {
	Agent     string `json:"agent"`
	SessionID string `json:"sessionId"`
	Message   string `json:"message"`
}

// PermissionRequest is a question the user has to answer before a tool runs.
// SessionID is the conversation it is shown in, which for a subagent's request
// is the conversation that started the subagent.
type PermissionRequest struct {
	Agent      string              `json:"agent"`
	SessionID  string              `json:"sessionId"`
	Permission opencode.Permission `json:"permission"`
}

// PermissionResolved says a request no longer waits.
type PermissionResolved struct {
	Agent     string `json:"agent"`
	SessionID string `json:"sessionId"`
	ID        string `json:"id"`
}

// QuestionAsked is something the agent asks the user in the middle of a turn.
// SessionID is the conversation it is shown in, as for a PermissionRequest.
type QuestionAsked struct {
	Agent     string                   `json:"agent"`
	SessionID string                   `json:"sessionId"`
	Question  opencode.QuestionRequest `json:"question"`
}

// QuestionResolved says a question no longer waits: it was answered or dismissed.
type QuestionResolved struct {
	Agent     string `json:"agent"`
	SessionID string `json:"sessionId"`
	ID        string `json:"id"`
}

// Emitter delivers an event to the UI.
type Emitter func(event string, payload any)

type message struct {
	opencode.Message
	head  bool            // the header changed since the last flush
	parts map[string]bool // parts that changed since the last flush
}

type session struct {
	order    []string // message ids, oldest first
	messages map[string]*message
	busy     bool
	retry    string
	touched  time.Time // the last event or local action
	turn     int       // counts the user's messages, so a late check cannot end a newer turn
	fetching bool
	dirty    bool
	loaded   bool // memory holds the whole conversation, not only what arrived as events
}

type pending struct {
	opencode.Permission
	root string // the conversation the request is shown in
}

type asked struct {
	opencode.QuestionRequest
	root string // the conversation the question is shown in
}

// Hub is one agent's connection.
type Hub struct {
	name      string
	workspace string
	lor       *lorica.Client
	oc        *opencode.Client
	store     *store.Store
	emit      Emitter

	// Tools, when set before Connect, are the tools the agent can run on
	// this machine.
	Tools Tools

	// Kit, when set before Connect, says where the agent's instructions and
	// skills come from. It is asked on every connect.
	Kit KitSource

	// Timings; tests shorten them.
	FlushEvery     time.Duration
	ReconcileEvery time.Duration
	QuietAfter     time.Duration

	mu          sync.Mutex
	state       string
	detail      string
	ctx         context.Context // lives as long as the current connection
	cancel      context.CancelFunc
	sessions    map[string]*session
	tops        map[string]opencode.Session // top-level sessions
	parents     map[string]string           // subagent session -> the session that started it
	permissions map[string]pending
	questions   map[string]asked
	commands    []opencode.Command
	haveCmds    bool
	streaming   bool // an event has arrived on this connection

	kitMu      sync.Mutex  // one build of the kit at a time
	kit        kit.Summary // what the project folder holds
	kitErr     string
	kitPending bool
	kitRead    bool // kit is known in this run
}

// New prepares a hub; nothing runs until Connect.
func New(name, workspace string, lor *lorica.Client, st *store.Store, emit Emitter) *Hub {
	h := &Hub{
		name: name, workspace: workspace, lor: lor, store: st, emit: emit,
		FlushEvery: 60 * time.Millisecond, ReconcileEvery: 3 * time.Second, QuietAfter: 6 * time.Second,
		state: StateStopped,
	}
	h.oc = &opencode.Client{
		Run:      func(ctx context.Context, argv ...string) *exec.Cmd { return lor.Exec(ctx, name, argv...) },
		BaseURL:  serverURL,
		HostDir:  filepath.Join(workspace, FolderName),
		GuestDir: guestDir,
	}
	h.reset()
	return h
}

func (h *Hub) reset() {
	h.sessions = map[string]*session{}
	h.tops = map[string]opencode.Session{}
	h.parents = map[string]string{}
	h.permissions = map[string]pending{}
	h.questions = map[string]asked{}
	h.commands, h.haveCmds = nil, false
	h.streaming = false
}

// Status returns the connection state.
func (h *Hub) Status() AgentStatus {
	h.mu.Lock()
	defer h.mu.Unlock()
	return AgentStatus{Name: h.name, State: h.state, Detail: h.detail}
}

func (h *Hub) ready() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.state == StateReady
}

// ErrNotConnected is returned by calls that need the sandbox while it is not connected.
var ErrNotConnected = errors.New("the agent is not connected")

func (h *Hub) setState(ctx context.Context, state, detail string) {
	h.mu.Lock()
	if h.ctx != ctx { // an older connection reporting late
		h.mu.Unlock()
		return
	}
	h.state, h.detail = state, detail
	status := AgentStatus{Name: h.name, State: state, Detail: detail}
	h.mu.Unlock()
	h.emit(EvAgent, status)
}

// Connect brings the agent to the ready state: sandbox running, server up,
// events flowing. It returns when that is done or has failed. Calling it while
// connected or connecting does nothing.
func (h *Hub) Connect() error {
	h.mu.Lock()
	if h.state == StateStarting || h.state == StateReady {
		h.mu.Unlock()
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	h.ctx, h.cancel = ctx, cancel
	h.state, h.detail = StateStarting, "sandbox"
	h.reset()
	h.mu.Unlock()

	h.emit(EvAgent, AgentStatus{Name: h.name, State: StateStarting, Detail: "sandbox"})
	if err := h.bringUp(ctx); err != nil {
		if ctx.Err() != nil {
			return ctx.Err() // disconnected while starting
		}
		h.setState(ctx, StateError, err.Error())
		cancel()
		return err
	}
	h.setState(ctx, StateReady, "")
	if h.Tools != nil {
		runner := &hosttools.Runner{Agent: h.name, Folder: filepath.Join(h.workspace, FolderName), Workspace: h.workspace,
			Lookup: h.Tools.Lookup, Log: h.Tools.Log}
		go runner.Run(ctx) // ends with the connection, and stops what it started
	}
	go h.eventLoop(ctx)
	go h.flushLoop(ctx)
	go h.reconcileLoop(ctx)
	return nil
}

// Disconnect drops the connection. The sandbox itself is left as it is.
func (h *Hub) Disconnect() {
	h.mu.Lock()
	ctx, cancel := h.ctx, h.cancel
	h.mu.Unlock()
	if cancel == nil {
		return
	}
	h.setState(ctx, StateStopped, "")
	cancel()
	h.keep()
}

// lost ends a connection that stopped working.
func (h *Hub) lost(ctx context.Context, reason string) {
	h.setState(ctx, StateStopped, reason)
	h.mu.Lock()
	cancel := h.cancel
	current := h.ctx == ctx
	h.mu.Unlock()
	if current && cancel != nil {
		cancel()
		h.keep()
	}
}

// keep saves the conversations that are whole in memory, so that they can be
// read while disconnected. The copy on disk is otherwise written when a
// conversation is fetched, and a fetch that was still on its way when the
// connection ended would take the last turn with it.
func (h *Hub) keep() {
	h.mu.Lock()
	whole := map[string][]opencode.Message{}
	for id, s := range h.sessions {
		if _, top := h.tops[id]; top && s.loaded {
			whole[id] = s.snapshot()
		}
	}
	h.mu.Unlock()
	for id, list := range whole {
		h.store.SaveCache(h.name, id, list)
	}
}

// ownFolder makes the app's folder in the project and keeps it out of the
// project's version control.
func (h *Hub) ownFolder() (string, error) {
	dir := filepath.Join(h.workspace, FolderName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("*\n"), 0o644)
}

// prepareFolder writes what the server is started with into the project
// folder, and returns a mark of it: a server started with the same mark has
// all of it already.
func (h *Hub) prepareFolder(ctx context.Context) (mark string, err error) {
	dir, err := h.ownFolder()
	if err != nil {
		return "", err
	}
	// Request bodies a crashed run left behind.
	if old, _ := filepath.Glob(filepath.Join(dir, "req-*.json")); len(old) > 0 {
		for _, path := range old {
			_ = os.Remove(path)
		}
	}
	if h.Kit != nil {
		h.setState(ctx, StateStarting, "kit")
	}
	summary := h.syncKit(ctx)
	if h.Kit != nil {
		h.setState(ctx, StateStarting, "sandbox")
	}
	config := configFor(summary)
	if err := os.WriteFile(filepath.Join(dir, "opencode.json"), config, 0o644); err != nil {
		return "", err
	}
	if summary.Agents || len(summary.Instructions) > 0 {
		if err := os.WriteFile(filepath.Join(dir, desktopNote), []byte(desktopNoteText), 0o644); err != nil {
			return "", err
		}
	} else {
		_ = os.Remove(filepath.Join(dir, desktopNote))
	}
	if err := h.writeTools(); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "serve.sh"), []byte(serveScript), 0o755); err != nil {
		return "", err
	}
	sum := sha256.Sum256(append(config, summary.Stamp...))
	return serverGen + " " + hex.EncodeToString(sum[:])[:16], nil
}

func (h *Hub) kitDir() string { return filepath.Join(h.workspace, FolderName, kit.FolderName) }

// syncKit brings the kit in the project folder in line with what the agent
// was given, and returns what is there afterwards. A kit that cannot be
// renewed stays as it is: an agent keeps the instructions it had.
func (h *Hub) syncKit(ctx context.Context) kit.Summary {
	h.kitMu.Lock()
	defer h.kitMu.Unlock()
	dst := h.kitDir()
	var summary kit.Summary
	source, problem := "", ""
	var err error
	if h.Kit != nil {
		source, err = h.Kit(ctx)
	}
	switch {
	case source == "" && err == nil:
		_ = kit.Remove(dst)
	case source == "":
		summary, _ = kit.Read(dst)
		problem = err.Error()
	default:
		built, buildErr := kit.Build(source, dst)
		switch {
		case buildErr != nil:
			summary, _ = kit.Read(dst)
			problem = buildErr.Error()
		case err != nil:
			summary, problem = built, err.Error()
		default:
			summary = built
		}
	}
	h.mu.Lock()
	h.kit, h.kitErr, h.kitRead = summary, problem, true
	status := h.kitStatusLocked()
	h.mu.Unlock()
	h.emit(EvKit, status)
	return summary
}

// EmptyKit is the status of an agent whose kit cannot be looked at, with the reason.
func EmptyKit(agent, problem string) KitStatus {
	return KitStatus{Agent: agent, Instructions: []string{}, Skills: []kit.Skill{}, Skipped: []string{}, Error: problem}
}

func (h *Hub) kitStatusLocked() KitStatus {
	st := KitStatus{Agent: h.name, Agents: h.kit.Agents, Instructions: h.kit.Instructions, Skills: h.kit.Skills,
		Skipped: h.kit.Skipped, Error: h.kitErr, Pending: h.kitPending}
	if st.Instructions == nil {
		st.Instructions = []string{}
	}
	if st.Skills == nil {
		st.Skills = []kit.Skill{}
	}
	if st.Skipped == nil {
		st.Skipped = []string{}
	}
	return st
}

// KitStatus says what the agent has of instructions and skills. Before the
// first connect of a run that is what an earlier run left in the project.
func (h *Hub) KitStatus() KitStatus {
	h.mu.Lock()
	known := h.kitRead
	h.mu.Unlock()
	if !known {
		summary, _ := kit.Read(h.kitDir())
		h.mu.Lock()
		if !h.kitRead {
			h.kit, h.kitRead = summary, true
		}
		h.mu.Unlock()
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.kitStatusLocked()
}

// SyncKit brings the kit in the project folder up to date now, for an agent
// that is not connected: the app can then say what the kit holds, and the
// next start finds it there.
func (h *Hub) SyncKit() KitStatus {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	if _, err := h.ownFolder(); err == nil {
		h.syncKit(ctx)
	}
	return h.KitStatus()
}

// Live says whether the agent is connected or on its way to be.
func (h *Hub) Live() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.state == StateReady || h.state == StateStarting
}

// Reconnect drops the connection and makes it anew, which is how a change of
// the agent's instructions or skills reaches the server.
func (h *Hub) Reconnect() error {
	h.Disconnect()
	return h.Connect()
}

// writeTools puts the commands of the tools that are switched on, and the
// note about them, into the app's folder in the project.
func (h *Hub) writeTools() error {
	var commands []hosttools.Command
	if h.Tools != nil {
		commands = h.Tools.Commands()
	}
	return hosttools.WriteCommands(filepath.Join(h.workspace, FolderName), commands)
}

// RefreshTools brings a connected agent's commands in line with the switches.
func (h *Hub) RefreshTools() {
	h.mu.Lock()
	live := h.state == StateReady || h.state == StateStarting
	h.mu.Unlock()
	if live {
		_ = h.writeTools()
	}
}

func (h *Hub) genFile() string { return filepath.Join(h.workspace, FolderName, "server.gen") }

// retire stops a running server that was started with something else than
// mark stands for: by an earlier version of the app, or with other
// instructions and skills. launch then starts it afresh. A server in the
// middle of a turn is left alone: the turn matters more, and the next connect
// tries again. It reports whether the server that runs now is one to replace.
func (h *Hub) retire(ctx context.Context, mark string) (stale bool) {
	if data, _ := os.ReadFile(h.genFile()); strings.TrimSpace(string(data)) == mark {
		return false
	}
	c, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if busy, err := h.oc.Busy(c); err != nil || len(busy) > 0 {
		return true
	}
	_, _ = h.lor.ExecOutput(c, h.name, "bash", "-c", retireScript)
	for i := 0; i < 40; i++ {
		if !h.oc.Healthy(c) {
			return false
		}
		select {
		case <-c.Done():
			return true
		case <-time.After(250 * time.Millisecond):
		}
	}
	return true // it would not stop
}

func (h *Hub) bringUp(ctx context.Context) error {
	mark, err := h.prepareFolder(ctx)
	if err != nil {
		return fmt.Errorf("prepare %s in the project folder: %w", FolderName, err)
	}

	if err := h.wake(ctx); err != nil {
		return fmt.Errorf("the sandbox does not answer: %w", err)
	}

	stale := false
	if h.oc.Healthy(ctx) {
		stale = h.retire(ctx, mark)
	}
	if !h.oc.Healthy(ctx) {
		stale = false
		h.setState(ctx, StateStarting, "server")
		if err := h.launch(ctx); err != nil {
			return err
		}
		_ = os.WriteFile(h.genFile(), []byte(mark+"\n"), 0o644)
		// A server that has just started connects every MCP server its
		// configuration names; the ones the user switched off go off again.
		if a, ok := h.store.Agent(h.name); ok {
			for _, name := range a.McpOff {
				off, cancel := context.WithTimeout(ctx, 30*time.Second)
				_ = h.oc.SetMcp(off, name, false)
				cancel()
			}
		}
	}

	h.mu.Lock()
	changed := h.kitPending != stale
	h.kitPending = stale
	status := h.kitStatusLocked()
	h.mu.Unlock()
	if changed {
		h.emit(EvKit, status)
	}

	// Not fatal: the event stream and the UI's own requests fill these in.
	sync, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if list, err := h.oc.Sessions(sync); err == nil {
		h.rememberSessions(list)
	}
	if busy, err := h.oc.Busy(sync); err == nil {
		h.mu.Lock()
		for id := range busy {
			if _, top := h.tops[id]; top {
				s := h.sess(id)
				s.busy, s.touched = true, time.Now()
			}
		}
		h.mu.Unlock()
		// A turn that was waiting for the member when the connection ended is
		// waiting still: what it asked is shown again at once.
		if len(busy) > 0 {
			for _, p := range h.oc.PendingPermissions(sync) {
				h.addPermission(ctx, p)
			}
			if questions, ok := h.oc.PendingQuestions(sync); ok {
				for _, q := range questions {
					h.addQuestion(ctx, q)
				}
			}
		}
	}
	return nil
}

// wake makes sure the sandbox runs and answers. A stopped one is started the
// way lor documents it, `lor run <name>`, in a console of the app's own, so
// nobody has to do that in a terminal first; either step can take minutes.
func (h *Hub) wake(ctx context.Context) error {
	start := func() error {
		c, cancel := context.WithTimeout(ctx, 10*time.Minute)
		defer cancel()
		return h.lor.Start(c, h.name)
	}
	answers := func() error {
		c, cancel := context.WithTimeout(ctx, 5*time.Minute)
		defer cancel()
		_, err := h.lor.ExecOutput(c, h.name, "true")
		return err
	}

	stopped := false
	look, cancel := context.WithTimeout(ctx, time.Minute)
	if list, err := h.lor.List(look); err == nil {
		for _, sb := range list {
			if sb.Name == h.name {
				stopped = sb.State == "stopped"
			}
		}
	}
	cancel()

	var startErr error
	if stopped {
		startErr = start()
	}
	err := answers()
	if err != nil && !stopped { // the list was no help: try starting all the same
		if startErr = start(); startErr == nil {
			err = answers()
		}
	}
	if err != nil && startErr != nil {
		return startErr // why it did not start says more than why it does not answer
	}
	return err
}

// launch starts the server and waits until it answers.
func (h *Hub) launch(ctx context.Context) error {
	cmd := h.lor.Exec(ctx, h.name, "bash", "-l", guestDir+"/serve.sh")
	log := &tail{max: 4 << 10}
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start the OpenCode server: %w", err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()

	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-exited:
			// A detached launcher may return at once and leave the server running.
			if h.oc.Healthy(ctx) {
				return nil
			}
			return fmt.Errorf("the OpenCode server stopped right after starting (%v): %s", err, log.String())
		case <-time.After(700 * time.Millisecond):
		}
		if h.oc.Healthy(ctx) {
			return nil
		}
	}
	return fmt.Errorf("the OpenCode server did not answer within two minutes: %s", log.String())
}

func (h *Hub) rememberSessions(list []opencode.Session) {
	h.mu.Lock()
	h.tops = map[string]opencode.Session{}
	for _, s := range list {
		h.tops[s.ID] = s
	}
	h.mu.Unlock()
	h.store.SaveCache(h.name, "sessions", list)
}

// --- the conversation in memory ---

// sess returns a session's state, creating it. The caller holds the lock.
func (h *Hub) sess(id string) *session {
	s := h.sessions[id]
	if s == nil {
		s = &session{messages: map[string]*message{}}
		h.sessions[id] = s
	}
	return s
}

// msg returns a message, creating it in id order, which is creation order.
func (s *session) msg(sessionID, id string) *message {
	m := s.messages[id]
	if m == nil {
		m = &message{Message: opencode.Message{ID: id, SessionID: sessionID, Parts: []opencode.Part{}}}
		s.messages[id] = m
		at := sort.SearchStrings(s.order, id)
		s.order = append(s.order, "")
		copy(s.order[at+1:], s.order[at:])
		s.order[at] = id
	}
	return m
}

func (m *message) part(id string) *opencode.Part {
	for i := range m.Parts {
		if m.Parts[i].ID == id {
			return &m.Parts[i]
		}
	}
	return nil
}

func (m *message) touch(partID string) {
	if m.parts == nil {
		m.parts = map[string]bool{}
	}
	m.parts[partID] = true
}

func (m *message) dropPart(id string) {
	for i := range m.Parts {
		if m.Parts[i].ID == id {
			m.Parts = append(m.Parts[:i], m.Parts[i+1:]...)
			m.head = true
			return
		}
	}
}

func (s *session) snapshot() []opencode.Message {
	list := make([]opencode.Message, 0, len(s.order))
	for _, id := range s.order {
		m := s.messages[id].Message
		m.Parts = append([]opencode.Part{}, m.Parts...)
		list = append(list, m)
	}
	return list
}

// root follows a subagent session up to the conversation the user sees.
func (h *Hub) root(id string) string {
	for i := 0; i < 8; i++ {
		parent, ok := h.parents[id]
		if !ok {
			break
		}
		id = parent
	}
	return id
}

// handle applies one server event. It runs on the event reader, so anything
// slow is handed to another goroutine.
func (h *Hub) handle(ctx context.Context, ev opencode.Event) {
	d := opencode.Decode(ev)
	if d.Kind == "" {
		return
	}
	now := time.Now()

	h.mu.Lock()
	switch d.Kind {
	case opencode.KindMessage:
		s := h.sess(d.SessionID)
		m := s.msg(d.SessionID, d.MessageID)
		opencode.ApplyInfo(&m.Message, d.Info)
		m.head, s.dirty, s.touched = true, true, now

	case opencode.KindMessageRemoved:
		s := h.sess(d.SessionID)
		if _, ok := s.messages[d.MessageID]; ok {
			delete(s.messages, d.MessageID)
			for i, id := range s.order {
				if id == d.MessageID {
					s.order = append(s.order[:i], s.order[i+1:]...)
					break
				}
			}
			h.mu.Unlock()
			go h.refresh(ctx, d.SessionID) // the simplest way to tell the UI
			return
		}

	case opencode.KindPart:
		s := h.sess(d.SessionID)
		m := s.msg(d.SessionID, d.MessageID)
		if !d.Visible {
			m.dropPart(d.PartID)
		} else if p := m.part(d.PartID); p != nil {
			*p = d.Part
			m.touch(d.PartID)
		} else {
			m.Parts = append(m.Parts, d.Part)
			m.touch(d.PartID)
		}
		s.dirty, s.touched = true, now

	case opencode.KindDelta:
		if d.Field != "text" || d.Delta == "" {
			break
		}
		s := h.sess(d.SessionID)
		m := s.msg(d.SessionID, d.MessageID)
		p := m.part(d.PartID)
		if p == nil { // the part's own event is still on its way; it brings the real type
			m.Parts = append(m.Parts, opencode.Part{ID: d.PartID, Type: "text"})
			p = &m.Parts[len(m.Parts)-1]
		}
		p.Text += d.Delta
		m.touch(d.PartID)
		s.dirty, s.touched = true, now

	case opencode.KindPartRemoved:
		s := h.sess(d.SessionID)
		if m := s.messages[d.MessageID]; m != nil {
			m.dropPart(d.PartID)
			s.dirty = true
		}

	case opencode.KindStatus:
		if _, child := h.parents[d.SessionID]; child {
			break // the conversation that started the subagent stays busy on its own
		}
		s := h.sess(d.SessionID)
		changed := s.busy != d.Busy || s.retry != d.Retry
		s.busy, s.retry, s.touched = d.Busy, d.Retry, now
		h.mu.Unlock()
		if changed {
			h.emit(EvStatus, SessionStatus{Agent: h.name, SessionID: d.SessionID, Busy: d.Busy, Retry: d.Retry})
		}
		if !d.Busy {
			go h.refresh(ctx, d.SessionID) // the turn is over: take the server's final word
		}
		return

	case opencode.KindSession:
		if d.Session.ParentID != "" {
			h.parents[d.Session.ID] = d.Session.ParentID
			break
		}
		h.tops[d.Session.ID] = d.Session
		h.mu.Unlock()
		h.emit(EvSession, SessionUpdate{Agent: h.name, Session: d.Session})
		return

	case opencode.KindSessionRemoved:
		delete(h.sessions, d.SessionID)
		delete(h.parents, d.SessionID)
		if top, ok := h.tops[d.SessionID]; ok {
			delete(h.tops, d.SessionID)
			h.mu.Unlock()
			h.store.DropCache(h.name, d.SessionID)
			h.emit(EvSession, SessionUpdate{Agent: h.name, Session: top, Removed: true})
			return
		}

	case opencode.KindPermission:
		h.mu.Unlock()
		h.addPermission(ctx, d.Permission)
		return

	case opencode.KindPermissionResolved:
		p, ok := h.permissions[d.PermissionID]
		delete(h.permissions, d.PermissionID)
		h.mu.Unlock()
		if ok {
			h.emit(EvPermissionResolved, PermissionResolved{Agent: h.name, SessionID: p.root, ID: p.ID})
		}
		return

	case opencode.KindQuestion:
		h.mu.Unlock()
		h.addQuestion(ctx, d.Question)
		return

	case opencode.KindQuestionResolved:
		h.mu.Unlock()
		h.dropQuestion(d.QuestionID)
		return

	case opencode.KindError:
		sessionID := h.root(d.SessionID)
		h.mu.Unlock()
		h.emit(EvError, ChatError{Agent: h.name, SessionID: sessionID, Message: d.Text})
		return
	}
	h.mu.Unlock()
}

// addPermission records a waiting request and shows it in the right conversation.
func (h *Hub) addPermission(ctx context.Context, p opencode.Permission) {
	if p.ID == "" || p.SessionID == "" {
		return
	}
	h.mu.Lock()
	_, known := h.permissions[p.ID]
	h.mu.Unlock()
	if known {
		return
	}
	h.place(ctx, p.SessionID)

	h.mu.Lock()
	if _, known := h.permissions[p.ID]; known {
		h.mu.Unlock()
		return
	}
	root := h.root(p.SessionID)
	h.permissions[p.ID] = pending{Permission: p, root: root}
	if s := h.sess(root); s != nil {
		s.touched = time.Now()
	}
	h.mu.Unlock()
	h.emit(EvPermission, PermissionRequest{Agent: h.name, SessionID: root, Permission: p})
}

// place finds out which conversation a session belongs to, when this
// connection has not seen the session yet: a subagent's is shown in the
// conversation that started it.
func (h *Hub) place(ctx context.Context, sessionID string) {
	h.mu.Lock()
	_, top := h.tops[sessionID]
	_, child := h.parents[sessionID]
	h.mu.Unlock()
	if top || child {
		return
	}
	look, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	for id, hops := sessionID, 0; hops < 8; hops++ {
		info, err := h.oc.Session(look, id)
		if err != nil || info.ParentID == "" {
			break
		}
		h.mu.Lock()
		h.parents[id] = info.ParentID
		h.mu.Unlock()
		id = info.ParentID
	}
}

// addQuestion records a question the agent asks and shows it in the right
// conversation.
func (h *Hub) addQuestion(ctx context.Context, q opencode.QuestionRequest) {
	if q.ID == "" || q.SessionID == "" || len(q.Questions) == 0 {
		return
	}
	h.mu.Lock()
	_, known := h.questions[q.ID]
	h.mu.Unlock()
	if known {
		return
	}
	h.place(ctx, q.SessionID)

	h.mu.Lock()
	if _, known := h.questions[q.ID]; known {
		h.mu.Unlock()
		return
	}
	root := h.root(q.SessionID)
	h.questions[q.ID] = asked{QuestionRequest: q, root: root}
	h.sess(root).touched = time.Now()
	h.mu.Unlock()
	h.emit(EvQuestion, QuestionAsked{Agent: h.name, SessionID: root, Question: q})
}

// dropQuestion forgets a question that no longer waits and tells the UI.
func (h *Hub) dropQuestion(id string) {
	h.mu.Lock()
	q, ok := h.questions[id]
	delete(h.questions, id)
	if s := h.sessions[q.root]; ok && s != nil {
		s.touched = time.Now()
	}
	h.mu.Unlock()
	if ok {
		h.emit(EvQuestionResolved, QuestionResolved{Agent: h.name, SessionID: q.root, ID: id})
	}
}

// refresh replaces a conversation in memory with the server's copy and sends
// it to the UI whole.
func (h *Hub) refresh(ctx context.Context, sessionID string) error {
	h.mu.Lock()
	s := h.sess(sessionID)
	if s.fetching {
		h.mu.Unlock()
		return nil
	}
	s.fetching = true
	h.mu.Unlock()

	fetch, cancel := context.WithTimeout(ctx, 60*time.Second)
	list, err := h.oc.Messages(fetch, sessionID)
	cancel()

	h.mu.Lock()
	s = h.sess(sessionID)
	s.fetching = false
	if err != nil {
		h.mu.Unlock()
		return err
	}
	// Messages that arrived as events while the request was on its way are
	// newer than the copy; keep them.
	last := ""
	if len(list) > 0 {
		last = list[len(list)-1].ID
	}
	var newer []*message
	for _, id := range s.order {
		if id > last {
			newer = append(newer, s.messages[id])
		}
	}
	s.order, s.messages = nil, map[string]*message{}
	for i := range list {
		s.order = append(s.order, list[i].ID)
		s.messages[list[i].ID] = &message{Message: list[i]}
	}
	for _, m := range newer {
		m.head, m.parts = false, nil
		s.order = append(s.order, m.ID)
		s.messages[m.ID] = m
	}
	s.dirty, s.loaded = false, true
	t := h.transcript(sessionID, s)
	_, top := h.tops[sessionID]
	h.mu.Unlock()

	if top {
		h.store.SaveCache(h.name, sessionID, t.Messages)
	}
	h.emit(EvSnapshot, t)
	return nil
}

// transcript builds the UI's view of a session. The caller holds the lock.
func (h *Hub) transcript(sessionID string, s *session) Transcript {
	t := Transcript{Agent: h.name, SessionID: sessionID, Messages: s.snapshot(), Busy: s.busy,
		Permissions: []opencode.Permission{}, Questions: []opencode.QuestionRequest{}, Live: true}
	for _, p := range h.permissions {
		if p.root == sessionID {
			t.Permissions = append(t.Permissions, p.Permission)
		}
	}
	sort.Slice(t.Permissions, func(i, j int) bool { return t.Permissions[i].ID < t.Permissions[j].ID })
	for _, q := range h.questions {
		if q.root == sessionID {
			t.Questions = append(t.Questions, q.QuestionRequest)
		}
	}
	sort.Slice(t.Questions, func(i, j int) bool { return t.Questions[i].ID < t.Questions[j].ID })
	return t
}

// --- background loops ---

func (h *Hub) eventLoop(ctx context.Context) {
	wait, failures := time.Second, 0
	for ctx.Err() == nil {
		started := time.Now()
		err := h.oc.Events(ctx, func(ev opencode.Event) {
			h.mu.Lock()
			h.streaming = true
			h.mu.Unlock()
			h.handle(ctx, ev)
		})
		if ctx.Err() != nil {
			return
		}
		if time.Since(started) > 30*time.Second {
			wait, failures = time.Second, 0
		}
		if h.oc.Healthy(ctx) {
			failures = 0
		} else if failures++; failures >= 3 {
			reason := "the OpenCode server in the sandbox stopped answering"
			if err != nil {
				reason += ": " + err.Error()
			}
			h.lost(ctx, reason)
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		if wait < 8*time.Second {
			wait *= 2
		}
		h.resync(ctx)
	}
}

// resync catches up after the event stream was interrupted.
func (h *Hub) resync(ctx context.Context) {
	fetch, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if list, err := h.oc.Sessions(fetch); err == nil {
		h.rememberSessions(list)
	}
	h.mu.Lock()
	var ids []string
	for id, s := range h.sessions {
		if _, top := h.tops[id]; top && (s.busy || len(s.order) > 0) {
			ids = append(ids, id)
		}
	}
	h.mu.Unlock()
	for _, id := range ids {
		_ = h.refresh(ctx, id)
	}
}

func (h *Hub) flushLoop(ctx context.Context) {
	tick := time.NewTicker(h.FlushEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			h.flush()
		}
	}
}

// flush sends what changed since the last flush. Streaming text arrives as
// hundreds of small events a second; the UI gets them a few times a second.
func (h *Hub) flush() {
	var updates []MessageUpdate
	h.mu.Lock()
	for sessionID, s := range h.sessions {
		if !s.dirty {
			continue
		}
		s.dirty = false
		for _, id := range s.order {
			m := s.messages[id]
			if !m.head && len(m.parts) == 0 {
				continue
			}
			out := m.Message
			out.Parts = make([]opencode.Part, 0, len(m.parts))
			order := make([]string, 0, len(m.Parts))
			for _, p := range m.Parts {
				order = append(order, p.ID)
				if m.parts[p.ID] {
					out.Parts = append(out.Parts, p)
				}
			}
			m.head, m.parts = false, nil
			updates = append(updates, MessageUpdate{Agent: h.name, SessionID: sessionID, Message: out, Order: order})
		}
	}
	h.mu.Unlock()
	for _, u := range updates {
		h.emit(EvMessage, u)
	}
}

// reconcileLoop is the safety net under the event stream: when a busy session
// has been silent for a while, it asks the server directly. If lor does not
// pass the stream through as it is produced, this is what keeps the UI moving.
func (h *Hub) reconcileLoop(ctx context.Context) {
	every := h.ReconcileEvery
	if every > time.Second {
		every = time.Second
	}
	tick := time.NewTicker(every)
	defer tick.Stop()
	last := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		h.mu.Lock()
		// Not one event so far means the stream is not getting through, and
		// asking is the only way to follow a turn: ask every second.
		quietAfter, pace := h.QuietAfter, h.ReconcileEvery
		if !h.streaming {
			quietAfter, pace = every, every
		}
		quiet := map[string]int{}
		if time.Since(last) >= pace {
			for id, s := range h.sessions {
				if s.busy && time.Since(s.touched) > quietAfter {
					quiet[id] = s.turn
				}
			}
		}
		// The questions known now: one of them that the server no longer lists
		// was answered or dismissed without this app hearing of it.
		open := make([]string, 0, len(h.questions))
		for id := range h.questions {
			open = append(open, id)
		}
		h.mu.Unlock()
		if len(quiet) == 0 {
			continue
		}
		last = time.Now()
		check, cancel := context.WithTimeout(ctx, 20*time.Second)
		busy, err := h.oc.Busy(check)
		waiting := h.oc.PendingPermissions(check)
		questions, sure := h.oc.PendingQuestions(check)
		cancel()
		if err != nil {
			continue
		}
		for _, p := range waiting {
			h.addPermission(ctx, p)
		}
		if sure {
			still := map[string]bool{}
			for _, q := range questions {
				still[q.ID] = true
				h.addQuestion(ctx, q)
			}
			for _, id := range open {
				if !still[id] {
					h.dropQuestion(id)
				}
			}
		}
		for id, turn := range quiet {
			if err := h.refresh(ctx, id); err == nil && !busy[id] {
				h.settle(id, turn)
			}
		}
	}
}

// settle marks a session idle on the word of a status check, unless the user
// has sent another message since the check was started.
func (h *Hub) settle(sessionID string, turn int) {
	h.mu.Lock()
	s := h.sess(sessionID)
	changed := s.turn == turn && s.busy
	if changed {
		s.busy, s.retry, s.touched = false, "", time.Now()
	}
	h.mu.Unlock()
	if changed {
		h.emit(EvStatus, SessionStatus{Agent: h.name, SessionID: sessionID})
	}
}

// begin marks a session busy for a message the user just sent.
func (h *Hub) begin(sessionID string) int {
	h.mu.Lock()
	s := h.sess(sessionID)
	changed := !s.busy
	s.turn++
	turn := s.turn
	s.busy, s.retry, s.touched = true, "", time.Now()
	h.mu.Unlock()
	if changed {
		h.emit(EvStatus, SessionStatus{Agent: h.name, SessionID: sessionID, Busy: true})
	}
	return turn
}

// --- what the UI asks for ---

func (h *Hub) request() (context.Context, context.CancelFunc, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.state != StateReady {
		return nil, nil, ErrNotConnected
	}
	ctx, cancel := context.WithTimeout(h.ctx, 45*time.Second)
	return ctx, cancel, nil
}

// Sessions lists the conversations: from the sandbox when connected, otherwise
// from the copy on this machine.
func (h *Hub) Sessions() ([]opencode.Session, bool) {
	ctx, cancel, err := h.request()
	if err == nil {
		defer cancel()
		if list, err := h.oc.Sessions(ctx); err == nil {
			h.rememberSessions(list)
			return list, true
		}
	}
	list := []opencode.Session{}
	h.store.LoadCache(h.name, "sessions", &list)
	return list, false
}

// CreateSession starts a new conversation.
func (h *Hub) CreateSession() (opencode.Session, error) {
	ctx, cancel, err := h.request()
	if err != nil {
		return opencode.Session{}, err
	}
	defer cancel()
	s, err := h.oc.CreateSession(ctx)
	if err != nil {
		return s, err
	}
	h.mu.Lock()
	h.tops[s.ID] = s
	h.sess(s.ID).loaded = true // it starts empty, and everything after arrives here
	h.mu.Unlock()
	return s, nil
}

// RenameSession changes a conversation's title.
func (h *Hub) RenameSession(id, title string) error {
	ctx, cancel, err := h.request()
	if err != nil {
		return err
	}
	defer cancel()
	return h.oc.RenameSession(ctx, id, title)
}

// DeleteSession removes a conversation from the sandbox and from this machine.
func (h *Hub) DeleteSession(id string) error {
	ctx, cancel, err := h.request()
	if err != nil {
		return err
	}
	defer cancel()
	if err := h.oc.DeleteSession(ctx, id); err != nil && !opencode.IsStatus(err, 404) {
		return err
	}
	h.mu.Lock()
	delete(h.sessions, id)
	delete(h.tops, id)
	h.mu.Unlock()
	h.store.DropCache(h.name, id)
	return nil
}

// Transcript returns a whole conversation.
func (h *Hub) Transcript(sessionID string) (Transcript, error) {
	h.mu.Lock()
	ready, ctx := h.state == StateReady, h.ctx
	h.mu.Unlock()
	if ready {
		if err := h.refresh(ctx, sessionID); err == nil {
			h.mu.Lock()
			t := h.transcript(sessionID, h.sess(sessionID))
			h.mu.Unlock()
			return t, nil
		}
	}
	t := Transcript{Agent: h.name, SessionID: sessionID, Messages: []opencode.Message{},
		Permissions: []opencode.Permission{}, Questions: []opencode.QuestionRequest{}}
	h.store.LoadCache(h.name, sessionID, &t.Messages)
	return t, nil
}

// Send posts the user's message. A message that starts with the name of a
// slash command runs that command, which is how an EFP skill is called.
func (h *Hub) Send(sessionID, text, model string) error {
	ctx, cancel, err := h.request()
	if err != nil {
		return err
	}
	defer cancel()

	if name, args, ok := h.asCommand(ctx, text); ok {
		h.inBackground(sessionID, func(run context.Context) error {
			return h.oc.Command(run, sessionID, name, args, model)
		})
		return nil
	}
	turn := h.begin(sessionID)
	if err := h.oc.Prompt(ctx, sessionID, text, model); err != nil {
		h.settle(sessionID, turn)
		return err
	}
	return nil
}

func (h *Hub) asCommand(ctx context.Context, text string) (name, args string, ok bool) {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "/") {
		return "", "", false
	}
	name, args, _ = strings.Cut(text[1:], " ")
	if i := strings.IndexAny(name, "\r\n\t"); i >= 0 {
		name, args = name[:i], name[i:]+" "+args
	}
	if name == "" {
		return "", "", false
	}
	for _, c := range h.commandList(ctx) {
		if c.Name == name {
			return name, strings.TrimSpace(args), true
		}
	}
	return "", "", false
}

func (h *Hub) commandList(ctx context.Context) []opencode.Command {
	h.mu.Lock()
	list, have := h.commands, h.haveCmds
	h.mu.Unlock()
	if have {
		return list
	}
	list, err := h.oc.Commands(ctx)
	if err != nil {
		return nil
	}
	h.mu.Lock()
	h.commands, h.haveCmds = list, true
	h.mu.Unlock()
	return list
}

// inBackground marks a session busy and runs a call that lasts a whole turn (a
// slash command, a compaction) without holding up the caller.
func (h *Hub) inBackground(sessionID string, call func(context.Context) error) {
	turn := h.begin(sessionID)
	h.mu.Lock()
	conn := h.ctx
	h.mu.Unlock()
	go h.runTurn(conn, sessionID, turn, call)
}

// runTurn waits for such a call; the reply itself arrives through the event
// stream like any other.
func (h *Hub) runTurn(ctx context.Context, sessionID string, turn int, call func(context.Context) error) {
	run, cancel := context.WithTimeout(ctx, 30*time.Minute)
	err := call(run)
	cancel()
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		h.emit(EvError, ChatError{Agent: h.name, SessionID: sessionID, Message: err.Error()})
	}
	check, cancel := context.WithTimeout(ctx, 20*time.Second)
	busy, busyErr := h.oc.Busy(check)
	cancel()
	_ = h.refresh(ctx, sessionID)
	if busyErr == nil && !busy[sessionID] {
		h.settle(sessionID, turn)
	}
}

// Compact has the model write a summary that stands in for the conversation
// so far, which frees room in a long one.
func (h *Hub) Compact(sessionID, model string) error {
	ctx, cancel, err := h.request()
	if err != nil {
		return err
	}
	defer cancel()
	if model == "" {
		if models, err := h.oc.Models(ctx); err == nil {
			model = models.Default
		}
	}
	if model == "" {
		return errors.New("no model to write the summary with")
	}
	h.inBackground(sessionID, func(run context.Context) error {
		return h.oc.Summarize(run, sessionID, model)
	})
	return nil
}

// Errors of Undo and Redo the UI words itself.
var (
	ErrNothingToUndo = errors.New("nothing to undo")
	ErrNothingToRedo = errors.New("nothing to redo")
)

// Undo takes back the user's last message and all that followed it, changes
// to files included, and returns the message's text so that it can be edited
// and sent again. Nothing is deleted until the next message is sent: until
// then Redo brings it back.
func (h *Hub) Undo(sessionID string) (string, error) {
	ctx, cancel, err := h.request()
	if err != nil {
		return "", err
	}
	defer cancel()
	info, list, err := h.rollback(ctx, sessionID)
	if err != nil {
		return "", err
	}
	// The newest message of the user that is still shown.
	var last *opencode.Message
	for i := range list {
		if list[i].ID == info.Revert {
			break
		}
		if list[i].Role == "user" {
			last = &list[i]
		}
	}
	if last == nil {
		return "", ErrNothingToUndo
	}
	h.mu.Lock()
	busy := h.sess(sessionID).busy
	h.mu.Unlock()
	if busy {
		_ = h.oc.Abort(ctx, sessionID)
	}
	if err := h.oc.Revert(ctx, sessionID, last.ID); err != nil {
		return "", err
	}
	h.sessionChanged(ctx, sessionID)
	var text []string
	for _, p := range last.Parts {
		if p.Type == "text" && p.Text != "" {
			text = append(text, p.Text)
		}
	}
	return strings.Join(text, "\n"), nil
}

// Redo brings back one undone message of the user with its reply, or all of
// them when it was the last.
func (h *Hub) Redo(sessionID string) error {
	ctx, cancel, err := h.request()
	if err != nil {
		return err
	}
	defer cancel()
	info, list, err := h.rollback(ctx, sessionID)
	if err != nil {
		return err
	}
	if info.Revert == "" {
		return ErrNothingToRedo
	}
	next, after := "", false
	for _, m := range list {
		if m.ID == info.Revert {
			after = true
		} else if after && m.Role == "user" {
			next = m.ID
			break
		}
	}
	if next == "" {
		err = h.oc.Unrevert(ctx, sessionID)
	} else {
		err = h.oc.Revert(ctx, sessionID, next)
	}
	if err != nil {
		return err
	}
	h.sessionChanged(ctx, sessionID)
	return nil
}

// rollback reads where a conversation is rolled back to, and its messages,
// the hidden ones included.
func (h *Hub) rollback(ctx context.Context, sessionID string) (opencode.Session, []opencode.Message, error) {
	info, err := h.oc.Session(ctx, sessionID)
	if err != nil {
		return info, nil, err
	}
	list, err := h.oc.Messages(ctx, sessionID)
	return info, list, err
}

// sessionChanged tells the UI about a conversation this app has just changed,
// without waiting for the event stream to say so.
func (h *Hub) sessionChanged(ctx context.Context, sessionID string) {
	if info, err := h.oc.Session(ctx, sessionID); err == nil && info.ID != "" && info.ParentID == "" {
		h.mu.Lock()
		h.tops[info.ID] = info
		h.mu.Unlock()
		h.emit(EvSession, SessionUpdate{Agent: h.name, Session: info})
	}
	_ = h.refresh(ctx, sessionID)
}

// Fork copies a conversation into a new one that can go its own way.
func (h *Hub) Fork(sessionID string) (opencode.Session, error) {
	ctx, cancel, err := h.request()
	if err != nil {
		return opencode.Session{}, err
	}
	defer cancel()
	s, err := h.oc.Fork(ctx, sessionID)
	if err != nil {
		return s, err
	}
	h.mu.Lock()
	h.tops[s.ID] = s
	h.mu.Unlock()
	return s, nil
}

// Abort stops the running turn.
func (h *Hub) Abort(sessionID string) error {
	ctx, cancel, err := h.request()
	if err != nil {
		return err
	}
	defer cancel()
	return h.oc.Abort(ctx, sessionID)
}

// ReplyPermission answers a waiting request: once, always or reject.
func (h *Hub) ReplyPermission(permissionID, response string) error {
	switch response {
	case "once", "always", "reject":
	default:
		return fmt.Errorf("unknown answer %q", response)
	}
	ctx, cancel, err := h.request()
	if err != nil {
		return err
	}
	defer cancel()
	h.mu.Lock()
	p, ok := h.permissions[permissionID]
	h.mu.Unlock()
	if !ok {
		return errors.New("this request is no longer waiting")
	}
	if err := h.oc.ReplyPermission(ctx, p.SessionID, p.ID, response); err != nil {
		return err
	}
	h.mu.Lock()
	delete(h.permissions, permissionID)
	if s := h.sessions[p.root]; s != nil {
		s.touched = time.Now()
	}
	h.mu.Unlock()
	h.emit(EvPermissionResolved, PermissionResolved{Agent: h.name, SessionID: p.root, ID: p.ID})
	return nil
}

// ErrNotWaiting is returned for an answer to a question or a request that is
// no longer open: it was answered elsewhere, or the turn that asked has ended.
var ErrNotWaiting = errors.New("this is no longer waiting for an answer")

func (h *Hub) question(id string) (asked, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	q, ok := h.questions[id]
	return q, ok
}

// ReplyQuestion answers what the agent asked: for each question of the
// request, in order, the options picked and whatever the user typed.
func (h *Hub) ReplyQuestion(questionID string, answers [][]string) error {
	ctx, cancel, err := h.request()
	if err != nil {
		return err
	}
	defer cancel()
	q, ok := h.question(questionID)
	if !ok {
		return ErrNotWaiting
	}
	clean := make([][]string, len(q.Questions))
	for i := range clean {
		clean[i] = []string{}
		if i >= len(answers) {
			continue
		}
		for _, answer := range answers[i] {
			if answer = strings.TrimSpace(answer); answer != "" {
				clean[i] = append(clean[i], answer)
			}
		}
	}
	if err := h.oc.ReplyQuestion(ctx, q.ID, clean); err != nil {
		if opencode.IsStatus(err, 404) {
			h.dropQuestion(questionID)
			return ErrNotWaiting
		}
		return err
	}
	h.dropQuestion(questionID)
	return nil
}

// RejectQuestion dismisses what the agent asked, which ends its turn.
func (h *Hub) RejectQuestion(questionID string) error {
	ctx, cancel, err := h.request()
	if err != nil {
		return err
	}
	defer cancel()
	q, ok := h.question(questionID)
	if !ok {
		return ErrNotWaiting
	}
	if err := h.oc.RejectQuestion(ctx, q.ID); err != nil && !opencode.IsStatus(err, 404) {
		return err
	}
	h.dropQuestion(questionID)
	return nil
}

// Models returns the model menu.
func (h *Hub) Models() (opencode.Models, error) {
	ctx, cancel, err := h.request()
	if err != nil {
		return opencode.Models{Items: []opencode.Model{}}, err
	}
	defer cancel()
	return h.oc.Models(ctx)
}

// Commands returns the slash commands.
func (h *Hub) Commands() ([]opencode.Command, error) {
	ctx, cancel, err := h.request()
	if err != nil {
		return []opencode.Command{}, err
	}
	defer cancel()
	list, err := h.oc.Commands(ctx)
	if err == nil {
		h.mu.Lock()
		h.commands, h.haveCmds = list, true
		h.mu.Unlock()
	}
	return list, err
}

// Mcp returns the MCP servers and their state.
func (h *Hub) Mcp() ([]opencode.McpServer, error) {
	ctx, cancel, err := h.request()
	if err != nil {
		return []opencode.McpServer{}, err
	}
	defer cancel()
	return h.oc.Mcp(ctx)
}

// SetMcp switches one MCP server on or off and remembers the choice, so that
// it still holds after the server in the sandbox has been started again.
func (h *Hub) SetMcp(name string, on bool) ([]opencode.McpServer, error) {
	ctx, cancel, err := h.request()
	if err != nil {
		return []opencode.McpServer{}, err
	}
	defer cancel()
	if err := h.oc.SetMcp(ctx, name, on); err != nil {
		return []opencode.McpServer{}, err
	}
	if a, ok := h.store.Agent(h.name); ok {
		a.McpOff = slices.DeleteFunc(a.McpOff, func(n string) bool { return n == name })
		if !on {
			a.McpOff = append(a.McpOff, name)
		}
		_ = h.store.PutAgent(a)
	}
	return h.oc.Mcp(ctx)
}

// tail keeps the end of what a process printed.
type tail struct {
	mu  sync.Mutex
	max int
	buf []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > t.max {
		t.buf = t.buf[len(t.buf)-t.max:]
	}
	return len(p), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.TrimSpace(string(t.buf))
}
