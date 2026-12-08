package mocktool

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// What the Upload evidence app asks the Jira, Confluence and image tools in
// the demo mode: a project with a test cycle of four cases, and a Confluence
// page with a table of them. The page is kept in a file of the demo's, so a
// change written to it is what the next read finds.
//
// Three cases ran on 7 December 2026 at 15:00, Hong Kong time: DEMO-202
// failed on DEMO-313, still being fixed; DEMO-203 failed on DEMO-311,
// resolved and closed since, with two screenshots of the retest; DEMO-204 was
// blocked by DEMO-312, resolved and verified since.

const demoRan = 1796626800000 // 2026-12-07 15:00 in Hong Kong, in ms

var demoCases = []obj{
	{"id": "5001", "issueKey": "DEMO-201", "summary": "Sign in with a password"},
	{"id": "5002", "issueKey": "DEMO-202", "summary": "Sign in with a fingerprint", "executionStatus": "2", "executedOnVal": demoRan,
		"executionDefects": []obj{{"defectKey": "DEMO-313", "defectStatus": "In Progress", "defectSummary": "The fingerprint prompt shows twice"}}},
	{"id": "5003", "issueKey": "DEMO-203", "summary": "Reset a forgotten password", "executionStatus": "2", "executedOnVal": demoRan,
		"executionDefects": []obj{{"defectKey": "DEMO-311", "defectStatus": "Resolved", "defectSummary": "The reset mail never arrives"}}},
	{"id": "5004", "issueKey": "DEMO-204", "summary": "Sign out from settings", "executionStatus": "4", "executedOnVal": demoRan,
		"executionDefects": []obj{{"defectKey": "DEMO-312", "defectStatus": "Verified", "defectSummary": "Settings close when opened"}}},
}

// The defects, as `jira issue get --fields attachment,status --expand
// changelog` gives them: what each was filed with on the 7th, when it was
// fixed, and what its retest added after.
var demoDefects = map[string]obj{
	"DEMO-311": demoIssue("DEMO-311", "Closed", []obj{
		{"id": "70011", "filename": "DEMO-311 no reset mail.png", "size": 48211, "created": "2026-12-07T15:02:10.000+0800"},
		{"id": "70012", "filename": "Screenshot_20261208_093012.png", "size": 51200, "created": "2026-12-08T09:30:12.000+0800"},
		{"id": "70013", "filename": "Screenshot_20261208_093140.png", "size": 49920, "created": "2026-12-08T09:31:40.000+0800"},
		{"id": "70014", "filename": "retest notes.txt", "size": 120, "created": "2026-12-08T09:32:00.000+0800"},
	}, "2026-12-07T16:00:00.000+0800 Open In Progress", "2026-12-08T09:20:00.000+0800 In Progress Resolved", "2026-12-08T09:35:00.000+0800 Resolved Closed"),
	"DEMO-312": demoIssue("DEMO-312", "Verified", []obj{
		{"id": "70021", "filename": "settings closing.png", "size": 40960, "created": "2026-12-07T15:05:00.000+0800"},
		{"id": "70022", "filename": "settings open.png", "size": 41200, "created": "2026-12-08T08:45:00.000+0800"},
	}, "2026-12-08T08:30:00.000+0800 Open Resolved", "2026-12-08T08:50:00.000+0800 Resolved Verified"),
	"DEMO-313": demoIssue("DEMO-313", "In Progress", []obj{
		{"id": "70031", "filename": "prompt twice.png", "size": 39000, "created": "2026-12-07T15:01:00.000+0800"},
	}, "2026-12-08T10:00:00.000+0800 Open In Progress"),
}

// demoIssue is an issue with its status changes, each "time from to" (the
// statuses one or two words: Open, In Progress, Resolved, Closed, Verified).
func demoIssue(key, status string, attachments []obj, changes ...string) obj {
	histories := []obj{}
	for _, c := range changes {
		at, rest, _ := strings.Cut(c, " ")
		from, to := rest, ""
		for _, s := range []string{"In Progress", "Open", "Resolved", "Closed", "Verified"} {
			if strings.HasSuffix(rest, " "+s) {
				from, to = strings.TrimSuffix(rest, " "+s), s
				break
			}
		}
		histories = append(histories, obj{"created": at, "items": []obj{{"field": "status", "fromString": from, "toString": to}}})
	}
	return obj{"key": key, "fields": obj{"status": obj{"name": status}, "attachment": attachments}, "changelog": obj{"histories": histories}}
}

// demoAttachment is a defect's attachment of that id, or nil.
func demoAttachment(id string) obj {
	for _, issue := range demoDefects {
		for _, a := range issue["fields"].(obj)["attachment"].([]obj) {
			if a["id"] == id {
				return a
			}
		}
	}
	return nil
}

// demoRetestPicture is a phone's screen after the retest: a page with a
// green bar at the top, a few lines and a green tick.
func demoRetestPicture() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 270, 585))
	fill := func(x0, y0, x1, y1 int, c color.RGBA) {
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				img.SetRGBA(x, y, c)
			}
		}
	}
	fill(0, 0, 270, 585, color.RGBA{248, 249, 251, 255})
	fill(0, 0, 270, 64, color.RGBA{35, 165, 90, 255})
	for i := 0; i < 5; i++ {
		fill(24, 110+i*34, 246-i*22, 124+i*34, color.RGBA{205, 210, 218, 255})
	}
	for y := 330; y < 420; y++ {
		for x := 90; x < 180; x++ {
			if dx, dy := x-135, y-375; dx*dx+dy*dy <= 45*45 {
				img.SetRGBA(x, y, color.RGBA{35, 165, 90, 255})
			}
		}
	}
	var out bytes.Buffer
	_ = png.Encode(&out, img)
	return out.Bytes()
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
		statuses := obj{}
		for id, name := range map[int]string{1: "PASS", 2: "FAIL", 3: "WIP", 4: "BLOCKED", -1: "UNEXECUTED"} {
			statuses[fmt.Sprint(id)] = obj{"id": id, "name": name}
		}
		return say(obj{"status": statuses, "executions": list, "recordsCount": len(list)}), true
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
	case name == "jira" && has("zephyr", "attachment", "list"):
		// The demo's executions start with nothing on them.
		return say(obj{"data": []obj{}}), true
	case name == "jira" && (has("zephyr", "attachment", "upload") || has("issue", "attachment", "upload")):
		return say(obj{"uploaded": true}), true
	case name == "jira" && has("issue", "get") && strings.Contains(flag(args, "fields"), "attachment"):
		for _, a := range args {
			if issue, ok := demoDefects[a]; ok {
				return say(issue), true
			}
		}
		return 0, false
	case name == "jira" && has("attachment", "download"):
		out := flag(args, "output")
		var found obj
		for _, a := range args {
			if found == nil && !strings.HasPrefix(a, "-") {
				found = demoAttachment(a)
			}
		}
		if found == nil {
			return fail("not_found", "no such attachment"), true
		}
		if out == "" {
			return fail("invalid_args", "--output required"), true
		}
		if err := os.WriteFile(out, demoRetestPicture(), 0o600); err != nil {
			return fail("invalid_args", "failed to write --output: "+err.Error()), true
		}
		return say(obj{"output": out, "saved": out}), true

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
		if strings.Contains(string(question), "the phone's home screen") {
			// Phone screenshots asks about a picture its hash is not sure of: the demo cannot look.
			return say(obj{"result": obj{"answer": "No.", "model": "gpt-5.4"}}), true
		}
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
