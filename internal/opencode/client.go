// Package opencode talks to an `opencode serve` running inside a Lorica sandbox.
//
// The host cannot open a connection to anything in the sandbox, so every HTTP
// request is one `lor exec <sandbox> -- curl ...`, and the event stream is one
// long-lived `curl -N`. A request body is written to the shared project folder
// and read by curl from there, so user text never appears on a command line
// and the client does not depend on lor forwarding standard input.
package opencode

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Runner prepares a program to run inside the sandbox.
type Runner func(ctx context.Context, argv ...string) *exec.Cmd

// Client reaches one sandbox's OpenCode server.
type Client struct {
	Run      Runner
	BaseURL  string // the server's address as seen inside the sandbox
	HostDir  string // a folder on this machine ...
	GuestDir string // ... and the same folder as the sandbox sees it
}

// HTTPError is a response with a status of 400 or above.
type HTTPError struct {
	Status int
	Body   string
}

func (e *HTTPError) Error() string {
	body := e.Body
	if len(body) > 400 {
		body = body[:400] + " ..."
	}
	return fmt.Sprintf("OpenCode answered %d: %s", e.Status, strings.TrimSpace(body))
}

// ErrUnreachable means curl could not connect: no server is listening.
var ErrUnreachable = errors.New("the OpenCode server in the sandbox is not reachable")

// IsStatus reports whether err is an HTTP error with one of the given statuses.
func IsStatus(err error, statuses ...int) bool {
	var he *HTTPError
	if errors.As(err, &he) {
		for _, s := range statuses {
			if he.Status == s {
				return true
			}
		}
	}
	return false
}

func randomName() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Do sends one request. body is JSON-encoded when not nil; out receives the
// decoded JSON response when not nil. The request is bounded by ctx's deadline,
// 30 seconds when ctx has none.
func (c *Client) Do(ctx context.Context, method, path string, body, out any) error {
	seconds := 30
	if deadline, ok := ctx.Deadline(); ok {
		if left := int(time.Until(deadline).Seconds()); left > 0 {
			seconds = left
		} else {
			return context.DeadlineExceeded
		}
	}
	argv := []string{"curl", "-sS", "--noproxy", "127.0.0.1", "--max-time", strconv.Itoa(seconds),
		"-X", method, "-H", "Accept: application/json"}
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		name := "req-" + randomName() + ".json"
		hostPath := filepath.Join(c.HostDir, name)
		if err := os.WriteFile(hostPath, data, 0o600); err != nil {
			return fmt.Errorf("write request body: %w", err)
		}
		defer os.Remove(hostPath)
		argv = append(argv, "-H", "Content-Type: application/json", "--data-binary", "@"+c.GuestDir+"/"+name)
	} else if method != "GET" && method != "DELETE" {
		argv = append(argv, "-H", "Content-Length: 0") // a POST with no body, said explicitly
	}
	// curl prints the body, then a newline and the status code.
	argv = append(argv, "-w", `\n%{http_code}`, c.BaseURL+path)

	cmd := c.Run(ctx, argv...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		msg := strings.TrimSpace(stderr.String())
		// curl exits 7 when nothing listens on the port.
		var exit *exec.ExitError
		if (errors.As(err, &exit) && exit.ExitCode() == 7) || strings.Contains(msg, "(7)") {
			return ErrUnreachable
		}
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("%s %s: %s", method, path, msg)
	}

	raw := stdout.Bytes()
	cut := bytes.LastIndexByte(raw, '\n')
	if cut < 0 {
		return fmt.Errorf("%s %s: unexpected output from curl", method, path)
	}
	status, err := strconv.Atoi(strings.TrimSpace(string(raw[cut+1:])))
	if err != nil {
		return fmt.Errorf("%s %s: no status code in curl output", method, path)
	}
	payload := bytes.TrimSpace(raw[:cut])
	if status >= 400 {
		return &HTTPError{Status: status, Body: string(payload)}
	}
	if out != nil && len(payload) > 0 {
		if err := json.Unmarshal(payload, out); err != nil {
			return fmt.Errorf("%s %s: response is not JSON: %w", method, path, err)
		}
	}
	return nil
}

