package desktop

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/demo/fakemodel"
	"engineering-flow-platform-spark/internal/schedule"
	"engineering-flow-platform-spark/internal/store"
)

// What an errand says of a model call that is retried, with a real OpenCode
// under both assistants: the stand-in for the model answers the other
// assistant's calls as a service does that is asked too much (429, with the
// time it asks to be left alone for), and OpenCode does the rest: it reports
// the retry, waits, and makes the call again. They need an opencode program
// (SPARK_E2E_OPENCODE) and are skipped without.

const pushedBackWith = "Rate limit reached for requests. Please try again later."

// retriedModel plays both models: the main assistant's hands the work over,
// asks how the errands stand when the member asks how it goes, and says what
// it was told; the other assistant's is pushed back, each time for so long,
// until lifted. Every answer takes two seconds, as a service's does: a call
// that is made again is then under way for long enough to be looked at.
func retriedModel(t *testing.T, after time.Duration, lifted *atomic.Bool) *fakemodel.Server {
	t.Helper()
	model, err := fakemodel.Start(func(r fakemodel.Request) fakemodel.Answer {
		if !strings.Contains(r.System(), mainMark) {
			if !lifted.Load() {
				return fakemodel.PushBack(pushedBackWith, after)
			}
			return fakemodel.Say("They are numbered in billing/number.go: INV-<year>-<five digits>.")
		}
		switch {
		case r.Last().Role == "tool":
			return fakemodel.Say("It says: " + r.Last().Text)
		case strings.Contains(r.Said(), "has replied"):
			return fakemodel.Say("billing reports: " + r.Said())
		case strings.Contains(r.Said(), "How is it going"):
			return fakemodel.Shell("efp assistant status")
		}
		return fakemodel.Shell(`efp assistant send billing "Say how the invoices are numbered, and in which file." --title "Invoice numbers"`)
	})
	if err != nil {
		t.Fatal(err)
	}
	model.Slow = 2 * time.Second
	t.Cleanup(model.Close)
	t.Setenv("OPENCODE_DISABLE_MODELS_FETCH", "true")
	return model
}

// TestAnErrandsRetriedModelCallOnARealOpenCode: the service pushes back for
// some seconds each time. From the first try that failed the errand's turn
// says why, between two tries and while the call is made again too; the main
// assistant's command says that the model answers late and not to stop the
// errand or send it again; and once the service answers, the errand ends as
// done and its turn says nothing of a retry any more.
func TestAnErrandsRetriedModelCallOnARealOpenCode(t *testing.T) {
	var lifted atomic.Bool
	const after = 9 * time.Second
	model := retriedModel(t, after, &lifted)
	a, _ := realApp(t, model.Config())
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	h := connected(t, a, "lead")
	session, err := a.CreateSession("lead")
	if err != nil {
		t.Fatal(err)
	}
	stand := turn(t, a, "lead", session.ID, "How are the invoices numbered in the billing project?", 2*time.Minute)
	if !strings.Contains(stand.Reply, "It says: Handed to billing as errand") {
		t.Fatalf("the main assistant's turn ended with %+v", stand)
	}
	e := waitErrand(t, a, onlyErrand(t, a).ID, func(e store.Errand) bool { return e.Session != "" })
	theirs := connected(t, a, "billing")

	// The first try fails at once, and OpenCode says so.
	began := time.Now()
	for theirs.Standing(e.Session).Retry == "" {
		if time.Since(began) > time.Minute {
			t.Fatalf("no retry was reported within a minute: %+v", theirs.Standing(e.Session))
		}
		time.Sleep(100 * time.Millisecond)
	}
	first := theirs.Standing(e.Session)
	t.Logf("OpenCode reported %q, next try in %s", first.Retry, time.Until(first.RetryNext).Round(time.Second))
	if !strings.Contains(first.Retry, "Rate limit reached") {
		t.Errorf("the retry is reported as %q", first.Retry)
	}
	if wait := time.Until(first.RetryNext); wait <= 0 || wait > after+2*time.Second {
		t.Errorf("the next try is %s away; the service asked for %s", wait, after)
	}
	// Through the wait and the call made again, to the next wait: at no
	// look is the turn without its retry.
	tries := map[int64]bool{first.RetryNext.UnixMilli(): true}
	for end := time.Now().Add(after + 5*time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		now := theirs.Standing(e.Session)
		if now.Retry == "" || !now.Busy {
			t.Fatalf("between two tries the turn stands as %+v", now)
		}
		tries[now.RetryNext.UnixMilli()] = true
	}
	if len(tries) < 2 {
		t.Errorf("the call was not seen made again: next tries %v", tries)
	}

	stand = turn(t, a, "lead", session.ID, "How is it going?", 2*time.Minute)
	for _, want := range []string{
		"billing works on it, but its model answers late: the call to it is being retried by itself, reported as \"",
		"Rate limit reached",
		"Do not stop it or send it again to hurry it",
	} {
		if !strings.Contains(stand.Reply, want) {
			t.Errorf("status lacks %q:\n%s", want, stand.Reply)
		}
	}
	t.Logf("status while the call is retried:\n%s", stand.Reply)

	// The service answers again: the next try gets a reply.
	lifted.Store(true)
	e = waitErrand(t, a, e.ID, func(e store.Errand) bool { return e.Told })
	if e.State != store.ErrandDone || !strings.Contains(e.Reply, "INV-<year>") {
		t.Fatalf("the errand ended as %+v", e)
	}
	if now := theirs.Standing(e.Session); now.Retry != "" || !now.RetryNext.IsZero() {
		t.Errorf("after the reply the turn still says %+v", now)
	}
	stand = rested(t, a, h, "lead", session.ID, 2*time.Minute)
	if !strings.Contains(stand.Reply, "billing reports: ") || !strings.Contains(stand.Reply, "INV-<year>") {
		t.Fatalf("the main assistant said of the reply: %+v", stand)
	}
}

