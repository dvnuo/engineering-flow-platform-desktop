package hosttools

// The GitHub CLI, the GitHub connector's tool. Unlike the connectors' own
// tools it reads no configuration file of theirs: the app hands it the
// connector's host and token in gh's own form.
//
// Each run gets a configuration folder of its own, made for it and removed
// after it, that holds the sign-in for the connector's host alone. So gh sends
// the token to that host and to no other one a command names (a token in
// GH_ENTERPRISE_TOKEN would go to any host), never uses the member's own
// sign-in, aliases or extensions, and keeps nothing from one run to the next.
//
// gh runs with its own folder as its whole PATH, so it finds no git. The
// project folder is the sandbox's to write, and git run there on this PC
// would carry out whatever hooks and settings the sandbox put into .git. The
// agent names the repository with -R instead.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

const ghTool = "gh"

// ghRefused are the gh commands the app does not run, and what the agent is told.
var ghRefused = map[string]string{
	"auth":       "the sign-in to GitHub is the GitHub connector's on the EFP Portal, and gh auth would show its token",
	"codespace":  "codespaces are not reached from this PC",
	"codespaces": "codespaces are not reached from this PC",
	"cs":         "codespaces are not reached from this PC",
	"alias":      "nothing gh keeps outlasts one command here",
	"config":     "nothing gh keeps outlasts one command here",
	"extension":  "nothing gh keeps outlasts one command here, so it has no extensions",
	"extensions": "nothing gh keeps outlasts one command here, so it has no extensions",
	"ext":        "nothing gh keeps outlasts one command here, so it has no extensions",
}

// refusedCommand says why a tool is not run with these arguments, or "" when it is.
func refusedCommand(tool string, args []string) string {
	if tool != ghTool {
		return ""
	}
	for _, arg := range args {
		if strings.HasPrefix(arg, "-") {
			continue
		}
		if why, ok := ghRefused[strings.ToLower(arg)]; ok {
			return "gh " + arg + " is not run by EFP Desktop: " + why
		}
		return ""
	}
	return ""
}

// ghHost is a host name with an optional port, which is all a GitHub host is.
var ghHost = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]{0,251}[a-z0-9])?(:[0-9]{1,5})?$`)

// ghReference is how the Portal writes a credential into the configuration.
var ghReference = regexp.MustCompile(`^\$\{(EFPD_[A-Z0-9_]{1,56})\}$`)

// ghSignIn reads the GitHub connector's host and token.
func ghSignIn(c Connector) (host, token string, err error) {
	var config struct {
		GitHub struct {
			Host  string `json:"host"`
			Token string `json:"token"`
		} `json:"github"`
	}
	if err := json.Unmarshal(c.Config, &config); err != nil {
		return "", "", fmt.Errorf("the EFP Portal's settings for %s could not be read", c.Title)
	}
	host = strings.ToLower(strings.TrimSpace(config.GitHub.Host))
	if !ghHost.MatchString(host) {
		return "", "", fmt.Errorf("the EFP Portal's settings for %s name no GitHub host", c.Title)
	}
	if m := ghReference.FindStringSubmatch(strings.TrimSpace(config.GitHub.Token)); m != nil {
		token = c.Secrets[m[1]]
	}
	if strings.TrimSpace(token) == "" {
		return "", "", fmt.Errorf("the EFP Portal sent no GitHub token for %s. The member can check the connector there", c.Title)
	}
	return host, token, nil
}

// ghRuns is the folder, in the app's own, that holds a folder for each run of
// gh while it runs. The sign-in in one is in the clear, as gh reads it: only
// for as long as the run lasts, and removed when the app starts in case the
// app's end cut a run short.
func (m *Manager) ghRuns() string { return m.dir("gh") }

// ghLocked gives a launch of gh its sign-in and its environment, and the
// clean-up that removes them once it has run.
func (m *Manager) ghLocked(c Connector, launch *Launch) error {
	host, token, err := ghSignIn(c)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(m.ghRuns(), 0o700); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(m.ghRuns(), "run-")
	if err != nil {
		return err
	}
	quote := func(s string) string { b, _ := json.Marshal(s); return string(b) } // JSON's strings are YAML's
	files := map[string]string{
		// The sign-in below is in the layout of this version of gh: nothing to convert.
		"config.yml": "version: \"1\"\n",
		"hosts.yml":  quote(host) + ":\n    oauth_token: " + quote(token) + "\n    git_protocol: https\n",
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			_ = os.RemoveAll(dir)
			return err
		}
	}
	env := withoutVars(launch.Env, "PATH", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME")
	launch.Env = append(env,
		"PATH="+filepath.Dir(m.paths[ghTool]),
		"GH_CONFIG_DIR="+dir,
		"XDG_DATA_HOME="+filepath.Join(dir, "data"),
		"XDG_STATE_HOME="+filepath.Join(dir, "state"),
		"XDG_CACHE_HOME="+filepath.Join(dir, "cache"),
		"GH_HOST="+host,
		"GH_PROMPT_DISABLED=1",
		"GH_NO_UPDATE_NOTIFIER=1",
		"GH_NO_EXTENSION_UPDATE_NOTIFIER=1",
	)
	launch.Cleanup = func() { _ = os.RemoveAll(dir) }
	return nil
}

// withoutVars is env with the named variables left out.
func withoutVars(env []string, names ...string) []string {
	var kept []string
	for _, pair := range env {
		name, _, _ := strings.Cut(pair, "=")
		drop := false
		for _, n := range names {
			if name == n || (runtime.GOOS == "windows" && strings.EqualFold(name, n)) {
				drop = true
			}
		}
		if !drop {
			kept = append(kept, pair)
		}
	}
	return kept
}
