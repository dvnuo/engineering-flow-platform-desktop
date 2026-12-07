// Package appdev is `efp app`: an assistant tries the Spark app it is making,
// in the panel beside the member's conversation with it. It opens the app
// there, reads its page and what it logged, clicks and types in it, and takes
// pictures of it, the way a person checks their own work. What the assistant
// asks goes to Spark's page, which holds the app's frame (frontend/src/trial.ts);
// the frame carries it out with Spark's helper (internal/apps/sdk/dev.js).
// While the assistant drives the app, the page keeps it from the member's
// files, phones, connectors and model and from what only the member's own
// click may do.
package appdev

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Trial is what Spark keeps of the apps tried beside a conversation: the
// questions the page has not answered yet, and the folder each assistant
// tried last, which `efp app open` opens again when it names none.
type Trial struct {
	// Send gives a question to Spark's page, which holds the app's frame;
	// its answer comes back through Answer.
	Send func(Ask) error
	// Making lists the folders of the apps an assistant is making in its
	// project, for `efp app open` with no folder named.
	Making func(agent string) []string

	mu      sync.Mutex
	waiting map[string]chan reply
	last    map[string]string // assistant -> app folder
}

type reply struct {
	result json.RawMessage
	err    string
}

// Ask is one question to the page.
type Ask struct {
	ID    string         `json:"id"`
	Agent string         `json:"agent"`
	Op    string         `json:"op"`
	Args  map[string]any `json:"args"`
}

// Tried notes that agent's app in folder was opened beside its conversation.
func (t *Trial) Tried(agent, folder string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.last == nil {
		t.last = map[string]string{}
	}
	t.last[agent] = folder
}

func (t *Trial) lastTried(agent string) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.last[agent]
}

// Answer is the page's answer to a question: what came of it as JSON, or why
// it could not be done.
func (t *Trial) Answer(id, result, problem string) {
	t.mu.Lock()
	ch := t.waiting[id]
	t.mu.Unlock()
	if ch == nil {
		return // asked too long ago, or never
	}
	select {
	case ch <- reply{result: json.RawMessage(result), err: problem}:
	default:
	}
}

// ask asks Spark's page about the app tried beside the conversation of
// agent, and waits for the answer for as long as within.
func (t *Trial) ask(ctx context.Context, agent, op string, args map[string]any, within time.Duration) (json.RawMessage, error) {
	if t.Send == nil {
		return nil, errors.New("Spark's window is not open")
	}
	random := make([]byte, 8)
	_, _ = rand.Read(random)
	id := hex.EncodeToString(random)
	ch := make(chan reply, 1)
	t.mu.Lock()
	if t.waiting == nil {
		t.waiting = map[string]chan reply{}
	}
	t.waiting[id] = ch
	t.mu.Unlock()
	defer func() {
		t.mu.Lock()
		delete(t.waiting, id)
		t.mu.Unlock()
	}()
	if args == nil {
		args = map[string]any{}
	}
	if err := t.Send(Ask{ID: id, Agent: agent, Op: op, Args: args}); err != nil {
		return nil, err
	}
	timer := time.NewTimer(within)
	defer timer.Stop()
	select {
	case r := <-ch:
		if r.err != "" {
			return nil, errors.New(r.err)
		}
		return r.result, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timer.C:
		return nil, errors.New("Spark's window did not answer in time; it may be busy. Try again")
	}
}

// The most files a folder's stamp looks at: an app is a few dozen.
const stampFiles = 5000

// FolderStamp says which version of an app's folder is on disk: it changes
// when a file in it is written, added or removed, and the page then loads the
// app again.
func FolderStamp(folder string) (string, error) {
	var count, size int64
	var newest time.Time
	err := filepath.WalkDir(folder, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // a file that went away while it was read
		}
		if d.IsDir() && path != folder && strings.HasPrefix(d.Name(), ".") {
			return filepath.SkipDir
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		count++
		if !d.IsDir() {
			size += info.Size()
		}
		if info.ModTime().After(newest) {
			newest = info.ModTime()
		}
		if count >= stampFiles {
			return filepath.SkipAll
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if count == 0 {
		return "", fmt.Errorf("%s is gone", folder)
	}
	return fmt.Sprintf("%d-%d-%d", count, size, newest.UnixNano()), nil
}
