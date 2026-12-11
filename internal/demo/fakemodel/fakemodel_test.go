package fakemodel

import (
	"bufio"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// ask sends a request as OpenCode's provider package does and returns the
// chunks of the answer.
func ask(t *testing.T, s *Server, body string) []map[string]any {
	t.Helper()
	resp, err := http.Post("http://"+s.listener.Addr().String()+"/v1/chat/completions", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var chunks []map[string]any
	lines := bufio.NewScanner(resp.Body)
	done := false
	for lines.Scan() {
		data, ok := strings.CutPrefix(lines.Text(), "data: ")
		if !ok {
			continue
		}
		if data == "[DONE]" {
			done = true
			continue
		}
		var chunk map[string]any
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			t.Fatalf("%q: %v", data, err)
		}
		chunks = append(chunks, chunk)
	}
	if !done {
		t.Fatal("the answer does not end")
	}
	return chunks
}

func delta(chunk map[string]any) (map[string]any, any) {
	choices, _ := chunk["choices"].([]any)
	if len(choices) == 0 {
		return nil, nil
	}
	choice := choices[0].(map[string]any)
	d, _ := choice["delta"].(map[string]any)
	return d, choice["finish_reason"]
}

func TestItIsGivenTheConversationAndAnswersWithWordsOrCalls(t *testing.T) {
	var got Request
	s, err := Start(func(r Request) Answer {
		got = r
		if r.Last().Role == "tool" {
			return Say("It printed: " + r.Last().Text)
		}
		return Shell("ls notes")
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	// A turn's first request: the system's words, an earlier turn, and a
	// message of two parts, as one with something folded under it is sent.
	chunks := ask(t, s, `{"model":"stub-1","stream":true,
		"tools":[{"type":"function","function":{"name":"bash","description":"Runs a command.","parameters":{}}},{"type":"function","function":{"name":"read","parameters":{}}}],
		"messages":[
			{"role":"system","content":"You are an assistant."},
			{"role":"user","content":"earlier"},
			{"role":"assistant","content":"an earlier answer"},
			{"role":"user","content":[{"type":"text","text":"what is in notes?"},{"type":"text","text":"(folded under it)"}]}]}`)
	if got.System() != "You are an assistant.\n" || got.Said() != "what is in notes?\n(folded under it)" || len(got.Since()) != 0 {
		t.Fatalf("it was given %q, %q, %v", got.System(), got.Said(), got.Since())
	}
	if strings.Join(got.Tools, " ") != "bash read" || got.About["bash"] != "Runs a command." || got.About["read"] != "" {
		t.Fatalf("the tools on offer: %q, and what they say of themselves: %q", got.Tools, got.About)
	}
	if sent := got.Sent(); !strings.Contains(sent, "You are an assistant.\n") || !strings.Contains(sent, "(folded under it)\n") ||
		!strings.Contains(sent, "bash: Runs a command.\n") {
		t.Fatalf("all it was sent: %q", sent)
	}
	var call map[string]any
	var finish any
	for _, chunk := range chunks {
		d, f := delta(chunk)
		if calls, _ := d["tool_calls"].([]any); len(calls) == 1 {
			call = calls[0].(map[string]any)
		}
		if f != nil {
			finish = f
		}
	}
	function, _ := call["function"].(map[string]any)
	if call["id"] == "" || function["name"] != "bash" || function["arguments"] != `{"command":"ls notes"}` || finish != "tool_calls" {
		t.Fatalf("it called %v and ended with %v", call, finish)
	}

	// The same turn once the tool has answered.
	chunks = ask(t, s, `{"model":"stub-1","stream":true,"messages":[
			{"role":"user","content":"what is in notes?"},
			{"role":"assistant","content":"","tool_calls":[{"id":"call_1_0","type":"function","function":{"name":"bash","arguments":"{\"command\":\"ls notes\"}"}}]},
			{"role":"tool","tool_call_id":"call_1_0","content":"todo.md"}]}`)
	since := got.Since()
	if got.Said() != "what is in notes?" || len(since) != 2 || since[0].Calls[0].Args["command"] != "ls notes" || since[1].CallID != "call_1_0" {
		t.Fatalf("mid-turn it was given %q and %+v", got.Said(), since)
	}
	words, finish := "", nil
	for _, chunk := range chunks {
		d, f := delta(chunk)
		if text, _ := d["content"].(string); text != "" {
			words += text
		}
		if f != nil {
			finish = f
		}
	}
	if words != "It printed: todo.md" || finish != "stop" {
		t.Fatalf("it said %q and ended with %v", words, finish)
	}
	if len(s.Asked()) != 2 {
		t.Fatalf("%d requests were kept", len(s.Asked()))
	}

	// A request for a conversation's title is answered, and is no request for a reply.
	ask(t, s, `{"stream":true,"messages":[{"role":"system","content":"You are a title generator."},{"role":"user","content":"hello"}]}`)
	if len(s.Asked()) != 2 || got.Said() != "what is in notes?" {
		t.Fatal("a request for a title was taken for one for a reply")
	}
}
