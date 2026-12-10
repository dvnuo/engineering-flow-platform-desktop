package desktop

// A change sent to the Portal whose answer does not come back (a time that
// ran out, a proxy's 502, a connection that broke) may have been done there
// all the same. A save of a proposal that meets one ends where a second Save
// finishes it, and does not put back what the Portal may have stored.

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"engineering-flow-platform-spark/internal/store"
)

// answerLost has the stand-in Portal do the first change that matches and
// then answers it with status, as a proxy does whose Portal took too long;
// with status 0 the connection is broken and no answer comes at all.
func answerLost(h *heldPortal, status int, match func(*http.Request) bool) func(http.ResponseWriter, *http.Request) bool {
	var done atomic.Bool
	return func(w http.ResponseWriter, r *http.Request) bool {
		if !match(r) || !done.CompareAndSwap(false, true) {
			return false
		}
		h.next.ServeHTTP(httptest.NewRecorder(), r)
		if status == 0 {
			if conn, _, err := w.(http.Hijacker).Hijack(); err == nil {
				_ = conn.Close()
			}
			return true
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"detail":""}`)
		return true
	}
}

func isModeCall(r *http.Request) bool { return strings.HasSuffix(r.URL.Path, "/mode") }
func isFormCall(r *http.Request) bool { return r.Method == http.MethodPut }

func TestAChangeWhoseAnswerDidNotComeIsFinishedBySavingAgain(t *testing.T) {
	// saveAgain saves the proposal that waits once more, with the Portal
	// answering again, and checks that Confluence is the member's own with
	// the new address and the stored token.
	saveAgain := func(what string, a *App, portal *heldPortal, id string, want ...string) {
		t.Helper()
		portal.set(nil, nil)
		portal.changes()
		saved, err := a.SaveConnectorProposal(id, nil)
		if err != nil || saved.State != store.ProposalSaved {
			t.Fatalf("%s: saved again: %+v %v", what, saved, err)
		}
		if sent := portal.changes(); len(sent) != len(want) {
			t.Fatalf("%s: saved again, the Portal was sent %q", what, sent)
		} else {
			for i := range want {
				if !strings.HasPrefix(sent[i], want[i]) {
					t.Fatalf("%s: saved again, the Portal was sent %q", what, sent)
				}
			}
		}
		form := formOf(t, a, "confluence")
		if card := cardOf(t, form, "wiki"); form.Mode != "custom" || card.Values["url"] != "https://wiki.new.example" || !card.Set["token"] {
			t.Fatalf("%s: after saving again Confluence is %q with %+v", what, form.Mode, card)
		}
	}
	const custom, system, put = `POST /api/desktop/connectors/confluence/mode {"mode":"custom"}`, `POST /api/desktop/connectors/confluence/mode {"mode":"system"}`, "PUT /api/desktop/connectors/confluence "

	// The answer to whose settings is lost, after the Portal made them the
	// member's own: they are put back, and the proposal waits as it was.
	a, portal := heldConnectorApp(t)
	p := proposed(t, a, "confluence", "--mode", "custom", "--card", "wiki", "url=https://wiki.new.example")
	portal.changes()
	portal.set(answerLost(portal, http.StatusBadGateway, isModeCall), nil)
	if _, err := a.SaveConnectorProposal(p.ID, nil); err == nil || err.Error() != "the EFP Portal answered 502 Bad Gateway" {
		t.Fatalf("whose settings, answer lost: %v", err)
	}
	if sent := portal.changes(); len(sent) != 2 || sent[0] != custom || sent[1] != system {
		t.Fatalf("whose settings, answer lost: the Portal was sent %q", sent)
	}
	if left := waiting(a); formOf(t, a, "confluence").Mode != "system" || len(left) != 1 || left[0].Mode != "custom" || left[0].Card != "wiki" {
		t.Fatalf("whose settings, answer lost: Confluence is %q, and what waits is %+v", formOf(t, a, "confluence").Mode, left)
	}
	saveAgain("whose settings, answer lost", a, portal, p.ID, custom, put)

	// The answer to the form is lost after the Portal stored it: whose
	// settings are not put back, which would set the change aside with the
	// member's own of before, and the proposal is the form alone.
	a, portal = heldConnectorApp(t)
	p = proposed(t, a, "confluence", "--mode", "custom", "--card", "wiki", "url=https://wiki.new.example")
	portal.changes()
	portal.set(answerLost(portal, http.StatusBadGateway, isFormCall), nil)
	const notKnown = "Confluence uses your own settings now and not your group's defaults, and whether the change was saved is not known (%s). Save again to send it"
	if _, err := a.SaveConnectorProposal(p.ID, nil); err == nil || err.Error() != fmt.Sprintf(notKnown, "the EFP Portal answered 502 Bad Gateway") {
		t.Fatalf("the form, answer lost: %v", err)
	}
	if sent := portal.changes(); len(sent) != 2 || sent[0] != custom || !strings.HasPrefix(sent[1], put) {
		t.Fatalf("the form, answer lost: the Portal was sent %q", sent)
	}
	form := formOf(t, a, "confluence")
	if left := waiting(a); form.Mode != "custom" || cardOf(t, form, "wiki").Values["url"] != "https://wiki.new.example" ||
		len(left) != 1 || left[0].ID != p.ID || left[0].Mode != "" || left[0].Card != "wiki" || len(left[0].Fields) != 1 {
		t.Fatalf("the form, answer lost: Confluence is %q, and what waits is %+v", form.Mode, left)
	}
	saveAgain("the form, answer lost", a, portal, p.ID, put)

	// The Portal's own error, with nothing stored: the second Save stores it.
	a, portal = heldConnectorApp(t)
	p = proposed(t, a, "confluence", "--mode", "custom", "--card", "wiki", "url=https://wiki.new.example")
	portal.set(refusing(isFormCall, http.StatusServiceUnavailable, ""), nil)
	if _, err := a.SaveConnectorProposal(p.ID, nil); err == nil || err.Error() != fmt.Sprintf(notKnown, "the EFP Portal answered 503 Service Unavailable") {
		t.Fatalf("the form, not stored: %v", err)
	}
	if form := formOf(t, a, "confluence"); form.Mode != "custom" || cardOf(t, form, "wiki").Values["url"] != "https://wiki.demo.example" {
		t.Fatalf("the form, not stored: Confluence is %q with %+v", form.Mode, cardOf(t, form, "wiki"))
	}
	saveAgain("the form, not stored", a, portal, p.ID, put)

	// The connection breaks with no answer at all, after the Portal stored it.
	a, portal = heldConnectorApp(t)
	p = proposed(t, a, "confluence", "--mode", "custom", "--card", "wiki", "url=https://wiki.new.example")
	portal.set(answerLost(portal, 0, isFormCall), nil)
	if _, err := a.SaveConnectorProposal(p.ID, nil); err == nil || !strings.HasPrefix(err.Error(), "Confluence uses your own settings now and not your group's defaults, "+
		"and whether the change was saved is not known (the EFP Portal cannot be reached: ") {
		t.Fatalf("the form, connection broken: %v", err)
	}
	saveAgain("the form, connection broken", a, portal, p.ID, put)

	// The answer to whose settings is lost, and so is the way back: whose
	// settings Confluence uses is not known.
	a, portal = heldConnectorApp(t)
	p = proposed(t, a, "confluence", "--mode", "custom", "--card", "wiki", "url=https://wiki.new.example")
	lost := answerLost(portal, http.StatusBadGateway, isModeCall)
	portal.set(func(w http.ResponseWriter, r *http.Request) bool {
		if portalSaid(portal, `{"mode":"system"}`) {
			return refusing(isModeCall, http.StatusGatewayTimeout, "")(w, r)
		}
		return lost(w, r)
	}, nil)
	if _, err := a.SaveConnectorProposal(p.ID, nil); err == nil || err.Error() != "the change was not saved (the EFP Portal answered 502 Bad Gateway), "+
		"but Confluence may use your own settings now and not your group's defaults: putting that back failed. Open its settings to see them" {
		t.Fatalf("whose settings and the way back, answers lost: %v", err)
	}

	// Whose settings turned down is nothing to put back.
	a, portal = heldConnectorApp(t)
	p = proposed(t, a, "confluence", "--mode", "custom", "--card", "wiki", "url=https://wiki.new.example")
	portal.changes()
	portal.set(refusing(isModeCall, http.StatusConflict, "This connector has no system default"), nil)
	if _, err := a.SaveConnectorProposal(p.ID, nil); err == nil || err.Error() != "This connector has no system default" {
		t.Fatalf("whose settings turned down: %v", err)
	}
	if sent := portal.changes(); len(sent) != 1 || sent[0] != custom {
		t.Fatalf("whose settings turned down: the Portal was sent %q", sent)
	}
}
