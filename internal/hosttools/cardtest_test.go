package hosttools_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestACardIsTestedOnThisComputerWithTheConnectorsOwnTool(t *testing.T) {
	d := newDesk(t)
	d.signIn()
	ctx := context.Background()
	if _, err := d.m.TestCard(ctx, "jira", "main"); err == nil || !strings.Contains(err.Error(), "switched off") {
		t.Fatalf("before switching on: %v", err)
	}
	d.switchOn("jira")

	got, err := d.m.TestCard(ctx, "jira", " main ")
	if err != nil || !got.OK || got.Who != "Demo Member" || got.Message != "" {
		t.Fatalf("the saved instance: %+v %v", got, err)
	}
	// A name the settings lack is the tool's own answer; one that starts with a dash is still a name.
	got, err = d.m.TestCard(ctx, "jira", "-elsewhere")
	if err != nil || got.OK || got.Message != "No jira instance is named -elsewhere." || got.Hint != "Run jira auth list --json." {
		t.Fatalf("an unknown instance: %+v %v", got, err)
	}
	// A tool that ends without an answer says what it printed.
	got, err = d.m.TestCard(ctx, "jira", "garbled")
	if err != nil || got.OK || got.Message != "panic: something broke" {
		t.Fatalf("a broken tool: %+v %v", got, err)
	}

	for _, refused := range [][2]string{{"github", "x"}, {"aws", "x"}, {"heet", "x"}, {"jira", " "}, {"jira", "a\nb"}, {"jira", strings.Repeat("x", 201)}} {
		if _, err := d.m.TestCard(ctx, refused[0], refused[1]); err == nil {
			t.Errorf("tested %q of %s", refused[1], refused[0])
		}
	}

	// Each test that ran is in the record of what ran, with no credential.
	log, err := os.ReadFile(filepath.Join(d.data, "logs", "tools.log"))
	if err != nil || strings.Count(string(log), `"agent":"spark:test"`) != 3 || strings.Contains(string(log), "made-up") {
		t.Fatalf("log (%v):\n%s", err, log)
	}
}

// A card saved in the app is the tool's to test at once; one switched off is
// not handed to the tool, as on the Portal.
func TestACardSavedInTheAppCanBeTestedAtOnce(t *testing.T) {
	d := newDesk(t)
	d.signIn()
	d.switchOn("jira")
	ctx := context.Background()
	raw, err := d.m.Portal().ConnectorForm(ctx, "jira")
	if err != nil {
		t.Fatal(err)
	}
	main := readForm(t, raw).Items[1].Rows[0]
	card := func(name, address string, on bool) map[string]any {
		return map[string]any{"values": map[string]any{"enabled": on, "name": name, "url": address, "username": "", "token": "made-up-" + name + "-token"}}
	}
	saved, err := d.m.SaveConnector(ctx, "jira", map[string]any{"rows": map[string]any{"jira": []any{
		map[string]any{"key": main.Key, "values": main.Values},
		card("second", "https://jira2.demo.example", true),
		card("asleep", "https://jira3.demo.example", false),
	}}})
	if err != nil || saved.Level != "success" {
		t.Fatalf("saved: %+v %v", saved, err)
	}
	for name, works := range map[string]bool{"main": true, "second": true, "asleep": false} {
		got, err := d.m.TestCard(ctx, "jira", name)
		if err != nil || got.OK != works {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
}
