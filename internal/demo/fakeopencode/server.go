// Package fakeopencode is a stand-in for `opencode serve` with scripted
// replies. It speaks the same routes and events the app uses, so the tests and
// the app's demo mode run without a sandbox or a model.
package fakeopencode

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

type obj = map[string]any

type fmessage struct {
	Info  obj   `json:"info"`
	Parts []obj `json:"parts"`
}

type fsession struct {
	Info     obj         `json:"info"`
	Messages []*fmessage `json:"messages"`
	busy     bool
	cancel   context.CancelFunc
	steer    []steered // sent while a turn ran, for it to answer next
}

// Server is the fake. Create it with New.
type Server struct {
	// Pace is the pause between streamed chunks.
	Pace time.Duration
	// StatePath, when set, is where conversations are kept between runs.
	StatePath string
	// HostFolder, when set, is the app's folder in the project: the scripted
	// agent asks there for the tools the app runs on the member's PC, as the
	// commands of a real sandbox do.
	HostFolder string
	// NoRules stands for an OpenCode that refuses a session's own permission
	// rules when one is created with them.
	NoRules bool
	// BaseAsks are shell commands the agents' own rules ask for, as a
	// company's configuration has them (levels.go).
	BaseAsks []string

	judged   []string // what the judge was given to read
	mu       sync.Mutex
	sessions map[string]*fsession
	subs     map[chan []byte]bool
	waiting  map[string]*ask   // permission id -> the turn waiting on it
	always   []string          // what was allowed "always": for every conversation, until the server ends
	asking   map[string]*quest // question id -> the turn waiting on it
	mcpOff   map[string]bool   // MCP servers that were disconnected
	seq      int
	mux      *http.ServeMux

	skillsOnce sync.Once
	skills     []obj // the skills its configuration names, read when first asked for

	textOnlyOnce   sync.Once
	textOnlyModels map[string]bool // the models its configuration says take no pictures (pictures.go)
	patched        int             // parts written again
}

type ask struct {
	info  obj
	reply chan string
}

// quest is a question the scripted agent asked. A nil answer on reply means
// the user dismissed it.
type quest struct {
	info  obj
	reply chan [][]string
}

// New returns a server with no conversations.
func New() *Server {
	s := &Server{
		Pace:     28 * time.Millisecond,
		sessions: map[string]*fsession{},
		subs:     map[chan []byte]bool{},
		waiting:  map[string]*ask{},
		asking:   map[string]*quest{},
		mcpOff:   map[string]bool{},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /global/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, obj{"healthy": true, "version": "1.19.3-demo"})
	})
	mux.HandleFunc("GET /event", s.events)
	mux.HandleFunc("GET /session", s.listSessions)
	mux.HandleFunc("POST /session", s.createSession)
	mux.HandleFunc("GET /session/status", s.status)
	mux.HandleFunc("GET /session/{id}", s.getSession)
	mux.HandleFunc("PATCH /session/{id}", s.patchSession)
	mux.HandleFunc("DELETE /session/{id}", s.deleteSession)
	mux.HandleFunc("GET /session/{id}/message", s.messages)
	mux.HandleFunc("PATCH /session/{id}/message/{mid}/part/{pid}", s.patchPart)
	mux.HandleFunc("POST /session/{id}/prompt_async", s.prompt)
	mux.HandleFunc("POST /session/{id}/command", s.command)
	mux.HandleFunc("POST /session/{id}/abort", s.abort)
	mux.HandleFunc("POST /session/{id}/permissions/{pid}", s.replyPermission)
	mux.HandleFunc("GET /permission", s.pendingPermissions)
	mux.HandleFunc("POST /permission/{pid}/reply", s.replyPermissionV2)
	mux.HandleFunc("POST /session/{id}/message", s.message)
	mux.HandleFunc("GET /agent", s.agents)
	mux.HandleFunc("GET /fake/judged", s.judgedInputs)
	mux.HandleFunc("GET /question", s.pendingQuestions)
	mux.HandleFunc("POST /question/{qid}/reply", s.replyQuestion)
	mux.HandleFunc("POST /question/{qid}/reject", s.replyQuestion)
	mux.HandleFunc("GET /provider", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, providers) })
	mux.HandleFunc("GET /config", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, obj{"model": "google-vertex/gemini-3.7-flash"})
	})
	mux.HandleFunc("GET /command", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, s.commandList()) })
	mux.HandleFunc("POST /session/{id}/summarize", s.summarize)
	mux.HandleFunc("POST /session/{id}/revert", s.revert)
	mux.HandleFunc("POST /session/{id}/unrevert", s.revert)
	mux.HandleFunc("POST /session/{id}/fork", s.fork)
	mux.HandleFunc("GET /mcp", s.mcp)
	mux.HandleFunc("POST /mcp/{name}/{action}", s.switchMcp)
	s.mux = mux
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.mux.ServeHTTP(w, r) }

