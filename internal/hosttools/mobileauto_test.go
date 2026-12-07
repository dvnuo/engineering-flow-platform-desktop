package hosttools

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestMobileAutoCommandsThatAreNotRun(t *testing.T) {
	for _, args := range [][]string{
		{"doctor", "--config", "members-own.yaml"},
		{"--config=members-own.yaml", "device", "list"},
		{"type", "--run-id", "run-1", "--ref", "obs-1:e2", "--text-env", "APP_PASSWORD"},
		{"type", "--run-id", "run-1", "--ref", "obs-1:e2", "--text-env=HTTPS_PROXY"},
		{"auth", "login", "--username", "someone", "--access-key", "x"},
		{"auth", "logout", "--yes"},
		{"--format", "json", "auth", "login"},
		{"AUTH", "LOGOUT"},
		{"auth", "--format", "json", "logout"},
		{"_keepalive", "--run-id", "run-1", "--deadline", "2026-12-07T10:00:00Z"},
	} {
		if why := refusedCommand("mobile-auto", args); why == "" {
			t.Errorf("mobile-auto %s is run", strings.Join(args, " "))
		}
	}
	for _, args := range [][]string{
		nil,
		{"commands", "--json"},
		{"auth", "status", "--json"},
		{"doctor", "--json"},
		{"run", "start", "--file", "app.apk", "--platform", "android", "--network", "public", "--json"},
		{"type", "--run-id", "run-1", "--ref", "obs-1:e2", "--text", "auth login", "--json"},
		{"type", "--run-id=run-1", "--ref=obs-1:e2", "--text=--config"},
		{"locate", "--run-id", "run-1", "--name", "_keepalive", "--role", "button"},
		{"type", "--run-id", "run-1", "--ref", "obs-1:e2", "--text-stdin"},
	} {
		if why := refusedCommand("mobile-auto", args); why != "" {
			t.Errorf("mobile-auto %s is refused: %s", strings.Join(args, " "), why)
		}
	}
}

func TestMobileAutoStaysInTheProjectFolder(t *testing.T) {
	workspace := t.TempDir()
	dir := filepath.Join(workspace, "sub")
	outside := filepath.Join(t.TempDir(), "app.apk")
	for _, args := range [][]string{
		{"run", "start", "--file", outside, "--platform", "android"},
		{"app", "upload", "--file=" + outside},
		{"screenshot", "--run-id", "run-1", "--out", filepath.Join(filepath.Dir(workspace), "Startup", "x.png")},
		{"test", "run", "--dir", "../../suites"},
		{"test", "export", "--plan", outside, "--scripts", "scripts"},
		{"plan", "status", "--plan", "plan.yaml", "--replays", outside},
		{"workflow", "run", outside},
		{"artifact", "collect", "--run-id", "run-1", "--out", "../../evidence"},
		{"locate", "--run-id", "run-1", "--source", outside},
		// An option of a later mobile-auto that this list does not know is a path.
		{"run", "start", "--some-new-file", outside},
	} {
		if got := mobileAutoOutside(args, dir, workspace); got == "" {
			t.Errorf("mobile-auto %s stays inside", strings.Join(args, " "))
		}
	}
	for _, args := range [][]string{
		{"run", "start", "--file", "../builds/app.apk", "--platform", "android", "--network", "public", "--device", "Google Pixel 9", "--os-version", "15.0", "--json"},
		{"type", "--run-id", "run-1", "--ref", "obs-1:e2", "--text", "/etc/passwd is not typed from a file"},
		{"tap", "--run-id", "run-1", "--appium-using", "xpath", "--appium-value", "//android.widget.Button[@text='OK']", "--wait-timeout", "10s"},
		{"locate", "--run-id", "run-1", "--name", "../../Sign in", "--nearby-text", `C:\Users`, "--within-text", "/"},
		{"session", "import", "--from-url", "https://app-automate.browserstack.com/dashboard/v2/builds/x/sessions/y"},
		{"workflow", "run", "flows/login.yaml", "--var", "user=/home/demo", "--evidence-dir", "evidence"},
		{"screenshot", "--run-id", "run-1", "--out", filepath.Join(workspace, "shots", "now.png"), "--label", "/after sign-in"},
		{"run", "start", "--app", "bs://abc123", "--custom-id", "../x"},
	} {
		if got := mobileAutoOutside(args, dir, workspace); got != "" {
			t.Errorf("mobile-auto %s is refused for %q", strings.Join(args, " "), got)
		}
	}

	// A link the sandbox made in the project folder counts as outside.
	away := t.TempDir()
	link(t, away, filepath.Join(workspace, "away"))
	if got := mobileAutoOutside([]string{"screenshot", "--run-id", "r", "--out", "../away/x.png"}, dir, workspace); got == "" {
		t.Error("a screenshot through a link stays inside")
	}
}

