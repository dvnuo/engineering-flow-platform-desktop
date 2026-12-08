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
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"engineering-flow-platform-spark/internal/portalapi"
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
	switch tool {
	case ghTool:
		return ghRefusedCommand(args)
	case inspectImageTool:
		return inspectImageRefused(args)
	case mobileAutoTool:
		return mobileAutoRefused(args)
	case awsAuthTool:
		return awsAuthRefused(args)
	case awsTool:
		return awsRefused(args)
	}
	return ""
}

// ghRefusedCommand says why gh is not run with these arguments, or "" when it is.
func ghRefusedCommand(args []string) string {
	for _, arg := range args {
		if strings.HasPrefix(arg, "-") {
			continue
		}
		if why, ok := ghRefused[strings.ToLower(arg)]; ok {
			return "gh " + arg + " is not run by Spark: " + why
		}
		return ""
	}
	return ""
}

// ghAPIValueFlags are gh api's options that take the next argument as their
// value: what follows one of them is not the endpoint.
var ghAPIValueFlags = map[string]bool{
	"-X": true, "--method": true, "-H": true, "--header": true, "-f": true, "--raw-field": true,
	"-F": true, "--field": true, "-q": true, "--jq": true, "-t": true, "--template": true,
	"--input": true, "--hostname": true, "--cache": true, "-p": true, "--preview": true,
}

// ghOutside names the first argument of gh that would have it read or write a
// file outside the project folder on this PC, or "" when there is none. gh
// has many options that take a file (download -D, --output, --input,
// -F key=@file, the files of release upload and gist create), and a file it
// wrote elsewhere, such as in the Startup folder, would run outside the
// sandbox. So every argument is read as a path from the folder gh runs in,
// and one that leads out of the project folder is refused; any other text
// stays inside and is no path at all. The endpoint of gh api (/user) is an
// address, not a file.
func ghOutside(args []string, dir, workspace string) string {
	endpoint := -1
	for i := 0; i < len(args); i++ {
		if !strings.HasPrefix(args[i], "-") {
			if args[i] == "api" {
				for j := i + 1; j < len(args); j++ {
					if ghAPIValueFlags[args[j]] {
						j++
						continue
					}
					if !strings.HasPrefix(args[j], "-") {
						endpoint = j
						break
					}
				}
			}
			break
		}
	}
	for i, arg := range args {
		if i == endpoint {
			continue
		}
		for _, c := range argPaths(arg) {
			if c != "" && !within(ghPlace(c, dir), workspace) {
				return arg
			}
		}
	}
	return ""
}

// argPaths is what one argument could name as a file: the argument itself;
// for an option, its value after "=", and for a short option what is written
// right after its letters, as a tool reads -ofile or -vofile (pflag does); and
// what follows an @ in any of them.
func argPaths(arg string) []string {
	candidates := []string{arg}
	if strings.HasPrefix(arg, "-") {
		candidates = nil
		if _, value, ok := strings.Cut(arg, "="); ok {
			candidates = append(candidates, value)
		}
		if !strings.HasPrefix(arg, "--") {
			// A run of short options is a few letters; what follows any of them may be a value.
			for k := 2; k < len(arg) && k <= 17 && isFlagLetter(arg[k-1]); k++ {
				candidates = append(candidates, strings.TrimPrefix(arg[k:], "="))
			}
		}
	}
	for _, c := range append([]string(nil), candidates...) {
		if _, file, ok := strings.Cut(c, "@"); ok {
			candidates = append(candidates, file)
		}
	}
	return candidates
}

func isFlagLetter(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9'
}

// ghPlace is where a path given to gh leads on this PC, from the folder it runs in.
func ghPlace(path, dir string) string {
	switch {
	case filepath.IsAbs(path):
		return filepath.Clean(path)
	case runtime.GOOS == "windows" && (strings.HasPrefix(path, `\`) || strings.HasPrefix(path, "/")):
		return filepath.Clean(filepath.VolumeName(dir) + path) // the drive's root, as Windows reads \x
	case runtime.GOOS == "windows" && filepath.VolumeName(path) != "":
		return filepath.Clean(path) // C:x: another drive's own folder; it is outside either way
	}
	return filepath.Join(dir, path)
}

// within says whether path is folder or inside it.
func within(path, folder string) bool {
	rel, err := filepath.Rel(folder, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// ghHint adds a line of the app's own under gh's complaint that it found no
// git, which would otherwise have the agent ask the member to install it.
func ghHint(errOut *os.File) {
	said, err := os.ReadFile(errOut.Name())
	if err == nil && strings.Contains(string(said), "unable to find git executable") {
		fmt.Fprintln(errOut, "efp: gh runs without git here on purpose; installing git will not change that. Name the repository with -R owner/repo, and use the sandbox's own git for local work.")
	}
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

// GitHubAccount is the host and token of the member's GitHub connector, for
// Spark's own use: an app made in Spark is published with them. The token
// stays in Spark: it is never given to a sandbox or a page.
func (m *Manager) GitHubAccount() (host, token string, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case m.sess.Token == "":
		return "", "", errors.New("sign in to the EFP Portal first, under Connectors")
	case m.outdated:
		return "", "", portalapi.ErrTooOld
	}
	c, ok := m.connector("github")
	if !ok || !c.Configured || !c.hasConfig() {
		return "", "", errors.New("the GitHub connector is not set up for you on the EFP Portal; an app is published with it. Set it up under Connectors")
	}
	return ghSignIn(c)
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
		// The sign-in below is in the layout of this version of gh, so it has
		// nothing to convert (tried with gh 2.93.0). A gh that brings a newer
		// layout may want to convert it on every run: check this when the
		// Portal's gh is moved forward.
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