var providers = obj{
	"all": []obj{
		// Variants as OpenCode lists them: a map of name to the options it sends.
		// Family and release_date as models.dev gives them: the menu offers the
		// newest of each family and keeps the older ones under "More models".
		// The limit is the context window, which the message box measures against.
		{"id": "google-vertex", "name": "Google Vertex AI", "models": obj{
			"gemini-3.7-flash": obj{"name": "Gemini 3.7 Flash", "family": "gemini-flash", "release_date": "2026-09-16", "limit": obj{"context": 1048576, "output": 65536},
				"variants": levels("minimal", "low", "medium", "high")},
			"gemini-3.7-pro": obj{"name": "Gemini 3.7 Pro", "family": "gemini-pro", "release_date": "2026-09-16", "limit": obj{"context": 1048576, "output": 65536},
				"variants": levels("low", "medium", "high")},
			"gemini-3.5-flash": obj{"name": "Gemini 3.5 Flash", "family": "gemini-flash", "release_date": "2026-03-10", "limit": obj{"context": 1048576, "output": 65536},
				"variants": levels("low", "medium", "high")},
			"gemini-3.5-pro": obj{"name": "Gemini 3.5 Pro", "family": "gemini-pro", "release_date": "2026-03-10", "limit": obj{"context": 1048576, "output": 65536},
				"variants": levels("low", "high")},
			"gemini-3.5-flash-lite": obj{"name": "Gemini 3.5 Flash Lite", "family": "gemini-flash-lite", "release_date": "2026-03-10", "limit": obj{"context": 1048576, "output": 65536},
				"variants": obj{}},
		}},
		{"id": "github-copilot", "name": "GitHub Copilot", "models": obj{
			"auto": obj{"name": "Auto"},
			"gpt-5.5": obj{"name": "GPT-5.5", "family": "gpt", "release_date": "2026-08-20", "limit": obj{"context": 272000, "output": 65536},
				"variants": levels("none", "low", "medium", "high", "xhigh")},
			"gpt-5.2": obj{"name": "GPT-5.2", "family": "gpt", "release_date": "2025-12-11", "limit": obj{"context": 128000, "output": 65536},
				"variants": levels("none", "low", "medium", "high")},
			// Names another provider or this one uses too, as GitHub Copilot's list has.
			"gpt-5.2-2025-12-11": obj{"name": "GPT-5.2", "family": "gpt", "release_date": "2025-12-11", "limit": obj{"context": 128000, "output": 65536},
				"variants": levels("none", "low", "medium", "high")},
			"gemini-3.7-pro": obj{"name": "Gemini 3.7 Pro", "family": "gemini-pro", "release_date": "2026-09-20", "limit": obj{"context": 128000, "output": 64000},
				"variants": obj{}},
		}},
		{"id": "not-connected", "name": "Not connected", "models": obj{"x": obj{"name": "X"}}},
	},
	"default":   obj{"google-vertex": "gemini-3.7-flash"},
	"connected": []string{"google-vertex", "github-copilot"},
}

// levels is a model's variants, each with the effort it would ask for.
func levels(names ...string) obj {
	out := obj{}
	for _, n := range names {
		out[n] = obj{"reasoningEffort": n}
	}
	return out
}

