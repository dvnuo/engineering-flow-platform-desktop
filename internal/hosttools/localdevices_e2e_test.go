package hosttools_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/hosttools"
	"engineering-flow-platform-spark/internal/localdevices"
)

// localOnly are settings with the phones of this computer and no
// BrowserStack account, as the Portal writes them for Spark 0.36.0.
func localOnly() map[string]any {
	return map[string]any{"version": 1, "mobile-auto": map[string]any{
		"default_provider": "local",
		"local_devices":    map[string]any{"enabled": true, "ios": map[string]any{"team_id": "ABCDE12345"}},
	}}
}

// fakeAppium is the test binary standing in for the member's Appium.
func fakeAppium(t *testing.T) *localdevices.Appium {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOSTTOOLS_TEST_TOOL", "1") // Appium's environment is this process's
	a := &localdevices.Appium{LogDir: t.TempDir(), Find: func() (localdevices.Program, error) {
		return localdevices.Program{Path: self, Args: []string{"appium-fake"}}, nil
	}}
	t.Cleanup(a.Stop)
	return a
}

func readMobileConfig(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		MobileAuto map[string]any `json:"mobile-auto"`
	}
	if err := json.Unmarshal(data, &config); err != nil {
		t.Fatalf("%v:\n%s", err, data)
	}
	return config.MobileAuto
}

func TestLocalDevicesStartAppiumForACommandThatNeedsIt(t *testing.T) {
	d := newDesk(t)
	d.m.Appium = fakeAppium(t)
	d.portal.Reconfigure("browserstack", localOnly(), map[string]any{})
	d.signIn()
	row := d.switchOn("browserstack")
	if !row.LocalDevices {
		t.Fatalf("the row does not say local devices are on: %+v", row)
	}
	if !d.m.LocalDevicesOn() {
		t.Fatal("LocalDevicesOn is false")
	}
	if account, local := d.m.MobileSettings(); account || !local {
		t.Fatalf("MobileSettings = %v, %v", account, local)
	}

	launch, err := d.m.Lookup("mobile-auto")
	if err != nil {
		t.Fatal(err)
	}
	path := env(launch, "EFP_CONFIG")
	local, _ := readMobileConfig(t, path)["local_devices"].(map[string]any)
	if local["appium_url"] != d.m.Appium.URL() || local["enabled"] != true {
		t.Fatalf("local_devices = %v, want appium_url %s", local, d.m.Appium.URL())
	}
	if ios, _ := local["ios"].(map[string]any); ios["team_id"] != "ABCDE12345" {
		t.Fatalf("the Portal's iOS settings were lost: %v", local)
	}
	if launch.Prepare == nil {
		t.Fatal("no Prepare for a launch with local devices")
	}

	// A command that lists devices does not start Appium...
	if err := launch.Prepare(context.Background(), []string{"device", "list"}); err != nil {
		t.Fatal(err)
	}
	if st := d.m.Appium.Status(); st.State != "stopped" {
		t.Fatalf("Appium started for device list: %+v", st)
	}
	// ...one that may reach a phone does.
	if err := launch.Prepare(context.Background(), []string{"run", "start", "--device", "local:emulator-5554"}); err != nil {
		t.Fatal(err)
	}
	if st := d.m.Appium.Status(); st.State != "running" || st.Version != "3.1.0" {
		t.Fatalf("Appium after a run start: %+v", st)
	}

	// Through the runner, a command still runs when Appium cannot be started,
	// with a word on why.
	d.m.Appium.Stop()
	d.m.Appium.Find = func() (localdevices.Program, error) { return localdevices.Program{}, localdevices.ErrNoAppium }
	workspace := t.TempDir()
	runner := &hosttools.Runner{Agent: "demo", Folder: filepath.Join(workspace, ".spark"), Workspace: workspace,
		Poll: 20 * time.Millisecond, Lookup: d.m.Lookup, Log: d.m.Log}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { runner.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	time.Sleep(80 * time.Millisecond)
	answer, err := hosttools.Call(context.Background(), runner.Folder, []string{"mobile-auto", "run", "start"}, "/workspace", nil)
	if err != nil || answer.Exit != 0 || !strings.Contains(answer.Err, "could not start Appium") || !strings.Contains(answer.Err, "npm install -g appium") {
		t.Fatalf("%v, %+v", err, answer)
	}

	// Switching the connector off stops Appium.
	d.m.Appium.Find = fakeAppium(t).Find
	if _, err := d.m.Appium.Ensure(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := d.m.SetEnabled("browserstack", false); err != nil {
		t.Fatal(err)
	}
	if st := d.m.Appium.Status(); st.State != "stopped" {
		t.Fatalf("Appium after the switch went off: %+v", st)
	}
}

func TestBrowserStackAloneLeavesAppiumAlone(t *testing.T) {
	d := newDesk(t)
	d.m.Appium = fakeAppium(t)
	d.portal.Reconfigure("browserstack", map[string]any{"version": 1, "mobile-auto": map[string]any{
		"default_provider": "browserstack", "browserstack": map[string]any{"username": "demo", "access_key": "${EFPD_S1}"}}},
		map[string]any{"EFPD_S1": "made-up-browserstack-key"})
	d.signIn()
	row := d.switchOn("browserstack")
	if account, local := d.m.MobileSettings(); !account || local {
		t.Fatalf("MobileSettings = %v, %v", account, local)
	}
	if row.LocalDevices || d.m.LocalDevicesOn() {
		t.Fatalf("local devices are on without the setting: %+v", row)
	}
	launch, err := d.m.Lookup("mobile-auto")
	if err != nil {
		t.Fatal(err)
	}
	if launch.Prepare != nil {
		t.Fatal("Prepare is set without local devices")
	}
	if _, ok := readMobileConfig(t, env(launch, "EFP_CONFIG"))["local_devices"]; ok {
		t.Fatal("local_devices written without the setting")
	}
}

func TestStartBackgroundRunsInTheConnectorsHolder(t *testing.T) {
	d := newDesk(t)
	d.signIn()
	d.switchOn("browserstack")
	var stdin interface{ Close() error }
	b, err := d.m.StartBackground("mobile-auto", []string{"stdin"}, t.TempDir(), []string{"EXTRA=1"}, func(cmd *exec.Cmd) error {
		w, err := cmd.StdinPipe()
		stdin = w
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = stdin.Close() // the tool reads its input to the end and ends
	select {
	case <-b.Done():
	case <-time.After(10 * time.Second):
		b.Stop()
		t.Fatal("the tool did not end when its input did")
	}
	if err := b.Err(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(b.Cmd.Env, "\n"), "EXTRA=1") {
		t.Fatal("the extra variable was not passed")
	}

	b, err = d.m.StartBackground("mobile-auto", []string{"sleep"}, t.TempDir(), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	b.Stop()
	select {
	case <-b.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("Stop did not end the tool")
	}

	if err := d.m.SetEnabled("browserstack", false); err != nil {
		t.Fatal(err)
	}
	if _, err := d.m.StartBackground("mobile-auto", nil, t.TempDir(), nil, nil); err == nil {
		t.Fatal("a tool of a connector that is off was started")
	}
}
