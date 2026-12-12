// Package mocktool stands in for the command-line tools in the demo mode: it
// answers the way they do, a JSON envelope on standard output, from made-up
// data. It also says what it was handed (the configuration file, whether the
// credentials in it resolve, the proxy), which is how the tests see that the
// app gave a tool what it needs.
package mocktool

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type obj = map[string]any

var reference = regexp.MustCompile(`"\$\{([A-Za-z_][A-Za-z0-9_]*)\}"`)

// handed reports what the app passed in, without printing any credential.
func handed() obj {
	out := obj{"config": "none"}
	// The connectors' proxy: where the tool is to go, without the user name and
	// password, whether it signs in there, and what it reaches directly.
	if proxy := os.Getenv("HTTPS_PROXY"); proxy != "" {
		out["proxy"] = "set"
		if u, err := url.Parse(proxy); err == nil && u.Host != "" {
			out["proxy"] = u.Scheme + "://" + u.Host
			if _, has := u.User.Password(); has {
				out["proxy_signs_in"] = true
			}
		}
	}
	if direct := os.Getenv("NO_PROXY"); direct != "" {
		out["no_proxy"] = direct
	}
	// The certificate authorities the tool is to trust: how many the file holds.
	if file := os.Getenv("AWS_CA_BUNDLE"); file != "" {
		out["ca_bundle"] = -1
		if data, err := os.ReadFile(file); err == nil {
			out["ca_bundle"] = bytes.Count(data, []byte("-----BEGIN CERTIFICATE-----"))
		}
	}
	path := os.Getenv("EFP_CONFIG")
	if path == "" {
		return out
	}
	data, err := os.ReadFile(path)
	if err != nil {
		out["config"] = "unreadable"
		return out
	}
	out["config"] = "read"
	resolved, missing := 0, []string{}
	for _, ref := range reference.FindAllStringSubmatch(string(data), -1) {
		if os.Getenv(ref[1]) == "" {
			missing = append(missing, ref[1])
		} else {
			resolved++
		}
	}
	out["credentials"] = resolved
	if len(missing) > 0 {
		out["credentials_missing"] = missing
	}
	return out
}

// asksHelp says whether a call asks what the tool can do: --help or -h
// anywhere, the word help first, or no word at all.
func asksHelp(args, words []string) bool {
	for _, a := range args {
		if a == "--help" || a == "-h" {
			return true
		}
	}
	return len(words) == 0 || words[0] == "help"
}

// helps is what a stand-in answers when asked what it can do, after the
// real tool's own help: the commands a talk or the demo has use for.
var helps = map[string]string{
	"jira": `Jira from the command line. Every command prints one JSON envelope with --json:
{"ok": true, "data": ...} or {"ok": false, "error": {"code", "message", "hint"}}.

Usage:
  jira [command]

Available Commands:
  auth         Check the sign-in: jira auth test
  myself       The account this tool is signed in with (the connector's, which may be shared)
  issue        Issues: get, search, create, update, transition, assign, delete
  project      Projects and their versions
  zephyr       Zephyr test cycles and executions
  attachment   Download an attachment
  version      The tool's version

Examples:
  jira issue get PROJ-123 --json
  jira issue search --jql "project = PROJ ORDER BY updated DESC" --json
  jira issue search --jql 'assignee = "jdoe" AND resolution = Unresolved' --limit 20 --json

Flags:
      --instance string   the Jira to use, by its name (default: the connector's first)
      --json              print JSON
  -h, --help              help for jira

Use "jira [command] --help" for more about a command.
`,
}