// The commands, each with its template as OpenCode lists it: a skill's is
// its SKILL.md without the front matter, and the folder it is in.
var commands = []obj{
	{"name": "explain-code", "description": "Explain what a file or a function does, step by step", "source": "skill",
		"template": demoSkill("explain-code", "Explain code", "Read the file or function the member names, then explain what it does step by step, in the member's language.")},
	{"name": "write-tests", "description": "Write unit tests for the code you point at", "source": "skill",
		"template": demoSkill("write-tests", "Write tests", "Find the code the member points at, write unit tests for it in the project's own test style, and run them.")},
	{"name": "summarize-ticket", "description": "Summarize a Jira ticket and its linked Confluence pages", "source": "skill",
		"template": demoSkill("summarize-ticket", "Summarize a ticket", "Read the Jira ticket the member names and the Confluence pages it links to, then summarize them.")},
	{"name": "init", "description": "Guided AGENTS.md setup", "source": "command",
		"template": "Please analyze this codebase and create an AGENTS.md file containing the build, lint and test commands and the code style guidelines.\n\n$ARGUMENTS"},
	{"name": "review", "description": "Review the uncommitted changes in this project", "source": "command",
		"template": "You are a code reviewer. Review the uncommitted changes in this project for bugs, then for style. Focus on: $ARGUMENTS"},
}

// demoSkill is the template of a skill of the demo: what a SKILL.md says,
// long enough to see what it would look like as a message.
func demoSkill(name, title, what string) string {
	return "# " + title + "\n\n" + what + "\n\n## Steps\n\n1. Read what the member asked for.\n" +
		"2. Look at the files it concerns.\n3. Do the work, and say what you did.\n\n" +
		"Base directory for this skill: /workspace/.skills/" + name + "\n" +
		"Relative paths in this skill (e.g., scripts/, references/) are relative to this base directory."
}

// commandTemplate is a command's template, "" when there is none.
func (s *Server) commandTemplate(name string) (string, bool) {
	for _, c := range s.commandList() {
		if c["name"] == name {
			template, _ := c["template"].(string)
			return template, true
		}
	}
	return "", false
}

// commandList is the built-in commands and, after them, the skills the
// configuration names; a name that is taken is not added twice.
func (s *Server) commandList() []obj {
	list := append([]obj{}, commands...)
	taken := map[string]bool{}
	for _, c := range list {
		taken[c["name"].(string)] = true
	}
	for _, skill := range s.configuredSkills() {
		if name := skill["name"].(string); !taken[name] {
			taken[name] = true
			list = append(list, skill)
		}
	}
	return list
}

// configuredSkills reads the skills as OpenCode does, once, when the server
// starts: the folders under skills.paths of the configuration the app wrote,
// each skill a folder with a SKILL.md whose front matter names it. A skill
// added later is not seen until the server is started again.
func (s *Server) configuredSkills() []obj {
	s.skillsOnce.Do(func() {
		if s.HostFolder == "" {
			return
		}
		var config struct {
			Skills struct {
				Paths []string `json:"paths"`
			} `json:"skills"`
		}
		data, err := os.ReadFile(filepath.Join(s.HostFolder, "opencode.json"))
		if err != nil || json.Unmarshal(data, &config) != nil {
			return
		}
		for _, guest := range config.Skills.Paths {
			rest, ok := strings.CutPrefix(guest, "/workspace/"+filepath.Base(s.HostFolder))
			if !ok {
				continue
			}
			root := filepath.Join(s.HostFolder, filepath.FromSlash(rest))
			folders, _ := os.ReadDir(root)
			for _, folder := range folders {
				if !folder.IsDir() {
					continue
				}
				files, _ := os.ReadDir(filepath.Join(root, folder.Name()))
				for _, file := range files {
					if file.Name() != "SKILL.md" { // the exact spelling, as on the sandbox's file system
						continue
					}
					text, err := os.ReadFile(filepath.Join(root, folder.Name(), file.Name()))
					if err != nil {
						continue
					}
					var front struct {
						Name        string `yaml:"name"`
						Description string `yaml:"description"`
					}
					content := strings.ReplaceAll(string(text), "\r\n", "\n")
					head, _, found := strings.Cut(strings.TrimPrefix(content, "---\n"), "\n---")
					if !strings.HasPrefix(content, "---\n") || !found || yaml.Unmarshal([]byte(head), &front) != nil || front.Name == "" {
						continue
					}
					_, body, _ := strings.Cut(strings.TrimPrefix(content, "---\n"), "\n---")
					dir := guest + "/" + folder.Name()
					s.skills = append(s.skills, obj{"name": front.Name, "description": front.Description, "source": "skill",
						"template": strings.TrimSpace(body) + "\n\nBase directory for this skill: " + dir +
							"\nRelative paths in this skill (e.g., scripts/, references/) are relative to this base directory."})
				}
			}
		}
	})
	return s.skills
}

