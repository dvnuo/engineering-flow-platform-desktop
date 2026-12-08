package apps

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/devices"
	"engineering-flow-platform-spark/internal/hosttools"
)

type fakeAsker struct {
	mu   sync.Mutex
	asks []hosttools.ImageQuestion
}

func (f *fakeAsker) AskImage(_ context.Context, q hosttools.ImageQuestion) (hosttools.ImageAnswer, error) {
	f.mu.Lock()
	f.asks = append(f.asks, q)
	f.mu.Unlock()
	return hosttools.ImageAnswer{Answer: `{"covered":["the home page"],"missing":[]}`, Model: "vision-1"}, nil
}

func phoneWorld(t *testing.T) (*world, *devices.Demo, *fakeAsker) {
	t.Helper()
	w := newWorld(t)
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	phone := &devices.Demo{Now: func() time.Time { return now }}
	asker := &fakeAsker{}
	w.d.Devices, w.d.Model = phone, asker
	return w, phone, asker
}

func names(files any) []string {
	var out []string
	list, _ := files.([]any)
	for _, f := range list {
		m, _ := f.(map[string]any)
		out = append(out, m["name"].(string))
	}
	return out
}

func TestAnAppReachesPhonesOnlyWhenAllowed(t *testing.T) {
	w, _, _ := phoneWorld(t)
	none := w.open(t, PermissionFiles)
	for _, method := range []string{"spark.device.phones", "spark.device.media", "spark.device.pull", "spark.device.remove", "spark.device.screenshot"} {
		if _, e := call(t, w, none, method, map[string]any{"serial": "demo-phone"}); e == nil || e.Code != CodeNotAllowed {
			t.Fatalf("%s without the device permission: %v", method, e)
		}
	}
	if _, e := call(t, w, none, "spark.model.ask", map[string]any{"prompt": "x", "image": map[string]any{"folder": "app", "path": "a.png"}}); e == nil || e.Code != CodeNotAllowed {
		t.Fatalf("a question without the model permission: %v", e)
	}
}

func TestPullingAPhonesScreenshotsIntoAFolder(t *testing.T) {
	w, phone, _ := phoneWorld(t)
	sess := w.open(t, PermissionFiles, PermissionDevice)
	got, e := call(t, w, sess, "spark.device.phones", nil)
	if e != nil || len(got["phones"].([]any)) != 3 {
		t.Fatalf("%v %v", got, e)
	}
	// Each phone says its kind and what it can do.
	for i, want := range []string{"android true true", "harmony true true", "ios false false"} {
		p := got["phones"].([]any)[i].(map[string]any)
		if have := fmt.Sprint(p["platform"], " ", p["canScreenshot"], " ", p["canRemove"]); have != want {
			t.Errorf("phone %d: %s, want %s", i, have, want)
		}
	}
	got, e = call(t, w, sess, "spark.device.media", map[string]any{"serial": "demo-phone"})
	if e != nil {
		t.Fatal(e)
	}
	files := got["files"].([]any)
	var paths []string
	for _, f := range files {
		paths = append(paths, f.(map[string]any)["path"].(string))
	}

	// Into a folder the member gave the app, in a folder of its own there.
	w.dialog.folder = filepath.Join(w.home, "work", "evidence")
	_ = os.MkdirAll(w.dialog.folder, 0o700)
	picked, _ := call(t, w, sess, "spark.files.pickFolder", nil)
	folder := picked["folder"].(map[string]any)["id"].(string)
	got, e = call(t, w, sess, "spark.device.pull", map[string]any{"serial": "demo-phone", "paths": paths[:2], "folder": folder, "dir": "inbox"})
	if e != nil {
		t.Fatal(e)
	}
	pulled := names(got["files"])
	if len(pulled) != 2 || !strings.HasPrefix(pulled[0], "inbox/Screenshot_") {
		t.Fatalf("pulled %v", got)
	}
	first := filepath.Join(w.dialog.folder, filepath.FromSlash(pulled[0]))
	info, err := os.Stat(first)
	if err != nil {
		t.Fatal(err)
	}
	listedAt, _ := time.Parse(time.RFC3339, files[0].(map[string]any)["modified"].(string))
	if !info.ModTime().Equal(listedAt) {
		t.Fatalf("the copy's time %v, the phone's %v", info.ModTime(), listedAt)
	}
	leftovers, _ := filepath.Glob(filepath.Join(w.dialog.folder, "inbox", ".spark-*"))
	if len(leftovers) != 0 {
		t.Fatalf("left behind %v", leftovers)
	}

	// Again: what is there with the same size is skipped; another size gets a name of its own.
	_ = os.WriteFile(filepath.Join(w.dialog.folder, filepath.FromSlash(pulled[1])), []byte("other"), 0o644)
	got, _ = call(t, w, sess, "spark.device.pull", map[string]any{"serial": "demo-phone", "paths": paths[:2], "folder": folder, "dir": "inbox"})
	again := got["files"].([]any)
	if again[0].(map[string]any)["skipped"] != true || again[1].(map[string]any)["skipped"] != false ||
		!strings.HasSuffix(again[1].(map[string]any)["name"].(string), " (2).png") {
		t.Fatalf("pulled again %v", again)
	}

	// Only what the phone lists now, and only into the app's folders.
	if _, e := call(t, w, sess, "spark.device.pull", map[string]any{"serial": "demo-phone", "paths": []string{"/sdcard/DCIM/Camera/me.jpg"}, "folder": folder}); e == nil || e.Code != CodeNotFound {
		t.Fatalf("a file the phone does not list: %v", e)
	}
	if _, e := call(t, w, sess, "spark.device.pull", map[string]any{"serial": "demo-phone", "paths": paths[:1], "folder": folder, "dir": "../out"}); e == nil || e.Code != CodeBadParams {
		t.Fatalf("a folder outside: %v", e)
	}
	if _, e := call(t, w, sess, "spark.device.pull", map[string]any{"serial": "demo-phone", "paths": paths[:1], "folder": "nope"}); e == nil || e.Code != CodeNotFound {
		t.Fatalf("a folder never given: %v", e)
	}
	if _, e := call(t, w, sess, "spark.device.media", map[string]any{"serial": "other"}); e == nil || e.Code != CodeNotFound {
		t.Fatalf("a phone not plugged in: %v", e)
	}

	// Removing them from the phone.
	got, e = call(t, w, sess, "spark.device.remove", map[string]any{"serial": "demo-phone", "paths": paths[:2]})
	if e != nil || got["removed"] != float64(2) {
		t.Fatalf("%v %v", got, e)
	}
	left, _ := phone.Media(context.Background(), "demo-phone")
	if len(left) != len(paths)-2 {
		t.Fatalf("%d left on the phone", len(left))
	}
}

