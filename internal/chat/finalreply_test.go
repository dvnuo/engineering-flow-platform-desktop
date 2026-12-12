package chat

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"testing"

	"engineering-flow-platform-spark/internal/opencode"
	"engineering-flow-platform-spark/internal/store"
)

// An older read can arrive after a question was answered, the assistant
// finished its reply, and the turn ended. It must not make a finished reply
// look like one cut off with its server (which would fail the errand).
func TestAnOlderReadDoesNotCutOffACompletedReply(t *testing.T) {
	if reply := os.Getenv("EFP_TEST_OLDER_READ"); reply != "" {
		fmt.Print(reply + "\n200")
		os.Exit(0)
	}
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := New("demo", "", nil, st, func(string, any) {})
	h.tops["s"] = opencode.Session{ID: "s"}
	var used []opencode.Usage
	h.Usage = func(u opencode.Usage) { used = append(used, u) }
	s := h.sess("s")
	s.loaded = true
	const partial = `[{"info":{"id":"m","sessionID":"s","role":"assistant","time":{"created":1}},"parts":[{"id":"p","type":"text","text":"in mi"}]}]`
	const updated = `[{"info":{"id":"m","sessionID":"s","role":"assistant","time":{"created":1,"completed":3},"tokens":{"output":12}},"parts":[{"id":"p","type":"text","text":"updated"}]}]`
	// The final events overtake the request for the older transcript.
	finish := func(ctx context.Context) {
		h.handle(ctx, opencode.Event{Type: "message.part.updated", Properties: []byte(`{"part":{"id":"p","sessionID":"s","messageID":"m","type":"text","text":"in mind."}}`)})
		h.handle(ctx, opencode.Event{Type: "message.updated", Properties: []byte(`{"info":{"id":"m","sessionID":"s","role":"assistant","time":{"created":1,"completed":2},"tokens":{"output":9}}}`)})
		h.settle("s", s.turn)
		if got := h.Standing("s"); !got.Ended || got.Reply != "in mind." {
			t.Fatalf("the server's reply did not end: %+v", got)
		}
	}
	read := func(snapshot string, during func(context.Context)) {
		t.Helper()
		s.busy = during != nil
		h.oc.Run = func(ctx context.Context, args ...string) *exec.Cmd {
			if during != nil {
				during(ctx)
			}
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestAnOlderReadDoesNotCutOffACompletedReply$")
			cmd.Env = []string{"EFP_TEST_OLDER_READ=" + snapshot}
			return cmd
		}
		if err := h.refresh(t.Context(), "s"); err != nil {
			t.Fatal(err)
		}
	}
	read(partial, finish)
	if got := h.Standing("s"); got.Busy || !got.Whole || !got.Ended || got.Reply != "in mind." {
		t.Fatalf("the late read cut off a completed reply: %+v", got)
	}
	if len(used) != 1 || used[0].Output != 9 || s.messages["m"].Usage == nil || s.messages["m"].Usage.Output != 9 {
		t.Fatalf("the old read changed the completed request's usage: %+v", used)
	}
	read(updated, finish)
	if got := h.Standing("s"); !got.Ended || got.Reply != "updated" || used[len(used)-1].Output != 12 {
		t.Fatalf("a complete snapshot should win: %+v, usage %+v", got, used)
	}
	// With no completion during this read, an unfinished reply really is cut off.
	read(partial, nil)
	if got := h.Standing("s"); !got.Whole || got.Ended || got.Reply != "in mi" {
		t.Fatalf("the separate read did not show the interruption: %+v", got)
	}
	read(partial, func(ctx context.Context) {
		finish(ctx)
		h.handle(ctx, opencode.Event{Type: "message.removed", Properties: []byte(`{"sessionID":"s","messageID":"m"}`)})
	})
	if got := h.Standing("s"); got.Replied || len(s.order) != 0 {
		t.Fatalf("the old read restored a removed reply: %+v", got)
	}
}