var mcpServers = []string{"mcp-confluence", "mcp-jira"}

func (s *Server) mcp(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	out := obj{}
	for _, name := range mcpServers {
		status := "connected"
		if s.mcpOff[name] {
			status = "disabled"
		}
		out[name] = obj{"status": status}
	}
	s.mu.Unlock()
	writeJSON(w, 200, out)
}

func (s *Server) switchMcp(w http.ResponseWriter, r *http.Request) {
	name, action := r.PathValue("name"), r.PathValue("action")
	known := false
	for _, n := range mcpServers {
		known = known || n == name
	}
	if !known || (action != "connect" && action != "disconnect") {
		writeJSON(w, 404, obj{"name": "NotFoundError", "data": obj{"message": "MCP server not found: " + name}})
		return
	}
	s.mu.Lock()
	s.mcpOff[name] = action == "disconnect"
	s.mu.Unlock()
	writeJSON(w, 200, true)
}

// revert serves both /revert and /unrevert. A rolled-back conversation keeps
// its messages until the next one is sent; Info["revert"] says where the
// hidden part starts.
func (s *Server) revert(w http.ResponseWriter, r *http.Request) {
	var body obj
	_ = json.NewDecoder(r.Body).Decode(&body)
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.find(w, r)
	if sess == nil {
		return
	}
	if strings.HasSuffix(r.URL.Path, "/unrevert") {
		delete(sess.Info, "revert")
	} else {
		id, _ := body["messageID"].(string)
		found := false
		for _, m := range sess.Messages {
			found = found || m.Info["id"] == id
		}
		if !found {
			writeJSON(w, 400, obj{"name": "BadRequest", "data": obj{"message": "messageID: no such message"}})
			return
		}
		sess.Info["revert"] = obj{"messageID": id}
	}
	s.publish("session.updated", obj{"info": clone(sess.Info)})
	s.save()
	writeJSON(w, 200, sess.Info)
}

// dropReverted removes what a rollback has hidden, as the real server does
// when the next message arrives. The caller holds the lock.
func (s *Server) dropReverted(sess *fsession) {
	from, _ := sess.Info["revert"].(obj)
	if from == nil {
		return
	}
	delete(sess.Info, "revert")
	for i, m := range sess.Messages {
		if m.Info["id"] != from["messageID"] {
			continue
		}
		for _, gone := range sess.Messages[i:] {
			s.publish("message.removed", obj{"sessionID": sess.Info["id"], "messageID": gone.Info["id"]})
		}
		sess.Messages = sess.Messages[:i]
		break
	}
	s.publish("session.updated", obj{"info": clone(sess.Info)})
}

func (s *Server) fork(w http.ResponseWriter, r *http.Request) {
	var body obj
	_ = json.NewDecoder(r.Body).Decode(&body)
	before, _ := body["messageID"].(string)
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.find(w, r)
	if sess == nil {
		return
	}
	id := s.id("ses")
	title, _ := sess.Info["title"].(string)
	info := obj{"id": id, "title": title + " (fork)", "version": "1.19.3-demo", "projectID": "demo", "directory": "/workspace",
		"time": obj{"created": now(), "updated": now()}}
	copied := &fsession{Info: info}
	// The copy ends before the message named, or holds every message; what
	// an undo hides is left out by the caller naming its first message.
	for _, m := range sess.Messages {
		if before != "" && m.Info["id"] == before {
			break
		}
		// The copy goes through JSON so that the two conversations share nothing.
		var twin fmessage
		data, _ := json.Marshal(m)
		_ = json.Unmarshal(data, &twin)
		twin.Info["sessionID"] = id
		for _, p := range twin.Parts {
			p["sessionID"] = id
		}
		copied.Messages = append(copied.Messages, &twin)
	}
	s.sessions[id] = copied
	s.publish("session.created", obj{"info": info})
	s.save()
	writeJSON(w, 200, info)
}