func (c *Client) get(ctx context.Context, path string) (any, error) {
	var out any
	err := c.Do(ctx, "GET", path, nil, &out)
	return out, err
}

// Healthy reports whether the server answers its health check.
func (c *Client) Healthy(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := c.get(ctx, "/global/health")
	if err != nil {
		return false
	}
	healthy, _ := asObj(out)["healthy"].(bool)
	return healthy
}

// Sessions lists the top-level sessions, newest first.
func (c *Client) Sessions(ctx context.Context) ([]Session, error) {
	out, err := c.get(ctx, "/session")
	if err != nil {
		return nil, err
	}
	return ParseSessions(out), nil
}

// Session returns one session, top-level or not.
func (c *Client) Session(ctx context.Context, id string) (Session, error) {
	var out obj
	if err := c.Do(ctx, "GET", "/session/"+id, nil, &out); err != nil {
		return Session{}, err
	}
	return ParseSession(out), nil
}

// CreateSession starts an empty session.
func (c *Client) CreateSession(ctx context.Context) (Session, error) {
	var out obj
	if err := c.Do(ctx, "POST", "/session", obj{}, &out); err != nil {
		return Session{}, err
	}
	return ParseSession(out), nil
}

// Rule is one line of a session's own permission rules: what OpenCode does
// when the agent wants to use Permission (a tool's name, as "bash") for
// something Pattern matches ("*" for any run of characters): Action is "ask",
// "allow" or "deny". A session's rules are read after its agent's, and the
// last rule that matches decides. For the shell, OpenCode matches each command
// of a line by itself, so "ls && rm x" is held by a rule for "rm *".
type Rule struct {
	Permission string `json:"permission"`
	Pattern    string `json:"pattern"`
	Action     string `json:"action"`
}

// CreateSessionWith starts an empty session with rules of its own. kept says
// the server answered with rules for the session: a server that does not know
// a session's own rules starts the session without them.
func (c *Client) CreateSessionWith(ctx context.Context, rules []Rule) (s Session, kept bool, err error) {
	var out obj
	if err := c.Do(ctx, "POST", "/session", obj{"permission": rules}, &out); err != nil {
		return Session{}, false, err
	}
	list, _ := out["permission"].([]any)
	return ParseSession(out), len(list) > 0, nil
}

// SetSessionRules gives a session that exists more rules of its own. OpenCode
// (1.19.6) adds them after those the session has and takes none away, and
// the last rule that fits a call decides: a rule is taken back by adding its
// opposite. kept says whether the server has rules for the session now: one
// that knows none takes the request and keeps nothing.
func (c *Client) SetSessionRules(ctx context.Context, id string, rules []Rule) (kept bool, err error) {
	var out obj
	if err := c.Do(ctx, "PATCH", "/session/"+id, obj{"permission": rules}, &out); err != nil {
		return false, err
	}
	list, _ := out["permission"].([]any)
	return len(list) > 0, nil
}

// SetSparkMeta keeps Spark's notes of a session in its metadata. OpenCode
// (1.19.6) takes the metadata whole, so what else is in it goes along.
func (c *Client) SetSparkMeta(ctx context.Context, id string, meta SparkMeta) error {
	var s obj
	if err := c.Do(ctx, "GET", "/session/"+id, nil, &s); err != nil {
		return err
	}
	all := asObj(s["metadata"])
	if all == nil {
		all = obj{}
	}
	all["spark"] = meta
	return c.Do(ctx, "PATCH", "/session/"+id, obj{"metadata": all}, nil)
}

// CreateChild starts a session under another one, as a subagent's: OpenCode
// lists only top-level sessions, so it is not shown among the conversations.
func (c *Client) CreateChild(ctx context.Context, parentID, title string) (Session, error) {
	var out obj
	if err := c.Do(ctx, "POST", "/session", obj{"parentID": parentID, "title": title}, &out); err != nil {
		return Session{}, err
	}
	return ParseSession(out), nil
}

