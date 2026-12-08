package mocktool

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// What the Upload evidence app asks the Jira, Confluence and image tools in
// the demo mode: a project with a test cycle of four cases, and a Confluence
// page with a table of them. The page is kept in a file of the demo's, so a
// change written to it is what the next read finds.

var demoCases = []obj{
	{"id": "5001", "issueKey": "DEMO-201", "summary": "Sign in with a password"},
	{"id": "5002", "issueKey": "DEMO-202", "summary": "Sign in with a fingerprint"},
	{"id": "5003", "issueKey": "DEMO-203", "summary": "Reset a forgotten password"},
	{"id": "5004", "issueKey": "DEMO-204", "summary": "Sign out from settings"},
}

const demoPage = `<p>Regression of 2.4.0 on Android and iOS.</p>` +
	`<table><tbody><tr><th><p>Case</p></th><th><p>Expected</p></th><th><p>Status</p></th><th><p>Evidence</p></th></tr>` +
	`<tr><td><p>DEMO-201</p></td><td><p>The home page shows the member's name</p></td><td><p><ac:structured-macro ac:name="status" ac:schema-version="1"><ac:parameter ac:name="colour">Grey</ac:parameter><ac:parameter ac:name="title">TODO</ac:parameter></ac:structured-macro></p></td><td><p /></td></tr>` +
	`<tr><td><p>DEMO-202</p></td><td><p>The fingerprint prompt shows, then the home page</p></td><td><p>TODO</p></td><td><p /></td></tr>` +
	`<tr><td><p>DEMO-203</p></td><td><p>A reset mail is sent; the new password signs in</p></td><td><p>TODO</p></td><td><p /></td></tr>` +
	`<tr><td><p>DEMO-204</p></td><td><p>The sign-in page shows after signing out</p></td><td><p>TODO</p></td><td><p /></td></tr>` +
	`</tbody></table>`

// demoPageFile is where the demo's Confluence page is kept between calls.
func demoPageFile() string { return filepath.Join(os.TempDir(), "spark-demo-confluence-page.xml") }

func demoPageNow() (string, int) {
	data, err := os.ReadFile(demoPageFile())
	if err != nil {
		return demoPage, 1
	}
	var kept struct {
		Body    string `json:"body"`
		Version int    `json:"version"`
	}
	if json.Unmarshal(data, &kept) != nil || kept.Body == "" {
		return demoPage, 1
	}
	return kept.Body, kept.Version
}

// flag is the value of --name in args.
func flag(args []string, name string) string {
	for i, a := range args {
		if a == "--"+name && i+1 < len(args) {
			return args[i+1]
		}
		if v, ok := strings.CutPrefix(a, "--"+name+"="); ok {
			return v
		}
	}
	return ""
}

func hasFlag(args []string, name string) bool {
	for _, a := range args {
		if a == "--"+name {
			return true
		}
	}
	return false
}

var numbered = regexp.MustCompile(`(?m)^\d+\. (.+)$`)

