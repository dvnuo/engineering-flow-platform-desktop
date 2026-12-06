package hosttools

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestGhCommandsThatAreNotRun(t *testing.T) {
	for _, args := range [][]string{
		{"auth", "token"},
		{"auth", "status", "--show-token"},
		{"--", "auth", "token"},
		{"AUTH", "token"},
		{"alias", "set", "--shell", "x", "calc"},
		{"extension", "install", "owner/gh-x"},
		{"ext", "exec", "x"},
		{"config", "set", "browser", "calc"},
		{"codespace", "ssh"},
		{"cs", "cp", "remote:a", "b"},
	} {
		if why := refusedCommand("gh", args); why == "" {
			t.Errorf("gh %s is run", strings.Join(args, " "))
		}
	}
	for _, args := range [][]string{
		nil,
		{"--version"},
		{"issue", "list", "-R", "o/r"},
		{"api", "repos/o/r/issues", "-f", "title=auth"},
		{"pr", "view", "1", "-R", "o/r", "--json", "title"},
		{"help", "auth"},
	} {
		if why := refusedCommand("gh", args); why != "" {
			t.Errorf("gh %s is refused: %s", strings.Join(args, " "), why)
		}
	}
	// Another tool's arguments are its own business.
	if why := refusedCommand("jira", []string{"auth", "token"}); why != "" {
		t.Errorf("jira auth is refused: %s", why)
	}
}

func githubConnector(t *testing.T, config map[string]any, secrets map[string]string) Connector {
	t.Helper()
	raw, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	return Connector{ID: "github", Title: "GitHub", Configured: true, Config: raw, Secrets: secrets}
}

func TestGhSignInReadsTheHostAndResolvesTheToken(t *testing.T) {
	for config, want := range map[string]string{
		`{"github": {"host": "github.com", "token": "${EFPD_S1}"}}`:               "github.com",
		`{"github": {"host": " GitHub.Corp.Example ", "token": "${EFPD_S1}"}}`:    "github.corp.example",
		`{"github": {"host": "github.corp.example:8443", "token": "${EFPD_S1}"}}`: "github.corp.example:8443",
	} {
		c := Connector{Title: "GitHub", Config: json.RawMessage(config), Secrets: map[string]string{"EFPD_S1": "tok"}}
		host, token, err := ghSignIn(c)
		if err != nil || host != want || token != "tok" {
			t.Errorf("%s: %q %q %v", config, host, token, err)
		}
	}
	for name, c := range map[string]Connector{
		"no section":             githubConnector(t, map[string]any{"jira": map[string]any{}}, nil),
		"no host":                githubConnector(t, map[string]any{"github": map[string]any{"token": "${EFPD_S1}"}}, map[string]string{"EFPD_S1": "tok"}),
		"a host that is not one": githubConnector(t, map[string]any{"github": map[string]any{"host": "evil.example\n    oauth_token: x", "token": "${EFPD_S1}"}}, map[string]string{"EFPD_S1": "tok"}),
		"a path in the host":     githubConnector(t, map[string]any{"github": map[string]any{"host": "github.com/evil", "token": "${EFPD_S1}"}}, map[string]string{"EFPD_S1": "tok"}),
		"a token in the clear":   githubConnector(t, map[string]any{"github": map[string]any{"host": "github.com", "token": "ghp_in_the_file"}}, nil),
		"a reference unanswered": githubConnector(t, map[string]any{"github": map[string]any{"host": "github.com", "token": "${EFPD_S2}"}}, map[string]string{"EFPD_S1": "tok"}),
		"not JSON":               {Title: "GitHub", Config: json.RawMessage(`{`)},
	} {
		if host, token, err := ghSignIn(c); err == nil {
			t.Errorf("%s: %q %q", name, host, token)
		}
	}
}

func TestWithoutVars(t *testing.T) {
	got := withoutVars([]string{"PATH=a", "HOME=h", "XDG_DATA_HOME=d", "PATHEXT=.EXE"}, "PATH", "XDG_DATA_HOME")
	if strings.Join(got, " ") != "HOME=h PATHEXT=.EXE" {
		t.Fatalf("%v", got)
	}
}