// SmallModel is the model the server's configuration names for small jobs
// (small_model), as provider/model; "" when it names none.
func (c *Client) SmallModel(ctx context.Context) string {
	cfg, err := c.get(ctx, "/config")
	if err != nil {
		return ""
	}
	return str(asObj(cfg), "small_model")
}

// AgentRules are the permission rules of each agent the server has, by name:
// its configuration's with OpenCode's own, in the order OpenCode reads them.
func (c *Client) AgentRules(ctx context.Context) (map[string][]Rule, error) {
	out, err := c.get(ctx, "/agent")
	if err != nil {
		return nil, err
	}
	items, _ := out.([]any)
	rules := map[string][]Rule{}
	for _, item := range items {
		a := asObj(item)
		name := str(a, "name")
		list, _ := a["permission"].([]any)
		if name == "" || list == nil {
			continue
		}
		var rs []Rule
		for _, r := range list {
			o := asObj(r)
			rs = append(rs, Rule{Permission: str(o, "permission"), Pattern: str(o, "pattern"), Action: str(o, "action")})
		}
		rules[name] = rs
	}
	return rules, nil
}

// Ask sends one message to a session and waits for the reply, which it
// returns as text: for a short exchange with a model, not for a turn of work.
func (c *Client) Ask(ctx context.Context, sessionID, agent, model, text string) (string, error) {
	body := obj{"parts": []obj{{"type": "text", "text": text}}}
	if agent != "" {
		body["agent"] = agent
	}
	if ref := modelRef(model); ref != nil {
		body["model"] = ref
	}
	var out obj
	if err := c.Do(ctx, "POST", "/session/"+sessionID+"/message", body, &out); err != nil {
		return "", err
	}
	var b strings.Builder
	parts, _ := out["parts"].([]any)
	for _, p := range parts {
		if o := asObj(p); str(o, "type") == "text" {
			b.WriteString(str(o, "text"))
		}
	}
	if msg := ParseMessage(out); msg.Error != "" && b.Len() == 0 {
		return "", errors.New(msg.Error)
	}
	return b.String(), nil
}

// RenameSession sets a session's title.
func (c *Client) RenameSession(ctx context.Context, id, title string) error {
	return c.Do(ctx, "PATCH", "/session/"+id, obj{"title": title}, nil)
}

// DeleteSession removes a session.
func (c *Client) DeleteSession(ctx context.Context, id string) error {
	return c.Do(ctx, "DELETE", "/session/"+id, nil, nil)
}

// Messages returns a session's whole transcript.
func (c *Client) Messages(ctx context.Context, sessionID string) ([]Message, error) {
	out, err := c.get(ctx, "/session/"+sessionID+"/message")
	if err != nil {
		return nil, err
	}
	return ParseMessages(out), nil
}

func modelRef(model string) obj {
	provider, id, ok := strings.Cut(model, "/")
	if !ok || provider == "" || id == "" {
		return nil
	}
	return obj{"providerID": provider, "modelID": id}
}

// Prompt sends a user message and returns at once; the reply arrives as events.
// variant is how hard the model thinks, one of its Variants; empty for the
// model's default.
func (c *Client) Prompt(ctx context.Context, sessionID, text, model, variant string) error {
	return c.PromptParts(ctx, sessionID, []obj{{"type": "text", "text": text}}, model, variant)
}

// PromptParts is Prompt with the message's parts as OpenCode takes them, such
// as SkillParts.
func (c *Client) PromptParts(ctx context.Context, sessionID string, parts []map[string]any, model, variant string, mode ...string) error {
	body := obj{"parts": parts}
	if len(mode) > 0 && mode[0] != "" {
		body["agent"] = mode[0]
	}
	if ref := modelRef(model); ref != nil {
		body["model"] = ref
	}
	if variant != "" {
		body["variant"] = variant
	}
	return c.Do(ctx, "POST", "/session/"+sessionID+"/prompt_async", body, nil)
}

