package fakeopencode

import (
	"context"
	"strconv"
	"strings"
	"time"
	"unicode"

	"engineering-flow-platform-spark/internal/hosttools"
)

// run is one scripted turn: the assistant message being written.
type run struct {
	s         *Server
	ctx       context.Context
	sessionID string
	msg       *fmessage
	zh        bool
	hant      bool   // the user wrote Traditional Chinese
	feedback  string // why the last request was refused, when it was told
}

func (r *run) messageID() string { return r.msg.Info["id"].(string) }

// pause waits n chunks' worth of time; false means the turn was stopped.
func (r *run) pause(n int) bool {
	select {
	case <-r.ctx.Done():
		return false
	case <-time.After(time.Duration(n) * r.s.Pace):
		return true
	}
}

// retry stands for a model that pushes back (a rate limit, an overload), as
// OpenCode reports it: a call that failed says that it is being retried,
// why and when; the turn waits, and is busy again while the call is made
// once more. The last of them goes through. false means the turn was
// stopped.
func (r *run) retry(message string, attempts int) bool {
	status := func(status obj) {
		r.s.mu.Lock()
		r.s.publish("session.status", obj{"sessionID": r.sessionID, "status": status})
		r.s.mu.Unlock()
	}
	for attempt := 1; attempt <= attempts; attempt++ {
		status(obj{"type": "retry", "attempt": attempt, "message": message, "next": time.Now().Add(40 * r.s.Pace).UnixMilli()})
		if !r.pause(40) {
			return false
		}
		status(obj{"type": "busy"})
		if !r.pause(4) { // the call takes a moment to fail again, or to answer
			return false
		}
	}
	return true
}

func (r *run) addPart(part obj) obj {
	r.s.mu.Lock()
	part["id"] = r.s.id("prt")
	part["sessionID"] = r.sessionID
	part["messageID"] = r.messageID()
	r.msg.Parts = append(r.msg.Parts, part)
	r.s.publish("message.part.updated", obj{"part": clone(part)})
	r.s.mu.Unlock()
	return part
}

func (r *run) update(part obj, change func()) {
	r.s.mu.Lock()
	change()
	r.s.publish("message.part.updated", obj{"part": clone(part)})
	r.s.mu.Unlock()
}

func clone(m obj) obj {
	out := obj{}
	for k, v := range m {
		if inner, ok := v.(obj); ok {
			v = clone(inner)
		}
		out[k] = v
	}
	return out
}

// stream writes a text or reasoning part a few characters at a time.
func (r *run) stream(kind, text string) bool {
	part := r.addPart(obj{"type": kind, "text": "", "time": obj{"start": now()}})
	for _, chunk := range chunks(text) {
		if !r.pause(1) {
			return false
		}
		r.s.mu.Lock()
		part["text"] = part["text"].(string) + chunk
		r.s.publish("message.part.delta", obj{"sessionID": r.sessionID, "messageID": r.messageID(),
			"partID": part["id"], "field": "text", "delta": chunk})
		r.s.mu.Unlock()
	}
	r.update(part, func() { part["time"] = obj{"start": part["time"].(obj)["start"], "end": now()} })
	return true
}

func chunks(text string) []string {
	runes := []rune(text)
	var out []string
	for i := 0; i < len(runes); {
		n := 4
		if runes[i] > 0x2E80 { // CJK reads slower per character
			n = 2
		}
		if i+n > len(runes) {
			n = len(runes) - i
		}
		out = append(out, string(runes[i:i+n]))
		i += n
	}
	return out
}