// evidence answers the calls of the Upload evidence app, or says it has none.
func evidence(name string, args []string, has func(...string) bool, say func(any) int, fail func(code, message string) int) (int, bool) {
	switch {
	case name == "jira" && has("project", "versions"):
		return say([]obj{
			{"id": "10100", "name": "2.4.0", "released": false, "archived": false},
			{"id": "10000", "name": "2.3.0", "released": true, "archived": false},
		}), true
	case name == "jira" && has("zephyr", "cycle", "list"):
		return say(obj{
			"-1":           obj{"name": "Ad hoc", "projectId": 10000, "versionId": -1},
			"301":          obj{"name": "Regression 2.4.0", "projectId": 10000, "versionId": 10100, "totalExecutions": 4},
			"recordsCount": 2,
		}), true
	case name == "jira" && has("zephyr", "cycle", "resolve"):
		return say(obj{"cycle_id": "301", "name": flag(args, "name"), "project_id": "10000", "version_id": flag(args, "version-id")}), true
	case name == "jira" && has("zephyr", "execution", "list"):
		list := []obj{}
		for _, c := range demoCases {
			e := obj{"executionStatus": "-1", "cycleId": 301, "projectKey": "DEMO"}
			for k, v := range c {
				e[k] = v
			}
			list = append(list, e)
		}
		return say(obj{"executions": list, "recordsCount": len(list)}), true
	case name == "jira" && has("zephyr", "execution", "resolve"):
		issue := flag(args, "issue")
		for _, c := range demoCases {
			if c["issueKey"] == issue {
				return say(obj{"execution_id": c["id"], "issue_key": issue, "cycle_id": flag(args, "cycle-id")}), true
			}
		}
		return fail("zephyr_execution_not_found", "no execution of "+issue+" in this cycle"), true
	case name == "jira" && has("zephyr", "execution", "update-status"):
		status := strings.ToUpper(flag(args, "status"))
		ids := map[string]int{"PASS": 1, "FAIL": 2, "WIP": 3, "BLOCKED": 4, "UNEXECUTED": -1}
		id, ok := ids[status]
		if !ok {
			return fail("invalid_zephyr_status", "unknown status "+status), true
		}
		if hasFlag(args, "dry-run") {
			return say(obj{"dry_run": true, "method": "PUT", "status": obj{"name": status, "id": id}, "target_status": status}), true
		}
		return say(obj{"id": 5001, "executionStatus": fmt.Sprint(id)}), true
	case name == "jira" && has("zephyr", "api", "put"):
		return say(obj{"id": 5001, "updated": true}), true
	case name == "jira" && has("zephyr", "teststep", "list"):
		issue := flag(args, "issue")
		return say(obj{"stepBeanCollection": []obj{
			{"orderId": 1, "step": "Open the app on " + issue, "data": "", "result": "The sign-in page shows"},
			{"orderId": 2, "step": "Sign in as the demo member", "data": "demo / ******", "result": "The home page shows the member's name"},
		}}), true
	case name == "jira" && (has("zephyr", "attachment", "upload") || has("issue", "attachment", "upload")):
		return say(obj{"uploaded": true}), true

	case name == "confluence" && has("page", "body-storage"):
		body, version := demoPageNow()
		out := flag(args, "output")
		if out == "" {
			return say(obj{"body": obj{"storage": obj{"value": body}}, "version": obj{"number": version}}), true
		}
		if err := os.WriteFile(out, []byte(body), 0o644); err != nil {
			return fail("invalid_args", "failed to write --output: "+err.Error()), true
		}
		return say(obj{"output": out, "id": "880231", "title": "Release 2.4.0 regression", "version": version, "bytes": len(body)}), true
	case name == "confluence" && has("page", "update"):
		_, version := demoPageNow()
		if want := flag(args, "version"); want != fmt.Sprint(version+1) {
			return fail("conflict", "request failed with HTTP 409: the page is at version "+fmt.Sprint(version)), true
		}
		body, err := os.ReadFile(flag(args, "body-file"))
		if err != nil {
			return fail("invalid_args", err.Error()), true
		}
		kept, _ := json.Marshal(obj{"body": string(body), "version": version + 1})
		_ = os.WriteFile(demoPageFile(), kept, 0o644)
		return say(obj{"id": "880231", "version": obj{"number": version + 1}}), true
	case name == "confluence" && has("api", "get") && strings.Contains(strings.Join(args, " "), "child/attachment"):
		return say(obj{"results": []obj{}, "size": 0}), true
	case name == "confluence" && has("page", "attachment"):
		return say(obj{"uploaded": true}), true

	case name == "inspect-image" && has("inspect"):
		question, _ := os.ReadFile(flag(args, "prompt-file"))
		if !strings.Contains(string(question), "Check points:") {
			return 0, false
		}
		points := []string{}
		for _, m := range numbered.FindAllStringSubmatch(string(question), -1) {
			points = append(points, m[1]+" (screenshot 1)")
		}
		answer, _ := json.Marshal(obj{"covered": points, "missing": []string{}, "summary": "Every check point is shown."})
		return say(obj{"result": obj{"answer": string(answer), "model": "gpt-5.4"}}), true
	}
	return 0, false
}