// Command runs a slash command as OpenCode does: the message is its template
// with arguments put in. The call returns when the whole turn is over, so the
// caller runs it in the background with a long deadline.
func (c *Client) Command(ctx context.Context, sessionID, name, arguments, model, variant string, mode ...string) error {
	body := obj{"command": name, "arguments": arguments}
	if len(mode) > 0 && mode[0] != "" {
		body["agent"] = mode[0]
	}
	if model != "" {
		body["model"] = model
	}
	if variant != "" {
		body["variant"] = variant
	}
	return c.Do(ctx, "POST", "/session/"+sessionID+"/command", body, nil)
}

// Summarize compacts a session: the model writes a summary that stands in for
// the conversation so far. The call returns when the summary is written.
func (c *Client) Summarize(ctx context.Context, sessionID, model string) error {
	ref := modelRef(model)
	if ref == nil {
		return fmt.Errorf("compacting needs a model, got %q", model)
	}
	return c.Do(ctx, "POST", "/session/"+sessionID+"/summarize", ref, nil)
}

// Revert rolls a session back to just before a message: that message and what
// followed are hidden, and the files they changed are restored. Nothing is
// lost until the next message is sent.
func (c *Client) Revert(ctx context.Context, sessionID, messageID string) error {
	return c.Do(ctx, "POST", "/session/"+sessionID+"/revert", obj{"messageID": messageID}, nil)
}

// Unrevert brings back everything a revert has hidden.
func (c *Client) Unrevert(ctx context.Context, sessionID string) error {
	return c.Do(ctx, "POST", "/session/"+sessionID+"/unrevert", nil, nil)
}

// Fork copies a session into a new one: all of it, or, given a message, the
// messages before that one.
func (c *Client) Fork(ctx context.Context, sessionID, messageID string) (Session, error) {
	body := obj{}
	if messageID != "" {
		body["messageID"] = messageID
	}
	var out obj
	if err := c.Do(ctx, "POST", "/session/"+sessionID+"/fork", body, &out); err != nil {
		return Session{}, err
	}
	return ParseSession(out), nil
}

// Abort stops the running turn of a session.
func (c *Client) Abort(ctx context.Context, sessionID string) error {
	return c.Do(ctx, "POST", "/session/"+sessionID+"/abort", nil, nil)
}

// ReplyPermission answers a permission request: once, always or reject. The
// session-scoped route is the one EFP's adapter uses; newer builds also have a
// request-scoped route, tried when the first one is missing.
func (c *Client) ReplyPermission(ctx context.Context, sessionID, permissionID, response string) error {
	err := c.Do(ctx, "POST", "/session/"+sessionID+"/permissions/"+permissionID, obj{"response": response}, nil)
	if IsStatus(err, 404, 405) {
		return c.Do(ctx, "POST", "/permission/"+permissionID+"/reply", obj{"reply": response}, nil)
	}
	return err
}

// RefusePermission refuses a waiting request and tells the agent why. OpenCode
// (1.19.6) gives the agent the reason and lets the turn go on, where a refusal
// without one ends it.
func (c *Client) RefusePermission(ctx context.Context, permissionID, reason string) error {
	return c.Do(ctx, "POST", "/permission/"+permissionID+"/reply", obj{"reply": "reject", "message": reason}, nil)
}

// PendingPermissions lists requests still waiting for an answer. Older builds
// have no such route; they report none.
func (c *Client) PendingPermissions(ctx context.Context) []Permission {
	out, err := c.get(ctx, "/permission")
	if err != nil {
		return nil
	}
	items, _ := out.([]any)
	var list []Permission
	for _, item := range items {
		if p := ParsePermission(asObj(item)); p.ID != "" && p.SessionID != "" {
			list = append(list, p)
		}
	}
	return list
}

