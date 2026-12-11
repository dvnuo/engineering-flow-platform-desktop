package desktop

// Diagnostics (diagnostics.go): a failed card Test's log, read by its id for
// Copy details, and the zip of Export diagnostics.

import (
	"archive/zip"
	"context"
	"encoding/base64"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/demo/mocktool"
	"engineering-flow-platform-spark/internal/hosttools"
	"engineering-flow-platform-spark/internal/schedule"
)

func TestAFailedCardTestGivesALogThatOnlyItsIdReads(t *testing.T) {
	a, _ := demoApp(t)
	switchedOn(t, a, "aws")
	t.Setenv(mocktool.AWSPasswordEnv, "rejected")
	got, err := a.TestConnectorCard("aws", "dev")
	if err != nil || got.OK || got.Message != "Error: Invalid username or password" || got.LogID == "" {
		t.Fatalf("the test: %+v %v", got, err)
	}
	text, err := a.RunLog(got.LogID)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Connector:   aws (AWS)\n", "Assistant:   spark:test\n", "Args:        \"login\" \"--account=dev\" \"--json\"\n",
		`"code": "auth_failed"`, "AWS_AUTH_LOG_DIR",
		// What the stand-in aws-auth wrote in its own log folder, which the envelope cuts short.
		"\n--- aws-auth's own log: ", "aws-auth login --account=dev --json\n", "[demo] Step 12 of the directory's answer",
		"adfs_assume.errors.SignInRejected: the directory said: Invalid username or password\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the log lacks %q:\n%s", want, text)
		}
	}
	authLogs, _ := os.ReadDir(filepath.Join(a.demoDir(), "tools", "state", "aws-auth-logs"))
	if len(authLogs) != 1 {
		t.Errorf("aws-auth's own log folder holds %d files", len(authLogs))
	}

	// Only a file of logs/runs is read, by its name alone.
	logs := filepath.Join(a.demoDir(), "logs")
	data, err := os.ReadFile(filepath.Join(logs, "runs", got.LogID))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(logs, got.LogID), data, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		"", "..", "../tools.log", `..\tools.log`, "../" + got.LogID, `..\` + got.LogID, "runs/" + got.LogID,
		filepath.Join(logs, "runs", got.LogID), filepath.Join(logs, got.LogID), filepath.Join(logs, "tools.log"),
		"tools.log", "../../tools/profile.bin", "20261210T000000.000Z-aws-auth-000000.log",
	} {
		if text, err := a.RunLog(bad); err == nil {
			t.Errorf("%q was read: %d bytes", bad, len(text))
		}
	}

	// A test that went well has no log.
	t.Setenv(mocktool.AWSPasswordEnv, "")
	if got, err := a.TestConnectorCard("aws", "dev"); err != nil || !got.OK || got.LogID != "" {
		t.Fatalf("the test once the directory takes the password: %+v %v", got, err)
	}
}

func TestTheDiagnosticsZipHoldsTheLogsAndNoCredential(t *testing.T) {
	a, project := demoApp(t)
	token := "to" + "ken-" + "Zp9+Lq2=Xw7-" + strings.Repeat("k4", 6)
	// The token is the Jira card's credential on the Portal, so the profile
	// Spark keeps holds it.
	if _, err := a.SaveConnector("jira", map[string]any{"rows": map[string]any{"jira": []any{
		map[string]any{"key": map[string]any{"name": "main", "url": "https://jira.demo.example"},
			"values": map[string]any{"enabled": true, "name": "main", "url": "https://jira.demo.example", "username": "demo@demo.example", "token": token}},
	}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.RefreshTools(); err != nil {
		t.Fatal(err)
	}
	switchedOn(t, a, "jira")

	// A run that failed with the token among its arguments: tools.log keeps
	// those as they were, and the tool says them back.
	m := a.toolbox()
	folder := t.TempDir()
	ran, err := m.RunConnector(context.Background(), hosttools.ConnectorRun{App: "zip-test", Connector: "jira",
		Args: []string{"--instance=" + token, "--json", "auth", "test"}, Dir: folder, Allowed: []string{folder}})
	if err != nil || !strings.Contains(ran.Out, "No jira instance is named "+token) {
		t.Fatalf("the run: %+v %v", ran, err)
	}

	// What the zip never holds, each with the token in it: the profile as
	// JSON, the browser's profile, a conversation, a file of the project folder,
	// and files beside the logs that are not Spark's logs.
	logs := filepath.Join(m.DataDir, "logs")
	plant := map[string]string{
		filepath.Join(m.DataDir, "tools", "profile.json"):            `{"secrets":{"EFPD_S1":"` + token + `"}}`,
		filepath.Join(a.main.Dir(), "browser", "Default", "Cookies"): token,
		filepath.Join(m.DataDir, "conversations", "chat.json"):       `{"text":"` + token + `"}`,
		filepath.Join(project, "notes.md"):                           token,
		filepath.Join(logs, "notes.txt"):                             token,
		filepath.Join(logs, "old", "tools.log"):                      token,
		filepath.Join(logs, "runs", "notes.txt"):                     token,
		// Spark's own logs, which it does hold.
		filepath.Join(logs, "tools.log.1"): "{\"tool\":\"jira\",\"exit\":0}\n",
		filepath.Join(logs, "appium.log"):  "[Appium] Welcome to Appium\n",
	}
	for path, text := range plant {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	saved := t.TempDir()
	before := saveWhere
	t.Cleanup(func() { saveWhere = before })
	saveWhere = func(_ context.Context, name string) (string, error) { return filepath.Join(saved, name), nil }
	to, err := a.ExportDiagnostics()
	want := filepath.Join(saved, "Spark-diagnostics-"+time.Now().In(schedule.Zone).Format("2006-01-02")+".zip")
	if err != nil || to != want {
		t.Fatalf("saved to %q (%v), want %q", to, err, want)
	}
	z, err := zip.OpenReader(to)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	entries := map[string]string{}
	var names []string
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(r)
		r.Close()
		entries[f.Name] = string(data)
		if strings.HasPrefix(f.Name, "logs/runs/") {
			names = append(names, "logs/runs/*")
		} else {
			names = append(names, f.Name)
		}
	}
	sort.Strings(names)
	if got := strings.Join(names, " "); got != "logs/appium.log logs/runs/* logs/tools.log logs/tools.log.1 summary.txt" {
		t.Fatalf("the zip holds %s", got)
	}
	for name, text := range entries {
		for what, form := range map[string]string{
			"plain": token, "query": url.QueryEscape(token), "path": url.PathEscape(token), "base64": base64.StdEncoding.EncodeToString([]byte(token)),
		} {
			if strings.Contains(text, form) {
				t.Errorf("%s holds the token, %s", name, what)
			}
		}
	}
	if text := entries["logs/tools.log"]; !strings.Contains(text, `"tool":"jira","args":["--instance=••••••"`) {
		t.Errorf("tools.log:\n%s", text)
	}
	summary := entries["summary.txt"]
	for _, want := range []string{
		"Spark:       " + Version + "\n", "Mode:        demo", "EFP Portal:  127.0.0.1:", "Signed in:   yes\n",
		"  jira (Jira): on, ready\n", "  nexus (Nexus): off, not_set_up\n", "  confluence (Confluence): off, off\n", "Tools:       ", "jira ",
	} {
		if !strings.Contains(summary, want) {
			t.Errorf("summary.txt lacks %q:\n%s", want, summary)
		}
	}
	if strings.Contains(summary, "http://") || strings.Contains(summary, "Demo Member") {
		t.Errorf("summary.txt says more than it should:\n%s", summary)
	}
}
