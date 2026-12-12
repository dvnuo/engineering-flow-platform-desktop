package opencode

import (
	"encoding/json"
	"sort"
	"strings"
)

// The shapes below are what the desktop UI needs, not OpenCode's full schema.
// Parsing is forgiving on purpose: the sandbox's OpenCode is a build we do not
// control, so an unknown field or part type is skipped rather than an error.

// Session is one conversation.
type Session struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	ParentID string `json:"parentId,omitempty"`
	Created  int64  `json:"created"`
	Updated  int64  `json:"updated"`
	// Revert is set while the conversation is rolled back: the first message
	// that is undone. That message and everything after it are hidden.
	Revert string `json:"revert,omitempty"`
	// Level is the conversation's permission level (chat.Level), as Spark
	// keeps it in the session's metadata; empty when none was set.
	Level string `json:"level,omitempty"`
	// Always are the rules the member allowed for this conversation alone,
	// kept beside Level; RulesMark names the rules Spark gave it last.
	Always    []Rule `json:"-"`
	RulesMark string `json:"-"`
}

// SparkMeta is what Spark keeps in a session's metadata, under "spark".
type SparkMeta struct {
	Level  string `json:"level,omitempty"`
	Always []Rule `json:"always,omitempty"`
	Rules  string `json:"rules,omitempty"`
}

// Message is one user or assistant turn with its visible parts.
type Message struct {
	ID        string  `json:"id"`
	SessionID string  `json:"sessionId"`
	Role      string  `json:"role"`
	Agent     string  `json:"agent,omitempty"` // OpenCode primary agent, distinct from Spark's sandbox name
	Created   int64   `json:"created"`
	Completed int64   `json:"completed"`
	Model     string  `json:"model,omitempty"`
	Variant   string  `json:"variant,omitempty"` // how hard the model was asked to think; empty for its default
	Error     string  `json:"error,omitempty"`
	Cost      float64 `json:"cost,omitempty"`
	Tokens    int64   `json:"tokens,omitempty"`
	// Context is how much of the model's context window the conversation
	// filled with this reply: what was sent, cached or not, and what came
	// back. After a compaction it is the summary that now stands for it.
	Context int64 `json:"context,omitempty"`
	// Summary marks the summary a compaction wrote, which stands in for the
	// messages before it: the model's words of them, not what was said.
	Summary bool   `json:"summary,omitempty"`
	Parts   []Part `json:"parts"`
	// Usage is what the model request behind an assistant message used, once
	// the message has ended; nil before that and for the user's messages.
	Usage *Usage `json:"-"`
	// Finish is why that request ended, in OpenCode's words: "tool-calls"
	// when the model called tools and the turn goes on with a request after
	// them. Empty while it runs.
	Finish string `json:"-"`
}

// Usage is what one model request used. OpenCode makes one assistant message
// per request, so a turn with tool calls is several. Spark reports these
// figures to the EFP Portal (internal/usage), and nothing of what was said.
type Usage struct {
	MessageID string
	// Turn is the user's message the request answers. A subagent's session
	// has turns of its own; the hub clears Turn for those, so that a turn
	// counts once, in the conversation the user sees.
	Turn  string
	Model string // provider/model
	// Input is the prompt without what was read from or written to the cache:
	// OpenCode counts those apart.
	Input      int64
	CacheRead  int64
	CacheWrite int64
	Output     int64
	Reasoning  int64
	Cost       float64 // in US dollars, as OpenCode priced it; 0 when it has no price
	Created    int64   // Unix milliseconds
	Completed  int64
	Failed     bool // ended with an error; a request the user stopped did not fail
}

