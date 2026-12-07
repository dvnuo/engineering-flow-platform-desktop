package hosttools_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/demo/fakeportal"
	"engineering-flow-platform-spark/internal/hosttools"
)

func TestMobileAutoGetsItsSettingsButNoSecretInItsEnvironment(t *testing.T) {
	// The member's own variables: none may reach a tool that types the
	// environment into a device.
	t.Setenv("BROWSERSTACK_ACCESS_KEY", "members-own-key")
	t.Setenv("BROWSERSTACK_USERNAME", "members-own-user")
	t.Setenv("SOME_TOKEN", "members-own-token")
	t.Setenv("MOBILE_AUTO_STATE_DIR", filepath.Join(t.TempDir(), "members-own"))
	t.Setenv("BROWSERSTACK_LOCAL_BINARY", filepath.Join(t.TempDir(), "BrowserStackLocal"))
	d := newDesk(t)
	d.signIn()
	row := d.switchOn("browserstack")
	if len(row.Tools) != 1 || row.Tools[0].Command != "mobile-auto" || !strings.Contains(commands(d.m), "mobile-auto") {
		t.Fatalf("%+v; commands %q", row, commands(d.m))
	}

	launch, err := d.m.Lookup("mobile-auto")
	if err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(d.data, "tools", "state", "browserstack")
	path := env(launch, "EFP_CONFIG")
	if path != filepath.Join(state, "mobile-auto.yaml") || env(launch, "MOBILE_AUTO_STATE_DIR") != filepath.Join(state, "mobile-auto") {
		t.Fatalf("EFP_CONFIG %q, MOBILE_AUTO_STATE_DIR %q", path, env(launch, "MOBILE_AUTO_STATE_DIR"))
	}
	for _, pair := range launch.Env {
		name, value, _ := strings.Cut(pair, "=")
		if strings.HasPrefix(name, "EFPD_") || name == "BROWSERSTACK_ACCESS_KEY" || name == "BROWSERSTACK_USERNAME" || name == "SOME_TOKEN" ||
			strings.Contains(value, "made-up-browserstack-key") || strings.Contains(value, "members-own") {
			t.Errorf("mobile-auto is handed %s", pair)
		}
	}
	if env(launch, "PATH") == "" || env(launch, "BROWSERSTACK_LOCAL_BINARY") == "" {
		t.Errorf("PATH %q, BROWSERSTACK_LOCAL_BINARY %q", env(launch, "PATH"), env(launch, "BROWSERSTACK_LOCAL_BINARY"))
	}
	var config struct {
		MobileAuto struct {
			BrowserStack map[string]string `json:"browserstack"`
		} `json:"mobile-auto"`
	}
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &config) != nil {
		t.Fatalf("%v:\n%s", err, data)
	}
	if bs := config.MobileAuto.BrowserStack; bs["access_key"] != "made-up-browserstack-key" || bs["username"] != "demo" {
		t.Fatalf("the configuration:\n%s", data)
	}
	if info, err := os.Stat(path); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
		t.Fatalf("%v, %v", info.Mode(), err)
	}
	// The connector's own file keeps the reference.
	if own, _ := os.ReadFile(filepath.Join(d.data, "tools", "config", "browserstack.yaml")); strings.Contains(string(own), "made-up-browserstack-key") {
		t.Fatalf("the connector's file holds the key:\n%s", own)
	}

	// Through the runner: its artifacts go to the project.
	workspace := t.TempDir()
	runner := &hosttools.Runner{Agent: "demo", Folder: filepath.Join(workspace, ".spark"), Workspace: workspace,
		Poll: 20 * time.Millisecond, Lookup: d.m.Lookup, Log: d.m.Log}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { runner.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	time.Sleep(80 * time.Millisecond)
	answer, err := hosttools.Call(context.Background(), runner.Folder, []string{"mobile-auto", "mobile-env"}, "/workspace", nil)
	if err != nil || answer.Exit != 0 {
		t.Fatalf("%v, %+v", err, answer)
	}
	if want := "MOBILE_AUTO_ARTIFACTS_DIR=" + filepath.Join(workspace, ".spark", "mobile-auto", "artifacts"); !strings.Contains(answer.Out, want) {
		t.Fatalf("want %s in:\n%s", want, answer.Out)
	}
	for _, args := range [][]string{
		{"mobile-auto", "auth", "login", "--username", "x"},
		{"mobile-auto", "doctor", "--config", "/workspace/mine.yaml"},
		{"mobile-auto", "type", "--run-id", "run-1", "--ref", "obs-1:e1", "--text-env", "PATH"},
		{"mobile-auto", "run", "start", "--file", "/home/sandbox/app.apk"},
		{"mobile-auto", "screenshot", "--run-id", "run-1", "--out", "/workspace/../now.png"},
	} {
		answer, _ := hosttools.Call(context.Background(), runner.Folder, args, "/workspace", nil)
		if answer.Exit != hosttools.ExitRefused || !strings.Contains(answer.Err, "mobile-auto") {
			t.Errorf("%s: %+v", strings.Join(args, " "), answer)
		}
	}

	// What mobile-auto leaves running outlives its command...
	answer, err = hosttools.Call(context.Background(), runner.Folder, []string{"mobile-auto", "spawn"}, "/workspace", nil)
	if err != nil || answer.Exit != 0 {
		t.Fatalf("%v, %+v", err, answer)
	}
	var helper int
	for _, line := range strings.Split(answer.Out, "\n") {
		if value, ok := strings.CutPrefix(strings.TrimSpace(line), "child="); ok {
			helper, _ = strconv.Atoi(value)
		}
	}
	if helper == 0 || !hosttools.Alive(helper) {
		t.Fatalf("the helper %d is not running after the command:\n%s", helper, answer.Out)
	}
	defer func() {
		if p, err := os.FindProcess(helper); err == nil {
			_ = p.Kill()
		}
	}()

	// ...until the settings it was made with change. The file with the key in
	// it goes with them too, and when the connector is switched off.
	d.portal.Reconfigure("browserstack", map[string]any{"version": 1, "mobile-auto": map[string]any{
		"browserstack": map[string]any{"username": "someone-else", "access_key": "${EFPD_S1}"}}}, map[string]any{"EFPD_S1": "another-key"})
	if err := d.m.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("the key outlived the settings it was made with (%v)", err)
	}
	time.Sleep(300 * time.Millisecond)
	if hosttools.Alive(helper) {
		t.Fatal("the helper outlived the settings it was made with")
	}
	if _, err := d.m.Lookup("mobile-auto"); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); !strings.Contains(string(data), "another-key") {
		t.Fatalf("the new configuration:\n%s", data)
	}
	if err := d.m.SetEnabled("browserstack", false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(state); !os.IsNotExist(err) {
		t.Fatalf("the state outlived the switch (%v)", err)
	}
}

