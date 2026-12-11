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
	return changeLast(statePath, sessionID, func(last *fmessage) {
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
	})
}

// CutAfterStep changes what a server kept in statePath, while it does not
// run, so that the last reply of a conversation stands as OpenCode (1.19.6)
// leaves one whose server ended between two of the model's requests in a
// turn: the first came to its end in a tool call, which ran, and the next was
// not begun. With toolError, the tool did not run and ended with that error:
// RefusedError when the member refused the tool's request, which ends the
// turn there; any other when the tool failed by itself, which does not.
func CutAfterStep(statePath, sessionID, toolError string) error {
	return changeLast(statePath, sessionID, func(last *fmessage) {
		delete(last.Info, "error")
		last.Info["finish"] = "tool-calls"
		state := obj{"status": "completed", "input": obj{"command": "make report"}, "title": "make report",
			"output": "report.csv written\n", "metadata": obj{}, "time": obj{"start": now(), "end": now()}}
		if toolError != "" {
			state = obj{"status": "error", "input": obj{"command": "make report"},
				"error": toolError, "time": obj{"start": now(), "end": now()}}
		}
		last.Parts = append(last.Parts, obj{"id": "prt_step", "sessionID": sessionID, "messageID": last.Info["id"], "type": "tool",
			"tool": "bash", "callID": "call_step", "state": state})
	})
}

// NotBegun changes what a server kept in statePath, while it does not run,
// so that a conversation stands as OpenCode (1.19.6) leaves one whose server
// ended after the member's message went in and before the turn began: its
// last reply is taken away, and the member's message is the last.
func NotBegun(statePath, sessionID string) error {
	data, err := os.ReadFile(statePath)
	if err != nil {
		return err
	}
	sessions := map[string]*fsession{}
	if err := json.Unmarshal(data, &sessions); err != nil {
		return err
	}
	sess := sessions[sessionID]
	if sess == nil || len(sess.Messages) == 0 || sess.Messages[len(sess.Messages)-1].Info["role"] != "assistant" {
		return errors.New("the conversation does not end with a reply")
	}
	sess.Messages = sess.Messages[:len(sess.Messages)-1]
	out, err := json.Marshal(sessions)
	if err != nil {
		return err
	}
	return os.WriteFile(statePath, out, 0o600)
}

// RefusedError is the error OpenCode (1.19.6) gives a tool call whose
// request the user refused.
const RefusedError = "The user rejected permission to use this specific tool call."

// changeLast changes the last reply of a conversation in what a server kept.
func changeLast(statePath, sessionID string, change func(last *fmessage)) error {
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
	change(last)
	out, err := json.Marshal(sessions)
	if err != nil {
		return err
	}
	return os.WriteFile(statePath, out, 0o600)
}