// tool shows a tool call going from pending to running to done. ask, when not
// nil, is called while the tool is pending; returning false marks it rejected.
func (r *run) tool(name string, input obj, title, output string, ask func(callID string) bool) bool {
	callID := "call_" + strings.TrimPrefix(r.s.idLocked("c"), "c_")
	part := r.addPart(obj{"type": "tool", "tool": name, "callID": callID,
		"state": obj{"status": "pending", "input": obj{}, "raw": ""}})
	if !r.pause(6) {
		return false
	}
	start := now()
	r.update(part, func() {
		part["state"] = obj{"status": "running", "input": input, "title": title, "time": obj{"start": start}}
	})
	if ask != nil && !ask(callID) {
		r.update(part, func() {
			msg := "The user rejected permission to use this specific tool call."
			if r.feedback != "" {
				msg = "The user rejected permission to use this specific tool call with the following feedback: " + r.feedback
			}
			part["state"] = obj{"status": "error", "input": input, "error": msg,
				"time": obj{"start": start, "end": now()}}
		})
		return r.ctx.Err() == nil
	}
	if !r.pause(14) {
		return false
	}
	r.update(part, func() {
		part["state"] = obj{"status": "completed", "input": input, "title": title, "output": output,
			"metadata": obj{}, "time": obj{"start": start, "end": now()}}
	})
	return true
}

// hostTool runs one of the tools Spark carries out on the member's PC,
// the way the sandbox's commands ask for it, and shows it as a shell call.
// It returns what the tool printed and whether it succeeded.
func (r *run) hostTool(description string, argv ...string) (output string, succeeded, going bool) {
	command := strings.Join(argv, " ")
	input := obj{"command": command, "description": description}
	callID := "call_" + strings.TrimPrefix(r.s.idLocked("c"), "c_")
	part := r.addPart(obj{"type": "tool", "tool": "bash", "callID": callID,
		"state": obj{"status": "pending", "input": obj{}, "raw": ""}})
	if !r.pause(6) {
		return "", false, false
	}
	start := now()
	r.update(part, func() {
		part["state"] = obj{"status": "running", "input": input, "title": command, "time": obj{"start": start}}
	})
	exit := 127
	output = "efp: Spark is not answering."
	if r.s.HostFolder != "" {
		ctx, cancel := context.WithTimeout(r.ctx, time.Minute)
		asked := argv
		if len(asked) > 1 && asked[0] == hosttools.Entry {
			asked = asked[1:] // the shell's "efp <tool> ..." asks Spark for <tool>
		}
		answer, err := hosttools.Call(ctx, r.s.HostFolder, asked, "/workspace", nil)
		cancel()
		if err == nil {
			exit, output = answer.Exit, answer.Out+answer.Err
		}
	}
	if r.ctx.Err() != nil {
		return "", false, false
	}
	r.update(part, func() {
		part["state"] = obj{"status": "completed", "input": input, "title": command, "output": output,
			"metadata": obj{"exit": exit}, "time": obj{"start": start, "end": now()}}
	})
	return output, exit == 0, true
}

func (s *Server) idLocked(prefix string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.id(prefix)
}

// permission asks the user and waits; true means allowed. What was allowed
// "always" is not asked about again.
func (r *run) permission(tool, command, callID string) bool {
	r.s.mu.Lock()
	if action, ruled := r.s.decides(r.sessionID, tool, command); ruled && action != "ask" {
		r.s.mu.Unlock()
		return action == "allow"
	}
	for _, pattern := range r.s.always {
		kind, wild := strings.CutSuffix(pattern, " *")
		if command == pattern || wild && (command == kind || strings.HasPrefix(command, kind+" ")) {
			r.s.mu.Unlock()
			return true
		}
	}
	id := r.s.id("per")
	info := obj{"id": id, "sessionID": r.sessionID, "permission": tool, "patterns": []string{command},
		"metadata": obj{"command": command}, "always": []string{strings.SplitN(command, " ", 3)[0] + " *"},
		"tool": obj{"messageID": r.messageID(), "callID": callID}}
	a := &ask{info: info, reply: make(chan string, 1)}
	r.s.waiting[id] = a
	r.s.publish("permission.asked", info)
	r.s.mu.Unlock()
	select {
	case <-r.ctx.Done():
		r.s.mu.Lock()
		delete(r.s.waiting, id)
		r.s.mu.Unlock()
		return false
	case reply := <-a.reply:
		if feedback, ok := strings.CutPrefix(reply, "reject:"); ok {
			r.feedback = feedback
			return false
		}
		return reply != "reject"
	}
}