// Part is a piece of a message: text, reasoning, a tool call, a file, the
// skill a user's message called ("skill": Title is its name, Text what was
// sent of it), or what Spark sent with a message of its own ("note": Title
// is what it is called, Text what it says).
type Part struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Text    string `json:"text,omitempty"`
	Tool    string `json:"tool,omitempty"`
	Status  string `json:"status,omitempty"`  // pending, running, completed, error
	Title   string `json:"title,omitempty"`   // tool's own one-line title, when it gives one
	Summary string `json:"summary,omitempty"` // the command, path or query, on one line
	Input   string `json:"input,omitempty"`
	Output  string `json:"output,omitempty"`
	CallID  string `json:"callId,omitempty"`
	// Diff is the change a tool made to a file, or proposes, as a unified
	// diff, when the tool says what it is (OpenCode's edit and patch tools).
	Diff string `json:"diff,omitempty"`
	// Todos is the agent's to-do list as a to-do tool left it.
	Todos []Todo `json:"todos,omitempty"`
	// Steps is what a subagent the task tool started has done so far.
	Steps []Step `json:"steps,omitempty"`
	// By is, for the text of a message Spark sent, at whose word it sent it
	// (SentMeta); empty for what the member wrote.
	By string `json:"by,omitempty"`
	// Errand is the errand whose end the message tells, on the text of a
	// message Spark sent for it (NoteParts).
	Errand *ErrandMark `json:"errand,omitempty"`
	// Schedule is the schedule and run that sent the message, on its text
	// (MarkSchedule).
	Schedule *ScheduleMark `json:"schedule,omitempty"`
	// Pictures counts the pictures the part carries: a tool's result's, or
	// the part itself as a picture file (pictures.go).
	Pictures int `json:"-"`
}

// Todo is one item of the agent's to-do list.
type Todo struct {
	Content  string `json:"content"`
	Status   string `json:"status"` // pending, in_progress, completed, cancelled
	Priority string `json:"priority,omitempty"`
}

// Step is one tool call of a subagent.
type Step struct {
	Tool   string `json:"tool"`
	Title  string `json:"title,omitempty"`
	Status string `json:"status,omitempty"`
}

// Permission is a pending request to run something the policy marks "ask".
type Permission struct {
	ID        string   `json:"id"`
	SessionID string   `json:"sessionId"`
	Tool      string   `json:"tool"`
	Title     string   `json:"title"`
	Patterns  []string `json:"patterns"`
	Detail    string   `json:"detail,omitempty"`
	// Diff is the change to a file the agent asks to make, when it says.
	Diff   string `json:"diff,omitempty"`
	CallID string `json:"callId,omitempty"`
	// Once says an answer to this request holds for the request alone, so
	// "always" is not offered. OpenCode does not say this; Spark does, for the
	// conversations it names (chat.Hub.Once), and for a request the
	// assistant's own rules ask for (ByBase).
	Once bool `json:"once,omitempty"`
	// Always are the patterns OpenCode offers to allow from now on.
	Always []string `json:"always,omitempty"`
	// ByBase says the assistant's own rules (the sandbox's configuration)
	// ask for this, not a level of Spark's: no level lets it through, and
	// "always" is not offered for it.
	ByBase bool `json:"byBase,omitempty"`
	// Note is what Spark's judge said when it left the request to the member,
	// in the member's language, and Verdict what it decided: "ask", "block"
	// (it would stop it, but another request of the conversation waits), or
	// "error" (it could not decide; Note says why).
	Note    string `json:"note,omitempty"`
	Verdict string `json:"verdict,omitempty"`
}

// Question is one thing the agent asks the user through OpenCode's question
// tool: a line of text and the answers it suggests.
type Question struct {
	Text     string           `json:"text"`
	Header   string           `json:"header,omitempty"`
	Options  []QuestionOption `json:"options"`
	Multiple bool             `json:"multiple,omitempty"` // several options may be picked
	Custom   bool             `json:"custom"`             // an answer of the user's own may be typed
}

// QuestionOption is one suggested answer.
type QuestionOption struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// QuestionRequest is a turn that waits for the user's answers. It holds one
// question or a few, answered together.
type QuestionRequest struct {
	ID        string     `json:"id"`
	SessionID string     `json:"sessionId"`
	Questions []Question `json:"questions"`
	CallID    string     `json:"callId,omitempty"`
}

// Model is one selectable model, id in provider/model form. Variants are the
// names of its thinking levels (OpenCode's variants of a model, such as low,
// high or max), from least to most thinking; none when it has no such choice.
type Model struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Provider     string   `json:"provider"`
	ProviderName string   `json:"providerName"`
	Variants     []string `json:"variants"`
	// Latest is set on the newest model of its family at its provider: the
	// menu shows these and keeps the others under "More models".
	Latest bool `json:"latest"`
	// Context is the model's context window in tokens; 0 when unknown.
	Context int64 `json:"context,omitempty"`
}

// Models is the model menu.
type Models struct {
	Default string  `json:"default"`
	Items   []Model `json:"items"`
}

