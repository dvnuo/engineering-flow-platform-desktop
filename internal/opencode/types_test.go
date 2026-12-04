package opencode

import (
	"encoding/json"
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
	if d := event(`{"type":"session.status","properties":{"sessionID":"s","status":{"type":"retry","message":"overloaded","attempt":2}}}`); d.Kind != KindStatus || !d.Busy || d.Retry != "overloaded" {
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
