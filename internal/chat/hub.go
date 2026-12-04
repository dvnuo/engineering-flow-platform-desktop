// Package chat keeps one live connection per agent: it starts the OpenCode
// server inside the sandbox, follows its event stream, holds the conversation
// in memory and tells the UI what changed.
package chat

import (
	"context"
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
	EvMessage            = "chat:message"             // MessageUpdate
	EvSnapshot           = "chat:snapshot"            // Transcript
	EvStatus             = "chat:status"              // SessionStatus
	EvSession            = "chat:session"             // SessionUpdate
	EvError              = "chat:error"               // ChatError
	EvPermission         = "chat:permission"          // PermissionRequest
	EvPermissionResolved = "chat:permission-resolved" // PermissionResolved
)

// Where the app's folder and the server are, as the sandbox sees them.
const (
	FolderName = ".efp-desktop"
	guestDir   = "/workspace/" + FolderName
	serverURL  = "http://127.0.0.1:4096"
)

// serveScript starts the server this app talks to. With an EFP kit mounted, the
// kit's launcher sets up skills and instructions first.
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

# The note that tells the agent which of those tools there are. OpenCode reads
# it again on every turn, so switching a connector takes effect at once.
if [ -z "${OPENCODE_CONFIG_CONTENT:-}" ]; then
  export OPENCODE_CONFIG_CONTENT='{"instructions":["/workspace/.efp-desktop/TOOLS.md"]}'
elif [ -z "${OPENCODE_CONFIG:-}" ]; then
  export OPENCODE_CONFIG=$home/opencode.json
fi

if [ -f /mnt/efp/launch.sh ]; then
  exec bash /mnt/efp/launch.sh serve --hostname 127.0.0.1 --port 4096
fi
exec opencode serve --hostname 127.0.0.1 --port 4096
`

// serverGen names the way serveScript starts the server. A server that an
// earlier version of the app started lacks what this one adds (the tools on
// its PATH, the note in its instructions), so it is replaced when it is idle.
// Raise it whenever serveScript changes what the server is started with.
const serverGen = "2"

// retireScript stops the running server: the one serveScript started, by the
// process id it wrote down; one from before that, by its command line. The
// bracket keeps the pattern from matching this script's own command line.
const retireScript = `pid=$(cat /tmp/efp-desktop-serve.pid 2>/dev/null)
if [ -n "$pid" ] && kill "$pid" 2>/dev/null; then exit 0; fi
pkill -f 'serve --hostname 127.0.0.1 --port 409[6]' 2>/dev/null
exit 0
`

// instructionsConfig is an OpenCode configuration that adds the tools' note.
const instructionsConfig = `{
  "$schema": "https://opencode.ai/config.json",
  "instructions": ["` + hosttools.InstructionsPath + `"]
}
`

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
	Agent       string                `json:"agent"`
	SessionID   string                `json:"sessionId"`
	Messages    []opencode.Message    `json:"messages"`
	Busy        bool                  `json:"busy"`
	Permissions []opencode.Permission `json:"permissions"`
	Live        bool                  `json:"live"` // false when read from the copy on this machine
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
	commands    []opencode.Command
	haveCmds    bool
	streaming   bool // an event has arrived on this connection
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

func (h *Hub) prepareFolder() error {
	dir := filepath.Join(h.workspace, FolderName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	// Keep the folder out of the project's version control.
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("*\n"), 0o644); err != nil {
		return err
	}
	// Request bodies a crashed run left behind.
	if old, _ := filepath.Glob(filepath.Join(dir, "req-*.json")); len(old) > 0 {
		for _, path := range old {
			_ = os.Remove(path)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "opencode.json"), []byte(instructionsConfig), 0o644); err != nil {
		return err
	}
	if err := h.writeTools(); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "serve.sh"), []byte(serveScript), 0o755)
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

// retire stops a server that was started the way an earlier version of the
// app did, so that launch can start it afresh. A server in the middle of a
// turn is left alone: the turn matters more, and the next connect tries again.
func (h *Hub) retire(ctx context.Context) {
	if data, _ := os.ReadFile(h.genFile()); strings.TrimSpace(string(data)) == serverGen {
		return
	}
	c, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if busy, err := h.oc.Busy(c); err != nil || len(busy) > 0 {
		return
	}
	_, _ = h.lor.ExecOutput(c, h.name, "bash", "-c", retireScript)
	for i := 0; i < 40 && h.oc.Healthy(c); i++ {
		select {
		case <-c.Done():
			return
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func (h *Hub) bringUp(ctx context.Context) error {
	if err := h.prepareFolder(); err != nil {
		return fmt.Errorf("prepare %s in the project folder: %w", FolderName, err)
	}

	if err := h.wake(ctx); err != nil {
		return fmt.Errorf("the sandbox does not answer: %w", err)
	}

	if h.oc.Healthy(ctx) {
		h.retire(ctx)
	}
	if !h.oc.Healthy(ctx) {
		h.setState(ctx, StateStarting, "server")
		if err := h.launch(ctx); err != nil {
			return err
		}
		_ = os.WriteFile(h.genFile(), []byte(serverGen+"\n"), 0o644)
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
	if _, known := h.permissions[p.ID]; known {
		h.mu.Unlock()
		return
	}
	_, top := h.tops[p.SessionID]
	_, child := h.parents[p.SessionID]
	h.mu.Unlock()

	if !top && !child { // a session this connection has not seen: ask where it belongs
		look, cancel := context.WithTimeout(ctx, 15*time.Second)
		for id, hops := p.SessionID, 0; hops < 8; hops++ {
			info, err := h.oc.Session(look, id)
			if err != nil || info.ParentID == "" {
				break
			}
			h.mu.Lock()
			h.parents[id] = info.ParentID
			h.mu.Unlock()
			id = info.ParentID
		}
		cancel()
	}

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
		Permissions: []opencode.Permission{}, Live: true}
	for _, p := range h.permissions {
		if p.root == sessionID {
			t.Permissions = append(t.Permissions, p.Permission)
		}
	}
	sort.Slice(t.Permissions, func(i, j int) bool { return t.Permissions[i].ID < t.Permissions[j].ID })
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
		h.mu.Unlock()
		if len(quiet) == 0 {
			continue
		}
		last = time.Now()
		check, cancel := context.WithTimeout(ctx, 20*time.Second)
		busy, err := h.oc.Busy(check)
		waiting := h.oc.PendingPermissions(check)
		cancel()
		if err != nil {
			continue
		}
		for _, p := range waiting {
			h.addPermission(ctx, p)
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
	t := Transcript{Agent: h.name, SessionID: sessionID, Messages: []opencode.Message{}, Permissions: []opencode.Permission{}}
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
