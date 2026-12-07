package portalapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"engineering-flow-platform-spark/internal/portalapi"
)

// What a request for a list says stays within what the Portal takes
// (DESKTOP_CONTRACT.md section 15): eight params of ten values, five values
// used before, 200 characters typed.
func TestASuggestionRequestIsBounded(t *testing.T) {
	params := map[string][]string{
		"types":    {" Epic ", "", "Story"},
		"empty":    {"", "  "},
		"Bad-Name": {"x"},
		"long":     {strings.Repeat("é", 250)},
	}
	for _, name := range []string{"a1", "a2", "a3", "a4", "a5", "a6", "a7"} {
		params[name] = []string{"v"}
	}
	many := []string{}
	for i := 0; i < 15; i++ {
		many = append(many, "item")
	}
	params["a1"] = many
	path, err := portalapi.SuggestionPath("jira.issues", portalapi.SuggestionAsk{
		Q:      "  " + strings.Repeat("q", 250) + "  ",
		Params: params,
		Recent: []string{"one", " ", "two", "three", "four", "five", "six"},
	})
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(path)
	if u.Path != "/api/desktop/suggestions/jira.issues" {
		t.Fatalf("path %s", u.Path)
	}
	got := u.Query()
	if len(got.Get("q")) != 200 {
		t.Errorf("q of %d characters", len(got.Get("q")))
	}
	if !reflect.DeepEqual(got["recent"], []string{"one", "two", "three", "four", "five"}) {
		t.Errorf("recent %v", got["recent"])
	}
	// The empty one and the misnamed one left out, and of the nine others the
	// first eight by name: a kit has cut a card's params to eight already, so
	// this only keeps a page that sent more within the Portal's limit.
	names := []string{}
	for key := range got {
		if strings.HasPrefix(key, "p.") {
			names = append(names, key)
		}
	}
	if len(names) != 8 || got["p.a7"] == nil || got["p.long"] == nil || got["p.types"] != nil || got["p.empty"] != nil || got["p.Bad-Name"] != nil {
		t.Errorf("params %v", names)
	}
	if len(got["p.a1"]) != 10 || len([]rune(got.Get("p.long"))) != 200 {
		t.Errorf("values %d %d", len(got["p.a1"]), len([]rune(got.Get("p.long"))))
	}
	few, _ := portalapi.SuggestionPath("jira.issues", portalapi.SuggestionAsk{Params: map[string][]string{"types": {" Epic ", "", "Story"}}})
	if u, _ := url.Parse(few); !reflect.DeepEqual(u.Query()["p.types"], []string{"Epic", "Story"}) {
		t.Errorf("a list: %s", few)
	}

	plain, _ := portalapi.SuggestionPath("aws.accounts", portalapi.SuggestionAsk{})
	if plain != "/api/desktop/suggestions/aws.accounts" {
		t.Errorf("nothing to say: %s", plain)
	}
	for _, bad := range []string{"", "Jira.Issues", "jira issues", "../profile", "jira.issues?x=1", strings.Repeat("a", 65)} {
		if p, err := portalapi.SuggestionPath(bad, portalapi.SuggestionAsk{}); err == nil {
			t.Errorf("%q was asked for as %s", bad, p)
		}
	}
}

func portalWith(t *testing.T, handler http.HandlerFunc) (portalapi.Client, *[]*http.Request) {
	t.Helper()
	asked := []*http.Request{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r)
		handler(w, r)
	}))
	t.Cleanup(server.Close)
	return portalapi.Client{Session: portalapi.Session{Portal: server.URL, Token: "t0ken"}}, &asked
}

