package chat

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/lorica"
	"engineering-flow-platform-spark/internal/opencode"
	"engineering-flow-platform-spark/internal/store"
)

func say(id, role string, texts ...string) opencode.Message {
	m := opencode.Message{ID: id, Role: role, Parts: []opencode.Part{}}
	for i, t := range texts {
		m.Parts = append(m.Parts, opencode.Part{ID: id + "-" + string(rune('a'+i)), Type: "text", Text: t})
	}
	return m
}

// offline is a hub that never connects, over a store holding copies of conversations.
func offline(t *testing.T) (*Hub, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "store"))
	if err != nil {
		t.Fatal(err)
	}
	return New("demo", filepath.Join(dir, "project"), &lorica.Client{}, st, func(string, any) {}), st
}

func TestSearchFindsWhatWasSaid(t *testing.T) {
	h, st := offline(t)
	st.SaveCache("demo", "sessions", []opencode.Session{
		{ID: "ses_1", Title: "Login times out", Updated: 300},
		{ID: "ses_2", Title: "New session - 2026-12-06T08:00:00.000Z", Updated: 200},
		{ID: "ses_3", Title: "Billing export", Updated: 100},
		{ID: "ses_4", Title: "Not fetched yet", Updated: 50},
		{ID: "ses_child", Title: "a subagent's", ParentID: "ses_1", Updated: 400},
	})
	long := strings.Repeat("filler words here ", 10)
	st.SaveCache("demo", "ses_1", []opencode.Message{
		say("msg_1", "user", "Why does the login page time out behind the proxy?"),
		say("msg_2", "assistant", "## Finding\n\n**The proxy** drops idle connections after `30 s`, "+long+"and the client retries every 45 s."),
		say("msg_3", "user", "Shorten the RETRY interval of the client then."),
	})
	st.SaveCache("demo", "ses_2", []opencode.Message{
		say("msg_4", "user", "上周构建失败了几次？"),
		say("msg_5", "assistant", "一共 4 次，其中 3 次是同一个不稳定的测试。"),
	})
	st.SaveCache("demo", "ses_3", []opencode.Message{
		say("msg_6", "user", "The nightly export misses the last hour"),
		say("msg_7", "assistant", "| step | now |\n|---|---|\n| query | cuts at UTC |\n\n```go\nexport := time.Now()\n```"),
	})

	// Words in any order and any case, in what the assistant said: the
	// first message with all of them is the one shown.
	r := h.Search("  client RETRIES ")
	if len(r.Hits) != 1 || r.Hits[0].SessionID != "ses_1" {
		t.Fatalf("hits: %+v", r.Hits)
	}
	hit := r.Hits[0]
	if hit.MessageID != "msg_2" || hit.Role != "assistant" || hit.Matches != 1 || hit.Title != "Login times out" {
		t.Errorf("hit: %+v", hit)
	}
	if !strings.HasPrefix(hit.Snippet, "…") || !strings.Contains(hit.Snippet, "the client retries every 45 s.") || strings.HasSuffix(hit.Snippet, "…") {
		t.Errorf("snippet: %q", hit.Snippet)
	}
	if len([]rune(hit.Snippet)) > snippetLength+2 {
		t.Errorf("snippet is %d characters long", len([]rune(hit.Snippet)))
	}
	// Markdown's marks are not part of what was said.
	r = h.Search("finding the proxy drops idle")
	if len(r.Hits) != 1 || r.Hits[0].Snippet[:20] != "Finding The proxy dr" {
		t.Errorf("markdown: %+v", r.Hits)
	}

	// The member's words, counted in every message that has them.
	r = h.Search("proxy")
	if len(r.Hits) != 1 || r.Hits[0].MessageID != "msg_1" || r.Hits[0].Role != "user" || r.Hits[0].Matches != 2 {
		t.Errorf("proxy: %+v", r.Hits)
	}

	// Chinese has no spaces between words: a piece of a sentence is found.
	r = h.Search("不稳定")
	if len(r.Hits) != 1 || r.Hits[0].SessionID != "ses_2" || r.Hits[0].Snippet != "一共 4 次，其中 3 次是同一个不稳定的测试。" {
		t.Errorf("不稳定: %+v", r.Hits)
	}

	// Titles count, newest first; OpenCode's name for an untitled one does not.
	r = h.Search("e")
	if len(r.Hits) != 3 || r.Hits[0].SessionID != "ses_1" || r.Hits[1].SessionID != "ses_3" || r.Hits[2].SessionID != "ses_4" {
		t.Fatalf("e: %+v", r.Hits)
	}
	if r.Hits[2].MessageID != "" || r.Hits[2].Matches != 0 {
		t.Errorf("a title only: %+v", r.Hits[2])
	}
	if r := h.Search("new session"); len(r.Hits) != 0 {
		t.Errorf("untitled: %+v", r.Hits)
	}
	// A subagent's conversation is not one of the list.
	if r := h.Search("subagent"); len(r.Hits) != 0 {
		t.Errorf("subagent: %+v", r.Hits)
	}

	// A table's rule and a code fence are not text; the code is.
	r = h.Search("cuts at utc export := time.now()")
	if len(r.Hits) != 1 || r.Hits[0].Snippet != "| step | now | | query | cuts at UTC | export := time.Now()" {
		t.Errorf("table and code: %+v", r.Hits)
	}

	// Every word must be in the same message or the title.
	if r := h.Search("login 45"); len(r.Hits) != 0 {
		t.Errorf("words from two messages: %+v", r.Hits)
	}
	if r := h.Search("login proxy"); len(r.Hits) != 1 || r.Hits[0].MessageID != "msg_1" {
		t.Errorf("login proxy: %+v", r.Hits)
	}

	// One conversation has no copy yet; disconnected, it is not fetched.
	if r.Pending != 1 || r.Fetching {
		t.Errorf("pending %d, fetching %v", r.Pending, r.Fetching)
	}
	if r := h.Search("   "); len(r.Hits) != 0 || r.Pending != 0 {
		t.Errorf("no words: %+v", r)
	}
}

