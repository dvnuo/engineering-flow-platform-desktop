package apps

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/hosttools"
)

func zipOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, text := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.Write([]byte(text))
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func TestABundleIsKeptCheckedAndDroppedWhenNoLongerListed(t *testing.T) {
	s := NewStore(t.TempDir())
	first := zipOf(t, map[string]string{"index.html": "<p>one</p>"})
	second := zipOf(t, map[string]string{"index.html": "<p>two</p>", "img/a.png": "x"})
	if err := s.Install("app-1", digest(first), first); err != nil {
		t.Fatal(err)
	}
	if err := s.Install("app-1", digest(second), second); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Installed("app-1", digest(first)); ok {
		t.Fatal("an older bundle was kept")
	}
	if data, ok := s.Installed("app-1", digest(second)); !ok || !bytes.Equal(data, second) {
		t.Fatal("the bundle was not kept")
	}
	// Changed on disk: not what it was, so not opened.
	_ = os.WriteFile(s.bundlePath("app-1", digest(second)), []byte("changed"), 0o600)
	if _, ok := s.Installed("app-1", digest(second)); ok {
		t.Fatal("a changed bundle was opened")
	}
	_ = s.Install("app-1", digest(second), second)
	_ = s.Install("app-2", digest(first), first)
	s.Prune(map[string]bool{"app-2": true})
	if _, ok := s.Installed("app-1", digest(second)); ok {
		t.Fatal("an app no longer listed kept its files")
	}
	if _, ok := s.Installed("app-2", digest(first)); !ok {
		t.Fatal("a listed app lost its files")
	}
	if err := s.Install("../x", digest(first), first); err == nil {
		t.Fatal("an id that is no folder name was taken")
	}
	for _, bad := range []string{"../evil.html", "/abs.html", `a\b.html`, "c:x.html", "a/./b"} {
		if err := s.Install("app-3", "", zipOf(t, map[string]string{bad: "x"})); err == nil {
			t.Fatalf("%q was taken", bad)
		}
		if _, err := Open(zipOf(t, map[string]string{bad: "x"})); err == nil {
			t.Fatalf("Open took %q", bad)
		}
	}
}

func TestGrantsAndStorage(t *testing.T) {
	s := NewStore(t.TempDir())
	if _, ok := s.Grant("app-1"); ok {
		t.Fatal("a grant before any")
	}
	if _, err := s.AddFolder("app-1", Folder{ID: "f", Path: "C:/x"}); err == nil {
		t.Fatal("a folder for an app never allowed")
	}
	if err := s.Allow("app-1", "Alice", []string{"files"}); err != nil {
		t.Fatal(err)
	}
	g, ok := s.Grant("app-1")
	if !ok || g.Owner != "Alice" || !MustAsk(g, ok, "Bob", []string{"files"}) || MustAsk(g, ok, "Alice", []string{"files"}) ||
		!MustAsk(g, ok, "Alice", []string{"files", "connector:jira"}) {
		t.Fatalf("grant: %+v", g)
	}
	folder := t.TempDir()
	a, _ := s.AddFolder("app-1", Folder{ID: "f1", Path: folder, Name: "x"})
	b, _ := s.AddFolder("app-1", Folder{ID: "f2", Path: folder + string(filepath.Separator), Name: "x"})
	if a.ID != "f1" || b.ID != "f1" {
		t.Fatalf("the same folder twice: %v %v", a, b)
	}
	if err := s.Forget("app-1"); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Grant("app-1"); ok {
		t.Fatal("forgotten grant kept")
	}

	if err := s.StorageSet("app-1", "k", json.RawMessage(`{"a":1}`)); err != nil {
		t.Fatal(err)
	}
	if got := string(s.StorageGet("app-1", "k")); got != `{"a":1}` {
		t.Fatalf("stored %s", got)
	}
	if err := s.StorageSet("app-1", "k", json.RawMessage(`{bad`)); err == nil {
		t.Fatal("a value that is not JSON")
	}
	if err := s.StorageSet("app-1", "", json.RawMessage(`1`)); err == nil {
		t.Fatal("an empty key")
	}
	big := json.RawMessage(`"` + strings.Repeat("x", maxStorage) + `"`)
	if err := s.StorageSet("app-1", "big", big); err == nil {
		t.Fatal("more than an app's room")
	}
	if keys := s.StorageKeys("app-1"); len(keys) != 1 || keys[0] != "k" {
		t.Fatalf("keys %v", keys)
	}
	_ = s.StorageSet("app-1", "k", nil)
	if s.StorageGet("app-1", "k") != nil || len(s.StorageKeys("app-2")) != 0 {
		t.Fatal("a value outlived its deletion, or another app sees it")
	}
}