// TestAnErrandsModelLimitThatLastsDaysOnARealOpenCode: the service asks to be
// left alone for two days, as it does of a plan's limit that was reached.
// OpenCode waits that long, and says when the next try is. The main
// assistant's command then says that the model does not answer, when the
// next try is, and to tell the member; and the errand can be stopped.
func TestAnErrandsModelLimitThatLastsDaysOnARealOpenCode(t *testing.T) {
	var lifted atomic.Bool
	const after = 48 * time.Hour
	model := retriedModel(t, after, &lifted)
	a, _ := realApp(t, model.Config())
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "lead")
	session, err := a.CreateSession("lead")
	if err != nil {
		t.Fatal(err)
	}
	stand := turn(t, a, "lead", session.ID, "How are the invoices numbered in the billing project?", 2*time.Minute)
	if !strings.Contains(stand.Reply, "It says: Handed to billing as errand") {
		t.Fatalf("the main assistant's turn ended with %+v", stand)
	}
	e := waitErrand(t, a, onlyErrand(t, a).ID, func(e store.Errand) bool { return e.Session != "" })
	theirs := connected(t, a, "billing")
	began := time.Now()
	for theirs.Standing(e.Session).Retry == "" {
		if time.Since(began) > time.Minute {
			t.Fatalf("no retry was reported within a minute: %+v", theirs.Standing(e.Session))
		}
		time.Sleep(100 * time.Millisecond)
	}
	first := theirs.Standing(e.Session)
	wait := time.Until(first.RetryNext)
	t.Logf("OpenCode reported %q, next try in %s", first.Retry, wait.Round(time.Minute))
	if wait < after-time.Minute || wait > after+time.Minute {
		t.Errorf("the next try is %s away; the service asked for %s", wait, after)
	}

	stand = turn(t, a, "lead", session.ID, "How is it going?", 2*time.Minute)
	next := first.RetryNext.In(schedule.Zone).Format("2006-01-02 15:04")
	for _, want := range []string{
		"billing works on it, but its model does not answer: the call to it is retried by itself, next at ",
		"Rate limit reached",
		"The errand stands still until then",
		"Tell the member what is reported and when the next try is",
		"efp assistant stop " + e.ID,
	} {
		if !strings.Contains(stand.Reply, want) {
			t.Errorf("status lacks %q:\n%s", want, stand.Reply)
		}
	}
	if !strings.Contains(stand.Reply, "next at "+next) {
		t.Errorf("status does not name the time of the next try (%s):\n%s", next, stand.Reply)
	}
	t.Logf("status while the limit lasts:\n%s", stand.Reply)

	// A turn that waits two days is still a turn: it is in one, and it can
	// be stopped.
	if now := theirs.Standing(e.Session); !now.Busy || now.Retry == "" {
		t.Errorf("while the limit lasts the turn stands as %+v", now)
	}
	if _, err := a.stopErrand(e); err != nil {
		t.Fatal(err)
	}
	e = waitErrand(t, a, e.ID, func(e store.Errand) bool { return e.Over() })
	if e.State != store.ErrandStopped {
		t.Errorf("the stopped errand ended as %+v", e)
	}
	deadline := time.Now().Add(20 * time.Second)
	for theirs.Standing(e.Session).Busy && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if now := theirs.Standing(e.Session); now.Busy || now.Retry != "" {
		t.Errorf("after the stop the turn stands as %+v", now)
	}
}
