package apps

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// The assistant permission: an app hands a piece of work to one of the
// member's assistants, as a new conversation of theirs with the app's words
// and files from its folders, and reads how that conversation stands. It is
// how an app that watches something asks for a look when what it sees makes
// no sense to it. The member is told of each conversation an app starts, and
// it is theirs like any other: the app reads only the conversations it
// started, and only their last reply.

// PermissionAssistant is the assistant permission.
const PermissionAssistant = "assistant"

const (
	maxHandOffPrompt = 32 << 10
	maxHandOffFiles  = 10
	maxHandOffTitle  = 120
	// handOffsPerHour is how many conversations an app starts in an hour:
	// each one is the member's to read.
	handOffsPerHour = 6
	maxReplyText    = 64 << 10
)

// AssistantInfo is one of the member's assistants, as an app sees it.
type AssistantInfo struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Connected bool   `json:"connected"` // whether it is running now; a hand-off starts it when not
}

// HandOff is a piece of work an app hands to an assistant.
type HandOff struct {
	App       string   // the app's id
	AppName   string   // its name, as the member knows it
	Assistant string   // the assistant's id
	Title     string   // the conversation's title, after the app's name
	Prompt    string   // the app's words
	Files     []string // files on this computer, in the app's folders, to attach
	Scheduled bool     // whether no one is watching the app
}

// AssistantReply is how a conversation an app started stands.
type AssistantReply struct {
	Busy    bool   `json:"busy"`    // the assistant is still working on it
	Waiting bool   `json:"waiting"` // it waits for the member: a question, or a permission
	Text    string `json:"text"`    // its last reply, "" while there is none
	Error   string `json:"error,omitempty"`
}

// Assistants are the member's assistants, as apps use them (internal/desktop).
type Assistants interface {
	List(ctx context.Context) ([]AssistantInfo, error)
	// HandOff starts the conversation and sends the app's words, and says which conversation it is.
	HandOff(ctx context.Context, h HandOff) (string, error)
	Reply(ctx context.Context, assistant, conversation string) (AssistantReply, error)
}

func (d *Dispatcher) assistant(ctx context.Context, sess *Session, method string, params json.RawMessage) (any, error) {
	if !sess.Allowed(PermissionAssistant) {
		return nil, fail(CodeNotAllowed, "this app was not allowed to hand work to an assistant")
	}
	if d.Assistants == nil {
		return nil, fail(CodeNotFound, "Spark has no assistants here")
	}
	run, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(sess.Ctx, cancel)
	defer stop()
	switch method {
	case "spark.assistant.list":
		list, err := d.Assistants.List(run)
		if err != nil {
			return nil, fail(CodeFailed, "%s", err.Error())
		}
		if list == nil {
			list = []AssistantInfo{}
		}
		return map[string]any{"assistants": list}, nil
	case "spark.assistant.start":
		return d.handOff(run, sess, params)
	case "spark.assistant.reply":
		var p struct {
			Assistant    string `json:"assistant"`
			Conversation string `json:"conversation"`
		}
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		if !d.Store.HandedOff(sess.App, p.Assistant, p.Conversation) {
			return nil, fail(CodeNotFound, "this app started no such conversation; it reads only the ones it started")
		}
		reply, err := d.Assistants.Reply(run, p.Assistant, p.Conversation)
		if err != nil {
			return nil, fail(CodeFailed, "%s", err.Error())
		}
		if len(reply.Text) > maxReplyText {
			cut := maxReplyText
			for cut > 0 && !utf8.RuneStart(reply.Text[cut]) {
				cut--
			}
			reply.Text = reply.Text[:cut] + "…"
		}
		return reply, nil
	}
	return nil, fail(CodeUnknownMethod, "Spark has no method %s", method)
}