func newServer(t *testing.T) *Server {
	t.Helper()
	server, err := Start()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(server.Close)
	return server
}

func get(t *testing.T, url string, header map[string]string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	for k, v := range header {
		if k == "Host" {
			req.Host = v
		} else {
			req.Header.Set(k, v)
		}
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp, string(body)
}

func TestTheServerHandsAnAppsPagesToItsFrameOnly(t *testing.T) {
	server := newServer(t)
	files, _ := Open(zipOf(t, map[string]string{"index.html": "<p>hi</p>", "js/app.js": "1", "data.bin": "x"}))
	sess := server.Open("app-1", "Hello", "Alice", files, "index.html", nil)

	resp, body := get(t, server.URL(sess), nil)
	csp := resp.Header.Get("Content-Security-Policy")
	if resp.StatusCode != 200 || body != "<p>hi</p>" || !strings.Contains(csp, "connect-src "+server.FramePrefix()+sess.ID+"/") ||
		!strings.Contains(csp, "frame-src 'none'") || !strings.Contains(csp, "form-action 'none'") ||
		resp.Header.Get("X-Content-Type-Options") != "nosniff" || resp.Header.Get("Content-Type") != "text/html; charset=utf-8" {
		t.Fatalf("the page: %d %q %v", resp.StatusCode, body, resp.Header)
	}
	if resp, _ := get(t, server.FramePrefix()+sess.ID+"/js/app.js", map[string]string{"Origin": "null"}); resp.StatusCode != 200 ||
		resp.Header.Get("Content-Type") != "text/javascript; charset=utf-8" {
		t.Fatalf("a script from the frame: %d", resp.StatusCode)
	}
	if resp, _ := get(t, server.FramePrefix()+sess.ID+"/data.bin", nil); resp.Header.Get("Content-Type") != "application/octet-stream" {
		t.Fatalf("an unknown type: %v", resp.Header)
	}
	if resp, body := get(t, server.FramePrefix()+sess.ID+"/_spark/spark-app.js", nil); resp.StatusCode != 200 || !strings.Contains(body, "window.spark") {
		t.Fatalf("the SDK: %d", resp.StatusCode)
	}
	for name, header := range map[string]map[string]string{
		"another page's request": {"Origin": "https://evil.example"},
		"Spark's own page":       {"Origin": "http://wails.localhost"},
		"another host name":      {"Host": "localhost:" + strings.Split(server.Host(), ":")[1]},
	} {
		if resp, _ := get(t, server.URL(sess), header); resp.StatusCode == 200 {
			t.Fatalf("%s was answered", name)
		}
	}
	wrongToken := strings.Replace(server.URL(sess), server.token, strings.Repeat("0", len(server.token)), 1)
	for _, url := range []string{wrongToken, server.FramePrefix() + "nosuchsession/index.html", server.FramePrefix() + sess.ID + "/../index.html"} {
		if resp, _ := get(t, url, nil); resp.StatusCode != 404 {
			t.Fatalf("%s answered %d", url, resp.StatusCode)
		}
	}

	// A file of the member's: shown in a sandbox, and gone with the app.
	dir := t.TempDir()
	picture := filepath.Join(dir, "a.png")
	_ = os.WriteFile(picture, []byte("\x89PNG"), 0o600)
	link := server.Link(sess, picture, dir)
	resp, body = get(t, link, nil)
	if resp.StatusCode != 200 || body != "\x89PNG" || !strings.HasPrefix(resp.Header.Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("a linked file: %d %v", resp.StatusCode, resp.Header)
	}
	server.End(sess.ID)
	if resp, _ := get(t, link, nil); resp.StatusCode != 404 {
		t.Fatal("a link outlived its app")
	}
	if resp, _ := get(t, server.URL(sess), nil); resp.StatusCode != 404 {
		t.Fatal("a closed app's page is still served")
	}
}

type fakeDialogs struct{ folder, save string }

func (f *fakeDialogs) PickFolder(string) (string, error)           { return f.folder, nil }
func (f *fakeDialogs) PickFiles(string, bool) ([]string, error)    { return []string{f.save}, nil }
func (f *fakeDialogs) SaveFile(title, name string) (string, error) { return f.save, nil }

type fakeRunner struct {
	mu      sync.Mutex
	runs    []hosttools.ConnectorRun
	release chan struct{}
}

func (f *fakeRunner) RunConnector(ctx context.Context, run hosttools.ConnectorRun) (hosttools.ConnectorResult, error) {
	f.mu.Lock()
	f.runs = append(f.runs, run)
	wait := f.release
	f.mu.Unlock()
	if wait != nil {
		select {
		case <-wait:
		case <-ctx.Done():
			return hosttools.ConnectorResult{Exit: hosttools.ExitCancelled}, nil
		}
	}
	return hosttools.ConnectorResult{Out: "ok"}, nil
}

type world struct {
	d      *Dispatcher
	server *Server
	runner *fakeRunner
	dialog *fakeDialogs
	home   string
}

func newWorld(t *testing.T) *world {
	t.Helper()
	server := newServer(t)
	root := t.TempDir()
	w := &world{server: server, runner: &fakeRunner{}, dialog: &fakeDialogs{}, home: filepath.Join(root, "home")}
	_ = os.MkdirAll(filepath.Join(w.home, "work"), 0o700)
	w.d = &Dispatcher{
		Store: NewStore(filepath.Join(root, "spark", "apps")), Server: server, Tools: w.runner, Dialogs: w.dialog,
		Private: []string{filepath.Join(root, "spark")}, Home: w.home,
	}
	return w
}

func (w *world) open(t *testing.T, allowed ...string) *Session {
	t.Helper()
	files, _ := Open(zipOf(t, map[string]string{"index.html": "x"}))
	_ = w.d.Store.Allow("app-1", "Alice", allowed)
	return w.server.Open("app-1", "Hello", "Alice", files, "index.html", allowed)
}

func call(t *testing.T, w *world, sess *Session, method string, params any) (map[string]any, *Error) {
	t.Helper()
	raw, _ := json.Marshal(params)
	result, err := w.d.Call(context.Background(), sess, method, raw)
	if err != nil {
		var e *Error
		if !errors.As(err, &e) {
			t.Fatalf("%s: an error that is not an app's: %v", method, err)
		}
		return nil, e
	}
	data, _ := json.Marshal(result)
	out := map[string]any{}
	_ = json.Unmarshal(data, &out)
	return out, nil
}

func TestAnAppKeepsItsOwnValues(t *testing.T) {
	w := newWorld(t)
	sess := w.open(t)
	if _, e := call(t, w, sess, "spark.storage.set", map[string]any{"key": "note", "value": map[string]any{"text": "hi"}}); e != nil {
		t.Fatal(e)
	}
	got, _ := call(t, w, sess, "spark.storage.get", map[string]any{"key": "note"})
	if value, _ := got["value"].(map[string]any); value["text"] != "hi" {
		t.Fatalf("got %v", got)
	}
	_, _ = call(t, w, sess, "spark.storage.delete", map[string]any{"key": "note"})
	if got, _ := call(t, w, sess, "spark.storage.get", map[string]any{"key": "note"}); got["value"] != nil {
		t.Fatalf("after delete: %v", got)
	}
	if _, e := call(t, w, sess, "spark.nothing", nil); e == nil || e.Code != CodeUnknownMethod {
		t.Fatalf("an unknown method: %v", e)
	}
}

func TestFilesStayInsideTheFoldersTheMemberGave(t *testing.T) {
	w := newWorld(t)
	none := w.open(t)
	for _, method := range []string{"spark.files.pickFolder", "spark.files.folders", "spark.files.list"} {
		if _, e := call(t, w, none, method, map[string]any{"folder": "f"}); e == nil || e.Code != CodeNotAllowed {
			t.Fatalf("%s without files: %v", method, e)
		}
	}
	// The app's own folder needs no permission.
	if _, e := call(t, w, none, "spark.files.write", map[string]any{"folder": "app", "path": "out/a.txt", "data": "hi"}); e != nil {
		t.Fatal(e)
	}
	if got, _ := call(t, w, none, "spark.files.read", map[string]any{"folder": "app", "path": "out/a.txt"}); got["data"] != "hi" {
		t.Fatalf("read back %v", got)
	}

	sess := w.open(t, PermissionFiles)
	for _, refused := range []string{w.home, filepath.Dir(w.home), filepath.VolumeName(w.home) + string(filepath.Separator), w.d.Private[0], filepath.Join(w.d.Private[0], "apps")} {
		w.dialog.folder = refused
		if _, e := call(t, w, sess, "spark.files.pickFolder", nil); e == nil || e.Code != CodeNotAllowed {
			t.Fatalf("%s was given: %v", refused, e)
		}
	}
	work := filepath.Join(w.home, "work")
	w.dialog.folder = work
	got, e := call(t, w, sess, "spark.files.pickFolder", nil)
	if e != nil {
		t.Fatal(e)
	}
	id := got["folder"].(map[string]any)["id"].(string)
	if _, e := call(t, w, sess, "spark.files.write", map[string]any{"folder": id, "path": "notes/b.txt", "data": "aGk=", "as": "base64"}); e != nil {
		t.Fatal(e)
	}
	if data, _ := os.ReadFile(filepath.Join(work, "notes", "b.txt")); string(data) != "hi" {
		t.Fatalf("written %q", data)
	}
	list, _ := call(t, w, sess, "spark.files.list", map[string]any{"folder": id})
	if entries := list["entries"].([]any); len(entries) != 1 || entries[0].(map[string]any)["name"] != "notes" {
		t.Fatalf("list %v", list)
	}
	for _, bad := range []string{"../x", "notes/../../x", "/etc/passwd", `..\x`, "C:/x"} {
		if _, e := call(t, w, sess, "spark.files.read", map[string]any{"folder": id, "path": bad}); e == nil {
			t.Fatalf("%q was read", bad)
		}
	}
	if _, e := call(t, w, sess, "spark.files.read", map[string]any{"folder": "nope", "path": "a"}); e == nil || e.Code != CodeNotFound {
		t.Fatalf("a folder never given: %v", e)
	}
	// A link inside the folder that leads out of it is not followed.
	outside := filepath.Join(w.home, "secret.txt")
	_ = os.WriteFile(outside, []byte("secret"), 0o600)
	if err := os.Symlink(outside, filepath.Join(work, "link.txt")); err == nil {
		if got, e := call(t, w, sess, "spark.files.read", map[string]any{"folder": id, "path": "link.txt"}); e == nil {
			t.Fatalf("a link out was followed: %v", got)
		}
		if _, e := call(t, w, sess, "spark.files.url", map[string]any{"folder": id, "path": "link.txt"}); e == nil {
			t.Fatal("a link out got an address")
		}
	}
	// A picked file is read by its id, without the files permission.
	w.dialog.save = outside
	picked, _ := call(t, w, none, "spark.files.pickFiles", nil)
	file := picked["files"].([]any)[0].(map[string]any)["file"].(string)
	if got, _ := call(t, w, none, "spark.files.read", map[string]any{"file": file}); got["data"] != "secret" {
		t.Fatalf("a picked file: %v", got)
	}
	if got, _ := call(t, w, none, "spark.files.read", map[string]any{"file": "other"}); got != nil {
		t.Fatal("a file nobody picked")
	}
	// Saving writes where the member said.
	saved := filepath.Join(w.home, "saved.txt")
	w.dialog.save = saved
	if _, e := call(t, w, none, "spark.files.save", map[string]any{"name": "x.txt", "data": "done"}); e != nil {
		t.Fatal(e)
	}
	if data, _ := os.ReadFile(saved); string(data) != "done" {
		t.Fatalf("saved %q", data)
	}
}

func TestConnectorsRunOnlyAsAllowed(t *testing.T) {
	w := newWorld(t)
	none := w.open(t)
	if _, e := call(t, w, none, "spark.connector.run", map[string]any{"connector": "jira", "args": []string{"issue", "list"}}); e == nil || e.Code != CodeNotAllowed {
		t.Fatalf("jira without permission: %v", e)
	}
	sess := w.open(t, "connector:jira", "connector:github")
	if _, e := call(t, w, sess, "spark.connector.run", map[string]any{"connector": "github", "args": []string{"api", "/user"}}); e == nil || e.Code != CodeNotAllowed {
		t.Fatalf("github: %v", e)
	}
	got, e := call(t, w, sess, "spark.connector.run", map[string]any{"connector": "jira", "args": []string{"issue", "view", "DEMO-1"}})
	if e != nil || got["out"] != "ok" {
		t.Fatalf("jira: %v %v", got, e)
	}
	run := w.runner.runs[0]
	if run.App != "Hello" || run.Dir != w.d.Store.WorkDir("app-1") || len(run.Allowed) != 1 || run.Allowed[0] != run.Dir || run.MaxOutput != connectorOutput {
		t.Fatalf("the run: %+v", run)
	}

	// Two at once at most, and closing the app stops them.
	w.runner.release = make(chan struct{})
	done := make(chan *Error, 2)
	for range 2 {
		go func() {
			_, e := call(t, w, sess, "spark.connector.run", map[string]any{"connector": "jira", "args": []string{"x"}})
			done <- e
		}()
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		w.d.mu.Lock()
		n := w.d.runs["app-1"]
		w.d.mu.Unlock()
		if n == 2 || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, e := call(t, w, sess, "spark.connector.run", map[string]any{"connector": "jira", "args": []string{"x"}}); e == nil {
		t.Fatal("a third run at once")
	}
	w.server.End(sess.ID)
	for range 2 {
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("a run outlived its app")
		}
	}
}

func TestADeveloperFolderIsReadLikeTheBundle(t *testing.T) {
	dir := t.TempDir()
	write := func(manifest string) {
		_ = os.WriteFile(filepath.Join(dir, "efp-app.json"), []byte(manifest), 0o600)
	}
	_ = os.WriteFile(filepath.Join(dir, "index.html"), []byte("x"), 0o600)
	write(`{"name": "Mine", "type": "spark", "permissions": ["connector:jira", "files", "files"]}`)
	m, err := ReadManifest(os.DirFS(dir))
	if err != nil || m.Entry != "index.html" || strings.Join(m.Permissions, ",") != "files,connector:jira" {
		t.Fatalf("%+v %v", m, err)
	}
	for _, bad := range []string{
		`{"name": "Mine", "type": "static"}`,
		`{"name": "Mine", "type": "spark", "entry": "main.py"}`,
		`{"name": "Mine", "type": "spark", "entry": "../index.html"}`,
		`{"name": "Mine", "type": "spark", "permissions": ["connector:github"]}`,
		`{"type": "spark"}`,
	} {
		write(bad)
		if _, err := ReadManifest(os.DirFS(dir)); err == nil {
			t.Fatalf("%s was taken", bad)
		}
	}
}
