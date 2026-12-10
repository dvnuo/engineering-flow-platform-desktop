package opencode

import (
	"encoding/json"
	"sort"
	"strings"
	"testing"
)

func decode(t *testing.T, text string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(text), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestParseMessages(t *testing.T) {
	list := ParseMessages(decode(t, `[
	 {"info":{"id":"msg_1","sessionID":"ses_1","role":"user","time":{"created":10},"model":{"providerID":"p","modelID":"m"}},
	  "parts":[{"id":"prt_1","type":"text","text":"hi"},{"id":"prt_2","type":"text","text":"hidden","synthetic":true}]},
	 {"info":{"id":"msg_2","sessionID":"ses_1","role":"assistant","providerID":"p","modelID":"m","time":{"created":11,"completed":12},
	          "tokens":{"input":5,"output":7,"reasoning":1},"cost":0.5},
	  "parts":[{"id":"prt_3","type":"step-start"},
	           {"id":"prt_4","type":"reasoning","text":"think"},
	           {"id":"prt_5","type":"tool","tool":"bash","callID":"c1","state":{"status":"completed","title":"ls","input":{"command":"ls -la\nsecond line"},"output":"file"}},
	           {"id":"prt_6","type":"tool","tool":"read","state":{"status":"error","input":{"filePath":"/x"},"error":"no such file"}},
	           {"id":"prt_7","type":"text","text":"done"}]},
	 {"info":{"id":"msg_3","sessionID":"ses_1","role":"assistant","error":{"name":"APIError","data":{"message":"boom"}}},"parts":[]},
	 {"info":{"id":"msg_4","sessionID":"ses_1","role":"assistant","error":{"name":"MessageAbortedError","data":{"message":"aborted by user"}}},"parts":[]}
	]`))
	if len(list) != 4 {
		t.Fatalf("got %d messages", len(list))
	}
	user, reply := list[0], list[1]
	if user.Role != "user" || len(user.Parts) != 1 || user.Parts[0].Text != "hi" || user.Model != "p/m" {
		t.Errorf("user message: %+v", user)
	}
	if reply.Model != "p/m" || reply.Completed != 12 || reply.Tokens != 13 || reply.Cost != 0.5 {
		t.Errorf("reply header: %+v", reply)
	}
	if len(reply.Parts) != 4 {
		t.Fatalf("reply parts: %+v", reply.Parts)
	}
	bash := reply.Parts[1]
	if bash.Type != "tool" || bash.Tool != "bash" || bash.Status != "completed" || bash.Summary != "ls -la" || bash.Output != "file" || bash.CallID != "c1" {
		t.Errorf("bash part: %+v", bash)
	}
	if read := reply.Parts[2]; read.Status != "error" || read.Output != "no such file" || read.Summary != "/x" {
		t.Errorf("read part: %+v", read)
	}
	if list[2].Error != "boom" || list[3].Error != Aborted {
		t.Errorf("errors: %q, %q", list[2].Error, list[3].Error)
	}
}

func TestTruncateKeepsWholeCharacters(t *testing.T) {
	text := strings.Repeat("中", 5000)
	got := truncate(text, 1000)
	if !strings.HasPrefix(got, "中") || strings.ContainsRune(strings.TrimSuffix(got, "\n… (truncated)"), '�') {
		t.Fatal("truncate split a character")
	}
	if b, err := json.Marshal(got); err != nil || strings.Contains(string(b), `�`) {
		t.Fatal("truncate produced invalid UTF-8")
	}
}

func TestParseSessionsDropsSubagents(t *testing.T) {
	list := ParseSessions(decode(t, `[
	 {"id":"ses_a","title":"A","time":{"created":1,"updated":5}},
	 {"id":"ses_b","title":"B","parentID":"ses_a","time":{"created":2,"updated":9}},
	 {"id":"ses_c","title":"C","time":{"created":3,"updated":7}}]`))
	if len(list) != 2 || list[0].ID != "ses_c" || list[1].ID != "ses_a" {
		t.Fatalf("got %+v", list)
	}
}

func TestParsePermissionBothShapes(t *testing.T) {
	newer := ParsePermission(asObj(decode(t, `{"id":"per_1","sessionID":"ses_1","permission":"bash","patterns":["git push"],
	  "metadata":{"command":"git push origin HEAD"},"tool":{"messageID":"msg_1","callID":"c9"}}`)))
	if newer.ID != "per_1" || newer.Tool != "bash" || newer.Patterns[0] != "git push" || newer.Detail != "git push origin HEAD" || newer.CallID != "c9" {
		t.Errorf("newer shape: %+v", newer)
	}
	older := ParsePermission(asObj(decode(t, `{"id":"per_2","sessionID":"ses_1","type":"edit","pattern":"src/a.go","title":"Edit src/a.go","callID":"c3","metadata":{}}`)))
	if older.Tool != "edit" || older.Title != "Edit src/a.go" || len(older.Patterns) != 1 || older.CallID != "c3" {
		t.Errorf("older shape: %+v", older)
	}
	// An edit that waits for a yes shows the change itself, not its JSON.
	edit := ParsePermission(asObj(decode(t, `{"id":"per_3","sessionID":"ses_1","permission":"edit","patterns":["src/a.go"],
	  "metadata":{"filepath":"/workspace/src/a.go","diff":"--- a\n+++ b\n@@ -1 +1 @@\n-old\n+new\n"}}`)))
	if edit.Diff == "" || !strings.Contains(edit.Diff, "+new") || edit.Detail != "/workspace/src/a.go" {
		t.Errorf("an edit: %+v", edit)
	}
}

// What the UI draws for a tool besides its input and output: the change it
// made, the to-do list, a subagent's steps.
func TestParsePartExtras(t *testing.T) {
	edit, ok := ParsePart(asObj(decode(t, `{"id":"p1","type":"tool","tool":"edit","callID":"c1","state":{"status":"completed",
	  "input":{"filePath":"/workspace/a.go","oldString":"x","newString":"y"},"output":"",
	  "metadata":{"diff":"Index: /workspace/a.go\n--- /workspace/a.go\n+++ /workspace/a.go\n@@ -1 +1 @@\n-x\n+y\n","filediff":{"additions":1,"deletions":1}}}}`)))
	if !ok || edit.Summary != "/workspace/a.go" || !strings.Contains(edit.Diff, "@@ -1 +1 @@") || edit.Todos != nil {
		t.Errorf("edit: %+v", edit)
	}

	todo, _ := ParsePart(asObj(decode(t, `{"id":"p2","type":"tool","tool":"todowrite","state":{"status":"completed",
	  "input":{"todos":[{"content":"Read the code","status":"completed","priority":"high","id":"1"},
	    {"content":"  ","status":"pending","id":"2"},{"content":"Fix the bug","id":"3"}]},"output":"[]"}}`)))
	if len(todo.Todos) != 2 || todo.Todos[0] != (Todo{Content: "Read the code", Status: "completed", Priority: "high"}) ||
		todo.Todos[1].Status != "pending" || todo.Diff != "" {
		t.Errorf("to-dos: %+v", todo.Todos)
	}

	task, _ := ParsePart(asObj(decode(t, `{"id":"p3","type":"tool","tool":"task","state":{"status":"running",
	  "input":{"description":"Find the callers","prompt":"…","subagent_type":"explore"},
	  "metadata":{"sessionId":"ses_2","summary":[{"id":"x","tool":"grep","state":{"status":"completed","title":"Login\nmore"}},
	    {"id":"y","tool":"read","state":{"status":"running"}},{"id":"z"}]}}}`)))
	if task.Summary != "Find the callers" || len(task.Steps) != 2 || task.Steps[0] != (Step{Tool: "grep", Title: "Login", Status: "completed"}) ||
		task.Steps[1].Status != "running" {
		t.Errorf("subagent: %+v", task)
	}
	// Only the task tool's summary is a list of steps.
	other, _ := ParsePart(asObj(decode(t, `{"id":"p4","type":"tool","tool":"mcp_x","state":{"status":"completed","metadata":{"summary":[{"tool":"a"}]}}}`)))
	if other.Steps != nil {
		t.Errorf("another tool's summary: %+v", other.Steps)
	}
}

func TestParseModelsOnlyConnected(t *testing.T) {
	m := ParseModels(decode(t, `{"all":[
	  {"id":"a","name":"A","models":{"m2":{"name":"Two"},"m1":{"name":"One"}}},
	  {"id":"b","name":"B","models":{"x":{}}},
	  {"id":"c","name":"C","models":{"y":{"name":"Y"}}}],
	  "connected":["a","b"]}`), "a/m1")
	if len(m.Items) != 3 || m.Items[0].ID != "a/m1" || m.Items[1].ID != "a/m2" || m.Items[2].ID != "b/x" || m.Items[2].Name != "x" || m.Default != "a/m1" {
		t.Fatalf("got %+v", m)
	}
}

func TestParseModelsVariantsInOrder(t *testing.T) {
	m := ParseModels(decode(t, `{"all":[{"id":"a","name":"A","models":{
	  "deep":{"name":"Deep","variants":{"max":{},"high":{"effort":"high"},"thinking":{},"low":{},"xhigh":{},"medium":{"disabled":true},"none":{}}},
	  "flat":{"name":"Flat","variants":{}},
	  "old":{"name":"Old"}}}]}`), "")
	got := map[string]string{}
	for _, item := range m.Items {
		if item.Variants == nil {
			t.Fatalf("%s: variants is nil, the page reads it as a list", item.ID)
		}
		got[item.ID] = strings.Join(item.Variants, ",")
	}
	if got["a/deep"] != "none,low,high,xhigh,max,thinking" || got["a/flat"] != "" || got["a/old"] != "" {
		t.Fatalf("got %v", got)
	}
}

func TestParseModelsLatestOfEachFamily(t *testing.T) {
	m := ParseModels(decode(t, `{"all":[
	  {"id":"g","name":"G","models":{
	    "gemini-3.7-flash":{"family":"gemini-flash","release_date":"2026-09-01"},
	    "gemini-3.5-flash":{"family":"gemini-flash","release_date":"2026-03-01"},
	    "gemini-3.5-flash-lite":{"family":"gemini-flash-lite","release_date":"2026-03-01"},
	    "gemini-3.7-pro":{"family":"gemini-pro","release_date":"2026-09-01"},
	    "gemini-3.5-pro":{"family":"gemini-pro","release_date":"2026-03-01"},
	    "gemini-3.8-pro-preview":{"family":"gemini-pro","release_date":"2026-11-01","status":"beta"},
	    "gemini-4-ultra-preview":{"family":"gemini-ultra","release_date":"2026-11-01","status":"beta"},
	    "m-02":{"family":"m","release_date":"2026-01-01"},
	    "m-2":{"family":"m","release_date":"2026-01-01"}}},
	  {"id":"c","name":"C","models":{
	    "auto":{},
	    "gpt-5.5":{"release_date":"2026-08-01"},
	    "gpt-5":{"release_date":"2025-08-07"},
	    "gpt-5.10-mini":{},
	    "gpt-5.9-mini":{},
	    "o3":{}}},
	  {"id":"v","name":"V","models":{
	    "gemini-3.5-flash":{"family":"gemini-flash","release_date":"2026-03-01"}}}]}`), "")
	latest := []string{}
	for _, item := range m.Items {
		if item.Latest {
			latest = append(latest, item.ID)
		}
	}
	sort.Strings(latest)
	// Without a family, one is read from the id; without a date, the greater
	// version is the newer; a beta is the newest only when alone; a family is
	// the provider's own; a tie is decided the same way each time.
	want := "c/auto,c/gpt-5.10-mini,c/gpt-5.5,c/o3,g/gemini-3.5-flash-lite,g/gemini-3.7-flash,g/gemini-3.7-pro,g/gemini-4-ultra-preview,g/m-2,v/gemini-3.5-flash"
	if got := strings.Join(latest, ","); got != want {
		t.Fatalf("latest:\n got %s\nwant %s", got, want)
	}
}

func TestModelsComeByProviderThenFamilyNewestFirst(t *testing.T) {
	m := ParseModels(decode(t, `{"all":[
	  {"id":"google-vertex","name":"Google Vertex AI","models":{
	    "gemini-3.5-pro":{"name":"Gemini 3.5 Pro","family":"gemini-pro","release_date":"2026-03-10"},
	    "gemini-3.7-flash":{"name":"Gemini 3.7 Flash","family":"gemini-flash","release_date":"2026-09-16"},
	    "gemini-3.7-pro":{"name":"Gemini 3.7 Pro","family":"gemini-pro","release_date":"2026-09-16"},
	    "gemini-3.5-flash":{"name":"Gemini 3.5 Flash","family":"gemini-flash","release_date":"2026-03-10"}}},
	  {"id":"github-copilot","name":"GitHub Copilot","models":{
	    "gpt-5.10":{"name":"GPT-5.10","family":"gpt","release_date":"2026-10-01"},
	    "gpt-5.9":{"name":"GPT-5.9","family":"gpt","release_date":"2026-08-01"},
	    "gemini-3.7-pro":{"name":"Gemini 3.7 Pro","family":"gemini-pro","release_date":"2026-09-20"},
	    "claude-opus-5":{"name":"claude Opus 5","family":"claude-opus","release_date":"2026-07-01"}}}]}`), "")
	ids := []string{}
	for _, item := range m.Items {
		ids = append(ids, item.ID)
	}
	// A provider's models stay together, whatever their names; in it the
	// families come by their newest model's name, any case, numbers as numbers.
	want := "github-copilot/claude-opus-5,github-copilot/gemini-3.7-pro,github-copilot/gpt-5.10,github-copilot/gpt-5.9," +
		"google-vertex/gemini-3.7-flash,google-vertex/gemini-3.5-flash,google-vertex/gemini-3.7-pro,google-vertex/gemini-3.5-pro"
	if got := strings.Join(ids, ","); got != want {
		t.Fatalf("order:\n got %s\nwant %s", got, want)
	}
}

func TestNaturalLess(t *testing.T) {
	for _, c := range []struct {
		a, b string
		less bool
	}{
		{"gpt-5.9", "gpt-5.10", true},
		{"gpt-5.10", "gpt-5.9", false},
		{"gpt-5", "gpt-5.5", true},
		{"a-02", "a-2", false},
		{"a-2", "a-02", false},
		{"claude-sonnet", "claude-opus", false},
	} {
		if got := naturalLess(c.a, c.b); got != c.less {
			t.Errorf("naturalLess(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

func TestParseMessagesVariant(t *testing.T) {
	list := ParseMessages(decode(t, `[
	 {"info":{"id":"msg_1","sessionID":"s","role":"user","model":{"providerID":"p","modelID":"m","variant":"high"}},"parts":[]},
	 {"info":{"id":"msg_2","sessionID":"s","role":"assistant","providerID":"p","modelID":"m","variant":"high"},"parts":[]},
	 {"info":{"id":"msg_3","sessionID":"s","role":"user","model":{"providerID":"p","modelID":"m","variant":"default"}},"parts":[]},
	 {"info":{"id":"msg_4","sessionID":"s","role":"assistant","providerID":"p","modelID":"m"},"parts":[]}
	]`))
	if len(list) != 4 || list[0].Variant != "high" || list[1].Variant != "high" || list[2].Variant != "" || list[3].Variant != "" {
		t.Fatalf("got %+v", list)
	}
}

func TestDecode(t *testing.T) {
	event := func(text string) Decoded {
		var ev Event
		if err := json.Unmarshal([]byte(text), &ev); err != nil {
			t.Fatal(err)
		}
		return Decode(ev)
	}
	if d := event(`{"type":"message.part.delta","properties":{"sessionID":"s","messageID":"m","partID":"p","field":"text","delta":"ab"}}`); d.Kind != KindDelta || d.SessionID != "s" || d.MessageID != "m" || d.PartID != "p" || d.Delta != "ab" {
		t.Errorf("delta: %+v", d)
	}
	if d := event(`{"type":"message.part.updated","properties":{"part":{"id":"p","sessionID":"s","messageID":"m","type":"step-finish"}}}`); d.Kind != KindPart || d.Visible || d.PartID != "p" {
		t.Errorf("hidden part: %+v", d)
	}
	if d := event(`{"type":"session.status","properties":{"sessionID":"s","status":{"type":"retry","message":"overloaded","attempt":2,"next":1796900000000}}}`); d.Kind != KindStatus || !d.Busy || d.Retry != "overloaded" || d.RetryNext != 1796900000000 {
		t.Errorf("retry: %+v", d)
	}
	if d := event(`{"type":"session.idle","properties":{"sessionID":"s"}}`); d.Kind != KindStatus || d.Busy {
		t.Errorf("idle: %+v", d)
	}
	if d := event(`{"type":"permission.replied","properties":{"sessionID":"s","requestID":"per_1","reply":"once"}}`); d.Kind != KindPermissionResolved || d.PermissionID != "per_1" {
		t.Errorf("replied: %+v", d)
	}
	if d := event(`{"type":"permission.replied","properties":{"sessionID":"s","permissionID":"per_2","response":"reject"}}`); d.PermissionID != "per_2" {
		t.Errorf("replied, older shape: %+v", d)
	}
	if d := event(`{"type":"session.error","properties":{"sessionID":"s","error":{"name":"MessageAbortedError","data":{"message":"x"}}}}`); d.Kind != "" {
		t.Errorf("abort is not an error to report: %+v", d)
	}
	if d := event(`{"type":"session.error","properties":{"sessionID":"s","error":{"name":"APIError","data":{"message":"quota"}}}}`); d.Kind != KindError || d.Text != "quota" {
		t.Errorf("error: %+v", d)
	}
	for _, ignored := range []string{`{"type":"server.heartbeat","properties":{}}`, `{"type":"file.watcher.updated","properties":{"file":"a"}}`, `{"type":"lsp.updated"}`} {
		if d := event(ignored); d.Kind != "" {
			t.Errorf("should be ignored: %s -> %+v", ignored, d)
		}
	}
}

func TestContextWindowAndUse(t *testing.T) {
	m := ParseModels(decode(t, `{"all":[{"id":"a","name":"A","models":{
	  "big":{"name":"Big","limit":{"context":1048576,"output":65536}},
	  "unknown":{"name":"Unknown"}}}]}`), "")
	got := map[string]int64{}
	for _, item := range m.Items {
		got[item.ID] = item.Context
	}
	if got["a/big"] != 1048576 || got["a/unknown"] != 0 {
		t.Fatalf("context windows: %v", got)
	}

	list := ParseMessages(decode(t, `[
	 {"info":{"id":"msg_1","role":"assistant","tokens":{"input":1200,"output":300,"reasoning":50,"cache":{"read":40000,"write":800}}},"parts":[]},
	 {"info":{"id":"msg_2","role":"assistant","summary":true,"tokens":{"input":42350,"output":900,"reasoning":0,"cache":{"read":0,"write":0}}},"parts":[]},
	 {"info":{"id":"msg_3","role":"assistant","tokens":{"input":10,"output":5,"reasoning":0}},"parts":[]}
	]`))
	// Usage counts what was charged as before; the context counts the cache too,
	// and after a compaction only the summary that now stands for the conversation.
	if list[0].Tokens != 1550 || list[0].Context != 42350 || list[1].Context != 900 || list[2].Context != 15 {
		t.Fatalf("got %+v", list)
	}
}

func TestUsageOfAnEndedRequest(t *testing.T) {
	list := ParseMessages(decode(t, `[
	 {"info":{"id":"msg_u","sessionID":"ses_1","role":"user","time":{"created":10},"model":{"providerID":"copilot","modelID":"gpt-6-sol"}},"parts":[]},
	 {"info":{"id":"msg_a","sessionID":"ses_1","role":"assistant","parentID":"msg_u","providerID":"copilot","modelID":"gpt-6-sol",
	          "time":{"created":11000,"completed":15000},"cost":0.02,
	          "tokens":{"input":900,"output":120,"reasoning":40,"cache":{"read":30000,"write":200}}},"parts":[]},
	 {"info":{"id":"msg_b","sessionID":"ses_1","role":"assistant","parentID":"msg_u","providerID":"copilot","modelID":"gpt-6-sol",
	          "time":{"created":16000},"tokens":{"input":5,"output":0,"reasoning":0,"cache":{"read":0,"write":0}}},"parts":[]},
	 {"info":{"id":"msg_c","sessionID":"ses_1","role":"assistant","parentID":"msg_u","providerID":"copilot","modelID":"gpt-6-sol",
	          "time":{"created":17000,"completed":17500},"error":{"name":"APIError","data":{"message":"boom"}},
	          "tokens":{"input":0,"output":0,"reasoning":0,"cache":{"read":0,"write":0}}},"parts":[]},
	 {"info":{"id":"msg_d","sessionID":"ses_1","role":"assistant","parentID":"msg_u","providerID":"copilot","modelID":"gpt-6-sol",
	          "time":{"created":18000,"completed":18200},"error":{"name":"MessageAbortedError","data":{"message":"x"}},
	          "tokens":{"input":10,"output":1,"reasoning":0,"cache":{"read":0,"write":0}}},"parts":[]}
	]`))
	if list[0].Usage != nil || list[2].Usage != nil {
		t.Fatalf("a user message or an unfinished request used nothing yet: %+v %+v", list[0].Usage, list[2].Usage)
	}
	got := *list[1].Usage
	want := Usage{MessageID: "msg_a", Turn: "msg_u", Model: "copilot/gpt-6-sol", Input: 900, CacheRead: 30000, CacheWrite: 200,
		Output: 120, Reasoning: 40, Cost: 0.02, Created: 11000, Completed: 15000}
	if got != want {
		t.Errorf("usage:\n got %+v\nwant %+v", got, want)
	}
	if !list[3].Usage.Failed || list[4].Usage.Failed {
		t.Errorf("an error fails a request, a stop does not: %+v %+v", list[3].Usage, list[4].Usage)
	}
}
