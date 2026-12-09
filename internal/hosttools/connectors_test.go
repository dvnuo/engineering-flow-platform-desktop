package hosttools_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"engineering-flow-platform-spark/internal/hosttools"
	"engineering-flow-platform-spark/internal/portalapi"
)

type formJSON struct {
	ID       string `json:"id"`
	Mode     string `json:"mode"`
	Editable bool   `json:"editable"`
	Items    []struct {
		Kind  string `json:"kind"`
		Name  string `json:"name"`
		Value any    `json:"value"`
		Set   *bool  `json:"set"`
		Rows  []struct {
			Key    map[string]any  `json:"key"`
			Values map[string]any  `json:"values"`
			Set    map[string]bool `json:"set"`
		} `json:"rows"`
	} `json:"items"`
}

func readForm(t *testing.T, data json.RawMessage) formJSON {
	t.Helper()
	var f formJSON
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatalf("the form %s: %v", data, err)
	}
	return f
}

func sourceOf(m *hosttools.Manager, id string) string {
	for _, c := range m.Status().Connectors {
		if c.ID == id {
			return c.Source
		}
	}
	return ""
}

// A connector's form is read, changed and stored on the Portal, and the
// member's connectors are read again at once.
func TestAConnectorIsChangedFromTheApp(t *testing.T) {
	d := newDesk(t)
	ctx := context.Background()
	if _, err := d.m.Portal().ConnectorForm(ctx, "jira"); err == nil {
		t.Fatal("a form without a sign-in")
	}
	d.signIn()

	raw, err := d.m.Portal().ConnectorForm(ctx, "jira")
	if err != nil {
		t.Fatal(err)
	}
	jira := readForm(t, raw)
	if jira.ID != "jira" || !jira.Editable || len(jira.Items) != 2 || len(jira.Items[1].Rows) != 1 {
		t.Fatalf("the Jira form: %s", raw)
	}
	row := jira.Items[1].Rows[0]
	// A credential is never sent, the member's own included: the form says it is stored.
	if row.Values["token"] != "" || !row.Set["token"] {
		t.Fatalf("the member's own token: %v, set %v", row.Values, row.Set)
	}
	values := row.Values // the blank token sent back as it was shown: kept
	values["url"] = "https://jira2.demo.example"
	saved, err := d.m.SaveConnector(ctx, "jira", map[string]any{
		"rows": map[string]any{"jira": []any{map[string]any{"key": row.Key, "values": values}}},
	})
	if err != nil || saved.Level != "success" {
		t.Fatalf("saved: %+v %v", saved, err)
	}
	after := readForm(t, saved.Connector).Items[1].Rows[0]
	if after.Values["url"] != "https://jira2.demo.example" || !after.Set["token"] {
		t.Fatalf("after the save: %+v", after)
	}
	// clear empties it.
	saved, err = d.m.SaveConnector(ctx, "jira", map[string]any{
		"rows": map[string]any{"jira": []any{map[string]any{"key": after.Key, "values": after.Values, "clear": []string{"token"}}}},
	})
	if err != nil || saved.Level != "success" || readForm(t, saved.Connector).Items[1].Rows[0].Set["token"] {
		t.Fatalf("cleared: %s %v", saved.Connector, err)
	}
	if _, err := d.m.SaveConnector(ctx, "jira", map[string]any{"rows": map[string]any{"jira": []any{map[string]any{"values": map[string]any{"url": "x"}}}}}); err == nil ||
		err.Error() != "Jira instance 1 needs a name." {
		t.Fatalf("a card without a name: %v", err)
	}
}

// A connector that follows the group is shown without its credentials and
// changes only once the member makes it theirs; the app's list follows.
func TestAConnectorOfTheGroupIsCustomizedFirst(t *testing.T) {
	d := newDesk(t)
	ctx := context.Background()
	d.signIn()
	if err := d.m.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	raw, err := d.m.Portal().ConnectorForm(ctx, "confluence")
	if err != nil {
		t.Fatal(err)
	}
	wiki := readForm(t, raw)
	if wiki.Mode != "system" || wiki.Editable || wiki.Items[1].Rows[0].Values["token"] != "" || !wiki.Items[1].Rows[0].Set["token"] {
		t.Fatalf("the group's connector: %s", raw)
	}
	if _, err := d.m.SaveConnector(ctx, "confluence", map[string]any{"values": map[string]any{"confluence_enabled": false}}); err == nil {
		t.Fatal("a connector of the group was changed")
	}
	saved, err := d.m.SetConnectorMode(ctx, "confluence", "custom")
	if err != nil {
		t.Fatal(err)
	}
	mine := readForm(t, saved.Connector)
	if mine.Mode != "custom" || !mine.Editable || !mine.Items[1].Rows[0].Set["token"] {
		t.Fatalf("made the member's own: %s", saved.Connector)
	}
	if got := sourceOf(d.m, "confluence"); got != "member" {
		t.Fatalf("the list says the connector is the %q's", got)
	}
	if _, err := d.m.SetConnectorMode(ctx, "confluence", "system"); err != nil || sourceOf(d.m, "confluence") != "group" {
		t.Fatalf("back to the group's: %v, %q", err, sourceOf(d.m, "confluence"))
	}
}

// A connector the Portal does not let the app change sends the member to the Portal's page.
func TestAConnectorWithoutAFormGoesToThePortal(t *testing.T) {
	d := newDesk(t)
	d.signIn()
	if _, err := d.m.Portal().ConnectorForm(context.Background(), "jenkins"); !errors.Is(err, portalapi.ErrNoConnectorForms) {
		t.Fatalf("got %v", err)
	}
}
