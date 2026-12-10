package desktop

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/demo/fakemodel"
	"engineering-flow-platform-spark/internal/store"
)

// TestAnErrandCutOffOnARealOpenCodeFails stops an errand's assistant in the
// middle of its turn, on a real OpenCode, while a command of its runs: the
// member's Stop in the Assistants view, the server ending with the sandbox.
// OpenCode keeps the reply as it was, with no time of completion and no
// error. Started again, the assistant has no turn under way, and the errand
// fails with what was written by then; it is not told as done.
func TestAnErrandCutOffOnARealOpenCodeFails(t *testing.T) {
	const begun = "Let me look at how the invoices"
	model, err := fakemodel.Start(func(r fakemodel.Request) fakemodel.Answer {
		switch {
		case r.ForTitle():
			return fakemodel.Say("Invoice numbers")
		case strings.Contains(r.System(), mainMark):
			return fakemodel.Say("Noted.")
		case r.Last().Role == "tool":
			return fakemodel.Say("They are numbered INV-<year>-<five digits>.")
		}
		answer := fakemodel.Shell("sleep 30")
		answer.Text = begun
		return answer
	})
	if err != nil {
		t.Fatal(err)
	}
	defer model.Close()
	t.Setenv("OPENCODE_DISABLE_MODELS_FETCH", "true")
	a, _ := realApp(t, model.Config())
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	if _, errs, code := runAssistant(t, a, "lead", "Look at how the invoices are numbered.\n", "send", "billing", "-"); code != 0 {
		t.Fatalf("send: %d %s", code, errs)
	}
	id := onlyErrand(t, a).ID
	e := waitErrand(t, a, id, func(e store.Errand) bool { return e.State == store.ErrandWorking || e.Over() })
	billing := connected(t, a, "billing")
	for deadline := time.Now().Add(time.Minute); !slices.Contains(billing.Running("sleep 30"), e.Session); time.Sleep(100 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the errand's command did not start: %+v", billing.Standing(e.Session))
		}
	}

	if err := a.StopAgent("billing"); err != nil {
		t.Fatal(err)
	}
	// The server ends with the sandbox.
	if data, err := os.ReadFile(filepath.Join(os.Getenv("MOCKLOR_HOME"), "billing.pid")); err == nil {
		if pid, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil {
			if p, err := os.FindProcess(pid); err == nil {
				_ = p.Kill()
			}
		}
	}
	time.Sleep(3 * followEvery)
	if e, _ := a.data().Errand(id); e.Over() {
		t.Fatalf("with its assistant stopped, the errand is over: %+v", e)
	}
	connected(t, a, "billing")
	e = waitErrand(t, a, id, func(e store.Errand) bool { return e.Over() })
	if e.State != store.ErrandFailed || e.Error != "the assistant stopped before the reply was done" || e.Reply != begun {
		t.Fatalf("an errand cut off with its assistant ended as %+v", e)
	}
}

// TestAnErrandTheMemberRefusesIsDone has the member refuse what an errand
// asks before it deletes, on a real OpenCode. OpenCode ends the turn there:
// the reply's last request ended in a tool call, as one cut off between two
// requests did, and the call did not run. The errand is done with what was
// written, not failed as cut off.
func TestAnErrandTheMemberRefusesIsDone(t *testing.T) {
	const said = "I will remove old.csv."
	model, err := fakemodel.Start(func(r fakemodel.Request) fakemodel.Answer {
		switch {
		case r.ForTitle():
			return fakemodel.Say("Old prices")
		case strings.Contains(r.System(), mainMark):
			return fakemodel.Say("Noted.")
		case r.Last().Role == "tool":
			return fakemodel.Say("Removed.")
		}
		answer := fakemodel.Shell("rm -f old.csv")
		answer.Text = said
		return answer
	})
	if err != nil {
		t.Fatal(err)
	}
	defer model.Close()
	t.Setenv("OPENCODE_DISABLE_MODELS_FETCH", "true")
	a, projects := realApp(t, model.Config())
	old := filepath.Join(projects["billing"], "old.csv")
	if err := os.WriteFile(old, []byte("a,b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	if _, errs, code := runAssistant(t, a, "lead", "Delete old.csv.\n", "send", "billing", "-"); code != 0 {
		t.Fatalf("send: %d %s", code, errs)
	}
	id := onlyErrand(t, a).ID
	e := waitErrand(t, a, id, func(e store.Errand) bool { return e.State == store.ErrandWaiting || e.Over() })
	if e.State != store.ErrandWaiting {
		t.Fatalf("the errand did not wait for the member: %+v", e)
	}
	billing := connected(t, a, "billing")
	asked := billing.Standing(e.Session).Permissions
	if len(asked) != 1 {
		t.Fatalf("the errand's conversation waits with %+v", billing.Standing(e.Session))
	}
	if err := a.ReplyPermission("billing", asked[0], "reject"); err != nil {
		t.Fatal(err)
	}
	e = waitErrand(t, a, id, func(e store.Errand) bool { return e.Over() })
	if e.State != store.ErrandDone || e.Error != "" || e.Reply != said {
		t.Fatalf("refused, the errand ended as %+v", e)
	}
	if _, err := os.Stat(old); err != nil {
		t.Errorf("refused, the file went: %v", err)
	}
}