// TestARealMobileAuto runs the real mobile-auto, not a stand-in, the way the
// app runs it, and has it say what it read. It reaches no device and no
// BrowserStack. It needs a build of it and is skipped otherwise:
//
//	EFPD_E2E_MOBILE_AUTO   the program (go build ./cmd/mobile-auto in the tools repository)
func TestARealMobileAuto(t *testing.T) {
	path := os.Getenv("EFPD_E2E_MOBILE_AUTO")
	if path == "" {
		t.Skip("no mobile-auto to run (EFPD_E2E_MOBILE_AUTO)")
	}
	program, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	d := newDesk(t)
	d.portal.SetFile(fakeportal.File{Name: "mobile-auto", About: "BrowserStack", Config: true, Data: program})
	d.m.Stand = "" // the real program, not the test's stand-in
	d.signIn()
	d.switchOn("browserstack")

	workspace := t.TempDir()
	runner := &hosttools.Runner{Agent: "demo", Folder: filepath.Join(workspace, ".spark"), Workspace: workspace,
		Poll: 20 * time.Millisecond, Lookup: d.m.Lookup, Log: d.m.Log}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { runner.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	time.Sleep(80 * time.Millisecond)

	answer, err := hosttools.Call(context.Background(), runner.Folder, []string{"mobile-auto", "doctor", "--json"}, "/workspace", nil)
	if err != nil || answer.Exit != 0 {
		t.Fatalf("%v, %+v", err, answer)
	}
	if strings.Contains(answer.Out+answer.Err, "made-up-browserstack-key") {
		t.Fatalf("mobile-auto printed the key: %+v", answer)
	}
	var doctor struct {
		Data struct {
			ConfigPath   string `json:"config_path"`
			StateDir     string `json:"state_dir"`
			ArtifactsDir string `json:"artifacts_dir"`
			Writable     bool   `json:"artifacts_dir_writable"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(answer.Out), &doctor); err != nil {
		t.Fatalf("%v:\n%s", err, answer.Out)
	}
	state := filepath.Join(d.data, "tools", "state", "browserstack")
	got := doctor.Data
	if got.ConfigPath != filepath.Join(state, "mobile-auto.yaml") || got.StateDir != filepath.Join(state, "mobile-auto") ||
		got.ArtifactsDir != filepath.Join(workspace, ".spark", "mobile-auto", "artifacts") || !got.Writable {
		t.Fatalf("%+v", got)
	}
	// What is not run stays refused with the real program too.
	answer, _ = hosttools.Call(context.Background(), runner.Folder, []string{"mobile-auto", "auth", "login", "--username", "x"}, "/workspace", nil)
	if answer.Exit != hosttools.ExitRefused {
		t.Fatalf("auth login: %+v", answer)
	}
}
