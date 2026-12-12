package chat

import (
	"testing"

	"engineering-flow-platform-spark/internal/opencode"
)

// The page may send the member's waiting message as soon as the first
// announcement of the run's end arrives. Deliver the second one only after
// begin, before the server has said that the member's turn is busy.
func TestASecondIdleDoesNotEndTheFollowingTurn(t *testing.T) {
	h := New("demo", "", nil, nil, func(string, any) {})
	h.blind = false
	h.sess("s").fetching = true // do not fetch a transcript from a server
	busy := opencode.Event{Type: "session.status", Properties: []byte(`{"sessionID":"s","status":{"type":"busy"}}`)}
	end := opencode.Event{Type: "session.status", Properties: []byte(`{"sessionID":"s","status":{"type":"idle"}}`)}
	idle := opencode.Event{Type: "session.idle", Properties: []byte(`{"sessionID":"s"}`)}
	if _, running, err := h.begin("s", "run", true); err != nil || running {
		t.Fatalf("begin run: %v, already running: %v", err, running)
	}
	h.handle(t.Context(), busy)
	h.handle(t.Context(), end)
	if got := h.Standing("s"); got.Busy || !got.At("run") {
		t.Fatalf("the first idle did not end the run: %+v", got)
	}
	if _, running, err := h.begin("s", "", false); err != nil || running {
		t.Fatalf("begin member's turn: %v, already running: %v", err, running)
	}
	// An event in another conversation does not split the pair.
	h.handle(t.Context(), opencode.Event{Type: "session.status", Properties: []byte(`{"sessionID":"other","status":{"type":"busy"}}`)})
	h.handle(t.Context(), idle)
	if got := h.Standing("s"); !got.Busy || !got.At("") {
		t.Errorf("the repeated idle ended the member's turn: %+v", got)
	}
	h.handle(t.Context(), busy)
	if got := h.Standing("s"); !got.Busy || !got.At("") || got.Before == nil || !got.Before.At("run") {
		t.Errorf("the member's turn was mistaken for a shared turn: %+v", got)
	}
	// A server that says session.idle alone still ends a turn.
	h.handle(t.Context(), idle)
	if got := h.Standing("s"); got.Busy || !got.At("") {
		t.Errorf("the member's own idle did not end their turn: %+v", got)
	}

	// With the second announcement missing, a fresh status still starts
	// the next turn and a single idle ends it.
	h.handle(t.Context(), end)
	h.handle(t.Context(), busy)
	h.handle(t.Context(), idle)
	if got := h.Standing("s"); got.Busy || !got.Shared {
		t.Errorf("the separate turn was not recognized and ended: %+v", got)
	}
}