// Command is a slash command the server runs. Source says where it comes
// from: "skill" for a skill, "mcp" for a prompt of an MCP server, "command"
// for OpenCode's own and the project's.
type Command struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Source      string `json:"source,omitempty"`
	// Lead is how the message OpenCode makes of the command begins, up to the
	// first place the user's words go in: a message that begins so is shown as
	// the command, not as the whole text. Empty when too short to tell.
	Lead string `json:"lead,omitempty"`
	// Words says that what follows the lead in such a message is the user's
	// words: the template ends where they go in, or takes them at its end.
	Words bool `json:"words,omitempty"`
	// Template is the command's text before the user's words go in, as the
	// server lists it; empty when it does not (an MCP prompt is made on use).
	Template string `json:"-"`
}

// McpServer is the state of one MCP server as OpenCode reports it.
type McpServer struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}

// Event is one server-sent event.
type Event struct {
	Type       string          `json:"type"`
	Properties json.RawMessage `json:"properties"`
}

const (
	maxInput  = 8 << 10
	maxOutput = 24 << 10
	maxDiff   = 48 << 10
	maxTodos  = 100
	maxSteps  = 200
	maxSkill  = 64 << 10
)

type obj = map[string]any

func asObj(v any) obj {
	m, _ := v.(obj)
	return m
}

func str(m obj, keys ...string) string {
	for _, k := range keys {
		if s, ok := m[k].(string); ok && s != "" {
			return s
		}
	}
	return ""
}

func num(m obj, key string) float64 {
	f, _ := m[key].(float64)
	return f
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	cut := max
	for cut > 0 && cut < len(s) && (s[cut]&0xC0) == 0x80 { // do not split a UTF-8 sequence
		cut--
	}
	return s[:cut] + "\n… (truncated)"
}

// ParseSession reads a session object.
func ParseSession(m obj) Session {
	t := asObj(m["time"])
	s := Session{
		ID:       str(m, "id"),
		Title:    str(m, "title"),
		ParentID: str(m, "parentID", "parentId"),
		Created:  int64(num(t, "created")),
		Updated:  int64(num(t, "updated")),
		Revert:   str(asObj(m["revert"]), "messageID"),
	}
	if spark := asObj(asObj(m["metadata"])["spark"]); spark != nil {
		var meta SparkMeta
		if b, err := json.Marshal(spark); err == nil && json.Unmarshal(b, &meta) == nil {
			s.Level, s.Always, s.RulesMark = meta.Level, meta.Always, meta.Rules
		}
	}
	return s
}

// ParseSessions reads GET /session and keeps top-level sessions, newest first.
func ParseSessions(raw any) []Session {
	items, _ := raw.([]any)
	if items == nil {
		if m := asObj(raw); m != nil {
			items, _ = m["sessions"].([]any)
		}
	}
	list := []Session{}
	for _, item := range items {
		s := ParseSession(asObj(item))
		if s.ID == "" || s.ParentID != "" {
			continue // a child session belongs to a subagent of another session
		}
		list = append(list, s)
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].Updated > list[j].Updated })
	return list
}

// ApplyInfo copies a message's header (OpenCode calls it "info") onto msg.
func ApplyInfo(msg *Message, info obj) {
	if v := str(info, "agent"); v != "" {
		msg.Agent = v
	}
	if v := str(info, "id"); v != "" {
		msg.ID = v
	}
	if v := str(info, "sessionID", "sessionId"); v != "" {
		msg.SessionID = v
	}
	if v := str(info, "role"); v != "" {
		msg.Role = v
	}
	t := asObj(info["time"])
	if v := int64(num(t, "created")); v > 0 {
		msg.Created = v
	}
	if v := int64(num(t, "completed")); v > 0 {
		msg.Completed = v
	}
	model := str(info, "modelID")
	provider := str(info, "providerID")
	variant := str(info, "variant")
	if m := asObj(info["model"]); m != nil { // user messages carry {providerID, modelID, variant}
		model, provider, variant = str(m, "modelID"), str(m, "providerID"), str(m, "variant")
	}
	if model != "" { // the level goes with the model it was asked of
		msg.Model = strings.TrimPrefix(provider+"/"+model, "/")
		msg.Variant = variant
		if variant == "default" {
			msg.Variant = ""
		}
	}
	if e := asObj(info["error"]); e != nil {
		msg.Error = errorText(e)
	}
	if summary, _ := info["summary"].(bool); summary { // a user message's summary is an object, of its changes
		msg.Summary = true
	}
	if v := str(info, "finish"); v != "" {
		msg.Finish = v
	}
	if v := num(info, "cost"); v > 0 {
		msg.Cost = v
	}
	if tk := asObj(info["tokens"]); tk != nil {
		msg.Tokens = int64(num(tk, "input") + num(tk, "output") + num(tk, "reasoning"))
		// As OpenCode's own interface counts it.
		cache := asObj(tk["cache"])
		msg.Context = msg.Tokens + int64(num(cache, "read")+num(cache, "write"))
		if summary, _ := info["summary"].(bool); summary {
			msg.Context = int64(num(tk, "output"))
		}
		if msg.Role == "assistant" && msg.Completed > 0 {
			cache := asObj(tk["cache"])
			msg.Usage = &Usage{
				MessageID:  msg.ID,
				Turn:       str(info, "parentID", "parentId"),
				Model:      msg.Model,
				Input:      int64(num(tk, "input")),
				CacheRead:  int64(num(cache, "read")),
				CacheWrite: int64(num(cache, "write")),
				Output:     int64(num(tk, "output")),
				Reasoning:  int64(num(tk, "reasoning")),
				Cost:       msg.Cost,
				Created:    msg.Created,
				Completed:  msg.Completed,
				Failed:     msg.Error != "" && msg.Error != Aborted,
			}
		}
	}
}

