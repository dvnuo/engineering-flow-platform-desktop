// Package share makes the copy of a conversation that the EFP Portal keeps
// when a member shares it (docs/DESKTOP_CONTRACT.md in the Portal's
// repository, the section on shared conversations).
//
// The conversation is on this computer, so the Portal cannot read it: the
// app sends what the Portal's share page shows, in the shape that page reads
// (a shared session's transcript), and the pictures attached to the member's
// messages, each named by the SHA-256 of its content. What the agent thought
// to itself is left out, and a tool call is one line: what it did, not what
// came back.
package share

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"engineering-flow-platform-desktop/internal/opencode"
)

// The audiences a link may have, as the Portal names them.
const (
	ScopeGroup   = "group"   // the member's group on the Portal
	ScopeMembers = "members" // every member signed in to the Portal
	ScopeAnyone  = "anyone"  // whoever has the link
)

// ValidScope says whether s is an audience the Portal knows.
func ValidScope(s string) bool {
	return s == ScopeGroup || s == ScopeMembers || s == ScopeAnyone
}

// The Portal's limits, a little inside them: what it refuses is not sent.
const (
	MaxMessages      = 2000
	MaxMarkdown      = 200_000 // characters of one message
	MaxImage         = 8 << 20
	MaxImages        = 40
	MaxImagesTotal   = 12 << 20 // the copy goes in one request, in base64
	maxAttachments   = 20
	maxTitle         = 255
	maxAssistantName = 120
)

// maxBody is the most the copy may weigh as sent: the Portal takes a request
// of up to its upload limit, 25 MB unless set otherwise.
var maxBody = 24 << 20

// Copy is what is sent to the Portal.
type Copy struct {
	Scope     string    `json:"scope"`
	Title     string    `json:"title"`
	Assistant string    `json:"assistant_name"`
	Messages  []Message `json:"messages"`
	Images    []Image   `json:"images"`
}

// Message is one row of the shared transcript.
type Message struct {
	Role        string       `json:"role"` // user or assistant
	Kind        string       `json:"kind"` // message, or tool for the line of a tool call
	Markdown    string       `json:"markdown"`
	Timestamp   int64        `json:"timestamp,omitempty"` // milliseconds since the epoch
	Model       string       `json:"model,omitempty"`
	Attachments []Attachment `json:"attachments,omitempty"`
}

// Attachment is a file of a member's message: a picture carries the id of
// its Image, any other file only its name.
type Attachment struct {
	Name   string `json:"name"`
	FileID string `json:"file_id,omitempty"`
}

// Image is a picture the copy shows, its content in base64.
type Image struct {
	FileID string `json:"file_id"`
	Data   string `json:"data"`
}

// Options say what Build needs besides the messages.
type Options struct {
	Scope     string
	Title     string // the conversation's title; empty when it has none of its own
	Assistant string // the agent's name
	// Revert is the first message an undo took back: it and what follows are
	// not part of the conversation.
	Revert string
	// ReadImage reads a picture by its path in the sandbox: its content, or an
	// error for a file that is not a picture or cannot be read.
	ReadImage func(path string) ([]byte, error)
}

// AttachedLabels are the lines that start a message's list of attached
// files, in each of the app's languages (the page's attachedFiles text).
var AttachedLabels = []string{"Attached files:", "附带的文件：", "附帶的檔案："}

var listedFile = regexp.MustCompile(`^- /\S`)

