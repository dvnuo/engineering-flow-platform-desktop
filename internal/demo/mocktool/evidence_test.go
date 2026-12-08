package mocktool

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// run calls the stand-in as the host tools call it and reads its envelope.
func run(t *testing.T, name string, args ...string) map[string]any {
	t.Helper()
	var out, errOut bytes.Buffer
	if code := Main(name, args, &out, &errOut); code != 0 {
		t.Fatalf("%s %v: exit %d, %s", name, args, code, errOut.String())
	}
	var env map[string]any
	if err := json.Unmarshal(out.Bytes(), &env); err != nil {
		t.Fatalf("%s %v: not an envelope: %s", name, args, out.String())
	}
	return env
}

func TestTheDemoAnswersTheUploadEvidenceApp(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMP", dir)
	t.Setenv("TEMP", dir)
	t.Setenv("TMPDIR", dir)

	// The cycle's executions, and the status id a dry run gives for the raw execute call.
	list := run(t, "jira", "zephyr", "execution", "list", "--cycle-id", "301", "--project-id", "10000", "--version-id", "10100", "--json")
	if got := len(list["data"].(map[string]any)["executions"].([]any)); got != 4 {
		t.Fatalf("executions: %d", got)
	}
	dry := run(t, "jira", "zephyr", "execution", "update-status", "5003", "--status", "FAIL", "--dry-run", "--json")
	if id := dry["data"].(map[string]any)["status"].(map[string]any)["id"]; id != float64(2) {
		t.Fatalf("FAIL's id: %v", id)
	}

	// A failed case's defect, closed since, with the screenshots of its retest; one downloaded is a picture.
	cases := list["data"].(map[string]any)["executions"].([]any)
	failed := cases[2].(map[string]any)
	if failed["issueKey"] != "DEMO-203" || failed["executionStatus"] != "2" || failed["executionDefects"].([]any)[0].(map[string]any)["defectKey"] != "DEMO-311" {
		t.Fatalf("the failed case: %v", failed)
	}
	issue := run(t, "jira", "issue", "get", "DEMO-311", "--fields", "attachment,status", "--expand", "changelog", "--json")["data"].(map[string]any)
	defect := issue["fields"].(map[string]any)
	if defect["status"].(map[string]any)["name"] != "Closed" || len(defect["attachment"].([]any)) != 4 {
		t.Fatalf("the defect: %v", defect)
	}
	changes := issue["changelog"].(map[string]any)["histories"].([]any)
	fixed := changes[1].(map[string]any)["items"].([]any)[0].(map[string]any)
	if len(changes) != 3 || fixed["fromString"] != "In Progress" || fixed["toString"] != "Resolved" {
		t.Fatalf("its changes: %v", changes)
	}
	saved := filepath.Join(dir, "retest.png")
	run(t, "jira", "attachment", "download", "70012", "--output", saved, "--json")
	if data, err := os.ReadFile(saved); err != nil || !bytes.HasPrefix(data, []byte("\x89PNG")) {
		t.Fatalf("download: %d bytes, %v", len(data), err)
	}
	if missing := run(t, "jira", "attachment", "download", "1", "--output", saved, "--json"); missing["ok"] != false {
		t.Fatalf("an attachment that is not there: %v", missing)
	}

	// The page is read into a file, changed, written back as version + 1; a stale version is a conflict.
	page := filepath.Join(dir, "page.xml")
	read := run(t, "confluence", "page", "body-storage", "--output", page, "--id", "880231", "--json")
	if v := read["data"].(map[string]any)["version"]; v != float64(1) {
		t.Fatalf("first version: %v", v)
	}
	body, _ := os.ReadFile(page)
	changed := strings.Replace(string(body), "<p>TODO</p>", "<p>PASS</p>", 1)
	_ = os.WriteFile(page, []byte(changed), 0o644)
	if up := run(t, "confluence", "page", "update", "--id", "880231", "--version", "2", "--minor-edit", "--body-file", page, "--json"); up["ok"] != true {
		t.Fatalf("update: %v", up)
	}
	stale := run(t, "confluence", "page", "update", "--id", "880231", "--version", "2", "--minor-edit", "--body-file", page, "--json")
	if stale["ok"] != false || stale["error"].(map[string]any)["code"] != "conflict" {
		t.Fatalf("a stale version: %v", stale)
	}
	again := run(t, "confluence", "page", "body-storage", "--output", page, "--id", "880231", "--json")
	body, _ = os.ReadFile(page)
	if again["data"].(map[string]any)["version"] != float64(2) || !strings.Contains(string(body), "<p>PASS</p>") {
		t.Fatalf("the next read does not find the change: %v", again)
	}

	// The model's review: every numbered check point comes back covered.
	prompt := filepath.Join(dir, "prompt.txt")
	_ = os.WriteFile(prompt, []byte("Check points:\n1. The sign-in page shows\n2. The home page shows the member's name\n"), 0o644)
	answer := run(t, "inspect-image", "inspect", "--image", filepath.Join(dir, "sheet.jpg"), "--prompt-file", prompt, "--json")
	var review struct {
		Covered []string `json:"covered"`
		Missing []string `json:"missing"`
	}
	text := answer["data"].(map[string]any)["result"].(map[string]any)["answer"].(string)
	if err := json.Unmarshal([]byte(text), &review); err != nil || len(review.Covered) != 2 || len(review.Missing) != 0 {
		t.Fatalf("review: %s", text)
	}
}
