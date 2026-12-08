package apps

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/browser"
)

// fakeBrowser stands for Spark's browser: it records what it was asked.
type fakeBrowser struct {
	mu     sync.Mutex
	opens  []browser.AppOpen
	keys   []string
	args   [][]string
	closed []string
}

func (f *fakeBrowser) Command(_ context.Context, key string, args []string, save browser.Save) (string, error) {
	f.mu.Lock()
	f.keys, f.args = append(f.keys, key), append(f.args, args)
	f.mu.Unlock()
	if args[0] == "shot" {
		name := ""
		if len(args) > 1 {
			name = args[1]
		}
		return save(name, []byte("\x89PNG"))
	}
	return "Clicked [3] button \"Collapse\".", nil
}

func (f *fakeBrowser) OpenForApp(_ context.Context, key string, o browser.AppOpen) (browser.AppTab, error) {
	f.mu.Lock()
	f.keys, f.opens = append(f.keys, key), append(f.opens, o)
	f.mu.Unlock()
	return browser.AppTab{Tab: 1, Profile: o.AWS, URL: "https://ap-east-1.console.aws.amazon.com/ec2/home", Title: "EC2"}, nil
}

func (f *fakeBrowser) TabsForApp(string) []browser.AppTab { return []browser.AppTab{} }

func (f *fakeBrowser) WaitForApp(context.Context, string, int, string, string, bool, time.Duration) (bool, error) {
	return true, nil
}

func (f *fakeBrowser) ShotForApp(context.Context, string, int, bool) ([]byte, error) {
	return []byte("\x89PNG"), nil
}

func (f *fakeBrowser) ReloadForApp(context.Context, string, int) (browser.AppTab, error) {
	return browser.AppTab{Tab: 1}, nil
}

func (f *fakeBrowser) WindowForApp(string, []int, bool, bool) error { return nil }

func (f *fakeBrowser) CloseForApp(key string, tab int) error {
	if tab == 0 {
		f.mu.Lock()
		f.closed = append(f.closed, key)
		f.mu.Unlock()
	}
	return nil
}

func TestAnAppUsesItsOwnBrowserOnlyWhenAllowed(t *testing.T) {
	w := newWorld(t)
	b := &fakeBrowser{}
	w.d.Browser = b
	none := w.open(t, PermissionFiles)
	for _, method := range []string{"spark.browser.open", "spark.browser.command", "spark.browser.tabs", "spark.browser.shot", "spark.browser.window"} {
		if _, e := call(t, w, none, method, map[string]any{"url": "https://example.com", "args": []string{"page"}}); e == nil || e.Code != CodeNotAllowed {
			t.Fatalf("%s without the browser permission: %v", method, e)
		}
	}
	sess := w.open(t, PermissionBrowser)
	// An AWS console needs the AWS connector too.
	if _, e := call(t, w, sess, "spark.browser.open", map[string]any{"aws": "dev"}); e == nil || e.Code != CodeNotAllowed {
		t.Fatalf("a console without connector:aws: %v", e)
	}
	for _, args := range [][]string{{"open", "--aws", "dev"}, {"open", "--aws=dev", "--region", "ap-east-1"}} {
		if _, e := call(t, w, sess, "spark.browser.command", map[string]any{"args": args}); e == nil || e.Code != CodeNotAllowed {
			t.Fatalf("%v without connector:aws: %v", args, e)
		}
	}
	got, e := call(t, w, sess, "spark.browser.command", map[string]any{"args": []string{"click", "[3]", "--tab", "2"}})
	if e != nil || !strings.Contains(got["output"].(string), "Clicked") {
		t.Fatalf("click: %v %v", got, e)
	}
	if b.keys[0] != browser.AppKey(sess.ID) {
		t.Fatalf("key %q", b.keys[0])
	}
	// A picture a command takes goes into the app's own folder.
	got, e = call(t, w, sess, "spark.browser.command", map[string]any{"args": []string{"shot", "evidence/dev.png"}})
	if e != nil || !strings.Contains(got["output"].(string), "evidence/dev.png") {
		t.Fatalf("shot: %v %v", got, e)
	}
	if data, err := os.ReadFile(filepath.Join(w.d.Store.WorkDir("app-1"), "evidence", "dev.png")); err != nil || string(data) != "\x89PNG" {
		t.Fatalf("the picture: %q %v", data, err)
	}
	for _, bad := range []string{"../out.png", "a/../../out.png", "a.txt"} {
		if _, e := call(t, w, sess, "spark.browser.command", map[string]any{"args": []string{"shot", bad}}); e == nil {
			t.Fatalf("a picture saved as %q", bad)
		}
	}
	if _, e := call(t, w, sess, "spark.browser.shot", map[string]any{"tab": 1, "folder": "app", "path": "shots/one.png"}); e != nil {
		t.Fatal(e)
	}
	if _, e := call(t, w, sess, "spark.browser.shot", map[string]any{"tab": 1, "folder": "app", "path": "shots/one.jpg"}); e == nil {
		t.Fatal("a picture that is not a .png")
	}
	if _, e := call(t, w, sess, "spark.browser.window", map[string]any{"tile": true, "back": true}); e == nil {
		t.Fatal("tile and back at once")
	}

	aws := w.open(t, PermissionBrowser, "connector:aws")
	tab, e := call(t, w, aws, "spark.browser.open", map[string]any{"aws": "dev", "region": "ap-east-1", "url": "https://ap-east-1.console.aws.amazon.com/ec2/home"})
	if e != nil || tab["tab"].(float64) != 1 {
		t.Fatalf("open: %v %v", tab, e)
	}
	if o := b.opens[0]; o.AWS != "dev" || o.Region != "ap-east-1" {
		t.Fatalf("opened %+v", o)
	}

	// The browser closes with the session.
	w.server.End(sess.ID)
	deadline := time.Now().Add(5 * time.Second)
	for {
		b.mu.Lock()
		closed := strings.Join(b.closed, ",")
		b.mu.Unlock()
		if strings.Contains(closed, browser.AppKey(sess.ID)) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("closed %q", closed)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