// The message Spark sends when an errand ends is found by what the
// conversation shows of it, and is not the member's.
func TestSearchFindsAnErrandsOutcomeAsItIsShown(t *testing.T) {
	h, st := offline(t)
	st.SaveCache("demo", "sessions", []opencode.Session{{ID: "ses_main", Title: "Main", Updated: 100}})
	told := say("msg_e", "user", "Errand e7 “Invoice numbers” failed with billing: the sandbox did not answer.\n\n(Sent by Spark for the assistant “billing”.)")
	told.Parts[0].Errand = &opencode.ErrandMark{ID: "e7", Agent: "billing", Title: "Invoice numbers", State: "failed", Error: "the sandbox did not answer"}
	told.Parts = append(told.Parts, opencode.Part{ID: "msg_e-n", Type: "note", Title: "What billing replied", Text: "Numbers run by year."})
	st.SaveCache("demo", "ses_main", []opencode.Message{
		say("msg_1", "user", "Ask billing how invoices are numbered."),
		told,
		say("msg_2", "assistant", "Billing could not start; I will try again later."),
	})

	r := h.Search("invoice numbers sandbox")
	if len(r.Hits) != 1 || r.Hits[0].MessageID != "msg_e" || r.Hits[0].Role != "spark" {
		t.Fatalf("what the row shows: %+v", r.Hits)
	}
	// Words the row does not show find nothing there.
	for _, words := range []string{"sent by spark", "errand e7", "numbers run by year"} {
		if r := h.Search(words); len(r.Hits) != 0 {
			t.Errorf("%q found %+v", words, r.Hits)
		}
	}
	// The member's own message is still theirs.
	if r := h.Search("ask billing"); len(r.Hits) != 1 || r.Hits[0].Role != "user" {
		t.Errorf("the member's: %+v", r.Hits)
	}
	// What the main assistant reads back keeps the message's words.
	if said := Said(told); !strings.Contains(said, "Sent by Spark") || !strings.Contains(said, "Numbers run by year.") {
		t.Errorf("said: %q", said)
	}
}

func TestSearchFollowsTheCopies(t *testing.T) {
	h, st := offline(t)
	st.SaveCache("demo", "sessions", []opencode.Session{{ID: "ses_1", Title: "One", Updated: 1, Revert: "msg_3"}})
	st.SaveCache("demo", "ses_1", []opencode.Message{
		say("msg_1", "user", "alpha"),
		say("msg_2", "assistant", "beta"),
		say("msg_3", "user", "gamma, rolled back"),
	})
	if r := h.Search("alpha"); len(r.Hits) != 1 {
		t.Fatalf("alpha: %+v", r.Hits)
	}
	// What a rollback hides is not found.
	if r := h.Search("gamma"); len(r.Hits) != 0 {
		t.Errorf("rolled back: %+v", r.Hits)
	}
	// A copy that changed is read again.
	st.SaveCache("demo", "ses_1", []opencode.Message{
		say("msg_1", "user", "alpha"),
		say("msg_2", "assistant", "beta, and now delta too"),
	})
	if r := h.Search("delta"); len(r.Hits) != 1 || r.Hits[0].MessageID != "msg_2" {
		t.Errorf("changed copy: %+v", r.Hits)
	}
	// A conversation that is gone leaves the search.
	st.SaveCache("demo", "sessions", []opencode.Session{})
	if r := h.Search("alpha"); len(r.Hits) != 0 {
		t.Errorf("gone: %+v", r.Hits)
	}
	h.searchMu.Lock()
	kept := len(h.docs)
	h.searchMu.Unlock()
	if kept != 0 {
		t.Errorf("%d conversations kept in memory", kept)
	}
}

