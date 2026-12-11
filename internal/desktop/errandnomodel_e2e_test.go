package desktop

import (
	"strings"
	"testing"

	"engineering-flow-platform-spark/internal/demo/fakemodel"
	"engineering-flow-platform-spark/internal/store"
)

// TestAnErrandWhoseModelCannotRunFailsWithWhatOpenCodeSaid hands an errand to
// an assistant whose model OpenCode does not know, on a real OpenCode.
// OpenCode fails the turn before a reply is begun, and says why only as an
// event. The errand fails with those words. Before, it failed as "the
// assistant stopped before the reply was done", though nothing stopped.
func TestAnErrandWhoseModelCannotRunFailsWithWhatOpenCodeSaid(t *testing.T) {
	model, err := fakemodel.Start(func(r fakemodel.Request) fakemodel.Answer {
		switch {
		case r.ForTitle():
			return fakemodel.Say("Invoice numbers")
		case strings.Contains(r.System(), mainMark):
			return fakemodel.Say("Noted.")
		}
		return fakemodel.Say("They are numbered INV-<year>.")
	})
	if err != nil {
		t.Fatal(err)
	}
	defer model.Close()
	t.Setenv("OPENCODE_DISABLE_MODELS_FETCH", "true")
	a, _ := realAppWith(t, model.Config(), []string{"lead", "billing"}, "nope/none")
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	if _, errs, code := runAssistant(t, a, "lead", "Look at how the invoices are numbered.\n", "send", "billing", "-"); code != 0 {
		t.Fatalf("send: %d %s", code, errs)
	}
	id := onlyErrand(t, a).ID
	e := waitErrand(t, a, id, func(e store.Errand) bool { return e.Over() })
	if e.State != store.ErrandFailed || !strings.Contains(e.Error, "nope/none") || strings.Contains(e.Error, "\n") {
		t.Fatalf("an errand whose model OpenCode cannot run ended as %+v", e)
	}
	t.Logf("the errand failed with: %s", e.Error)
}
