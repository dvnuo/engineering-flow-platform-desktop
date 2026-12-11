package desktop

// When a save of a proposal cannot put back whose settings a connector uses,
// the member reads what is left as it is, and nothing that says otherwise.

import (
	"net/http"
	"strings"
	"testing"
)

// Settings of the member's own from before came back, so nothing was saved,
// and the group's could not be put back: the member is not told that nothing
// was changed, since Confluence uses their settings of before now, or may.
func TestSettingsOfBeforeThatCannotBePutBackAreSaidToBeInUse(t *testing.T) {
	const told = "Confluence has your own settings from before, which are not the group's that this card shows, so the change was not saved; " +
		"but Confluence %s those settings of yours now: putting the group's back failed. Open its settings to see them"
	for _, c := range []struct {
		status int
		uses   string
	}{
		{http.StatusConflict, "uses"},      // turned down: not put back
		{http.StatusBadGateway, "may use"}, // no answer: put back or not
		{http.StatusGatewayTimeout, "may use"},
	} {
		a, portal := heldConnectorApp(t)
		if _, err := a.SetConnectorMode("confluence", "custom"); err != nil {
			t.Fatal(err)
		}
		body := map[string]any{"rows": map[string]any{"confluence": []any{map[string]any{"key": map[string]any{},
			"values": map[string]any{"enabled": true, "name": "docs", "url": "https://docs.old.example", "username": ""}}}}}
		if _, err := a.SaveConnector("confluence", body); err != nil {
			t.Fatal(err)
		}
		if _, err := a.SetConnectorMode("confluence", "system"); err != nil {
			t.Fatal(err)
		}
		p := proposed(t, a, "confluence", "--mode", "custom", "--card", "wiki", "url=https://wiki.new.example")
		portal.set(refusing(func(r *http.Request) bool { return portalSaid(portal, `{"mode":"system"}`) }, c.status, ""), nil)
		_, err := a.SaveConnectorProposal(p.ID, nil)
		if err == nil || err.Error() != strings.Replace(told, "%s", c.uses, 1) {
			t.Errorf("the way back answered %d: %v", c.status, err)
		}
		if form := formOf(t, a, "confluence"); form.Mode != "custom" || len(waiting(a)) != 1 {
			t.Errorf("the way back answered %d: Confluence is %q, %d wait", c.status, form.Mode, len(waiting(a)))
		}
	}
}
