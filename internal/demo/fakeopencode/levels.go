package fakeopencode

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
)

// What the fake does for Spark's permission levels: it gives each agent's own
// rules, keeps a session's metadata, runs the judge's short exchange, and,
// for a session Spark has given a level, decides as OpenCode does whether a
// command asks.

// agents answers GET /agent: the build and plan agents with rules that allow
// everything but the commands BaseAsks names, which ask.
func (s *Server) agents(w http.ResponseWriter, r *http.Request) {
	rules := []obj{{"permission": "*", "pattern": "*", "action": "allow"}}
	for _, p := range s.BaseAsks {
		rules = append(rules, obj{"permission": "bash", "pattern": p, "action": "ask"})
	}
	plan := append(append([]obj{}, rules...), obj{"permission": "edit", "pattern": "*", "action": "deny"},
		obj{"permission": "edit", "pattern": ".opencode/plans/*.md", "action": "allow"})
	writeJSON(w, 200, []obj{{"name": "build", "mode": "primary", "permission": rules}, {"name": "plan", "mode": "primary", "permission": plan}})
}

var judgeSays = regexp.MustCompile(`judge-says-(allow|block|ask|nothing)`)

// message answers POST /session/{id}/message for the judge's agent: its
// answer is what the member's newest words name as judge-says-allow, -block, -ask
// or -nothing (no answer at all); "ask" when they name none.
func (s *Server) message(w http.ResponseWriter, r *http.Request) {
	var body obj
	_ = json.NewDecoder(r.Body).Decode(&body)
	if agent, _ := body["agent"].(string); agent != "spark-judge" {
		writeJSON(w, 400, obj{"name": "BadRequest", "data": obj{"message": "the fake answers only the judge here"}})
		return
	}
	text := ""
	if parts, _ := body["parts"].([]any); len(parts) > 0 {
		text, _ = parts[0].(map[string]any)["text"].(string)
	}
	decision := "ask"
	if all := judgeSays.FindAllStringSubmatch(text, -1); len(all) > 0 {
		decision = all[len(all)-1][1] // the member's newest words
	}
	reply := `{"decision":"` + decision + `","reason":"the fake judge read ` + decision + `"}`
	if decision == "nothing" {
		reply = "I cannot tell."
	}
	s.mu.Lock()
	s.judged = append(s.judged, text)
	s.mu.Unlock()
	writeJSON(w, 200, obj{"info": obj{"id": s.idLocked("msg"), "role": "assistant", "sessionID": r.PathValue("id")},
		"parts": []obj{{"id": s.idLocked("prt"), "type": "text", "text": reply}}})
}

// judgedInputs answers GET /fake/judged: what the judge was given to read.
func (s *Server) judgedInputs(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	list := append([]string{}, s.judged...)
	s.mu.Unlock()
	writeJSON(w, 200, list)
}

// replyPermissionV2 answers POST /permission/{pid}/reply, OpenCode's newer
// form, which carries the reason of a refusal: the fake shows it in the tool's
// error, as OpenCode tells the agent.
func (s *Server) replyPermissionV2(w http.ResponseWriter, r *http.Request) {
	var body obj
	_ = json.NewDecoder(r.Body).Decode(&body)
	reply, _ := body["reply"].(string)
	message, _ := body["message"].(string)
	s.mu.Lock()
	a := s.waiting[r.PathValue("pid")]
	delete(s.waiting, r.PathValue("pid"))
	if a != nil {
		if reply == "always" {
			patterns, _ := a.info["always"].([]string)
			s.always = append(s.always, patterns...)
		}
		s.publish("permission.replied", obj{"sessionID": a.info["sessionID"], "requestID": r.PathValue("pid"), "reply": reply})
	}
	s.mu.Unlock()
	if a == nil {
		writeJSON(w, 404, obj{"name": "NotFoundError", "data": obj{"message": "Permission request not found"}})
		return
	}
	if reply == "reject" && message != "" {
		reply = "reject:" + message
	}
	a.reply <- reply
	writeJSON(w, 200, true)
}

// decides says what OpenCode would do for a command in a session that Spark
// has given a level: "allow", "deny" or "ask". ruled is false for any other
// session, which the fake asks about as it always has.
func (s *Server) decides(sessionID, tool, command string) (action string, ruled bool) {
	sess := s.sessions[sessionID]
	if sess == nil {
		return "", false
	}
	meta, _ := sess.Info["metadata"].(map[string]any)
	if spark, _ := meta["spark"].(map[string]any); spark == nil || spark["level"] == nil {
		return "", false
	}
	action = "ask"
	match := func(permission, pattern, a string) {
		if wildcard(tool, permission) && wildcard(command, pattern) {
			action = a
		}
	}
	match("*", "*", "allow")
	for _, p := range s.BaseAsks {
		match("bash", p, "ask")
	}
	rules, _ := sess.Info["permission"].([]any)
	for _, item := range rules {
		rule, _ := item.(map[string]any)
		permission, _ := rule["permission"].(string)
		pattern, _ := rule["pattern"].(string)
		a, _ := rule["action"].(string)
		match(permission, pattern, a)
	}
	return action, true
}

// wildcard is OpenCode's match, as chat.Wildcard has it.
func wildcard(s, pattern string) bool {
	s = strings.ReplaceAll(s, `\`, "/")
	var b strings.Builder
	for _, r := range strings.ReplaceAll(pattern, `\`, "/") {
		switch r {
		case '*':
			b.WriteString(".*")
		case '?':
			b.WriteString(".")
		default:
			b.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	expr := b.String()
	if rest, ok := strings.CutSuffix(expr, " .*"); ok {
		expr = rest + "( .*)?"
	}
	re, err := regexp.Compile("(?si)^" + expr + "$")
	return err == nil && re.MatchString(s)
}

// withAgent carries the agent a message was sent to along with its model, to
// the user message the turn records.
func withAgent(model obj, agent string) obj {
	out := obj{"agent": agent}
	for k, v := range model {
		out[k] = v
	}
	return out
}