// SplitAttachments parses what the page sends for a message with files: the
// text, then a blank line, a label and the files' paths in the sandbox, one
// per line. It returns the text without the list, and the paths.
func SplitAttachments(text string) (string, []string) {
	for _, label := range AttachedLabels {
		at := strings.LastIndex(text, label+"\n")
		if at < 0 || (at > 0 && (at < 2 || text[at-2:at] != "\n\n")) {
			continue
		}
		lines := strings.Split(text[at+len(label)+1:], "\n")
		ok := true
		for _, line := range lines {
			if !listedFile.MatchString(line) {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		paths := make([]string, 0, len(lines))
		for _, line := range lines {
			paths = append(paths, strings.TrimSpace(line[2:]))
		}
		if at == 0 {
			return "", paths
		}
		return text[:at-2], paths
	}
	return text, nil
}

// pictureName is the attachments the page shows as pictures, and that are sent.
var pictureName = regexp.MustCompile(`(?i)\.(png|jpe?g|gif|webp|bmp)$`)

// Build makes the copy of a conversation.
func Build(messages []opencode.Message, o Options) (Copy, error) {
	if !ValidScope(o.Scope) {
		return Copy{}, fmt.Errorf("%q is not someone a conversation can be shared with", o.Scope)
	}
	c := Copy{
		Scope: o.Scope, Title: clip(oneLine(o.Title), maxTitle), Assistant: clip(oneLine(o.Assistant), maxAssistantName),
		Messages: []Message{}, Images: []Image{},
	}
	sent := map[string]bool{}
	total := 0
	picture := func(path string) string {
		if o.ReadImage == nil {
			return ""
		}
		data, err := o.ReadImage(path)
		if err != nil || len(data) == 0 || len(data) > MaxImage {
			return ""
		}
		sum := sha256.Sum256(data)
		id := hex.EncodeToString(sum[:])
		if sent[id] {
			return id // one already sent is shown again, however many there are
		}
		if len(c.Images) >= MaxImages || total+len(data) > MaxImagesTotal {
			return "" // shown by its name only
		}
		total += len(data)
		sent[id] = true
		c.Images = append(c.Images, Image{FileID: id, Data: base64.StdEncoding.EncodeToString(data)})
		return id
	}

	for _, m := range messages {
		if o.Revert != "" && m.ID == o.Revert {
			break
		}
		switch m.Role {
		case "user":
			c.Messages = append(c.Messages, userMessage(m, picture))
		case "assistant":
			c.Messages = append(c.Messages, replyRows(m)...)
		}
	}
	// What is empty is not shown.
	kept := c.Messages[:0]
	for _, row := range c.Messages {
		if strings.TrimSpace(row.Markdown) != "" || len(row.Attachments) > 0 {
			kept = append(kept, row)
		}
	}
	c.Messages = kept
	if len(c.Messages) == 0 {
		return Copy{}, errors.New("the conversation has nothing in it to share yet")
	}
	if len(c.Messages) > MaxMessages {
		return Copy{}, fmt.Errorf("the conversation is too long to share (more than %d messages)", MaxMessages)
	}
	return fit(c)
}

// fit keeps the copy within one request the Portal takes: the pictures that
// do not fit after the text are shown by their name only.
func fit(c Copy) (Copy, error) {
	text, err := json.Marshal(Copy{Scope: c.Scope, Title: c.Title, Assistant: c.Assistant, Messages: c.Messages})
	if err != nil {
		return Copy{}, err
	}
	size := len(text)
	if size > maxBody {
		return Copy{}, errors.New("the conversation is too large to share")
	}
	dropped := map[string]bool{}
	kept := c.Images[:0]
	for _, img := range c.Images {
		n := len(img.FileID) + len(img.Data) + 32 // and the image's JSON around them
		if size+n > maxBody {
			dropped[img.FileID] = true
			continue
		}
		size += n
		kept = append(kept, img)
	}
	c.Images = kept
	if len(dropped) > 0 {
		for i := range c.Messages {
			for j := range c.Messages[i].Attachments {
				if dropped[c.Messages[i].Attachments[j].FileID] {
					c.Messages[i].Attachments[j].FileID = ""
				}
			}
		}
	}
	return c, nil
}

func userMessage(m opencode.Message, picture func(string) string) Message {
	var texts []string
	var files []Attachment
	for _, p := range m.Parts {
		switch p.Type {
		case "text":
			texts = append(texts, p.Text)
		case "file":
			if p.Text != "" {
				files = append(files, Attachment{Name: baseName(p.Text)})
			}
		}
	}
	body, paths := SplitAttachments(strings.Join(texts, "\n"))
	for _, path := range paths {
		a := Attachment{Name: baseName(path)}
		if pictureName.MatchString(path) {
			a.FileID = picture(path)
		}
		files = append(files, a)
	}
	if len(files) > maxAttachments {
		files = files[:maxAttachments]
	}
	return Message{Role: "user", Kind: "message", Markdown: clip(body, MaxMarkdown), Timestamp: m.Created, Attachments: files}
}

// replyRows is one reply step in order: its text, and a line for each tool it called.
func replyRows(m opencode.Message) []Message {
	var rows []Message
	var text []string
	flush := func() {
		if len(text) > 0 {
			rows = append(rows, Message{
				Role: "assistant", Kind: "message", Markdown: clip(strings.Join(text, "\n\n"), MaxMarkdown),
				Timestamp: m.Created, Model: m.Model,
			})
		}
		text = nil
	}
	for _, p := range m.Parts {
		switch p.Type {
		case "text":
			if strings.TrimSpace(p.Text) != "" {
				text = append(text, p.Text)
			}
		case "tool":
			flush()
			rows = append(rows, Message{Role: "assistant", Kind: "tool", Markdown: toolLine(p), Timestamp: m.Created, Model: m.Model})
		}
	}
	flush()
	if m.Error != "" && m.Error != "aborted" {
		rows = append(rows, Message{Role: "assistant", Kind: "message", Markdown: "> " + oneLine(m.Error), Timestamp: m.Created, Model: m.Model})
	}
	return rows
}

// toolLine says what a tool call did in one line: the tool, and its own
// title or a summary of what it was given.
func toolLine(p opencode.Part) string {
	what := p.Title
	if what == "" {
		what = p.Summary
	}
	line := "`" + strings.ReplaceAll(p.Tool, "`", "") + "`"
	if what = clip(oneLine(what), 300); what != "" {
		line += " " + what
	}
	if p.Status == "error" {
		line += " ✗"
	}
	return line
}

func baseName(path string) string {
	path = strings.TrimRight(strings.ReplaceAll(path, "\\", "/"), "/")
	if i := strings.LastIndex(path, "/"); i >= 0 {
		return path[i+1:]
	}
	return path
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// clip keeps at most n characters of s.
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n])
}