// question asks the user through the question tool and waits. answered is
// false when the user dismissed it, which ends the turn as it does on a real
// server; going is false when the turn was stopped meanwhile.
func (r *run) question(questions []obj) (answers [][]string, answered, going bool) {
	callID := "call_" + strings.TrimPrefix(r.s.idLocked("c"), "c_")
	input := obj{"questions": questions}
	start := now()
	part := r.addPart(obj{"type": "tool", "tool": "question", "callID": callID,
		"state": obj{"status": "running", "input": input, "time": obj{"start": start}}})

	r.s.mu.Lock()
	id := r.s.id("que")
	info := obj{"id": id, "sessionID": r.sessionID, "questions": questions,
		"tool": obj{"messageID": r.messageID(), "callID": callID}}
	q := &quest{info: info, reply: make(chan [][]string, 1)}
	r.s.asking[id] = q
	r.s.publish("question.asked", info)
	r.s.mu.Unlock()

	select {
	case <-r.ctx.Done():
		// A stopped turn takes its question with it and says nothing of it,
		// as on a real server: the app has to notice by itself.
		r.s.mu.Lock()
		delete(r.s.asking, id)
		r.s.mu.Unlock()
		return nil, false, false
	case answers = <-q.reply:
	}
	if answers == nil {
		r.update(part, func() {
			part["state"] = obj{"status": "error", "input": input, "error": "The user dismissed this question",
				"time": obj{"start": start, "end": now()}}
		})
		return nil, false, true
	}
	var said []string
	for i, question := range questions {
		answer := "Unanswered"
		if i < len(answers) && len(answers[i]) > 0 {
			answer = strings.Join(answers[i], ", ")
		}
		text, _ := question["question"].(string)
		said = append(said, `"`+text+`"="`+answer+`"`)
	}
	title := "Asked " + strconv.Itoa(len(questions)) + " question"
	if len(questions) != 1 {
		title += "s"
	}
	r.update(part, func() {
		part["state"] = obj{"status": "completed", "input": input, "title": title,
			"output":   "User has answered your questions: " + strings.Join(said, ", ") + ". You can now continue with the user's answers in mind.",
			"metadata": obj{"answers": answers}, "time": obj{"start": start, "end": now()}}
	})
	return answers, true, true
}

func hasCJK(text string) bool {
	for _, c := range text {
		if unicode.Is(unicode.Han, c) {
			return true
		}
	}
	return false
}

func mentions(text string, words ...string) bool {
	lower := strings.ToLower(text)
	for _, w := range words {
		if strings.Contains(lower, w) {
			return true
		}
	}
	return false
}

func short(text string, max int) string {
	text = strings.Join(strings.Fields(text), " ")
	runes := []rune(text)
	if len(runes) > max {
		return string(runes[:max]) + "…"
	}
	return text
}