// ParsePart turns an OpenCode part into a visible Part. ok is false for parts
// the UI does not show (step markers, snapshots, synthetic text).
func ParsePart(p obj) (part Part, ok bool) {
	part.ID = str(p, "id")
	part.Pictures = picturesIn(p)
	kind := str(p, "type")
	switch kind {
	case "text", "reasoning":
		if b, _ := p["synthetic"].(bool); b {
			// The skill a message called, sent with it (SkillParts): shown
			// folded under the message, not as what the user wrote.
			if name := str(asObj(p["metadata"]), SkillMeta); name != "" && kind == "text" {
				part.Type, part.Title, part.Text = "skill", name, truncate(str(p, "text"), maxSkill)
				return part, true
			}
			// What Spark sent with a message of its own (NoteParts): folded
			// under the message as well, under what it is called.
			if title := str(asObj(p["metadata"]), NoteMeta); title != "" && kind == "text" {
				part.Type, part.Title, part.Text = "note", title, truncate(str(p, "text"), maxSkill)
				return part, true
			}
			return part, false
		}
		if b, _ := p["ignored"].(bool); b {
			return part, false
		}
		part.Type = kind
		part.Text = str(p, "text")
		if kind == "text" {
			part.By = str(asObj(p["metadata"]), SentMeta)
			if m := asObj(asObj(p["metadata"])[ErrandMeta]); str(m, "id") != "" {
				part.Errand = &ErrandMark{ID: str(m, "id"), Agent: str(m, "agent"), Title: str(m, "title"), State: str(m, "state"), Error: str(m, "error")}
			}
		}
		if m := asObj(asObj(p["metadata"])[ScheduleMeta]); kind == "text" && str(m, "id") != "" {
			part.Schedule = &ScheduleMark{ID: str(m, "id"), Run: str(m, "run"), Name: str(m, "name")}
		}
		return part, true
	case "tool":
		part.Type = "tool"
		part.Tool = str(p, "tool")
		part.CallID = str(p, "callID", "callId")
		state := asObj(p["state"])
		part.Status = str(state, "status")
		part.Title = str(state, "title")
		input := asObj(state["input"])
		part.Summary = summarize(input)
		if len(input) > 0 {
			if b, err := json.MarshalIndent(input, "", "  "); err == nil {
				part.Input = truncate(string(b), maxInput)
			}
		}
		output := str(state, "output")
		if output == "" {
			output = str(state, "error")
		}
		part.Output = truncate(output, maxOutput)
		meta := asObj(state["metadata"])
		part.Diff = truncate(str(meta, "diff"), maxDiff)
		if list, ok := input["todos"].([]any); ok {
			part.Todos = parseTodos(list)
		} else if list, ok := meta["todos"].([]any); ok {
			part.Todos = parseTodos(list)
		}
		if list, ok := meta["summary"].([]any); ok && part.Tool == "task" {
			part.Steps = parseSteps(list)
		}
		return part, true
	case "file":
		part.Type = "file"
		part.Text = str(p, "filename", "url")
		return part, part.Text != ""
	}
	return part, false
}