func (d *Dispatcher) handOff(ctx context.Context, sess *Session, params json.RawMessage) (any, error) {
	var p struct {
		Assistant string  `json:"assistant"`
		Title     string  `json:"title"`
		Prompt    string  `json:"prompt"`
		Files     []where `json:"files"`
	}
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	title := strings.Join(strings.FieldsFunc(p.Title, unicode.IsControl), " ")
	title = strings.TrimSpace(title)
	switch {
	case strings.TrimSpace(p.Assistant) == "":
		return nil, fail(CodeBadParams, "name the assistant (spark.assistant.list gives them)")
	case strings.TrimSpace(p.Prompt) == "":
		return nil, fail(CodeBadParams, "say what the assistant should do")
	case len(p.Prompt) > maxHandOffPrompt:
		return nil, fail(CodeBadParams, "an app's words to an assistant are at most %d KB; attach the rest as files", maxHandOffPrompt>>10)
	case utf8.RuneCountInString(title) > maxHandOffTitle:
		return nil, fail(CodeBadParams, "a title is at most %d characters", maxHandOffTitle)
	case len(p.Files) > maxHandOffFiles:
		return nil, fail(CodeBadParams, "an app attaches at most %d files", maxHandOffFiles)
	}
	var files []string
	for _, w := range p.Files {
		path, err := d.attachable(sess, w)
		if err != nil {
			return nil, err
		}
		files = append(files, path)
	}
	started := time.Now()
	if why := d.handOffAllowed(sess.App, started); why != "" {
		return nil, fail(CodeFailed, "%s", why)
	}
	conversation, err := d.Assistants.HandOff(ctx, HandOff{
		App: sess.App, AppName: sess.Name, Assistant: p.Assistant, Title: title, Prompt: p.Prompt,
		Files: files, Scheduled: sess.Scheduled != nil,
	})
	if err != nil {
		d.handOffFailed(sess.App, started)
		return nil, fail(CodeFailed, "%s", err.Error())
	}
	if err := d.Store.AddHandOff(sess.App, p.Assistant, conversation); err != nil {
		return nil, d.wrap(err)
	}
	return map[string]any{"assistant": p.Assistant, "conversation": conversation}, nil
}

// attachable is where a file the app attaches is on this computer: a file
// in one of its folders, not one the member picked for it to read.
func (d *Dispatcher) attachable(sess *Session, w where) (string, error) {
	if w.File != "" {
		return "", fail(CodeBadParams, "an app attaches files from its folders; write a copy into its own folder first")
	}
	root, rel, err := d.open(sess, w)
	if err != nil {
		return "", err
	}
	info, err := root.Stat(rel)
	root.Close()
	if err != nil || !info.Mode().IsRegular() {
		return "", fail(CodeNotFound, "%s is not a file there", w.Path)
	}
	if info.Size() > maxFileBytes {
		return "", fail(CodeBadParams, "an app attaches files of at most %d MB", maxFileBytes>>20)
	}
	dir, _ := d.grantedFolder(sess, w.Folder)
	path := filepath.Join(dir, filepath.FromSlash(rel))
	if !inside(path, dir) {
		return "", fail(CodeNotFound, "%s is not a file there", w.Path)
	}
	if _, err := os.Stat(path); err != nil {
		return "", fail(CodeNotFound, "%s is not a file there", w.Path)
	}
	return path, nil
}

// handOffAllowed says why an app may start no conversation now, or counts
// this one and says "".
func (d *Dispatcher) handOffAllowed(app string, now time.Time) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.started == nil {
		d.started = map[string][]time.Time{}
	}
	var recent []time.Time
	for _, at := range d.started[app] {
		if now.Sub(at) < time.Hour {
			recent = append(recent, at)
		}
	}
	if len(recent) >= handOffsPerHour {
		wait := max((time.Hour - now.Sub(recent[0])).Round(time.Minute), time.Minute)
		return fmt.Sprintf("this app started %d conversations in the last hour; it may start another in %s", handOffsPerHour, wait)
	}
	d.started[app] = append(recent, now)
	return ""
}

// handOffFailed takes back the hand-off counted at at: no conversation started.
func (d *Dispatcher) handOffFailed(app string, at time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	list := d.started[app]
	for i := len(list) - 1; i >= 0; i-- {
		if list[i].Equal(at) {
			d.started[app] = append(list[:i:i], list[i+1:]...)
			return
		}
	}
}
