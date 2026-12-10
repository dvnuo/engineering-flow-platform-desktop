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
	if proxy := os.Getenv("HTTPS_PROXY"); proxy != "" {
		out["proxy"] = "set"
	}
	return out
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
	if code, ok := evidence(name, args, has, say, fail); ok {
		return code
	}
	if name == "mobile-auto" && has("record", "serve") {
		return recordServe(args, stdout, stderr)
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
