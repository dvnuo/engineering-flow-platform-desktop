package desktop

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/hosttools"
	"engineering-flow-platform-spark/internal/mobilehost"
)

func TestMobileRel(t *testing.T) {
	for _, ok := range []string{
		"mobile/recordings/login.wdlog.json", "/workspace/mobile/scripts/android/login.yaml",
		"mobile/replays/replay-1/screens/login.png",
	} {
		if _, err := mobileRel(ok); err != nil {
			t.Errorf("%s refused: %v", ok, err)
		}
	}
	for _, bad := range []string{
		"mobile/login.json", "mobile/other/x.json", "notes/x.json", "mobile/recordings/../../x",
		"mobile/recordings/.hidden", "mobile/recordings/a b.json", "/workspace/../mobile/recordings/x.json",
		"mobile/replays/a/b/c/d/e/f.png",
	} {
		if _, err := mobileRel(bad); err == nil {
			t.Errorf("%s taken", bad)
		}
	}
}

func TestMobileFilesGoIntoTheProject(t *testing.T) {
	a, project := attachApp(t)
	path, err := a.MobileWrite("demo", "mobile/recordings/login.wdlog.json", `{"format":"efp-webdriver-log/v1"}`, "text")
	if err != nil || path != "/workspace/mobile/recordings/login.wdlog.json" {
		t.Fatalf("MobileWrite = %q, %v", path, err)
	}
	if text, err := a.MobileRead("demo", path); err != nil || !strings.Contains(text, "efp-webdriver-log") {
		t.Fatalf("MobileRead = %q, %v", text, err)
	}
	if _, err := a.MobileWrite("demo", "mobile/scripts/android/login.yaml", "name: login\n", "text"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.MobileWrite("demo", "mobile/scripts/android/login.report.json", `{"grade":"B"}`, "text"); err != nil {
		t.Fatal(err)
	}
	png := base64.StdEncoding.EncodeToString([]byte("\x89PNG made up"))
	if _, err := a.MobileWrite("demo", "mobile/replays/replay-1/screens/login.png", png, "base64"); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(project, "mobile", "replays", "replay-1", "screens", "login.png")); string(data) != "\x89PNG made up" {
		t.Fatalf("the picture: %q", data)
	}
	if _, err := a.MobileWrite("demo", "mobile/replays/replay-1/report.json", `{"status":"failed","segments":[{"name":"login"}]}`, "text"); err != nil {
		t.Fatal(err)
	}
	items, err := a.MobileLibrary("demo")
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]MobileItem{}
	for _, it := range items {
		kinds[it.Kind] = it
	}
	if r := kinds["recording"]; r.Name != "login" || r.Path != "/workspace/mobile/recordings/login.wdlog.json" {
		t.Fatalf("recording: %+v", r)
	}
	if s := kinds["script"]; s.Name != "login" || s.Platform != "android" || s.Grade != "B" {
		t.Fatalf("script: %+v", s)
	}
	if r := kinds["replay"]; r.Status != "failed" || r.Name != "login" || r.Path != "/workspace/mobile/replays/replay-1/report.json" {
		t.Fatalf("replay: %+v", r)
	}
	if _, err := a.MobileWrite("demo", "notes/x.txt", "x", "text"); err == nil {
		t.Fatal("a file outside mobile/ was written")
	}
	if _, err := a.MobileRead("demo", "/workspace/../etc/passwd"); err == nil {
		t.Fatal("a file outside mobile/ was read")
	}
}

func TestMobileBuildsComeFromTheProjectOrTheMember(t *testing.T) {
	a, project := attachApp(t)
	writeFiles(t, project, map[string]string{"builds/app.apk": "apk"})
	if full, err := a.mobileBuild("demo", "/workspace/builds/app.apk"); err != nil || full != filepath.Join(project, "builds", "app.apk") {
		t.Fatalf("a build in the project: %q, %v", full, err)
	}
	outside := filepath.Join(t.TempDir(), "other.apk")
	if _, err := a.mobileBuild("demo", outside); err == nil {
		t.Fatal("a build the member did not pick was taken")
	}
	h := a.mobile()
	h.mu.Lock()
	h.picked[outside] = true
	h.mu.Unlock()
	if full, err := a.mobileBuild("demo", outside); err != nil || full != outside {
		t.Fatalf("a picked build: %q, %v", full, err)
	}
	answer, err := a.MobileRun("demo", "apps.upload", map[string]any{"path": filepath.Join(t.TempDir(), "x.apk")}, 0)
	if err != nil || answer.OK || answer.Error == nil || answer.Error.Code != "not_allowed" {
		t.Fatalf("an upload from elsewhere: %+v, %v", answer, err)
	}
	answer, _ = a.MobileRun("demo", "session.start", map[string]any{"provider": "local", "app": "C:\\Windows\\x.apk"}, 0)
	if answer.Error == nil || answer.Error.Code != "not_allowed" {
		t.Fatalf("a local session with a build from elsewhere: %+v", answer)
	}
	answer, _ = a.MobileRun("demo", "shell.run", nil, 0)
	if answer.Error == nil || answer.Error.Code != "not_allowed" {
		t.Fatalf("a command the tab does not run: %+v", answer)
	}
}

