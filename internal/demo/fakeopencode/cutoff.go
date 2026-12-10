package fakeopencode

import (
	"encoding/json"
	"errors"
	"os"
)

// CutOff changes what a server kept in statePath, while it does not run, so
// that the last reply of a conversation stands as OpenCode (1.19.6) leaves
// one whose server ended in the middle of it: with no time of completion and
// no error, its text cut to the first keep bytes and a tool it called still
// running. The next server started on statePath finds it so.
func CutOff(statePath, sessionID string, keep int) error {
	data, err := os.ReadFile(statePath)
	if err != nil {
		return err
	}
	sessions := map[string]*fsession{}
	if err := json.Unmarshal(data, &sessions); err != nil {
		return err
	}
	sess := sessions[sessionID]
	if sess == nil || len(sess.Messages) == 0 {
		return errors.New("no such conversation, or an empty one")
	}
	last := sess.Messages[len(sess.Messages)-1]
	if last.Info["role"] != "assistant" {
		return errors.New("the conversation does not end with a reply")
	}
	if t, ok := last.Info["time"].(obj); ok {
		delete(t, "completed")
	}
	delete(last.Info, "error")
	parts := []obj{}
	for _, p := range last.Parts {
		if p["type"] == "text" {
			if text, _ := p["text"].(string); len(text) > keep {
				p["text"] = text[:keep]
			}
		}
		parts = append(parts, p)
	}
	last.Parts = append(parts, obj{"id": "prt_cut", "sessionID": sessionID, "messageID": last.Info["id"], "type": "tool",
		"tool": "bash", "callID": "call_cut", "state": obj{"status": "running", "input": obj{"command": "make report"},
			"time": obj{"start": now()}}})
	out, err := json.Marshal(sessions)
	if err != nil {
		return err
	}
	return os.WriteFile(statePath, out, 0o600)
}
