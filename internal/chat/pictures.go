package chat

// Pictures and GitHub Copilot. The company has switched pictures off for
// GitHub Copilot: a request that holds one is turned down ("Vision has been
// disabled for your enterprise, organization or user"). OpenCode keeps a
// picture a tool returned with the conversation and sends it with every later
// request, so one screenshot read by mistake left a conversation where
// nothing more could be said. Two things keep it from happening:
//
//   - The server's configuration says GitHub Copilot's models take text only
//     (textOnlyConfig): OpenCode then puts a line saying so in place of a
//     picture, in every request, and the turn goes on. Its models are known
//     only once a server lists them, so Spark remembers them in the project
//     folder (textOnlyFile) and starts the server again when they change.
//   - Before a message goes to one of them, the pictures kept in the
//     conversation are taken out of it (clearPictures): that covers a model
//     OpenCode would still send a tool's picture to (Claude, through its own
//     interface) and a conversation that began with a model that sees them.
//
// Other providers are left alone: Gemini on Google Vertex sees pictures.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"time"

	"engineering-flow-platform-spark/internal/opencode"
)

// noPictures begins the ids of the providers whose models are never sent a
// picture: github-copilot and github-copilot-enterprise.
const noPictures = "github-copilot"

// takesNoPictures says whether a model ("provider/model") is one of them.
func takesNoPictures(model string) bool {
	provider, _, ok := strings.Cut(model, "/")
	return ok && strings.HasPrefix(provider, noPictures)
}

// What stands in for a picture taken out, for the model to read.
const (
	pictureGone     = "[Spark removed the picture from this result: GitHub Copilot's models cannot take pictures here. To have a picture looked at, use inspect-image on its file if that tool is offered; otherwise tell the member what you could not see.]"
	pictureFileGone = "[Spark removed the picture %s: GitHub Copilot's models cannot take pictures here.]"
)

// The state of a conversation's pictures, as far as the hub knows.
const (
	picturesUnknown int8 = 0 // not looked at in this run
	picturesSome    int8 = 1
	picturesNone    int8 = -1
)

// textOnlyFile names the models the configuration says take text only, each
// with whether the server gave it a context window when it was first seen.
const textOnlyFile = "text-only-models.json"

func (h *Hub) textOnlyPath() string { return filepath.Join(h.workspace, FolderName, textOnlyFile) }

// textOnlyModels reads what textOnlyFile holds.
func (h *Hub) textOnlyModels() map[string]bool {
	known := map[string]bool{}
	data, err := os.ReadFile(h.textOnlyPath())
	if err == nil {
		_ = json.Unmarshal(data, &known)
	}
	return known
}

// textOnlyConfig is the part of the server's configuration that says the
// models take text only: no pictures, no PDFs.
func textOnlyConfig(models map[string]bool) map[string]any {
	providers := map[string]any{}
	ids := make([]string, 0, len(models))
	for id := range models {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		provider, model, ok := strings.Cut(id, "/")
		if !ok || model == "" {
			continue
		}
		p, _ := providers[provider].(map[string]any)
		if p == nil {
			p = map[string]any{"models": map[string]any{}}
			providers[provider] = p
		}
		p["models"].(map[string]any)[model] = map[string]any{"modalities": map[string]any{"input": []string{"text"}}}
	}
	return providers
}

// learnModels reads the models of the running server and keeps those that
// take no pictures in textOnlyFile. It says whether that changed, and so the
// configuration with it. A model named there and listed with no context
// window, though it had one when first seen, is one the configuration alone
// keeps alive after the provider dropped it: it is left out.
func (h *Hub) learnModels(ctx context.Context) (changed bool) {
	c, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	list, err := h.oc.Models(c)
	if err != nil || len(list.Items) == 0 {
		return false
	}
	h.mu.Lock()
	h.defaultModel = list.Default
	h.mu.Unlock()
	old := h.textOnlyModels()
	now := textOnlyFrom(old, list.Items)
	if len(now) == 0 {
		// No Copilot listed at all, for now: what was known stands.
		return false
	}
	if reflect.DeepEqual(now, old) {
		return false
	}
	data, _ := json.MarshalIndent(now, "", "  ")
	if err := os.WriteFile(h.textOnlyPath(), append(data, '\n'), 0o644); err != nil {
		return false
	}
	return true
}

// textOnlyFrom is what textOnlyFile is to hold, from what it held and the
// models the server lists.
func textOnlyFrom(old map[string]bool, models []opencode.Model) map[string]bool {
	now := map[string]bool{}
	for _, m := range models {
		if !takesNoPictures(m.ID) {
			continue
		}
		hadContext, known := old[m.ID]
		switch {
		case !known:
			now[m.ID] = m.Context > 0
		case hadContext && m.Context == 0:
			// Gone from the provider: only the configuration keeps it listed.
		default:
			now[m.ID] = hadContext
		}
	}
	return now
}

// clearPictures takes the pictures out of a conversation before a message
// goes to a model that takes none. model "" is the server's default. It does
// says why when it cannot: the message is not sent then, as the model service
// would only turn it down.
func (h *Hub) clearPictures(ctx context.Context, sessionID, model string) error {
	h.mu.Lock()
	if model == "" {
		model = h.defaultModel
	}
	s := h.sess(sessionID)
	state, seen := s.pictures, s.pictureEvents
	h.mu.Unlock()
	if model == "" {
		if list, err := h.oc.Models(ctx); err == nil && list.Default != "" {
			model = list.Default
			h.mu.Lock()
			h.defaultModel = model
			h.mu.Unlock()
		}
	}
	if !takesNoPictures(model) || state == picturesNone {
		return nil
	}
	raw, err := h.oc.RawMessages(ctx, sessionID)
	if err == nil {
		for _, part := range opencode.WithoutPictures(raw, pictureGone, pictureFileGone) {
			if err = h.oc.UpdatePart(ctx, part); err != nil {
				break
			}
		}
	}
	if err != nil {
		return fmt.Errorf("the pictures in this conversation could not be taken out, and GitHub Copilot takes none: %w", err)
	}
	// None now, unless a picture came in meanwhile.
	h.mu.Lock()
	if s := h.sess(sessionID); s.pictureEvents == seen {
		s.pictures = picturesNone
	}
	h.mu.Unlock()
	return nil
}

// picturesOf says whether a conversation held in memory has pictures.
func picturesOf(s *session) int8 {
	for _, m := range s.messages {
		for _, p := range m.Parts {
			if p.Pictures > 0 {
				return picturesSome
			}
		}
	}
	return picturesNone
}