func TestAScreenshotOfThePhone(t *testing.T) {
	w, _, _ := phoneWorld(t)
	sess := w.open(t, PermissionDevice) // its own folder needs no files permission
	got, e := call(t, w, sess, "spark.device.screenshot", map[string]any{"serial": "demo-phone", "folder": "app", "path": "shots/now.png"})
	if e != nil || got["name"] != "shots/now.png" {
		t.Fatalf("%v %v", got, e)
	}
	got, _ = call(t, w, sess, "spark.device.screenshot", map[string]any{"serial": "demo-phone", "folder": "app", "path": "shots/now.png"})
	if got["name"] != "shots/now (2).png" {
		t.Fatalf("a second one: %v", got)
	}
	data, err := os.ReadFile(filepath.Join(w.d.Store.WorkDir("app-1"), "shots", "now.png"))
	if err != nil || !strings.HasPrefix(string(data), "\x89PNG") {
		t.Fatalf("%v", err)
	}
	if _, e := call(t, w, sess, "spark.device.screenshot", map[string]any{"serial": "demo-phone", "folder": "app", "path": "shots/now.txt"}); e == nil || e.Code != CodeBadParams {
		t.Fatalf("not a .png: %v", e)
	}
	// An iPhone takes one only by its buttons, and keeps its files.
	if _, e := call(t, w, sess, "spark.device.screenshot", map[string]any{"serial": "demo-iphone", "folder": "app", "path": "shots/i.png"}); e == nil || e.Code != CodeFailed {
		t.Fatalf("an iPhone's screenshot: %v", e)
	}
	media, _ := call(t, w, sess, "spark.device.media", map[string]any{"serial": "demo-iphone"})
	first := media["files"].([]any)[0].(map[string]any)["path"]
	if _, e := call(t, w, sess, "spark.device.remove", map[string]any{"serial": "demo-iphone", "paths": []any{first}}); e == nil || e.Code != CodeFailed {
		t.Fatalf("removed from an iPhone: %v", e)
	}
}

func TestAskingTheModelAboutAPicture(t *testing.T) {
	w, _, asker := phoneWorld(t)
	sess := w.open(t, PermissionModel)
	if _, e := call(t, w, sess, "spark.files.write", map[string]any{"folder": "app", "path": "review/case.jpg", "data": "/9j/", "as": "base64"}); e != nil {
		t.Fatal(e)
	}
	got, e := call(t, w, sess, "spark.model.ask", map[string]any{"prompt": "Does it cover the check points?", "image": map[string]any{"folder": "app", "path": "review/case.jpg"}})
	if e != nil || got["model"] != "vision-1" || !strings.Contains(got["answer"].(string), "covered") {
		t.Fatalf("%v %v", got, e)
	}
	if len(asker.asks) != 1 || asker.asks[0].App != "Hello" || filepath.Base(asker.asks[0].Image) != "case.jpg" {
		t.Fatalf("%+v", asker.asks)
	}
	for _, bad := range []map[string]any{
		{"prompt": " ", "image": map[string]any{"folder": "app", "path": "review/case.jpg"}},
		{"prompt": strings.Repeat("x", maxPromptBytes+1), "image": map[string]any{"folder": "app", "path": "review/case.jpg"}},
		{"prompt": "x", "image": map[string]any{"file": "f1"}},
	} {
		if _, e := call(t, w, sess, "spark.model.ask", bad); e == nil || e.Code != CodeBadParams {
			t.Fatalf("%v: %v", bad, e)
		}
	}
	if _, e := call(t, w, sess, "spark.model.ask", map[string]any{"prompt": "x", "image": map[string]any{"folder": "app", "path": "none.png"}}); e == nil || e.Code != CodeNotFound {
		t.Fatalf("a picture that is not there: %v", e)
	}
	if _, e := call(t, w, sess, "spark.model.ask", map[string]any{"prompt": "x", "image": map[string]any{"folder": "f1", "path": "a.png"}}); e == nil || e.Code != CodeNotAllowed {
		t.Fatalf("a folder without the files permission: %v", e)
	}
}

func TestTheNewPermissionsAreKnown(t *testing.T) {
	known := strings.Join(Known(), ",")
	if !strings.HasPrefix(known, "files,device,model,browser,assistant,connector:jira") || !strings.HasSuffix(known, ",connector:aws") {
		t.Fatalf("known %s", known)
	}
	if got := Declared([]string{"connector:jira", "model", "device", "camera"}); strings.Join(got, ",") != "device,model,connector:jira" {
		t.Fatalf("declared %v", got)
	}
}