// parseTodos reads a to-do list: [{content, status, priority, id}].
func parseTodos(list []any) []Todo {
	todos := []Todo{}
	for _, item := range list {
		m := asObj(item)
		content := strings.TrimSpace(str(m, "content"))
		if content == "" {
			continue
		}
		status := str(m, "status")
		if status == "" {
			status = "pending"
		}
		todos = append(todos, Todo{Content: truncate(content, 500), Status: status, Priority: str(m, "priority")})
		if len(todos) == maxTodos {
			break
		}
	}
	return todos
}

// parseSteps reads what the task tool says of its subagent's tool calls:
// [{id, tool, state: {status, title}}].
func parseSteps(list []any) []Step {
	steps := []Step{}
	start := 0
	if len(list) > maxSteps { // the latest ones
		start = len(list) - maxSteps
	}
	for _, item := range list[start:] {
		m := asObj(item)
		tool := str(m, "tool")
		if tool == "" {
			continue
		}
		state := asObj(m["state"])
		title, _, _ := strings.Cut(strings.TrimSpace(str(state, "title")), "\n")
		steps = append(steps, Step{Tool: tool, Title: truncate(title, 300), Status: str(state, "status")})
	}
	return steps
}

// summarize picks the one field of a tool's input that says what it is doing.
func summarize(input obj) string {
	for _, key := range []string{"command", "filePath", "path", "pattern", "query", "url", "description", "name", "prompt"} {
		if s := str(input, key); s != "" {
			line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
			return truncate(line, 300)
		}
	}
	// The question tool: what it asks first.
	if list, _ := input["questions"].([]any); len(list) > 0 {
		if s := str(asObj(list[0]), "question"); s != "" {
			line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
			return truncate(line, 300)
		}
	}
	return ""
}

// ParseQuestions reads the questions of a question request or of the question
// tool's input. A question without text is left out.
func ParseQuestions(raw any) []Question {
	items, _ := raw.([]any)
	list := []Question{}
	for _, item := range items {
		m := asObj(item)
		q := Question{Text: str(m, "question"), Header: str(m, "header"), Options: []QuestionOption{}, Custom: true}
		if q.Text == "" {
			continue
		}
		q.Multiple, _ = m["multiple"].(bool)
		// The model never says whether an own answer is welcome, and OpenCode
		// takes any text: only an explicit no closes the field.
		if custom, ok := m["custom"].(bool); ok {
			q.Custom = custom
		}
		options, _ := m["options"].([]any)
		for _, option := range options {
			o := asObj(option)
			if label := str(o, "label"); label != "" {
				q.Options = append(q.Options, QuestionOption{Label: label, Description: str(o, "description")})
			}
		}
		list = append(list, q)
	}
	return list
}

// ParseQuestion reads a question request: {id, sessionID, questions, tool}.
func ParseQuestion(p obj) QuestionRequest {
	return QuestionRequest{
		ID:        str(p, "id", "requestID"),
		SessionID: str(p, "sessionID", "sessionId"),
		Questions: ParseQuestions(p["questions"]),
		CallID:    str(asObj(p["tool"]), "callID", "callId"),
	}
}

// ParseMessage reads one entry of GET /session/{id}/message: {info, parts}.
func ParseMessage(entry obj) Message {
	msg := Message{Parts: []Part{}}
	ApplyInfo(&msg, asObj(entry["info"]))
	parts, _ := entry["parts"].([]any)
	for _, raw := range parts {
		if part, ok := ParsePart(asObj(raw)); ok {
			msg.Parts = append(msg.Parts, part)
		}
	}
	return msg
}

// ParseMessages reads GET /session/{id}/message.
func ParseMessages(raw any) []Message {
	items, _ := raw.([]any)
	list := []Message{}
	for _, item := range items {
		if msg := ParseMessage(asObj(item)); msg.ID != "" {
			list = append(list, msg)
		}
	}
	return list
}

