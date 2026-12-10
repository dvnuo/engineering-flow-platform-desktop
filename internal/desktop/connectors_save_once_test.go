package desktop

// A proposal is saved once at a time: a second Save while the first goes on
// sends the Portal nothing.

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"engineering-flow-platform-spark/internal/store"
)

// The card's Save is held back by the card alone, and the card is drawn anew
// when a turn begins in the conversation, so the member can press it again
// while a slow save goes on. The second save read the Portal between the
// steps of the first and put back what the first saved: the proposal read
// saved, and the new card was set aside with the member's own of before.
func TestAProposalIsSavedOnceAtATime(t *testing.T) {
	a, portal := heldConnectorApp(t)
	p := proposed(t, a, "confluence", "--mode", "custom", "--add", "ops", "url=https://ops.demo.example")
	portal.changes()
	arrived, release := make(chan struct{}), make(chan struct{})
	var held atomic.Bool
	portal.set(func(w http.ResponseWriter, r *http.Request) bool {
		if strings.HasSuffix(r.URL.Path, "/mode") && held.CompareAndSwap(false, true) {
			close(arrived)
			<-release // the first save's whose settings waits until the second save was tried
		}
		return false
	}, nil)
	done := make(chan error, 1)
	go func() {
		_, err := a.SaveConnectorProposal(p.ID, map[string]string{"token": "typed-on-the-card"})
		done <- err
	}()
	<-arrived
	_, second := a.SaveConnectorProposal(p.ID, map[string]string{"token": "typed-on-the-card"})
	close(release)
	if err := <-done; err != nil || second == nil || second.Error() != "that proposal is being saved" {
		t.Fatalf("the saves: %v | %v", err, second)
	}
	if sent := portal.changes(); len(sent) != 2 || !strings.HasSuffix(sent[0], `/mode {"mode":"custom"}`) || !strings.HasPrefix(sent[1], "PUT ") {
		t.Fatalf("the Portal was sent %q", sent)
	}
	form := formOf(t, a, "confluence")
	stored, _ := a.data().ConnectorProposal(p.ID)
	if card := cardOf(t, form, "ops"); form.Mode != "custom" || stored.State != store.ProposalSaved || card.Values["url"] != "https://ops.demo.example" || !card.Set["token"] {
		t.Fatalf("Confluence is %q with %+v; the proposal is %s", form.Mode, card, stored.State)
	}
	// Once the first is over, the proposal is answered.
	if _, err := a.SaveConnectorProposal(p.ID, nil); err == nil || err.Error() != "that proposal is answered already, or gone" {
		t.Fatalf("a save after it: %v", err)
	}
}