func TestTheSourcesAreThePortalsOrNone(t *testing.T) {
	ctx := context.Background()
	c, asked := portalWith(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"sources": [{"id": "jira.issues", "connector": "jira", "searchable": true},
			{"id": "aws.accounts", "connector": "aws", "searchable": false}, {"id": "Bad Name"}]}`))
	})
	sources, err := c.SuggestionSources(ctx)
	want := []portalapi.SuggestionSource{{ID: "jira.issues", Connector: "jira", Searchable: true}, {ID: "aws.accounts", Connector: "aws"}}
	if err != nil || !reflect.DeepEqual(sources, want) {
		t.Fatalf("%v %v", sources, err)
	}
	if r := (*asked)[0]; r.URL.Path != "/api/desktop/suggestions" || r.Header.Get("Authorization") != "Bearer t0ken" {
		t.Errorf("asked %s with %v", r.URL, r.Header)
	}

	// Not signed in: none, and the Portal is not asked.
	signedOut := c
	signedOut.Token = ""
	if sources, err := signedOut.SuggestionSources(ctx); err != nil || len(sources) != 0 || len(*asked) != 1 {
		t.Errorf("signed out: %v %v, asked %d times", sources, err, len(*asked))
	}

	// A Portal from before: none, and no error.
	old, _ := portalWith(t, func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	if sources, err := old.SuggestionSources(ctx); err != nil || sources == nil || len(sources) != 0 {
		t.Errorf("an old Portal: %v %v", sources, err)
	}

	// A sign-in that ended says so, and whoever holds it hears of it.
	ended := false
	gone, _ := portalWith(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusUnauthorized) })
	gone.Ended = func(context.Context) { ended = true }
	if _, err := gone.SuggestionSources(ctx); !errors.Is(err, portalapi.ErrSignedOut) || !ended {
		t.Errorf("signed out on the Portal: %v, told %v", err, ended)
	}
}

func TestAListIsWhatThePageShows(t *testing.T) {
	rows := []map[string]any{}
	for i := 0; i < 40; i++ {
		rows = append(rows, map[string]any{"value": "PR-" + strings.Repeat("1", i%3+1), "title": "Row"})
	}
	answer := map[string]any{
		"source": "github.pull_requests", "state": "ok", "connector": "github", "identity": "shared",
		"groups": []any{
			map[string]any{"id": "review_requested", "items": []any{
				map[string]any{"value": " https://github.example/o/r/pull/7 ", "title": "Fix the login", "subtitle": "o/r", "meta": "2026-12-06T08:00:00Z",
					"badge": "#7", "status": "open", "count": 2, "url": "https://github.example/o/r/pull/7",
					"fields": map[string]any{"repo": "o/r", "Bad-Name": "x"}},
				map[string]any{"value": "  ", "title": "No value"},
				map[string]any{"value": "https://github.example/" + strings.Repeat("x", 600), "title": "Too long to send whole"},
			}},
			map[string]any{"id": "mine", "items": rows},
			map[string]any{"id": "empty", "items": []any{}},
		},
	}
	c, asked := portalWith(t, func(w http.ResponseWriter, r *http.Request) { _ = json.NewEncoder(w).Encode(answer) })
	got, err := c.Suggestions(context.Background(), "github.pull_requests", portalapi.SuggestionAsk{Q: "login", Params: map[string][]string{"repo": {"o/r"}}})
	if err != nil {
		t.Fatal(err)
	}
	if r := (*asked)[0]; r.URL.Path != "/api/desktop/suggestions/github.pull_requests" || r.URL.Query().Get("q") != "login" || r.URL.Query().Get("p.repo") != "o/r" {
		t.Errorf("asked %s", r.URL)
	}
	if got.State != "ok" || got.Identity != "shared" || got.Connector != "github" || len(got.Groups) != 2 {
		t.Fatalf("%+v", got)
	}
	first := got.Groups[0].Items
	two := 2
	want := portalapi.SuggestionItem{Value: "https://github.example/o/r/pull/7", Title: "Fix the login", Subtitle: "o/r",
		Meta: "2026-12-06T08:00:00Z", Badge: "#7", Status: "open", Count: &two, Fields: map[string]string{"repo": "o/r"}}
	if len(first) != 1 || !reflect.DeepEqual(first[0], want) {
		t.Errorf("rows %+v", first)
	}
	if len(got.Groups[1].Items) != 30 {
		t.Errorf("%d rows of a group", len(got.Groups[1].Items))
	}

	// A list that is not there to be had: the state the page says.
	off, _ := portalWith(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"source": "jira.issues", "state": "not_configured", "groups": [], "connector": "jira"}`))
	})
	if got, err := off.Suggestions(context.Background(), "jira.issues", portalapi.SuggestionAsk{}); err != nil || got.State != "not_configured" || got.Connector != "jira" || got.Groups == nil {
		t.Errorf("not set up: %+v %v", got, err)
	}
}