func TestSnippetEnds(t *testing.T) {
	line := func(s string) searchLine { return searchLine{text: s, lower: lower(s)} }
	// Short: all of it.
	if got := snippet(line("Short text"), []string{"text"}); got != "Short text" {
		t.Errorf("short: %q", got)
	}
	// Near the start: no mark before.
	long := "Start " + strings.Repeat("x", 300)
	if got := snippet(line(long), []string{"start"}); strings.HasPrefix(got, "…") || !strings.HasSuffix(got, "…") {
		t.Errorf("start: %q", got)
	}
	// Near the end: from a word a little before, to where the message ends.
	long = strings.Repeat("y", 300) + " so this is the end"
	if got := snippet(line(long), []string{"end"}); got != "…so this is the end" {
		t.Errorf("end: %q", got)
	}
	// In the middle: about a line before, starting at a word, and a line's worth after.
	long = strings.Repeat("lorem ipsum ", 30) + "needle " + strings.Repeat("dolor sit ", 30)
	got := snippet(line(long), []string{"needle"})
	if !strings.HasPrefix(got, "…lorem ipsum lorem ipsum needle dolor sit") || !strings.HasSuffix(got, "…") || len([]rune(got)) > snippetLength+2 {
		t.Errorf("middle: %q", got)
	}
	// Chinese characters are twice as wide: half as many come before.
	long = strings.Repeat("前", 40) + "目标" + strings.Repeat("后", 10)
	if got := snippet(line(long), []string{"目标"}); got != "…"+strings.Repeat("前", 14)+"目标"+strings.Repeat("后", 10) {
		t.Errorf("chinese: %q", got)
	}
	// A character whose lower case is shorter in UTF-8 does not move the place.
	long = strings.Repeat("İ", 100) + " Ünïcode here"
	if got := snippet(line(long), []string{"ünïcode"}); !strings.Contains(got, "Ünïcode here") {
		t.Errorf("unicode: %q", got)
	}
}

// Connected, the conversations with no copy are fetched in the background.
func TestSearchFetchesWhatIsMissing(t *testing.T) {
	f := setup(t)
	s, err := f.hub.CreateSession()
	if err != nil {
		t.Fatal(err)
	}
	if err := f.hub.Send(s.ID, "first question", "", ""); err != nil {
		t.Fatal(err)
	}
	from := 0
	_, from = f.rec.wait(t, from, "the first turn", idle(s.ID))
	if err := f.hub.Send(s.ID, "the purple elephant", "", ""); err != nil {
		t.Fatal(err)
	}
	_, from = f.rec.wait(t, from, "the second turn", idle(s.ID))
	if _, live := f.hub.Sessions(); !live {
		t.Fatal("not live")
	}
	// The copy written at the end of the turn is what is searched.
	waitFor(t, "the copy of the second turn", func() bool { return len(f.hub.Search("purple elephant").Hits) == 1 })

	// A refresh still on its way from the turn's end may write the copy again: drop it until it stays gone.
	var r SearchResult
	for i := 0; i < 20; i++ {
		f.st.DropCache("demo", s.ID)
		if r = f.hub.Search("Purple Elephant"); r.Pending == 1 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(r.Hits) != 0 || r.Pending != 1 || !r.Fetching {
		t.Fatalf("before the fetch: %+v", r)
	}
	f.rec.wait(t, from, "the fetch", func(name string, payload any) bool {
		p, ok := payload.(SearchIndexed)
		return name == EvIndexed && ok && p.Agent == "demo"
	})
	r = f.hub.Search("Purple Elephant")
	if len(r.Hits) != 1 || r.Pending != 0 || r.Fetching {
		t.Fatalf("after the fetch: %+v", r)
	}
	hit := r.Hits[0]
	if hit.SessionID != s.ID || hit.Role != "user" || hit.Snippet != "the purple elephant" || hit.Matches < 2 {
		t.Errorf("hit: %+v", hit)
	}
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for i := 0; i < 300; i++ {
		if ok() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}