// summarize answers when the summary is written, as the real server does.
func (s *Server) summarize(w http.ResponseWriter, r *http.Request) {
	var body obj
	_ = json.NewDecoder(r.Body).Decode(&body)
	s.mu.Lock()
	sess := s.find(w, r)
	s.mu.Unlock()
	if sess == nil {
		return
	}
	if p, _ := body["providerID"].(string); p == "" {
		writeJSON(w, 400, obj{"name": "BadRequest", "data": obj{"message": "providerID: required"}})
		return
	}
	s.compact(r.PathValue("id"), body)
	writeJSON(w, 200, true)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// id returns an identifier that sorts in creation order, as OpenCode's do.
func (s *Server) id(prefix string) string {
	s.seq++
	return fmt.Sprintf("%s_%012x%05d", prefix, time.Now().UnixMilli(), s.seq)
}

func now() int64 { return time.Now().UnixMilli() }

// publish sends an event to every open stream. The caller may hold the lock.
func (s *Server) publish(kind string, properties obj) {
	data, _ := json.Marshal(obj{"type": kind, "properties": properties})
	line := append(append([]byte("data: "), data...), '\n', '\n')
	for ch := range s.subs {
		select {
		case ch <- line:
		default: // a stream that does not keep up loses events, as a real one would on reconnect
		}
	}
}

func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", 500)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	ch := make(chan []byte, 4096)
	s.mu.Lock()
	s.subs[ch] = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.subs, ch)
		s.mu.Unlock()
	}()
	fmt.Fprint(w, "data: {\"type\":\"server.connected\",\"properties\":{}}\n\n")
	flusher.Flush()
	beat := time.NewTicker(10 * time.Second)
	defer beat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case line := <-ch:
			_, _ = w.Write(line)
			flusher.Flush()
		case <-beat.C:
			fmt.Fprint(w, "data: {\"type\":\"server.heartbeat\",\"properties\":{}}\n\n")
			flusher.Flush()
		}
	}
}

func (s *Server) listSessions(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	list := []obj{}
	for _, sess := range s.sessions {
		list = append(list, sess.Info)
	}
	s.mu.Unlock()
	sort.Slice(list, func(i, j int) bool { return list[i]["id"].(string) > list[j]["id"].(string) })
	writeJSON(w, 200, list)
}

func (s *Server) createSession(w http.ResponseWriter, r *http.Request) {
	var body obj
	_ = json.NewDecoder(r.Body).Decode(&body)
	if _, has := body["permission"]; has && s.NoRules {
		writeJSON(w, 400, obj{"name": "BadRequest", "data": obj{"message": "unknown key: permission"}})
		return
	}
	s.mu.Lock()
	id := s.id("ses")
	title, _ := body["title"].(string)
	if title == "" {
		title = "New session - " + time.Now().UTC().Format(time.RFC3339)
	}
	info := obj{"id": id, "title": title, "version": "1.19.3-demo", "projectID": "demo", "directory": "/workspace",
		"time": obj{"created": now(), "updated": now()}}
	if parent, _ := body["parentID"].(string); parent != "" {
		info["parentID"] = parent
	}
	// A session's own permission rules are kept and given back, as OpenCode
	// does. The fake's turns are scripted and do not read them.
	if rules, _ := body["permission"].([]any); len(rules) > 0 {
		info["permission"] = rules
	}
	s.sessions[id] = &fsession{Info: info}
	s.publish("session.created", obj{"info": info})
	s.save()
	s.mu.Unlock()
	writeJSON(w, 200, info)
}

func (s *Server) find(w http.ResponseWriter, r *http.Request) *fsession {
	sess := s.sessions[r.PathValue("id")]
	if sess == nil {
		writeJSON(w, 404, obj{"name": "NotFoundError", "data": obj{"message": "Session not found: " + r.PathValue("id")}})
	}
	return sess
}

func (s *Server) getSession(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sess := s.find(w, r); sess != nil {
		writeJSON(w, 200, sess.Info)
	}
}

