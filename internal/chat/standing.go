package chat

import (
	"strings"

	"engineering-flow-platform-spark/internal/opencode"
)

// Standing is how a conversation stands, as this connection knows it: what a
// scheduled run follows (internal/desktop, schedules.go).
type Standing struct {
	Connected   bool     // the hub is ready; false when it stopped or failed
	Busy        bool     // in a turn
	Permissions []string // requests waiting for an answer, shown in this conversation
	Questions   []string // questions waiting for an answer, shown in this conversation
	// Error says why the last reply failed; empty when it did not, or was stopped.
	Error string
	// Reply is the text of the last reply.
	Reply string
}

// Waiting says the conversation waits for the member.
func (s Standing) Waiting() bool { return len(s.Permissions) > 0 || len(s.Questions) > 0 }

// Standing reads how a conversation stands now.
func (h *Hub) Standing(sessionID string) Standing {
	h.mu.Lock()
	defer h.mu.Unlock()
	st := Standing{Connected: h.state == StateReady}
	if s := h.sessions[sessionID]; s != nil {
		st.Busy = s.busy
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
			if m.Error != opencode.Aborted {
				st.Error = m.Error
			}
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