// PendingQuestions lists the questions still waiting for an answer. ok is
// false when the server could not say: it did not answer, or it is a build
// without the question tool, which has no such route.
func (c *Client) PendingQuestions(ctx context.Context) (list []QuestionRequest, ok bool) {
	out, err := c.get(ctx, "/question")
	if err != nil {
		return nil, false
	}
	items, _ := out.([]any)
	for _, item := range items {
		if q := ParseQuestion(asObj(item)); q.ID != "" && q.SessionID != "" && len(q.Questions) > 0 {
			list = append(list, q)
		}
	}
	return list, true
}

// ReplyQuestion answers a question request: for each of its questions, in
// order, the labels picked and whatever the user typed.
func (c *Client) ReplyQuestion(ctx context.Context, requestID string, answers [][]string) error {
	return c.Do(ctx, "POST", "/question/"+url.PathEscape(requestID)+"/reply", obj{"answers": answers}, nil)
}

// RejectQuestion dismisses a question request. The turn that asked ends.
func (c *Client) RejectQuestion(ctx context.Context, requestID string) error {
	return c.Do(ctx, "POST", "/question/"+url.PathEscape(requestID)+"/reject", nil, nil)
}

// Busy returns the sessions that are in the middle of a turn.
func (c *Client) Busy(ctx context.Context) (map[string]bool, error) {
	out, err := c.get(ctx, "/session/status")
	if err != nil {
		return nil, err
	}
	return ParseBusy(out), nil
}

// Models returns the model menu.
func (c *Client) Models(ctx context.Context) (Models, error) {
	out, err := c.get(ctx, "/provider")
	if err != nil {
		return Models{Items: []Model{}}, err
	}
	fallback := ""
	if cfg, err := c.get(ctx, "/config"); err == nil {
		fallback = str(asObj(cfg), "model")
	}
	return ParseModels(out, fallback), nil
}

// Commands lists the slash commands.
func (c *Client) Commands(ctx context.Context) ([]Command, error) {
	out, err := c.get(ctx, "/command")
	if err != nil {
		return []Command{}, err
	}
	return ParseCommands(out), nil
}

// Mcp returns the MCP servers and their connection state.
func (c *Client) Mcp(ctx context.Context) ([]McpServer, error) {
	out, err := c.get(ctx, "/mcp")
	if err != nil {
		return []McpServer{}, err
	}
	return ParseMcp(out), nil
}

// SetMcp connects or disconnects one MCP server. A disconnected server shows
// as "disabled" and its tools are not offered to the model.
func (c *Client) SetMcp(ctx context.Context, name string, on bool) error {
	action := "disconnect"
	if on {
		action = "connect"
	}
	return c.Do(ctx, "POST", "/mcp/"+url.PathEscape(name)+"/"+action, nil, nil)
}

// Events reads the server's event stream and calls handle for each event until
// the stream ends or ctx is cancelled. It returns nil only on cancellation.
func (c *Client) Events(ctx context.Context, handle func(Event)) error {
	cmd := c.Run(ctx, "curl", "-sS", "-N", "--noproxy", "127.0.0.1",
		"-H", "Accept: text/event-stream", c.BaseURL+"/event")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return err
	}

	reader := bufio.NewReaderSize(stdout, 64<<10)
	var data []string
	dispatch := func() {
		if len(data) == 0 {
			return
		}
		var event Event
		if err := json.Unmarshal([]byte(strings.Join(data, "\n")), &event); err == nil && event.Type != "" {
			handle(event)
		}
		data = data[:0]
	}
	for {
		line, readErr := reader.ReadString('\n')
		line = strings.TrimRight(line, "\r\n")
		switch {
		case strings.HasPrefix(line, "data:"):
			data = append(data, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		case line == "":
			dispatch()
		}
		if readErr != nil {
			dispatch()
			if readErr != io.EOF && ctx.Err() == nil {
				_ = cmd.Process.Kill()
			}
			break
		}
	}
	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return nil
	}
	if msg := strings.TrimSpace(stderr.String()); msg != "" {
		return fmt.Errorf("event stream ended: %s", msg)
	}
	if waitErr != nil {
		return fmt.Errorf("event stream ended: %w", waitErr)
	}
	return errors.New("event stream ended")
}