// ParsePermission reads a permission request in either of OpenCode's shapes:
// the newer {id, sessionID, permission, patterns, metadata, tool} and the
// older {id, sessionID, type, pattern, title, metadata, callID}.
func ParsePermission(p obj) Permission {
	perm := Permission{
		ID:        str(p, "id", "requestID", "permissionID"),
		SessionID: str(p, "sessionID", "sessionId"),
		Tool:      str(p, "permission", "type"),
		Title:     str(p, "title"),
		CallID:    str(p, "callID", "callId"),
		Patterns:  []string{},
	}
	switch v := p["patterns"].(type) {
	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok {
				perm.Patterns = append(perm.Patterns, s)
			}
		}
	}
	switch v := p["pattern"].(type) {
	case string:
		if v != "" {
			perm.Patterns = append(perm.Patterns, v)
		}
	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok {
				perm.Patterns = append(perm.Patterns, s)
			}
		}
	}
	if tool := asObj(p["tool"]); tool != nil && perm.CallID == "" {
		perm.CallID = str(tool, "callID", "callId")
	}
	if v, ok := p["always"].([]any); ok {
		for _, item := range v {
			if s, ok := item.(string); ok && s != "" {
				perm.Always = append(perm.Always, s)
			}
		}
	}
	if meta := asObj(p["metadata"]); len(meta) > 0 {
		if cmd := str(meta, "command"); cmd != "" {
			perm.Detail = truncate(cmd, maxInput)
		} else if diff := str(meta, "diff"); diff != "" {
			// A change to a file: the file, and the change shown as one.
			perm.Diff = truncate(diff, maxDiff)
			perm.Detail = str(meta, "filepath", "filePath", "path")
		} else if b, err := json.MarshalIndent(meta, "", "  "); err == nil {
			perm.Detail = truncate(string(b), maxInput)
		}
	}
	if perm.Title == "" {
		perm.Title = perm.Tool
	}
	return perm
}

// ParseModels reads GET /provider. Only providers OpenCode says are connected
// are offered; fallback is the configured default model, "" when unknown.
func ParseModels(raw any, fallback string) Models {
	models := Models{Default: fallback, Items: []Model{}}
	type entry struct {
		family string // the provider and the family
		rel    release
	}
	seen := []entry{}          // by the index of the item
	newest := map[string]int{} // provider and family -> the index of its newest model
	m := asObj(raw)
	all, _ := m["all"].([]any)
	if all == nil {
		all, _ = m["providers"].([]any)
	}
	connected := map[string]bool{}
	if list, ok := m["connected"].([]any); ok {
		for _, id := range list {
			if s, ok := id.(string); ok {
				connected[s] = true
			}
		}
	}
	for _, item := range all {
		provider := asObj(item)
		pid := str(provider, "id")
		if pid == "" || (len(connected) > 0 && !connected[pid]) {
			continue
		}
		pname := str(provider, "name")
		if pname == "" {
			pname = pid
		}
		for mid, mv := range asObj(provider["models"]) {
			model := asObj(mv)
			name := str(model, "name")
			if name == "" {
				name = mid
			}
			// The newest of each family so far, by the provider.
			this := release{id: mid, date: str(model, "release_date"), beta: str(model, "status") == "beta"}
			key := pid + "\x00" + familyOf(mid, str(model, "family"))
			if at, ok := newest[key]; !ok || this.after(seen[at].rel) {
				newest[key] = len(models.Items)
			}
			seen = append(seen, entry{family: key, rel: this})
			models.Items = append(models.Items, Model{ID: pid + "/" + mid, Name: name, Provider: pid, ProviderName: pname,
				Variants: variantsOf(model), Context: int64(num(asObj(model["limit"]), "context"))})
		}
	}
	// Grouped by provider, as the menu shows them under its name; in it the
	// families in the order of their newest model's name, each newest first.
	head := map[string]string{} // provider and family -> its newest model's name, as it sorts
	for key, at := range newest {
		models.Items[at].Latest = true
		head[key] = strings.ToLower(models.Items[at].Name)
	}
	order := make([]int, len(models.Items))
	for i := range order {
		order[i] = i
	}
	sort.Slice(order, func(i, j int) bool {
		a, b := models.Items[order[i]], models.Items[order[j]]
		ea, eb := seen[order[i]], seen[order[j]]
		switch {
		case a.Provider != b.Provider:
			return a.Provider < b.Provider
		case ea.family != eb.family:
			if ha, hb := head[ea.family], head[eb.family]; ha != hb {
				return naturalLess(ha, hb) || (!naturalLess(hb, ha) && ha < hb)
			}
			return ea.family < eb.family
		case ea.rel.after(eb.rel) != eb.rel.after(ea.rel):
			return ea.rel.after(eb.rel)
		}
		return a.ID < b.ID
	})
	items := make([]Model, len(order))
	for i, at := range order {
		items[i] = models.Items[at]
	}
	models.Items = items
	return models
}

