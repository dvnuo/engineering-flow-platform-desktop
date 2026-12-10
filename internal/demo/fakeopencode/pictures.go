package fakeopencode

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// Pictures, as OpenCode and GitHub Copilot treat them. A tool's picture is
// kept with its result and goes with every later request; GitHub Copilot,
// with pictures switched off for the company, turns down every request that
// holds one, unless the configuration says the model takes text only, when
// OpenCode puts a line in its place.

// copilotRefusal is what GitHub Copilot answers then.
const copilotRefusal = "Vision has been disabled for your enterprise, organization or user."

// demoPicture is a one-pixel PNG.
const demoPicture = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="

// textOnly says whether the configuration the server was started with says
// a model ("provider/model") takes no pictures.
func (s *Server) textOnly(model string) bool {
	s.textOnlyOnce.Do(func() {
		s.textOnlyModels = map[string]bool{}
		if s.HostFolder == "" {
			return
		}
		var config struct {
			Provider map[string]struct {
				Models map[string]struct {
					Modalities struct {
						Input []string `json:"input"`
					} `json:"modalities"`
				} `json:"models"`
			} `json:"provider"`
		}
		data, err := os.ReadFile(filepath.Join(s.HostFolder, "opencode.json"))
		if err != nil || json.Unmarshal(data, &config) != nil {
			return
		}
		for provider, p := range config.Provider {
			for id, m := range p.Models {
				if m.Modalities.Input != nil && !contains(m.Modalities.Input, "image") {
					s.textOnlyModels[provider+"/"+id] = true
				}
			}
		}
	})
	return s.textOnlyModels[model]
}

func contains(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

// modelOf is the "provider/model" of a message's model reference.
func modelOf(ref obj) string {
	provider, _ := ref["providerID"].(string)
	id, _ := ref["modelID"].(string)
	return provider + "/" + id
}

// refuses says whether GitHub Copilot turns down a request of model that
// carries the messages: one of them holds a picture it would be sent.
func (s *Server) refuses(model string, messages []*fmessage) bool {
	if !strings.HasPrefix(model, "github-copilot/") || s.textOnly(model) {
		return false
	}
	for _, m := range messages {
		for _, p := range m.Parts {
			if hasPicture(p) {
				return true
			}
		}
	}
	return false
}

func hasPicture(p obj) bool {
	switch p["type"] {
	case "file":
		mime, _ := p["mime"].(string)
		return strings.HasPrefix(mime, "image/")
	case "tool":
		state, _ := p["state"].(obj)
		list, _ := state["attachments"].([]any)
		for _, a := range list {
			if m, ok := a.(obj); ok {
				if mime, _ := m["mime"].(string); strings.HasPrefix(mime, "image/") {
					return true
				}
			}
		}
	}
	return false
}

// patchPart writes a part of a message again, as OpenCode's part.update does.
func (s *Server) patchPart(w http.ResponseWriter, r *http.Request) {
	var part obj
	if err := json.NewDecoder(r.Body).Decode(&part); err != nil {
		writeJSON(w, 400, obj{"error": err.Error()})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.find(w, r)
	if sess == nil {
		return
	}
	mid, pid := r.PathValue("mid"), r.PathValue("pid")
	for _, m := range sess.Messages {
		if m.Info["id"] != mid {
			continue
		}
		for i, p := range m.Parts {
			if p["id"] == pid {
				part["id"], part["sessionID"], part["messageID"] = pid, r.PathValue("id"), mid
				m.Parts[i] = part
				s.patched++
				s.publish("message.part.updated", obj{"part": clone(part)})
				s.save()
				writeJSON(w, 200, part)
				return
			}
		}
	}
	writeJSON(w, 404, obj{"error": "no such part"})
}

// Patched counts the parts written again, for tests.
func (s *Server) Patched() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.patched
}

// readPicture is the read tool on a screenshot: its result keeps the picture.
func (r *run) readPicture() bool {
	if !r.tool("read", obj{"filePath": "/workspace/shots/now.png"}, "shots/now.png", "Image read successfully", nil) {
		return false
	}
	r.s.mu.Lock()
	part := r.msg.Parts[len(r.msg.Parts)-1]
	state := part["state"].(obj)
	state["attachments"] = []any{obj{"id": r.s.id("prt"), "sessionID": r.sessionID, "messageID": r.messageID(),
		"type": "file", "mime": "image/png", "filename": "now.png", "url": demoPicture}}
	r.s.publish("message.part.updated", obj{"part": clone(part)})
	r.s.mu.Unlock()
	return r.ctx.Err() == nil
}