// turn plays one user message and its scripted reply. parts are the
// message's text parts as they were sent; text is what the user wrote, which
// the script reads. variant is the thinking level asked for, "" for the
// model's default; both messages record it, as OpenCode's do.
//
// A message sent while the conversation is busy is kept at once, as OpenCode
// keeps it, and the turn that runs answers it when it has finished what it
// was doing; a stopped turn leaves it unanswered.
func (s *Server) turn(sessionID string, parts []obj, text string, model obj, variant string) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	s.mu.Lock()
	sess := s.sessions[sessionID]
	if sess == nil {
		s.mu.Unlock()
		return
	}
	if sess.busy {
		user := s.userMessage(sess, sessionID, parts, model, variant)
		sess.steer = append(sess.steer, steered{text: text, user: user})
		s.save()
		s.mu.Unlock()
		return
	}
	sess.busy, sess.cancel = true, cancel
	s.dropReverted(sess)
	first := len(sess.Messages) == 0
	user := s.userMessage(sess, sessionID, parts, model, variant)
	s.publish("session.status", obj{"sessionID": sessionID, "status": obj{"type": "busy"}})
	s.mu.Unlock()

	title := text // a new conversation is named after what was asked first
	for {
		failure := s.reply(ctx, sess, sessionID, user, text)
		s.mu.Lock()
		next := sess.steer
		sess.steer = nil
		if ctx.Err() != nil || failure != "" || len(next) == 0 {
			// As OpenCode does: only a conversation still called by its default
			// name is named after it; one named beforehand (a scheduled run) keeps its name.
			if old, _ := sess.Info["title"].(string); first && strings.HasPrefix(old, "New session - ") {
				sess.Info["title"] = short(title, 36)
			}
			sess.Info["time"].(obj)["updated"] = now()
			s.publish("session.updated", obj{"info": clone(sess.Info)})
			sess.busy, sess.cancel = false, nil
			s.publish("session.status", obj{"sessionID": sessionID, "status": obj{"type": "idle"}})
			s.publish("session.idle", obj{"sessionID": sessionID})
			s.save()
			s.mu.Unlock()
			return
		}
		// What came in meanwhile is answered next, as one.
		said := make([]string, 0, len(next))
		for _, m := range next {
			said = append(said, m.text)
		}
		user, text = next[len(next)-1].user, strings.Join(said, "\n")
		s.mu.Unlock()
	}
}

// steered is a message that came in while a turn ran.
type steered struct {
	text string
	user *fmessage
}

// userMessage records what the user sent. The caller holds the lock.
func (s *Server) userMessage(sess *fsession, sessionID string, parts []obj, model obj, variant string) *fmessage {
	agent, _ := model["agent"].(string)
	if agent == "" {
		agent = "build"
	}
	if model["providerID"] == nil {
		model = obj{"providerID": "google-vertex", "modelID": "gemini-3.7-flash"}
	}
	model = obj{"providerID": model["providerID"], "modelID": model["modelID"]}
	if variant != "" {
		model["variant"] = variant
	}
	user := &fmessage{Info: obj{"id": s.id("msg"), "sessionID": sessionID, "role": "user", "agent": agent,
		"model": model, "time": obj{"created": now()}}}
	user.Parts = []obj{}
	for _, p := range parts {
		part := clone(p)
		part["id"], part["sessionID"], part["messageID"] = s.id("prt"), sessionID, user.Info["id"]
		user.Parts = append(user.Parts, part)
	}
	sess.Messages = append(sess.Messages, user)
	s.publish("message.updated", obj{"info": clone(user.Info)})
	for _, part := range user.Parts {
		s.publish("message.part.updated", obj{"part": clone(part)})
	}
	return user
}