// release is what tells a newer model of a family from an older one, as
// OpenCode itself does: the later release_date (YYYY-MM-DD), then the
// greater id, read with its numbers as numbers. A beta model is the newest
// only of a family that has nothing else (OpenCode already leaves out alpha
// and deprecated ones).
type release struct {
	id, date string
	beta     bool
}

func (r release) after(o release) bool {
	if r.beta != o.beta {
		return !r.beta
	}
	if r.date != o.date {
		return r.date > o.date
	}
	if naturalLess(o.id, r.id) || naturalLess(r.id, o.id) {
		return naturalLess(o.id, r.id)
	}
	return r.id > o.id // a-2 and a-02: the same whichever is met first
}

// familyOf is the family OpenCode gives a model (from models.dev), else one
// read from its id without the parts that hold a number, so that
// gemini-3.7-flash and gemini-3.5-flash are one family and
// gemini-3.5-flash-lite another. An id of numbers alone is a family of its own.
func familyOf(id, family string) string {
	if family != "" {
		return family
	}
	words := []string{}
	for _, w := range strings.FieldsFunc(strings.ToLower(id), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	}) {
		if !strings.ContainsAny(w, "0123456789") {
			words = append(words, w)
		}
	}
	if len(words) == 0 {
		return id
	}
	return strings.Join(words, "-")
}

// naturalLess orders strings with their runs of digits read as numbers, so
// that gpt-5.10 comes after gpt-5.9.
func naturalLess(a, b string) bool {
	for a != "" && b != "" {
		da, db := digits(a), digits(b)
		if da > 0 && db > 0 {
			na, nb := strings.TrimLeft(a[:da], "0"), strings.TrimLeft(b[:db], "0")
			if len(na) != len(nb) {
				return len(na) < len(nb)
			}
			if na != nb {
				return na < nb
			}
			a, b = a[da:], b[db:]
			continue
		}
		if a[0] != b[0] {
			return a[0] < b[0]
		}
		a, b = a[1:], b[1:]
	}
	return len(a) < len(b)
}

// digits is how many digits s starts with.
func digits(s string) int {
	n := 0
	for n < len(s) && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	return n
}

// Thinking levels in OpenCode's names, from least to most thinking. A model
// lists some of them, or names of its own (such as "thinking"), which come
// after these.
var variantLadder = []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}

// variantsOf reads the names of a model's variants, from least to most
// thinking. A variant the configuration turned off is left out.
func variantsOf(model obj) []string {
	names := []string{}
	for name, v := range asObj(model["variants"]) {
		if off, _ := asObj(v)["disabled"].(bool); off || name == "" || name == "default" {
			continue
		}
		names = append(names, name)
	}
	rank := func(name string) int {
		for i, n := range variantLadder {
			if n == name {
				return i
			}
		}
		return len(variantLadder)
	}
	sort.Slice(names, func(i, j int) bool {
		a, b := rank(names[i]), rank(names[j])
		if a != b {
			return a < b
		}
		return names[i] < names[j]
	})
	return names
}

// ParseCommands reads GET /command.
func ParseCommands(raw any) []Command {
	items, _ := raw.([]any)
	list := []Command{}
	for _, item := range items {
		c := asObj(item)
		if name := str(c, "name"); name != "" {
			// A template the server makes on use (an MCP prompt) comes as no text.
			template, _ := c["template"].(string)
			lead, words := leadOf(template)
			list = append(list, Command{Name: name, Description: str(c, "description"), Source: str(c, "source"),
				Template: template, Lead: lead, Words: words})
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	return list
}

// ParseMcp reads GET /mcp: a map of server name to {status, error}.
func ParseMcp(raw any) []McpServer {
	list := []McpServer{}
	for name, v := range asObj(raw) {
		s := asObj(v)
		status := str(s, "status")
		if status == "" {
			status = "unknown"
		}
		list = append(list, McpServer{Name: name, Status: status, Error: str(s, "error")})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	return list
}

// ParseBusy reads GET /session/status: sessions that are not idle. A session
// missing from the map is idle.
func ParseBusy(raw any) map[string]bool {
	busy := map[string]bool{}
	for id, v := range asObj(raw) {
		if t := str(asObj(v), "type"); t != "" && t != "idle" {
			busy[id] = true
		}
	}
	return busy
}
