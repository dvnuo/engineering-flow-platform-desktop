// Package fakemodel stands in for a model provider: it speaks OpenAI's chat
// completions, streamed, as a real OpenCode asks for them, and answers what a
// test tells it to. With it a real OpenCode runs whole turns, tools and all,
// with no model and no key: the test decides what "the model" says and which
// tools it calls, and reads off what it was given.
package fakemodel

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Call is a tool the model calls, or called earlier in the conversation.
type Call struct {
	ID   string
	Name string
	Args map[string]any
}

// Message is one message of the conversation the model is given.
type Message struct {
	Role   string // system, user, assistant or tool
	Text   string
	Calls  []Call // an assistant's
	CallID string // a tool's: the call it answers
}

// Request is one request for a completion.
type Request struct {
	Messages []Message
	Tools    []string          // the names of the tools on offer
	About    map[string]string // what each of them says of itself
}

// Sent is every word the model is sent before it answers: what it is told,
// the conversation, and what the tools on offer say of themselves.
func (r Request) Sent() string {
	var b strings.Builder
	for _, m := range r.Messages {
		b.WriteString(m.Text)
		b.WriteString("\n")
	}
	for _, name := range r.Tools {
		b.WriteString(name + ": " + r.About[name] + "\n")
	}
	return b.String()
}

// System is what the model is told before the conversation.
func (r Request) System() string {
	var b strings.Builder
	for _, m := range r.Messages {
		if m.Role == "system" {
			b.WriteString(m.Text)
			b.WriteString("\n")
		}
	}
	return b.String()
}

// Last is the message to answer.
func (r Request) Last() Message {
	if len(r.Messages) == 0 {
		return Message{}
	}
	return r.Messages[len(r.Messages)-1]
}

// Said is the last thing the user's side said: the words of every user
// message since the model last spoke, which is one message of the
// conversation with all its parts.
func (r Request) Said() string {
	end := len(r.Messages)
	for end > 0 && r.Messages[end-1].Role != "user" {
		end--
	}
	start := end
	for start > 0 && r.Messages[start-1].Role == "user" {
		start--
	}
	var parts []string
	for _, m := range r.Messages[start:end] {
		parts = append(parts, m.Text)
	}
	return strings.Join(parts, "\n")
}

// Since is what happened after the user's side last spoke: the model's own
// calls in this turn and what came of them.
func (r Request) Since() []Message {
	for i := len(r.Messages) - 1; i >= 0; i-- {
		if r.Messages[i].Role == "user" {
			return r.Messages[i+1:]
		}
	}
	return nil
}

// ForTitle says whether OpenCode asks for a conversation's title, which it
// does beside a conversation's first turn, not for a reply.
func (r Request) ForTitle() bool { return strings.Contains(r.System(), "title generator") }

// Answer is what the model says: words, calls of tools, or both. Or the
// service pushes back instead: Busy is the status it answers with (429 for
// a limit that was reached, 529 for an overload), Why what it says of it,
// and After the time it asks to be left alone for (its retry-after header).
type Answer struct {
	Text  string
	Calls []Call

	Busy  int
	Why   string
	After time.Duration
}

// Say answers with words.
func Say(text string) Answer { return Answer{Text: text} }

// Run answers with one call of a tool.
func Run(tool string, args map[string]any) Answer {
	return Answer{Calls: []Call{{Name: tool, Args: args}}}
}

// PushBack answers as a service does that is asked too much: a limit that
// was reached, to be tried again after so long. OpenCode makes the call
// again by itself.
func PushBack(why string, after time.Duration) Answer {
	return Answer{Busy: http.StatusTooManyRequests, Why: why, After: after}
}

// Shell answers with a command for OpenCode's shell tool.
func Shell(command string) Answer { return Run("bash", map[string]any{"command": command}) }

// Server is the provider. Reply decides each answer; it is called for every
// request but those for a title.
type Server struct {
	Reply func(Request) Answer
	Slow  time.Duration // how long each answer takes

	listener net.Listener
	mu       sync.Mutex
	asked    []Request
}

// Start runs a provider on a port of this machine.
func Start(reply func(Request) Answer) (*Server, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	s := &Server{Reply: reply, listener: listener}
	go func() { _ = http.Serve(listener, s) }()
	return s, nil
}

// Close stops it.
func (s *Server) Close() { _ = s.listener.Close() }

// Asked is every request for a reply so far, in order.
func (s *Server) Asked() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.asked...)
}

// Model is the model OpenCode is told to use, as provider/model.
const Model = "stub/stub-1"

