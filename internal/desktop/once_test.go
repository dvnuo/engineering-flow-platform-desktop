package desktop

import (
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/store"
)

// waitsWith waits until a conversation waits for the member and returns the
// requests it waits with.
func waitsWith(t *testing.T, a *App, agent, session string) []string {
	t.Helper()
	h := connected(t, a, agent)
	deadline := time.Now().Add(90 * time.Second)
	for {
		stand := h.Standing(session)
		if len(stand.Permissions) > 0 {
			return stand.Permissions
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s's conversation asked for nothing: %+v", agent, stand)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// What the member allows in an errand's conversation is allowed that once.
// OpenCode keeps an "always" for the whole assistant until it is started
// again, and the stand-in does as it does: an "always" under one errand's
// request would answer for every later one. In a conversation the member
// started themselves "always" is theirs to give, and holds as OpenCode keeps
// it.
func TestWhatAnErrandIsAllowedItIsAllowedOnce(t *testing.T) {
	a, _, _ := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "lead")
	a.away.tell = func(string, string, string) {}

	// The stand-in asks before it pushes.
	hand := func(words string) store.Errand {
		t.Helper()
		before := len(a.data().Errands())
		if _, errs, code := runAssistant(t, a, "lead", words+"\n", "send", "hand", "-"); code != 0 {
			t.Fatalf("send: %d %s", code, errs)
		}
		list := a.data().Errands()
		if len(list) != before+1 {
			t.Fatalf("%d errands after one more: %+v", len(list), list)
		}
		return list[len(list)-1]
	}
	request := func(session string) (id string, once bool) {
		t.Helper()
		ids := waitsWith(t, a, "hand", session)
		tr, err := a.GetTranscript("hand", session)
		if err != nil {
			t.Fatal(err)
		}
		if len(ids) != 1 || len(tr.Permissions) != 1 || tr.Permissions[0].ID != ids[0] {
			t.Fatalf("the conversation waits with %v, shown as %+v", ids, tr.Permissions)
		}
		return ids[0], tr.Permissions[0].Once
	}

	first := hand("Push the release branch.")
	first = waitErrand(t, a, first.ID, func(e store.Errand) bool { return e.State == store.ErrandWaiting })
	id, once := request(first.Session)
	if !once {
		t.Error(`an errand's request is shown as one "always" can answer`)
	}
	// "Always" all the same, as a page that does not know better sends it.
	if err := a.ReplyPermission("hand", id, "always"); err != nil {
		t.Fatal(err)
	}
	if e := waitErrand(t, a, first.ID, func(e store.Errand) bool { return e.Told }); e.State != store.ErrandDone {
		t.Fatalf("allowed, the errand ended as %+v", e)
	}

	// The next errand that pushes asks again.
	second := hand("Push the hotfix branch.")
	second = waitErrand(t, a, second.ID, func(e store.Errand) bool { return e.State == store.ErrandWaiting || e.Over() })
	if second.State != store.ErrandWaiting {
		t.Fatalf(`after "always" under the first errand's request, the second pushed unasked: %+v`, second)
	}
	// So does the first one, when it goes on.
	id, _ = request(second.Session)
	if err := a.ReplyPermission("hand", id, "once"); err != nil {
		t.Fatal(err)
	}
	waitErrand(t, a, second.ID, func(e store.Errand) bool { return e.Told })
	if _, errs, code := runAssistant(t, a, "lead", "Push it once more.\n", "send", "--to", first.ID, "-"); code != 0 {
		t.Fatalf("going on: %d %s", code, errs)
	}
	again := waitErrand(t, a, first.ID, func(e store.Errand) bool { return e.Turns == 2 && (e.State == store.ErrandWaiting || e.Over()) })
	if again.State != store.ErrandWaiting {
		t.Fatalf("the first errand, going on, pushed unasked: %+v", again)
	}
	id, once = request(first.Session)
	if !once {
		t.Error(`the request of an errand that goes on is shown as one "always" can answer`)
	}
	if err := a.ReplyPermission("hand", id, "reject"); err != nil {
		t.Fatal(err)
	}
	waitErrand(t, a, first.ID, func(e store.Errand) bool { return e.Told && e.Over() })

	// A conversation the member started with that assistant: "always" is
	// offered, and it holds in that conversation alone. Spark keeps it in the
	// conversation's rules and tells OpenCode "once", which would keep it for
	// every conversation of the assistant.
	h := connected(t, a, "hand")
	own, err := a.CreateSession("hand")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SendMessage("hand", own.ID, "Push my branch.", "", "", ""); err != nil {
		t.Fatal(err)
	}
	id, once = request(own.ID)
	if once {
		t.Error(`in the member's own conversation "always" is not offered`)
	}
	if err := a.ReplyPermission("hand", id, "always"); err != nil {
		t.Fatal(err)
	}
	still(t, h, own.ID)
	if err := a.SendMessage("hand", own.ID, "Push my branch again.", "", "", ""); err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond)
	if stand := still(t, h, own.ID); len(stand.Permissions) > 0 {
		t.Errorf(`after the member's "always", the next push in the same conversation asked again: %+v`, stand)
	}
	other, err := a.CreateSession("hand")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SendMessage("hand", other.ID, "Push my other branch.", "", "", ""); err != nil {
		t.Fatal(err)
	}
	id, _ = request(other.ID)
	if err := a.ReplyPermission("hand", id, "reject"); err != nil {
		t.Fatal(err)
	}
	still(t, h, other.ID)
}