// reply plays the scripted answer to user's text. It returns the failure the
// script ended in, "" when it did not.
func (s *Server) reply(ctx context.Context, sess *fsession, sessionID string, user *fmessage, text string) string {
	s.mu.Lock()
	model := user.Info["model"].(obj)
	variant, _ := model["variant"].(string)
	msg := &fmessage{Info: obj{"id": s.id("msg"), "sessionID": sessionID, "role": "assistant", "parentID": user.Info["id"],
		"providerID": model["providerID"], "modelID": model["modelID"], "mode": "build", "agent": "build",
		"cost": 0, "tokens": obj{"input": 0, "output": 0, "reasoning": 0}, "time": obj{"created": now()}}, Parts: []obj{}}
	if variant != "" {
		msg.Info["variant"] = variant
	}
	// What the conversation so far costs the model: it grows with each message.
	before := len(sess.Messages)
	refused := s.refuses(modelOf(model), sess.Messages)
	sess.Messages = append(sess.Messages, msg)
	s.publish("message.updated", obj{"info": clone(msg.Info)})
	s.mu.Unlock()

	r := &run{s: s, ctx: ctx, sessionID: sessionID, msg: msg, zh: hasCJK(text), hant: traditional(text)}
	r.addPart(obj{"type": "step-start"}) // a part the UI does not show
	failure := copilotRefusal
	if !refused {
		failure = r.play(text)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	msg.Info["time"].(obj)["completed"] = now()
	switch {
	case ctx.Err() != nil:
		msg.Info["error"] = obj{"name": "MessageAbortedError", "data": obj{"message": "The operation was aborted."}}
	case failure != "":
		msg.Info["error"] = obj{"name": "APIError", "data": obj{"message": failure}}
		s.publish("session.error", obj{"sessionID": sessionID, "error": msg.Info["error"]})
	default:
		msg.Info["cost"] = 0.0042
		msg.Info["tokens"] = obj{"input": 5210, "output": 386, "reasoning": 92,
			"cache": obj{"read": 18400 * before, "write": 0}}
	}
	s.publish("message.updated", obj{"info": clone(msg.Info)})
	return failure
}

// compact writes the summary that stands in for a conversation so far.
func (s *Server) compact(sessionID string, model obj) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	s.mu.Lock()
	sess := s.sessions[sessionID]
	if sess == nil || sess.busy {
		s.mu.Unlock()
		return
	}
	sess.busy, sess.cancel = true, cancel
	s.dropReverted(sess)
	turns, zh, hant := 0, false, false
	for _, m := range sess.Messages {
		if m.Info["role"] != "user" {
			continue
		}
		turns++
		for _, p := range m.Parts {
			text, _ := p["text"].(string)
			zh, hant = zh || hasCJK(text), hant || traditional(text)
		}
	}
	s.publish("session.status", obj{"sessionID": sessionID, "status": obj{"type": "busy"}})
	msg := &fmessage{Info: obj{"id": s.id("msg"), "sessionID": sessionID, "role": "assistant", "summary": true,
		"providerID": model["providerID"], "modelID": model["modelID"], "mode": "compaction", "agent": "compaction",
		"cost": 0, "tokens": obj{"input": 0, "output": 0, "reasoning": 0}, "time": obj{"created": now()}}, Parts: []obj{}}
	sess.Messages = append(sess.Messages, msg)
	s.publish("message.updated", obj{"info": clone(msg.Info)})
	s.mu.Unlock()

	r := &run{s: s, ctx: ctx, sessionID: sessionID, msg: msg, zh: zh, hant: hant}
	r.stream("text", r.say(
		"## 到目前为止\n\n这段对话共有 "+strconv.Itoa(turns)+" 轮提问。这是演示模式下的摘要：真实的助手会在这里写下目标、已完成的工作和下一步。",
		"## 到目前為止\n\n這段對話共有 "+strconv.Itoa(turns)+" 輪提問。這是示範模式下的摘要：真實的助手會在這裏寫下目標、已完成的工作和下一步。",
		"## So far\n\nThis conversation has "+strconv.Itoa(turns)+" requests. This is the demo's summary: a real assistant writes the goal, the work done and the next steps here.",
	))

	s.mu.Lock()
	msg.Info["time"].(obj)["completed"] = now()
	if ctx.Err() != nil {
		msg.Info["error"] = obj{"name": "MessageAbortedError", "data": obj{"message": "The operation was aborted."}}
	}
	s.publish("message.updated", obj{"info": clone(msg.Info)})
	sess.Info["time"].(obj)["updated"] = now()
	s.publish("session.updated", obj{"info": clone(sess.Info)})
	sess.busy, sess.cancel = false, nil
	s.publish("session.status", obj{"sessionID": sessionID, "status": obj{"type": "idle"}})
	s.publish("session.idle", obj{"sessionID": sessionID})
	s.save()
	s.mu.Unlock()
}