func (s *Server) patchSession(w http.ResponseWriter, r *http.Request) {
	var body obj
	_ = json.NewDecoder(r.Body).Decode(&body)
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.find(w, r)
	if sess == nil {
		return
	}
	if title, _ := body["title"].(string); title != "" {
		sess.Info["title"] = title
		sess.Info["time"].(obj)["updated"] = now()
		s.publish("session.updated", obj{"info": sess.Info})
		s.save()
	}
	if meta, ok := body["metadata"].(map[string]any); ok {
		sess.Info["metadata"] = meta
		s.save()
	}
	// More rules of its own, after those it has, as OpenCode takes them:
	// none is taken away, and an empty list changes nothing.
	if rules, _ := body["permission"].([]any); len(rules) > 0 && !s.NoRules {
		had, _ := sess.Info["permission"].([]any)
		sess.Info["permission"] = append(had, rules...)
		s.save()
	}
	writeJSON(w, 200, sess.Info)
}

func (s *Server) deleteSession(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.find(w, r)
	if sess == nil {
		return
	}
	if sess.cancel != nil {
		sess.cancel()
	}
	delete(s.sessions, r.PathValue("id"))
	s.publish("session.deleted", obj{"info": sess.Info})
	s.save()
	writeJSON(w, 200, true)
}

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	out := obj{}
	for id, sess := range s.sessions {
		if sess.busy {
			out[id] = obj{"type": "busy"}
		}
	}
	s.mu.Unlock()
	writeJSON(w, 200, out)
}

func (s *Server) messages(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.find(w, r)
	if sess == nil {
		return
	}
	list := sess.Messages
	if list == nil {
		list = []*fmessage{}
	}
	writeJSON(w, 200, list)
}

func (s *Server) pendingPermissions(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	list := []obj{}
	for _, a := range s.waiting {
		list = append(list, a.info)
	}
	s.mu.Unlock()
	writeJSON(w, 200, list)
}

func (s *Server) replyPermission(w http.ResponseWriter, r *http.Request) {
	var body obj
	_ = json.NewDecoder(r.Body).Decode(&body)
	response, _ := body["response"].(string)
	s.mu.Lock()
	a := s.waiting[r.PathValue("pid")]
	delete(s.waiting, r.PathValue("pid"))
	if a != nil {
		// As OpenCode 1.19.6 keeps it: with the server and not with the
		// conversation, so the next command of that kind runs unasked in any
		// of them.
		if response == "always" {
			patterns, _ := a.info["always"].([]string)
			s.always = append(s.always, patterns...)
		}
		s.publish("permission.replied", obj{"sessionID": r.PathValue("id"), "requestID": r.PathValue("pid"), "reply": response})
	}
	s.mu.Unlock()
	if a == nil {
		writeJSON(w, 404, obj{"name": "NotFoundError", "data": obj{"message": "Permission request not found"}})
		return
	}
	a.reply <- response
	writeJSON(w, 200, true)
}

func (s *Server) pendingQuestions(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	list := []obj{}
	for _, q := range s.asking {
		list = append(list, q.info)
	}
	s.mu.Unlock()
	sort.Slice(list, func(i, j int) bool { return list[i]["id"].(string) < list[j]["id"].(string) })
	writeJSON(w, 200, list)
}

