package desktop

import (
	"strings"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/store"
)

// Words on standard input and an argument besides are two answers to what to
// do: a model that means the argument as a title, or names the assistant
// again after --to, has its words on standard input dropped if one of them is
// taken. Neither is: nothing is sent, and the refusal says how to give them.
func TestWhatToDoGivenTwiceIsRefused(t *testing.T) {
	a, _, _ := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	const words = "Look at how the invoices are numbered and say where the code is.\n\nSecond paragraph.\n"
	out, errs, code := runAssistant(t, a, "lead", words, "send", "hand", "Invoice numbers")
	if code == 0 || !strings.Contains(errs, "given twice") || !strings.Contains(errs, "--title") {
		t.Fatalf("an argument and words on standard input: %d %q %q", code, out, errs)
	}
	if n := len(a.data().Errands()); n != 0 {
		t.Fatalf("refused, %d errands were made", n)
	}

	// Going on, with the assistant named as a new errand names it.
	now := time.Now()
	over := store.Errand{ID: "over01", From: "lead", Agent: "hand", Title: "Invoice numbers", Session: "ses_x",
		State: store.ErrandDone, Reply: "INV-<year>.", Started: now, Sent: now, Ended: now, Told: true, Turns: 1}
	if err := a.data().PutErrand(over); err != nil {
		t.Fatal(err)
	}
	out, errs, code = runAssistant(t, a, "lead", "And who changed them last?\n", "send", "--to", over.ID, "hand")
	if code == 0 || !strings.Contains(errs, "given twice") || !strings.Contains(errs, "with --to, no assistant is named") {
		t.Fatalf("going on with an argument and words on standard input: %d %q %q", code, out, errs)
	}
	if e, _ := a.data().Errand(over.ID); e.Turns != 1 || e.State != store.ErrandDone {
		t.Fatalf("refused, the errand went on: %+v", e)
	}

	// An argument with nothing on standard input is what to do, as before.
	if _, errs, code := runAssistant(t, a, "lead", " \n", "send", "hand", "Look at how the receipts are numbered."); code != 0 {
		t.Fatalf("an argument with an empty standard input: %d %q", code, errs)
	}
	e := onlyNew(t, a, over.ID)
	if !strings.HasPrefix(said(t, a, "hand", waitErrand(t, a, e, func(e store.Errand) bool { return e.Session != "" }).Session), "Look at how the receipts are numbered.") {
		t.Errorf("the argument was not sent as what to do")
	}
}

// onlyNew is the one errand that is not old.
func onlyNew(t *testing.T, a *App, old string) string {
	t.Helper()
	for _, e := range a.data().Errands() {
		if e.ID != old {
			return e.ID
		}
	}
	t.Fatal("no new errand")
	return ""
}

// A blank argument says nothing: what is on standard input is what to do,
// and the refusal for two answers is not given for it.
func TestABlankArgumentBesideStandardInputIsNone(t *testing.T) {
	a, _, _ := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	if _, errs, code := runAssistant(t, a, "lead", "Count the receipts of May.\n", "send", "hand", " "); code != 0 {
		t.Fatalf("a blank argument and words on standard input: %d %q", code, errs)
	}
	e := onlyNew(t, a, "")
	if !strings.HasPrefix(said(t, a, "hand", waitErrand(t, a, e, func(e store.Errand) bool { return e.Session != "" }).Session), "Count the receipts of May.") {
		t.Errorf("the words on standard input were not sent as what to do")
	}
}