// Config is the part of an OpenCode configuration that makes this provider
// its model.
func (s *Server) Config() map[string]any {
	return map[string]any{
		"provider": map[string]any{
			"stub": map[string]any{
				"npm": "@ai-sdk/openai-compatible", "name": "Stub",
				"options": map[string]any{"baseURL": "http://" + s.listener.Addr().String() + "/v1", "apiKey": "none"},
				"models":  map[string]any{"stub-1": map[string]any{"name": "Stub 1"}},
			},
		},
		"model": Model, "small_model": Model,
	}
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 64<<20))
	if !strings.Contains(r.URL.Path, "/chat/completions") {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"stub-1","object":"model"}]}`)
		return
	}
	req, err := parse(body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	answer := Say("A conversation")
	if !req.ForTitle() {
		s.mu.Lock()
		s.asked = append(s.asked, req)
		n := len(s.asked)
		s.mu.Unlock()
		if s.Slow > 0 {
			time.Sleep(s.Slow)
		}
		answer = s.Reply(req)
		for i := range answer.Calls {
			if answer.Calls[i].ID == "" {
				answer.Calls[i].ID = fmt.Sprintf("call_%d_%d", n, i)
			}
		}
	}

	if answer.Busy != 0 {
		if answer.After > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(int(answer.After/time.Second)))
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(answer.Busy)
		data, _ := json.Marshal(map[string]any{"error": map[string]any{
			"message": answer.Why, "type": "rate_limit_error", "code": "rate_limit_exceeded",
		}})
		_, _ = w.Write(data)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	chunk := func(fields map[string]any) {
		base := map[string]any{"id": "cmpl-1", "object": "chat.completion.chunk", "created": time.Now().Unix(), "model": "stub-1"}
		for key, value := range fields {
			base[key] = value
		}
		data, _ := json.Marshal(base)
		fmt.Fprintf(w, "data: %s\n\n", data)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
	}
	choice := func(delta map[string]any, finish any) map[string]any {
		return map[string]any{"choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}}}
	}
	if answer.Text != "" || len(answer.Calls) == 0 {
		chunk(choice(map[string]any{"role": "assistant", "content": answer.Text}, nil))
	}
	for i, c := range answer.Calls {
		args, _ := json.Marshal(c.Args)
		chunk(choice(map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{
			"index": i, "id": c.ID, "type": "function",
			"function": map[string]any{"name": c.Name, "arguments": string(args)},
		}}}, nil))
	}
	finish := "stop"
	if len(answer.Calls) > 0 {
		finish = "tool_calls"
	}
	chunk(choice(map[string]any{}, finish))
	chunk(map[string]any{"choices": []any{}, "usage": map[string]any{"prompt_tokens": 10, "completion_tokens": 3, "total_tokens": 13}})
	_, _ = io.WriteString(w, "data: [DONE]\n\n")
}

// parse reads a request for a completion.
func parse(body []byte) (Request, error) {
	var raw struct {
		Messages []struct {
			Role       string          `json:"role"`
			Content    json.RawMessage `json:"content"`
			ToolCallID string          `json:"tool_call_id"`
			ToolCalls  []struct {
				ID       string `json:"id"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"messages"`
		Tools []struct {
			Function struct {
				Name        string `json:"name"`
				Description string `json:"description"`
			} `json:"function"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return Request{}, err
	}
	req := Request{About: map[string]string{}}
	for _, t := range raw.Tools {
		req.Tools = append(req.Tools, t.Function.Name)
		req.About[t.Function.Name] = t.Function.Description
	}
	for _, m := range raw.Messages {
		msg := Message{Role: m.Role, Text: textOf(m.Content), CallID: m.ToolCallID}
		for _, c := range m.ToolCalls {
			call := Call{ID: c.ID, Name: c.Function.Name, Args: map[string]any{}}
			_ = json.Unmarshal([]byte(c.Function.Arguments), &call.Args)
			msg.Calls = append(msg.Calls, call)
		}
		req.Messages = append(req.Messages, msg)
	}
	return req, nil
}

// textOf is a message's content as text: it is a string, or a list of parts.
func textOf(content json.RawMessage) string {
	var text string
	if json.Unmarshal(content, &text) == nil {
		return text
	}
	var parts []struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(content, &parts) != nil {
		return ""
	}
	var all []string
	for _, p := range parts {
		if p.Text != "" {
			all = append(all, p.Text)
		}
	}
	return strings.Join(all, "\n")
}
