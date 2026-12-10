package desktop

// A card of the Portal's can store more than one credential: its Atlassian
// cards have a password beside the API token. When an address changes, what
// propose tells the main assistant of the stored ones is true of each of
// them, the ones it asks the member to type and the ones it does not.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"engineering-flow-platform-spark/internal/chat"
	"engineering-flow-platform-spark/internal/demo/fakeportal"
	"engineering-flow-platform-spark/internal/store"
	"engineering-flow-platform-spark/internal/usage"
)

// passwordBesideToken is the stand-in Portal whose Jira cards have a Password
// beside the API token, as the Portal's do. The card main has one stored.
type passwordBesideToken struct{ next http.Handler }

func (h passwordBesideToken) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet || r.URL.Path != "/api/desktop/connectors/jira" {
		h.next.ServeHTTP(w, r)
		return
	}
	rec := httptest.NewRecorder()
	h.next.ServeHTTP(rec, r)
	form := map[string]any{}
	if err := json.Unmarshal(rec.Body.Bytes(), &form); err != nil || rec.Code != http.StatusOK {
		w.WriteHeader(rec.Code)
		_, _ = w.Write(rec.Body.Bytes())
		return
	}
	items, _ := form["items"].([]any)
	for _, it := range items {
		item, _ := it.(map[string]any)
		if item["kind"] != "rows" {
			continue
		}
		item["fields"] = append(item["fields"].([]any), map[string]any{"kind": "secret", "name": "password", "label": "Password"})
		rows, _ := item["rows"].([]any)
		for _, row := range rows {
			card, _ := row.(map[string]any)
			set, _ := card["set"].(map[string]any)
			if set == nil {
				set = map[string]any{}
				card["set"] = set
			}
			values, _ := card["values"].(map[string]any)
			set["password"] = values["name"] == "main"
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(form)
}

// connectorAppBehind is heldConnectorApp with the stand-in Portal behind
// a handler of the test's.
func connectorAppBehind(t *testing.T, wrap func(http.Handler) http.Handler) *App {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := st.Settings()
	s.Demo = true
	if err := st.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	a := &App{main: st, hubs: map[string]*chat.Hub{}, used: usage.Open(st.Dir(), Version, "windows-amd64")}
	t.Cleanup(a.resetTools)
	portal := fakeportal.New()
	portal.Keep = true
	srv := httptest.NewServer(wrap(portal))
	t.Cleanup(srv.Close)
	a.demoPortalURL = srv.URL
	if err := a.data().PutAgent(store.Agent{Name: "demo", Workspace: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.PortalSignIn(); err != nil {
		t.Fatal(err)
	}
	if ok, err := a.data().SetMain("demo", "ses_main"); err != nil || !ok {
		t.Fatalf("the main assistant: %v %v", ok, err)
	}
	return a
}

// "Left empty, the stored credential stays" is said when every credential
// stored in the card is one the member is asked to type. One that is not
// asked for goes to the new address whatever the member types, and then the
// assistant is told that, as when nothing is asked for.
func TestACredentialNotAskedForIsSaidToGoWithTheNewAddress(t *testing.T) {
	a := connectorAppBehind(t, func(next http.Handler) http.Handler { return passwordBesideToken{next} })
	const plain = "The credential stored with it would be used with the new address; the card says so."
	const leftEmpty = "Left empty, the stored credential stays and would be used with the new address; the card says so."
	// A second card with its API token stored and no password.
	p := proposed(t, a, "jira", "--add", "ops", "url=https://ops.demo.example")
	if _, err := a.SaveConnectorProposal(p.ID, map[string]string{"token": "typed-on-the-card"}); err != nil {
		t.Fatal(err)
	}
	if card := cardOf(t, formOf(t, a, "jira"), "main"); !card.Set["token"] || !card.Set["password"] {
		t.Fatalf("the card main: %+v", card)
	}
	if card := cardOf(t, formOf(t, a, "jira"), "ops"); !card.Set["token"] || card.Set["password"] {
		t.Fatalf("the card ops: %+v", card)
	}
	for _, c := range []struct {
		args []string
		told string
	}{
		{[]string{"--card", "main", "url=https://jira.new.example", "--ask", "token"}, plain},
		{[]string{"--card", "main", "url=https://jira.new.example", "--ask", "password"}, plain},
		{[]string{"--card", "main", "url=https://jira.new.example", "--ask", "token", "--ask", "password"}, leftEmpty},
		{[]string{"--card", "main", "url=https://jira.new.example"}, plain},
		{[]string{"--card", "ops", "url=https://ops.new.example", "--ask", "token"}, leftEmpty},
		{[]string{"--card", "ops", "url=https://ops.new.example", "--ask", "password"}, plain},
		{[]string{"--card", "ops", "url=https://ops.new.example"}, plain},
	} {
		out, errs, code := runConnector(t, a, append([]string{"propose", "jira"}, c.args...)...)
		other := leftEmpty
		if c.told == leftEmpty {
			other = plain
		}
		if code != 0 || !strings.Contains(out, c.told) || strings.Contains(out, other) {
			t.Errorf("%v: %q %q", c.args, out, errs)
		}
		if left := waiting(a); len(left) != 1 || !left[0].KeepsSecret {
			t.Errorf("%v: what waits is %+v", c.args, left)
		}
		for _, p := range waiting(a) {
			if err := a.DeclineConnectorProposal(p.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
}
