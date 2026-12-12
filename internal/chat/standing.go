package chat

import (
	"slices"
	"strings"
	"time"

	"engineering-flow-platform-spark/internal/opencode"
)

// Standing is how a conversation stands, as this connection knows it: what a
// scheduled run follows (internal/desktop, schedules.go).
type Standing struct {
	Connected   bool     // the hub is ready; false when it stopped or failed
	Busy        bool     // in a turn
	Permissions []string // requests waiting for an answer, shown in this conversation
	Questions   []string // questions waiting for an answer, shown in this conversation
	// Retry says why the model is being asked again in the turn that runs,
	// in OpenCode's words: the model side pushed back (a rate limit, an
	// overload, a usage limit) and OpenCode retries by itself, so the turn
	// waits and nothing of it is lost. It holds from the first try that
	// failed, through each wait and each call made again, until something
	// of a reply arrives or the turn ends: one look between two tries does
	// not find it gone. Empty when the model is not being retried.
	Retry string
	// RetryNext is when OpenCode makes the call again, as it said with
	// Retry: seconds away as a rule, and as far off as the model service
	// said when it named a time (hours or days, for a limit that was
	// reached). Zero when OpenCode did not say; past while the call is made.
	RetryNext time.Time
	// Error says why the last reply failed; empty when it did not, or was stopped.
	Error string
	// Failed is what OpenCode said, in this connection, of the last turn
	// that failed with no reply to say it: one whose model it cannot run
	// fails before a reply is begun. Empty when no turn failed since the
	// last one began.
	Failed string
	// Stopped says the last reply was stopped before its end.
	Stopped bool
	// Ended says the last message is a reply that came to its end: it was
	// completed, failed or was stopped. One cut off with its server (the
	// sandbox stopped or restarted in the middle of a turn) has not, and
	// OpenCode (1.19.6) leaves it so, with no error: its text is what was
	// written before the server ended. Nor has one whose model called tools,
	// for the turn goes on after them, unless a request in it was refused,
	// which ends the turn there. False when the last message is not a reply.
	Ended bool
	// Whole says this connection has the conversation as the sandbox keeps
	// it: it was read from the sandbox, or made, since the connection began.
	// What arrived as events alone may not hold the end of a turn.
	Whole bool
	// Replied says a reply follows the member's last message: the turn it
	// began did begin. False when the server ended before that, and when
	// nothing was sent into the conversation.
	Replied bool
	// Reply is the text of the last reply.
	Reply string
	// By is whose word the last message sent into the conversation was: ""
	// the member's own, anything else what Spark sent it for (SendFor,
	// SendNote). A conversation nothing was sent into since Spark started
	// stands at the member's word.
	By string
	// Shared says the turn that runs, or the last one, is not at one word
	// alone: messages at different words went into it, or it began without
	// a message from here.
	Shared bool
	// Before is how the conversation stood when a turn was last begun from
	// here: the turn before that one, as it had ended (By, Shared, Reply,
	// Error, Stopped). A scheduled run that looks at its turn only every so
	// often reads its own end here when somebody else's message began the
	// next turn first. Nil while no turn was begun from here since the
	// assistant was connected.
	Before *Standing
}

// At says the conversation's turn is at this word and no other.
func (s Standing) At(by string) bool { return s.By == by && !s.Shared }

// Waiting says the conversation waits for the member.
func (s Standing) Waiting() bool { return len(s.Permissions) > 0 || len(s.Questions) > 0 }

// Running lists the conversations in which a shell command (OpenCode's bash
// tool) whose text holds fragment is running now: a subagent's conversation counts as the one that
// started it. It is how Spark tells which conversation one of its own
// commands (efp schedule) was run from.
func (h *Hub) Running(fragment string) []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var found []string
	for id, s := range h.sessions {
		if _, sub := h.parents[id]; !s.busy && !sub {
			continue // a conversation of the member's that is not in a turn runs nothing
		}
		for i := len(s.order) - 1; i >= 0; i-- {
			m := s.messages[s.order[i]]
			if m == nil {
				continue
			}
			if m.Role != "assistant" {
				break
			}
			hit := false
			for _, p := range m.Parts {
				// The shell's command itself: a file written or a subagent's
				// brief that only mentions it is not it.
				if p.Type == "tool" && p.Tool == "bash" && (p.Status == "running" || p.Status == "pending") &&
					(strings.Contains(p.Summary, fragment) || strings.Contains(p.Input, fragment)) {
					hit = true
				}
			}
			if hit {
				if root := h.root(id); !slices.Contains(found, root) {
					found = append(found, root)
				}
				break
			}
		}
	}
	return found
}

// Working counts the member's conversations with the assistant that are in a
// turn now.
func (h *Hub) Working() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for id, s := range h.sessions {
		if _, sub := h.parents[id]; s.busy && !sub {
			n++
		}
	}
	return n
}

// Has says whether the assistant has the conversation, as the sandbox lists
// them; known is false when it could not be asked.
func (h *Hub) Has(sessionID string) (has, known bool) {
	list, live := h.Sessions()
	if !live {
		return false, false
	}
	for _, s := range list {
		if s.ID == sessionID {
			return true, true
		}
	}
	return false, true
}

// Standing reads how a conversation stands now.
func (h *Hub) Standing(sessionID string) Standing {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.standing(sessionID)
}

// standing is Standing for a caller that holds h.mu.
func (h *Hub) standing(sessionID string) Standing {
	st := Standing{Connected: h.state == StateReady}
	if s := h.sessions[sessionID]; s != nil {
		st.Busy, st.Retry, st.By, st.Shared, st.Whole, st.Failed = s.busy, s.retried, s.by, s.shared, s.loaded, s.failed
		if s.retryAt > 0 {
			st.RetryNext = time.UnixMilli(s.retryAt)
		}
		// The last reply after the member's last message: none when that
		// message has none yet.
		for i := len(s.order) - 1; i >= 0; i-- {
			m := s.messages[s.order[i]]
			if m == nil {
				continue
			}
			if m.Role != "assistant" {
				break
			}
			st.Replied = true
			if m.Error != opencode.Aborted {
				st.Error = m.Error
			} else {
				st.Stopped = true
			}
			st.Ended = m.Error != "" || m.Completed > 0 && (m.Finish != "tool-calls" && m.Finish != "unknown" || refused(&m.Message))
			var text strings.Builder
			for _, p := range m.Parts {
				if p.Type == "text" && p.Text != "" {
					if text.Len() > 0 {
						text.WriteString("\n")
					}
					text.WriteString(p.Text)
				}
			}
			st.Reply = text.String()
			break
		}
		if s.before != nil {
			before := *s.before
			st.Before = &before
		}
	}
	for id, p := range h.permissions {
		if p.root == sessionID {
			st.Permissions = append(st.Permissions, id)
		}
	}
	for id, q := range h.questions {
		if q.root == sessionID {
			st.Questions = append(st.Questions, id)
		}
	}
	return st
}

// refused says the member refused a request of a tool the reply called, or
// dismissed a question it asked: OpenCode (1.19.6) ends the turn there, with
// the model's request ended in tool calls. A tool that failed by itself (a
// file not found, a command that broke) does not end the turn: the model is
// told and goes on.
func refused(m *opencode.Message) bool {
	for _, p := range m.Parts {
		if p.Type == "tool" && p.Status == "error" && (p.Output == opencode.Rejected || p.Output == opencode.Dismissed) {
			return true
		}
	}
	return false
}