// Main answers one call of the tool called name and returns the exit code.
func Main(name string, args []string, stdout, stderr io.Writer) int {
	words := []string{}
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			words = append(words, a)
		}
	}
	say := func(data any) int {
		out, _ := json.MarshalIndent(obj{"ok": true, "data": data, "demo": handed()}, "", "  ")
		fmt.Fprintln(stdout, string(out))
		return 0
	}
	has := func(prefix ...string) bool {
		if len(words) < len(prefix) {
			return false
		}
		for i, p := range prefix {
			if words[i] != p {
				return false
			}
		}
		return true
	}
	fail := func(code, message string) int {
		out, _ := json.MarshalIndent(obj{"ok": false, "error": obj{"code": code, "message": message}}, "", "  ")
		fmt.Fprintln(stdout, string(out))
		return 0
	}
	// Asked what it can do, a tool says so and does nothing: a model that
	// reads `jira --help` to learn the search command must not be handed
	// three issues as if it had searched.
	if text, ok := helps[name]; ok && asksHelp(args, words) {
		fmt.Fprint(stdout, text)
		return 0
	}
	if code, ok := evidence(name, args, has, say, fail); ok {
		return code
	}
	if name == "mobile-auto" && has("record", "serve") {
		return recordServe(args, stdout, stderr)
	}
	if name == "mobile-auto" && os.Getenv(MobileFailEnv) != "" {
		return mobileFail(args, fail)
	}
	switch {
	case has("auth", "test") && (name == "inspect-image" || name == "heet" || name == "mobile-auto"):
		return signInTest(name, say, fail)
	case has("auth", "test"):
		return authTest(name, flag(args, "instance"), say, fail)
	case name == "gh" && has("api", "user"):
		// As gh prints GitHub's answer through --jq .login, with the sign-in Spark gave this run.
		if hosts, err := os.ReadFile(filepath.Join(os.Getenv("GH_CONFIG_DIR"), "hosts.yml")); err != nil || !strings.Contains(string(hosts), "oauth_token") {
			fmt.Fprintln(stderr, "gh: Bad credentials (HTTP 401)")
			return 1
		}
		fmt.Fprintln(stdout, "demo-member")
		return 0
	}
	if name == "aws-auth" {
		if code, ok := awsAuth(args, has, say, fail); ok {
			return code
		}
	}
	if name == "aws" && len(words) >= 2 {
		return awsCLI(awsWords(args), stdout, stderr)
	}
	switch {
	case has("version"):
		return say(obj{"version": "0.1.0-demo", "commit": "demo", "date": "2026-12-04"})
	case name == "jira" && has("issue", "get") && len(words) > 2:
		return say(obj{"key": words[2], "summary": "Login page times out behind the proxy", "status": "In Progress",
			"assignee": "Demo Member", "priority": "High", "updated": "2026-12-03T09:12:00+08:00"})
	case name == "jira" && has("myself"):
		// Whose the credential is, as Jira says it: not issues, which a
		// model took for the member's own.
		return say(obj{"name": "demo", "key": "demo", "displayName": "Demo Member", "emailAddress": "demo.member@demo.example", "active": true})
	case name == "jira":
		return say(obj{"total": 3, "issues": []obj{
			{"key": "DEMO-128", "summary": "Login page times out behind the proxy", "status": "In Progress"},
			{"key": "DEMO-131", "summary": "Nightly export misses the last hour", "status": "To Do"},
			{"key": "DEMO-140", "summary": "Upgrade the build image", "status": "In Review"},
		}})
	case name == "confluence" && has("page", "create"):
		// As Confluence answers a new page (ASG refresh check's report).
		return say(obj{"id": "880777", "type": "page", "title": flag(args, "title"),
			"_links": obj{"base": "https://confluence.demo.example", "webui": "/pages/viewpage.action?pageId=880777"}})
	case name == "confluence":
		return say(obj{"results": []obj{
			{"id": "880231", "title": "Release checklist", "space": "DEMO"},
			{"id": "880544", "title": "Proxy settings for build agents", "space": "DEMO"},
		}})
	case name == "inspect-image" && has("inspect"):
		return say(obj{"result": obj{
			"answer":       "A login page with an error banner: the request to the sign-in service timed out after 30 seconds.",
			"visible_text": "Sign in\nRequest timed out (504). Try again later.",
			"model":        "gpt-5.4",
		}})
	case name == "mobile-auto" && has("run", "start"):
		return say(obj{"run_id": "run-demo-1", "status": "ready", "platform": "android",
			"device": obj{"name": "Google Pixel 9", "os_version": "15.0"}, "app": obj{"app_url": "bs://demo-app"}})
	case name == "mobile-auto" && has("observe"):
		return say(obj{"run_id": "run-demo-1", "observation_id": "obs-demo-1", "elements": []obj{
			{"ref": "obs-demo-1:e1", "role": "button", "name": "Sign in"},
			{"ref": "obs-demo-1:e2", "role": "textbox", "name": "Username"},
		}})
	case name == "jenkins":
		return say(obj{"job": "demo/main", "last_build": obj{"number": 412, "result": "SUCCESS", "duration_seconds": 318}})
	}
	return say(obj{"tool": name, "arguments": args, "note": "A made-up answer of the demo mode."})
}

