package chat

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/demo/fakeopencode"
)

// A reply whose server ended in the middle of it (the sandbox stopped or
// restarted) is kept by OpenCode with no time of completion and no error.
// Standing says it did not end, and says so only once the conversation was
// read in the connection that asks: before that, nothing is known of it.
func TestAReplyCutOffWithItsServerHasNotEnded(t *testing.T) {
	f := setup(t)
	s, err := f.hub.CreateSession()
	if err != nil {
		t.Fatal(err)
	}
	if err := f.hub.Send(s.ID, "hello there", "", ""); err != nil {
		t.Fatal(err)
	}
	f.rec.wait(t, 0, "the turn to end", idle(s.ID))
	if st := f.hub.Standing(s.ID); st.Busy || !st.Ended || !st.Whole || st.Error != "" || st.Reply == "" {
		t.Fatalf("a reply that came to its end stands as %+v", st)
	}

	// The server ends with the connection here; what it kept is changed as
	// a server that ended in the middle of the reply leaves it. It keeps the
	// turn a moment after it says the turn is over.
	home := ""
	for _, kv := range f.lor.Env {
		if dir, ok := strings.CutPrefix(kv, "MOCKLOR_HOME="); ok {
			home = dir
		}
	}
	kept := filepath.Join(home, "demo.conversations.json")
	for deadline := time.Now().Add(10 * time.Second); keptMessages(kept, s.ID) < 2; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the stand-in did not keep the turn")
		}
	}
	f.hub.Disconnect()
	if err := fakeopencode.CutOff(kept, s.ID, 12); err != nil {
		t.Fatal(err)
	}
	if err := f.hub.Connect(); err != nil {
		t.Fatal(err)
	}
	if st := f.hub.Standing(s.ID); st.Busy || st.Whole || st.Ended {
		t.Fatalf("a conversation this connection has not read stands as %+v", st)
	}
	if _, err := f.hub.Transcript(s.ID); err != nil {
		t.Fatal(err)
	}
	st := f.hub.Standing(s.ID)
	if st.Busy || !st.Whole || st.Ended || st.Error != "" || st.Stopped || len(st.Reply) != 12 {
		t.Fatalf("a reply cut off with its server stands as %+v", st)
	}
}

// keptMessages counts the messages of a conversation in what a stand-in
// server kept.
func keptMessages(path, session string) int {
	data, _ := os.ReadFile(path)
	var kept map[string]struct {
		Messages []json.RawMessage `json:"messages"`
	}
	if json.Unmarshal(data, &kept) != nil {
		return 0
	}
	return len(kept[session].Messages)
}
