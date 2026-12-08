package apps

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeAssistants stand for the member's assistants.
type fakeAssistants struct {
	mu   sync.Mutex
	offs []HandOff
}

func (f *fakeAssistants) List(context.Context) ([]AssistantInfo, error) {
	return []AssistantInfo{{ID: "ops", Name: "ops", Connected: true}}, nil
}

func (f *fakeAssistants) HandOff(_ context.Context, h HandOff) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if h.Assistant == "down" {
		return "", errors.New("the assistant could not start")
	}
	f.offs = append(f.offs, h)
	return "ses_" + string(rune('a'+len(f.offs))), nil
}

func (f *fakeAssistants) Reply(context.Context, string, string) (AssistantReply, error) {
	return AssistantReply{Text: "The new instance fails its health check."}, nil
}

func TestAnAppHandsWorkToAnAssistant(t *testing.T) {
	w := newWorld(t)
	a := &fakeAssistants{}
	w.d.Assistants = a
	none := w.open(t, PermissionFiles)
	for _, method := range []string{"spark.assistant.list", "spark.assistant.start", "spark.assistant.reply"} {
		if _, e := call(t, w, none, method, map[string]any{}); e == nil || e.Code != CodeNotAllowed {
			t.Fatalf("%s without the assistant permission: %v", method, e)
		}
	}
	sess := w.open(t, PermissionAssistant)
	got, e := call(t, w, sess, "spark.assistant.list", nil)
	if e != nil || len(got["assistants"].([]any)) != 1 {
		t.Fatalf("list: %v %v", got, e)
	}

	work := w.d.Store.WorkDir("app-1")
	_ = os.MkdirAll(filepath.Join(work, "stall"), 0o700)
	_ = os.WriteFile(filepath.Join(work, "stall", "activities.json"), []byte("{}"), 0o600)
	for _, bad := range []map[string]any{
		{"assistant": "", "prompt": "look"},
		{"assistant": "ops", "prompt": " "},
		{"assistant": "ops", "prompt": strings.Repeat("x", 33<<10)},
		{"assistant": "ops", "prompt": "look", "files": []map[string]any{{"folder": "app", "path": "missing.json"}}},
		{"assistant": "ops", "prompt": "look", "files": []map[string]any{{"folder": "app", "path": "../grants.json"}}},
		{"assistant": "ops", "prompt": "look", "files": []map[string]any{{"file": "f1"}}},
	} {
		if _, e := call(t, w, sess, "spark.assistant.start", bad); e == nil {
			t.Fatalf("%v was taken", bad)
		}
	}
	got, e = call(t, w, sess, "spark.assistant.start", map[string]any{"assistant": "ops", "title": "dev\nweb-asg stalled", "prompt": "Why is the refresh stuck?",
		"files": []map[string]any{{"folder": "app", "path": "stall/activities.json"}}})
	if e != nil {
		t.Fatal(e)
	}
	conversation := got["conversation"].(string)
	h := a.offs[0]
	if h.App != "app-1" || h.AppName != "Hello" || h.Title != "dev web-asg stalled" || len(h.Files) != 1 ||
		h.Files[0] != filepath.Join(work, "stall", "activities.json") || h.Scheduled {
		t.Fatalf("handed %+v", h)
	}

	// It reads only the conversations it started.
	if _, e := call(t, w, sess, "spark.assistant.reply", map[string]any{"assistant": "ops", "conversation": "ses_member"}); e == nil || e.Code != CodeNotFound {
		t.Fatalf("another conversation: %v", e)
	}
	got, e = call(t, w, sess, "spark.assistant.reply", map[string]any{"assistant": "ops", "conversation": conversation})
	if e != nil || got["text"] != "The new instance fails its health check." {
		t.Fatalf("reply: %v %v", got, e)
	}

	// At most six an hour; one that did not start is not counted.
	for range handOffsPerHour + 2 {
		if _, e := call(t, w, sess, "spark.assistant.start", map[string]any{"assistant": "down", "prompt": "again"}); e == nil || !strings.Contains(e.Message, "could not start") {
			t.Fatalf("a failing one: %v", e)
		}
	}
	for range handOffsPerHour - 1 {
		if _, e := call(t, w, sess, "spark.assistant.start", map[string]any{"assistant": "ops", "prompt": "again"}); e != nil {
			t.Fatal(e)
		}
	}
	if _, e := call(t, w, sess, "spark.assistant.start", map[string]any{"assistant": "ops", "prompt": "again"}); e == nil || !strings.Contains(e.Message, "in the last hour") {
		t.Fatalf("a seventh: %v", e)
	}
	if why := w.d.handOffAllowed("app-1", time.Now().Add(61*time.Minute)); why != "" {
		t.Fatalf("an hour later: %s", why)
	}
}