func TestMobileAutoKeepsItsArtifactsInTheProject(t *testing.T) {
	workspace := t.TempDir()
	r := &Runner{Folder: filepath.Join(workspace, ".spark"), Workspace: workspace}
	got, err := r.mobileAutoArtifactsEnv()
	if want := "MOBILE_AUTO_ARTIFACTS_DIR=" + filepath.Join(workspace, ".spark", "mobile-auto", "artifacts"); err != nil || got != want {
		t.Fatalf("%q, %v; want %q", got, err, want)
	}
	// The sandbox can put a link where the artifacts go.
	if err := os.MkdirAll(r.Folder, 0o755); err != nil {
		t.Fatal(err)
	}
	link(t, t.TempDir(), filepath.Join(r.Folder, "mobile-auto"))
	if got, err := r.mobileAutoArtifactsEnv(); err == nil {
		t.Fatalf("artifacts through a link: %q", got)
	}
}

func TestMobileAutoIsToldWhereItsFilesAre(t *testing.T) {
	note := instructions([]Command{{Name: "jira", About: "Jira"}, {Name: "mobile-auto", About: "BrowserStack"}})
	if !strings.Contains(note, "/workspace/.spark/mobile-auto/artifacts") || !strings.Contains(note, "mobile-auto screenshot") {
		t.Fatalf("TOOLS.md:\n%s", note)
	}
	if note := instructions([]Command{{Name: "jira", About: "Jira"}}); strings.Contains(note, "mobile-auto") {
		t.Fatalf("TOOLS.md without mobile-auto:\n%s", note)
	}
}

func TestMobileAutoCredentialsAreFilledIn(t *testing.T) {
	config := map[string]any{"mobile-auto": map[string]any{
		"browserstack": map[string]any{"username": "demo", "access_key": "${EFPD_S1}"},
		"test":         []any{"${EFPD_S2}", "${EFPD_S9}", "text ${EFPD_S1}"},
	}}
	got := withSecrets(config, map[string]string{"EFPD_S1": "key", "EFPD_S2": "two"}).(map[string]any)["mobile-auto"].(map[string]any)
	if got["browserstack"].(map[string]any)["access_key"] != "key" {
		t.Errorf("access_key = %v", got["browserstack"])
	}
	if list := got["test"].([]any); list[0] != "two" || list[1] != "${EFPD_S9}" || list[2] != "text ${EFPD_S1}" {
		t.Errorf("list = %v", list)
	}
}

// TestHelpersOfAToolThatLeavesThemRunningOutliveIt: on Windows a tool's job
// ends what the tool started once the tool has ended, but not mobile-auto's
// helpers. Elsewhere what a tool started outlives it either way.
func TestHelpersOfAToolThatLeavesThemRunningOutliveIt(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, leave := range []bool{false, true} {
		cmd := exec.Command(self, "spawn")
		cmd.Env = append(os.Environ(), helperEnv+"=1")
		var out bytes.Buffer
		cmd.Stdout = &out
		proc, err := start(cmd, leave)
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Wait(); err != nil {
			t.Fatal(err)
		}
		proc.release()
		pid, _ := strconv.Atoi(lines(out.String())["child"])
		if pid == 0 {
			t.Fatalf("no child: %q", out.String())
		}
		time.Sleep(300 * time.Millisecond)
		got := alive(pid)
		if p, err := os.FindProcess(pid); err == nil {
			_ = p.Kill()
		}
		if want := leave || runtime.GOOS != "windows"; got != want {
			t.Errorf("leaveChildren %v: the helper is alive %v, want %v", leave, got, want)
		}
	}
}