// replyQuestion serves both /reply and /reject.
func (s *Server) replyQuestion(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Answers [][]string `json:"answers"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	id := r.PathValue("qid")
	rejected := strings.HasSuffix(r.URL.Path, "/reject")
	s.mu.Lock()
	q := s.asking[id]
	delete(s.asking, id)
	if q != nil {
		if rejected {
			s.publish("question.rejected", obj{"sessionID": q.info["sessionID"], "requestID": id})
		} else {
			s.publish("question.replied", obj{"sessionID": q.info["sessionID"], "requestID": id, "answers": body.Answers})
		}
	}
	s.mu.Unlock()
	if q == nil {
		writeJSON(w, 404, obj{"name": "NotFoundError", "data": obj{"message": "Question request not found: " + id}})
		return
	}
	if rejected {
		q.reply <- nil
	} else {
		if body.Answers == nil {
			body.Answers = [][]string{}
		}
		q.reply <- body.Answers
	}
	writeJSON(w, 200, true)
}

func (s *Server) abort(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	sess := s.find(w, r)
	if sess == nil {
		s.mu.Unlock()
		return
	}
	cancel := sess.cancel
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	writeJSON(w, 200, true)
}

// promptParts is the text parts of a message as they were sent, synthetic
// ones and their metadata too, and what the user wrote in them.
func promptParts(body obj) (parts []obj, text string) {
	list, _ := body["parts"].([]any)
	var texts []string
	for _, p := range list {
		m, ok := p.(obj)
		if !ok || m["type"] != "text" {
			continue
		}
		t, _ := m["text"].(string)
		if t == "" {
			continue
		}
		part := obj{"type": "text", "text": t}
		for _, key := range []string{"synthetic", "metadata"} {
			if v, ok := m[key]; ok {
				part[key] = v
			}
		}
		parts = append(parts, part)
		if synthetic, _ := m["synthetic"].(bool); !synthetic {
			texts = append(texts, t)
		}
	}
	return parts, strings.Join(texts, "\n")
}

func (s *Server) prompt(w http.ResponseWriter, r *http.Request) {
	var body obj
	_ = json.NewDecoder(r.Body).Decode(&body)
	s.mu.Lock()
	sess := s.find(w, r)
	s.mu.Unlock()
	if sess == nil {
		return
	}
	parts, text := promptParts(body)
	if text == "" {
		writeJSON(w, 400, obj{"name": "BadRequest", "data": obj{"message": "parts: expected a text part"}})
		return
	}
	model, _ := body["model"].(obj)
	if agent, _ := body["agent"].(string); agent != "" {
		model = withAgent(model, agent)
	}
	variant, _ := body["variant"].(string)
	go s.turn(r.PathValue("id"), parts, text, model, variant)
	w.WriteHeader(204)
}

func (s *Server) command(w http.ResponseWriter, r *http.Request) {
	var body obj
	_ = json.NewDecoder(r.Body).Decode(&body)
	s.mu.Lock()
	sess := s.find(w, r)
	s.mu.Unlock()
	if sess == nil {
		return
	}
	name, _ := body["command"].(string)
	args, _ := body["arguments"].(string)
	template, known := s.commandTemplate(name)
	if !known {
		writeJSON(w, 400, obj{"name": "BadRequest", "data": obj{"message": "Command not found: " + name}})
		return
	}
	var model obj
	if ref, _ := body["model"].(string); ref != "" {
		if provider, id, ok := strings.Cut(ref, "/"); ok {
			model = obj{"providerID": provider, "modelID": id}
		}
	}
	variant, _ := body["variant"].(string)
	// As the real server does, the message is the template with the words
	// put in ($ARGUMENTS, else after it), and the answer comes only when the
	// whole turn is over.
	text := template
	if strings.Contains(text, "$ARGUMENTS") {
		text = strings.ReplaceAll(text, "$ARGUMENTS", args)
	} else if strings.TrimSpace(args) != "" {
		text += "\n\n" + args
	}
	if text = strings.TrimSpace(text); text == "" {
		text = "/" + name + " " + args
	}
	if agent, _ := body["agent"].(string); agent != "" {
		model = withAgent(model, agent)
	}
	s.turn(r.PathValue("id"), []obj{{"type": "text", "text": text}}, "/"+name+" "+args, model, variant)
	writeJSON(w, 200, obj{})
}

// save writes the conversations to StatePath. The caller holds the lock.
func (s *Server) save() {
	if s.StatePath == "" {
		return
	}
	data, err := json.Marshal(s.sessions)
	if err != nil {
		return
	}
	tmp := s.StatePath + ".tmp"
	if os.WriteFile(tmp, data, 0o600) != nil {
		return
	}
	// On Windows the file cannot be replaced while a test reads it: try
	// again for a moment, or the turn is not kept until something else is.
	for try := 0; os.Rename(tmp, s.StatePath) != nil && try < 50; try++ {
		time.Sleep(10 * time.Millisecond)
	}
}

// Load reads the conversations a previous run saved to StatePath.
func (s *Server) Load() {
	data, err := os.ReadFile(s.StatePath)
	if err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	loaded := map[string]*fsession{}
	if json.Unmarshal(data, &loaded) != nil {
		return
	}
	for id, sess := range loaded {
		if sess != nil && sess.Info != nil {
			if t, ok := sess.Info["time"].(obj); !ok || t == nil {
				sess.Info["time"] = obj{"created": now(), "updated": now()}
			}
			s.sessions[id] = sess
		}
	}
}