// data reads an answer's data.
func data(t *testing.T, answer mobilehost.Answer, err error) map[string]any {
	t.Helper()
	if err != nil || !answer.OK {
		t.Fatalf("%+v, %v (%+v)", answer, err, answer.Error)
	}
	var out map[string]any
	if err := json.Unmarshal(answer.Data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestTheMobileTabInTheDemo drives the tab's calls against the demo's
// stand-ins: the recording core and Appium.
func TestTheMobileTabInTheDemo(t *testing.T) {
	a, project := demoApp(t)
	if _, err := a.SetToolConnector("browserstack", true); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(30 * time.Second)
	for st := a.MobileStatus(); st.Connector != hosttools.ConnReady; st = a.MobileStatus() {
		if time.Now().After(deadline) {
			t.Fatalf("the connector is %+v", st)
		}
		time.Sleep(20 * time.Millisecond)
	}
	run := func(command string, params map[string]any) map[string]any {
		t.Helper()
		answer, err := a.MobileRun("demo", command, params, 0)
		return data(t, answer, err)
	}
	st := a.MobileStatus()
	if !st.Account || !st.LocalDevices || st.Inspector != mobilehost.HasInspector() {
		t.Fatalf("status: %+v", st)
	}

	devices := run("devices.list", map[string]any{"platform": "android", "provider": "local"})
	if list, _ := devices["devices"].([]any); len(list) != 1 || !strings.Contains(string(mustJSON(list[0])), "local:emulator-5554") {
		t.Fatalf("devices: %v", devices)
	}
	if a.toolbox().Appium.Status().State != "stopped" {
		t.Fatal("Appium started for a device list")
	}

	rec := run("session.start", map[string]any{"provider": "local", "device": "local:emulator-5554", "platform": "android", "app_id": "com.demo", "segment": "login"})
	if a.toolbox().Appium.Status().State != "running" {
		t.Fatalf("Appium is %+v after a local start", a.toolbox().Appium.Status())
	}
	id, _ := rec["id"].(string)
	for status := ""; status != "active"; {
		if time.Now().After(deadline.Add(30 * time.Second)) {
			t.Fatal("the device did not start")
		}
		time.Sleep(200 * time.Millisecond)
		s := run("session.status", map[string]any{"id": id})
		status, _ = s["status"].(string)
	}
	if url := a.MobileInspector(id, "demo-session-"+id); mobilehost.HasInspector() != (url != "") {
		t.Fatalf("Inspector %q with the build %v", url, mobilehost.HasInspector())
	}
	answer, err := a.MobileRun("demo", "segment.done", map[string]any{"id": id, "segment": "login", "next_segment": "next"}, 0)
	if err != nil || answer.OK || answer.Error.Code != "nothing_recorded" {
		t.Fatalf("segment.done with nothing done: %+v, %v", answer, err)
	}
	compiled := run("script.compile", map[string]any{"log": map[string]any{}, "file": "login.wdlog.json", "platform": "android"})
	if compiled["name"] != "login" || !strings.Contains(compiled["script"].(string), "steps:") {
		t.Fatalf("compiled: %v", compiled)
	}
	run("recording.replay", map[string]any{"id": id, "name": "login", "log": map[string]any{}})
	var result map[string]any
	for result == nil {
		time.Sleep(300 * time.Millisecond)
		s := run("replay.status", map[string]any{"id": id})
		result, _ = s["result"].(map[string]any)
	}
	files, _ := result["files"].(map[string]any)
	for rel, value := range files {
		if _, err := a.MobileWrite("demo", "mobile/replays/r1/"+rel, value.(string), "base64"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(project, "mobile", "replays", "r1", "screens", "login.png")); err != nil {
		t.Fatal(err)
	}
	run("session.finish", map[string]any{"id": id})

	// Leaving the mode ends the core and Appium.
	appium := a.toolbox().Appium
	a.resetTools()
	if appium.Status().State != "stopped" {
		t.Fatalf("Appium after the mode ended: %+v", appium.Status())
	}
}

func mustJSON(v any) []byte {
	out, _ := json.Marshal(v)
	return out
}
