package fakeopencode

import (
	"context"
	"strings"
	"time"
	"unicode"
)

// run is one scripted turn: the assistant message being written.
type run struct {
	s         *Server
	ctx       context.Context
	sessionID string
	msg       *fmessage
	zh        bool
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
			part["state"] = obj{"status": "error", "input": input, "error": "The user rejected permission to use this specific tool call.",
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

func (s *Server) idLocked(prefix string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.id(prefix)
}

// permission asks the user and waits; true means allowed.
func (r *run) permission(tool, command, callID string) bool {
	r.s.mu.Lock()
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
		return reply != "reject"
	}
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

// turn plays one user message and its scripted reply.
func (s *Server) turn(sessionID, text string, model obj) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	s.mu.Lock()
	sess := s.sessions[sessionID]
	if sess == nil || sess.busy {
		s.mu.Unlock()
		return
	}
	sess.busy, sess.cancel = true, cancel
	first := len(sess.Messages) == 0
	if model == nil {
		model = obj{"providerID": "google-vertex", "modelID": "gemini-3.7-flash"}
	}

	user := &fmessage{Info: obj{"id": s.id("msg"), "sessionID": sessionID, "role": "user", "agent": "build",
		"model": model, "time": obj{"created": now()}}}
	userPart := obj{"id": s.id("prt"), "sessionID": sessionID, "messageID": user.Info["id"], "type": "text", "text": text}
	user.Parts = []obj{userPart}
	sess.Messages = append(sess.Messages, user)
	s.publish("message.updated", obj{"info": clone(user.Info)})
	s.publish("message.part.updated", obj{"part": clone(userPart)})
	s.publish("session.status", obj{"sessionID": sessionID, "status": obj{"type": "busy"}})

	msg := &fmessage{Info: obj{"id": s.id("msg"), "sessionID": sessionID, "role": "assistant", "parentID": user.Info["id"],
		"providerID": model["providerID"], "modelID": model["modelID"], "mode": "build", "agent": "build",
		"cost": 0, "tokens": obj{"input": 0, "output": 0, "reasoning": 0}, "time": obj{"created": now()}}, Parts: []obj{}}
	sess.Messages = append(sess.Messages, msg)
	s.publish("message.updated", obj{"info": clone(msg.Info)})
	s.mu.Unlock()

	r := &run{s: s, ctx: ctx, sessionID: sessionID, msg: msg, zh: hasCJK(text)}
	r.addPart(obj{"type": "step-start"}) // a part the UI does not show
	failure := r.play(text)

	s.mu.Lock()
	msg.Info["time"].(obj)["completed"] = now()
	switch {
	case ctx.Err() != nil:
		msg.Info["error"] = obj{"name": "MessageAbortedError", "data": obj{"message": "The operation was aborted."}}
	case failure != "":
		msg.Info["error"] = obj{"name": "APIError", "data": obj{"message": failure}}
		s.publish("session.error", obj{"sessionID": sessionID, "error": msg.Info["error"]})
	default:
		msg.Info["cost"] = 0.0042
		msg.Info["tokens"] = obj{"input": 5210, "output": 386, "reasoning": 92}
	}
	s.publish("message.updated", obj{"info": clone(msg.Info)})
	if first {
		sess.Info["title"] = short(text, 36)
	}
	sess.Info["time"].(obj)["updated"] = now()
	s.publish("session.updated", obj{"info": clone(sess.Info)})
	sess.busy, sess.cancel = false, nil
	s.publish("session.status", obj{"sessionID": sessionID, "status": obj{"type": "idle"}})
	s.publish("session.idle", obj{"sessionID": sessionID})
	s.save()
	s.mu.Unlock()
}

// play picks a script from what the user wrote. It returns an error text for
// the turn that is scripted to fail.
func (r *run) play(text string) string {
	say := func(zh, en string) string {
		if r.zh {
			return zh
		}
		return en
	}
	switch {
	case mentions(text, "模拟错误", "simulate error"):
		if r.stream("reasoning", say("用户想看出错时的样子。", "The user wants to see what a failure looks like.")) {
			r.pause(10)
		}
		return say("模型服务返回 503：上游暂时不可用（这是演示模式里预设的错误）。",
			"The model service answered 503: upstream unavailable (a scripted error of the demo mode).")

	case strings.HasPrefix(strings.TrimSpace(text), "/"):
		name := strings.Fields(strings.TrimPrefix(strings.TrimSpace(text), "/"))[0]
		_ = r.stream("reasoning", say("这是一个技能调用，先读技能说明再动手。", "This is a skill call. Read the skill first, then act.")) &&
			r.tool("skill", obj{"name": name}, name, "Loaded skill: "+name, nil) &&
			r.tool("read", obj{"filePath": "/workspace/README.md"}, "README.md", "# Demo project\n\nA small service used by the demo mode.\n", nil) &&
			r.stream("text", say(
				"已按技能 **"+name+"** 的步骤处理完。\n\n1. 读取了技能说明\n2. 查看了项目里的 `README.md`\n3. 下面是结果\n\n> 这是演示模式的预设回答；接上真实沙盒后，这里是技能的实际输出。\n",
				"Done, following the steps of the **"+name+"** skill.\n\n1. Read the skill\n2. Looked at `README.md` in the project\n3. The result is below\n\n> This is a scripted answer of the demo mode; with a real sandbox this is the skill's own output.\n"))

	case mentions(text, "push", "commit", "推送", "提交", "许可", "permission"):
		command := "git push origin HEAD"
		allowed := false
		ok := r.stream("reasoning", say("推送会改动远端仓库，按策略要先问用户。", "Pushing changes the remote, so policy says to ask first.")) &&
			r.tool("bash", obj{"command": "git status --short", "description": "Show changed files"}, "git status --short",
				" M src/server.go\n M src/server_test.go\n", nil) &&
			r.tool("bash", obj{"command": command, "description": "Push the current branch"}, command,
				"To github.example.com:demo/project.git\n   3f2a1c9..8d4e7b0  HEAD -> feature/demo\n",
				func(callID string) bool { allowed = r.permission("bash", command, callID); return allowed })
		if ok && allowed {
			r.stream("text", say("已推送当前分支。\n\n- 改动文件：`src/server.go`、`src/server_test.go`\n- 远端分支：`feature/demo`\n",
				"Pushed the current branch.\n\n- Changed files: `src/server.go`, `src/server_test.go`\n- Remote branch: `feature/demo`\n"))
		} else if ok {
			r.stream("text", say("好的，没有推送。改动还留在本地，需要时再告诉我。",
				"Understood, nothing was pushed. The changes are still local; tell me when you want them pushed."))
		}

	case mentions(text, "jira", "confluence", "工单", "ticket"):
		_ = r.stream("reasoning", say("通过 MCP 查 Jira，不直接访问站点。", "Query Jira through MCP, not the site itself.")) &&
			r.tool("mcp-jira_search", obj{"query": "project = DEMO AND status != Done ORDER BY updated DESC"}, "Search Jira",
				`[{"key":"DEMO-128","summary":"Login page times out behind the proxy","status":"In Progress"},{"key":"DEMO-131","summary":"Nightly export misses the last hour","status":"To Do"},{"key":"DEMO-140","summary":"Upgrade the build image","status":"In Review"}]`, nil) &&
			r.stream("text", say(
				"找到 3 个未完成的工单：\n\n| 工单 | 标题 | 状态 |\n|---|---|---|\n| DEMO-128 | 登录页在代理后超时 | 进行中 |\n| DEMO-131 | 夜间导出漏掉最后一小时 | 待办 |\n| DEMO-140 | 升级构建镜像 | 评审中 |\n\n要我先看哪一个？\n",
				"Three tickets are still open:\n\n| Ticket | Summary | Status |\n|---|---|---|\n| DEMO-128 | Login page times out behind the proxy | In Progress |\n| DEMO-131 | Nightly export misses the last hour | To Do |\n| DEMO-140 | Upgrade the build image | In Review |\n\nWhich one should I look at first?\n"))

	default:
		topic := short(text, 60)
		_ = r.stream("reasoning", say("先看一下项目里有什么，再回答。", "Look at what the project holds before answering.")) &&
			r.tool("bash", obj{"command": "ls -la", "description": "List the project folder"}, "ls -la",
				"total 24\ndrwxr-xr-x 5 agent agent 4096 Dec  3 09:12 .\n-rw-r--r-- 1 agent agent  812 Dec  3 09:10 README.md\ndrwxr-xr-x 3 agent agent 4096 Dec  3 09:10 src\n", nil) &&
			r.tool("read", obj{"filePath": "/workspace/README.md"}, "README.md", "# Demo project\n\nA small service used by the demo mode.\n", nil) &&
			r.stream("text", say(
				"这是演示模式的预设回答。你问的是：**"+topic+"**\n\n## 我做了什么\n\n- 列出了项目目录\n- 读了 `README.md`\n\n## 示例代码\n\n```go\nfunc Health(w http.ResponseWriter, r *http.Request) {\n\tw.WriteHeader(http.StatusOK)\n\tfmt.Fprintln(w, \"ok\")\n}\n```\n\n可以试试这些说法，看不同的界面效果：\n\n1. “帮我**提交**并推送” — 会弹出许可请求\n2. “查一下 **Jira** 工单” — 走 MCP 工具并返回表格\n3. “**模拟错误**” — 看出错时的提示\n4. 输入 `/` — 选择技能\n",
				"This is a scripted answer of the demo mode. You asked: **"+topic+"**\n\n## What I did\n\n- Listed the project folder\n- Read `README.md`\n\n## Sample code\n\n```go\nfunc Health(w http.ResponseWriter, r *http.Request) {\n\tw.WriteHeader(http.StatusOK)\n\tfmt.Fprintln(w, \"ok\")\n}\n```\n\nTry these to see other parts of the interface:\n\n1. \"**commit** and push this\" asks for permission\n2. \"look up the **Jira** tickets\" uses an MCP tool and answers with a table\n3. \"**simulate error**\" shows a failed turn\n4. Type `/` to pick a skill\n"))
	}
	return ""
}
