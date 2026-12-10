package opencode

import (
	"context"
	"net/url"
	"strings"
)

// Pictures in a conversation. OpenCode keeps a picture a tool returned (its
// read tool on a PNG, an MCP server's screenshot) with the tool's result, and
// sends it again with every later request of the conversation. A model
// service that takes no pictures then turns down every request, whatever is
// said; taking them out of what is kept ends that (internal/chat/pictures.go).

// IsPicture says whether a media type is a picture's.
func IsPicture(mime string) bool {
	mime, _, _ = strings.Cut(strings.ToLower(strings.TrimSpace(mime)), ";")
	return strings.HasPrefix(mime, "image/")
}

// picturesIn counts the pictures a part carries: those of a tool's result, or
// the part itself when it is a picture file.
func picturesIn(p obj) int {
	switch str(p, "type") {
	case "tool":
		n := 0
		list, _ := asObj(p["state"])["attachments"].([]any)
		for _, a := range list {
			if IsPicture(str(asObj(a), "mime")) {
				n++
			}
		}
		return n
	case "file":
		if IsPicture(str(p, "mime")) {
			return 1
		}
	}
	return 0
}

// WithoutPictures returns the parts of a conversation (as the server gives
// its messages) that carry pictures, each with its pictures taken out: a
// tool's result keeps its words and anything else it returned, and says what
// became of the pictures (note); a picture file becomes a line that names it
// (fileNote, with %s for its name), which the model reads and the
// conversation does not show. The parts go back to the server as they are.
func WithoutPictures(messages any, note, fileNote string) []map[string]any {
	list, _ := messages.([]any)
	out := []map[string]any{}
	for _, item := range list {
		parts, _ := asObj(item)["parts"].([]any)
		for _, raw := range parts {
			p := asObj(raw)
			if picturesIn(p) == 0 {
				continue
			}
			switch str(p, "type") {
			case "tool":
				state := asObj(p["state"])
				attachments, _ := state["attachments"].([]any)
				kept := []any{}
				for _, a := range attachments {
					if !IsPicture(str(asObj(a), "mime")) {
						kept = append(kept, a)
					}
				}
				changed := obj{}
				for k, v := range state {
					changed[k] = v
				}
				if len(kept) > 0 {
					changed["attachments"] = kept
				} else {
					delete(changed, "attachments")
				}
				words := strings.TrimRight(str(state, "output"), "\n")
				if words != "" {
					words += "\n\n"
				}
				changed["output"] = words + note
				part := obj{}
				for k, v := range p {
					part[k] = v
				}
				part["state"] = changed
				out = append(out, part)
			case "file":
				name := str(p, "filename")
				if name == "" {
					name = "picture"
				}
				out = append(out, obj{
					"id": str(p, "id"), "sessionID": str(p, "sessionID", "sessionId"), "messageID": str(p, "messageID", "messageId"),
					"type": "text", "text": strings.Replace(fileNote, "%s", name, 1), "synthetic": true,
				})
			}
		}
	}
	return out
}

// RawMessages returns a session's messages as the server gives them, with
// nothing left out: what WithoutPictures reads.
func (c *Client) RawMessages(ctx context.Context, sessionID string) (any, error) {
	return c.get(ctx, "/session/"+url.PathEscape(sessionID)+"/message")
}

// UpdatePart writes one part of a message again, as it is given.
func (c *Client) UpdatePart(ctx context.Context, part map[string]any) error {
	session, message, id := str(part, "sessionID", "sessionId"), str(part, "messageID", "messageId"), str(part, "id")
	path := "/session/" + url.PathEscape(session) + "/message/" + url.PathEscape(message) + "/part/" + url.PathEscape(id)
	return c.Do(ctx, "PATCH", path, part, nil)
}