// MobileFailEnv, set, makes every command of the stand-in mobile-auto fail
// as one does when BrowserStack starts no session, and write its own log
// into the folder ToolLogVar names. Beside it goes a log named for another
// tool under the same process id. The tests set it; the demo never does.
const MobileFailEnv = "SPARK_DEMO_MOBILE_FAIL"

// mobileFail is a mobile-auto command that failed.
func mobileFail(args []string, fail func(code, message string) int) int {
	dir := os.Getenv(ToolLogVar)
	toolLog(dir, "mobile-auto", args, os.Getpid(), "mobile-auto log, format 1\nmobile-auto "+strings.Join(args, " ")+
		"\n[demo] POST https://api-cloud.browserstack.com/app-automate/sessions\n[demo] BrowserStack answered 504 after 30 s\n")
	toolLog(dir, "browser", []string{"open"}, os.Getpid(), "browser log, format 1\nanother tool's log\n")
	return fail("session_failed", "BrowserStack started no session.")
}

// signInTest is `auth test` of a tool with one sign-in: it has the settings
// Spark handed over, and every credential they name resolves.
func signInTest(name string, say func(any) int, fail func(code, message string) int) int {
	data, err := os.ReadFile(os.Getenv("EFP_CONFIG"))
	if err != nil {
		return fail("config_missing", "No configuration file was found.")
	}
	for _, ref := range reference.FindAllStringSubmatch(string(data), -1) {
		if os.Getenv(ref[1]) == "" {
			return fail("auth_missing", fmt.Sprintf("The credential of %s is not set.", name))
		}
	}
	return say(obj{"authenticated": true})
}

// authTest signs in to an instance of the configuration file, as the tools'
// `auth test` does: the named one, else the default. One the file lacks, one
// whose credential does not resolve and one at an address with "fail" in it
// are refused, the way a real tool says it.
func authTest(name, instance string, say func(any) int, fail func(code, message string) int) int {
	var config map[string]json.RawMessage
	var section struct {
		DefaultInstance string `json:"default_instance"`
		Instances       []obj  `json:"instances"`
	}
	data, err := os.ReadFile(os.Getenv("EFP_CONFIG"))
	if err != nil || json.Unmarshal(data, &config) != nil {
		return fail("config_missing", "No configuration file was found.")
	}
	_ = json.Unmarshal(config[name], &section)
	if instance == "" {
		instance = section.DefaultInstance
	}
	for _, inst := range section.Instances {
		if found, _ := inst["name"].(string); !strings.EqualFold(found, instance) {
			continue
		}
		address, _ := inst["base_url"].(string)
		auth, _ := json.Marshal(inst["auth"])
		for _, ref := range reference.FindAllStringSubmatch(string(auth), -1) {
			if os.Getenv(ref[1]) == "" {
				return fail("auth_missing", fmt.Sprintf("The credential of %s instance %s is not set.", name, instance))
			}
		}
		if strings.Contains(address, "fail") {
			return fail("auth_failed", fmt.Sprintf("%s answered 401 Unauthorized: the credentials were refused.", address))
		}
		return say(obj{"authenticated": true, "displayName": "Demo Member", "base_url": address})
	}
	return fail("instance_not_found", fmt.Sprintf("No %s instance is named %s.", name, instance))
}
