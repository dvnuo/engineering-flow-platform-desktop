package mobilehost

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// The test binary stands in for `mobile-auto record serve` when
// FAKE_RECORD_SERVE is set.
func TestMain(m *testing.M) {
	if mode := os.Getenv("FAKE_RECORD_SERVE"); mode != "" {
		os.Exit(fakeRecordServe(mode, os.Args[1:]))
	}
	os.Exit(m.Run())
}

func fakeRecordServe(mode string, args []string) int {
	keyFile := ""
	for i, a := range args {
		if a == "--key-file" && i+1 < len(args) {
			keyFile = args[i+1]
		}
	}
	data, err := os.ReadFile(keyFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, "no key:", err)
		return 2
	}
	key := strings.TrimSpace(string(data))
	switch mode {
	case "old":
		fmt.Fprintln(os.Stderr, `Error: unknown command "serve" for "mobile-auto record"`)
		return 1
	case "v2":
		fmt.Println(`{"ok":true,"data":{"listening":"127.0.0.1:1234","pid":1,"protocol_version":2}}`)
		time.Sleep(time.Minute)
		return 0
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return 1
	}
	fmt.Println("mobile-auto record serve: starting") // a line before the one that counts
	fmt.Printf(`{"ok":true,"data":{"listening":%q,"pid":%d,"protocol_version":1}}`+"\n", l.Addr().String(), os.Getpid())
	mux := http.NewServeMux()
	slowWaits := 0
	mux.HandleFunc("/run", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Command string         `json:"command"`
			Params  map[string]any `json:"params"`
			Wait    int            `json:"wait_seconds"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Command == "mobile.fail" {
			fmt.Fprint(w, `{"ok":false,"error":{"code":"nothing_recorded","message":"Nothing recorded yet"}}`)
			return
		}
		// A command that outlasts the wait: answered as a job, which ends at
		// the second job.wait.
		if body.Command == "mobile.slow" {
			w.WriteHeader(http.StatusAccepted)
			fmt.Fprint(w, `{"ok":true,"job":{"id":"slow-1","state":"running"}}`)
			return
		}
		if body.Command == "job.wait" && body.Params["id"] == "slow-1" {
			slowWaits++
			if slowWaits < 2 {
				w.WriteHeader(http.StatusAccepted)
				fmt.Fprint(w, `{"ok":true,"job":{"id":"slow-1","state":"running","progress":{"status":"sending"}}}`)
				return
			}
			fmt.Fprintf(w, `{"ok":true,"job":{"id":"slow-1","state":"done"},"data":{"waits":%d,"wait":%d}}`, slowWaits, body.Wait)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "data": map[string]any{"command": body.Command, "params": body.Params, "wait": body.Wait}})
	})
	mux.HandleFunc("/wd/", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"value": map[string]any{"path": r.URL.Path, "origin": r.Header.Get("Origin"), "cookie": r.Header.Get("Cookie")}})
	})
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(KeyHeader) != key {
			http.Error(w, `{"ok":false,"error":{"code":"unauthorized","message":"no key"}}`, http.StatusUnauthorized)
			return
		}
		if r.Header.Get("Origin") != "" {
			http.Error(w, "origin", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})}
	go func() { _ = srv.Serve(l) }()
	// Ends when its input does.
	_, _ = io.Copy(io.Discard, bufio.NewReader(os.Stdin))
	if f := os.Getenv("FAKE_ENDED"); f != "" {
		_ = os.WriteFile(f, []byte("ended"), 0o600)
	}
	return 0
}

// process is a started program for the tests, as hosttools.Background is.
type process struct {
	cmd  *exec.Cmd
	done chan struct{}
}

func (p *process) Done() <-chan struct{} { return p.done }
func (p *process) Stop()                 { _ = p.cmd.Process.Kill() }

func newCore(t *testing.T, mode string) *Core {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	c := &Core{Dir: t.TempDir(), Start: func(args, env []string, setup func(*exec.Cmd) error) (Process, error) {
		cmd := exec.Command(self, args...)
		cmd.Env = append(append(os.Environ(), "FAKE_RECORD_SERVE="+mode), env...)
		if err := setup(cmd); err != nil {
			return nil, err
		}
		if err := cmd.Start(); err != nil {
			return nil, err
		}
		p := &process{cmd: cmd, done: make(chan struct{})}
		go func() { _ = cmd.Wait(); close(p.done) }()
		return p, nil
	}}
	t.Cleanup(c.Stop)
	return c
}

func TestCoreRunsCommandsWithItsKey(t *testing.T) {
	c := newCore(t, "ok")
	answer, err := c.Run(context.Background(), "mobile.devices.list", map[string]any{"provider": "local"}, 0)
	if err != nil || !answer.OK {
		t.Fatalf("Run = %+v, %v", answer, err)
	}
	var data struct {
		Command string         `json:"command"`
		Params  map[string]any `json:"params"`
	}
	if err := json.Unmarshal(answer.Data, &data); err != nil || data.Command != "mobile.devices.list" || data.Params["provider"] != "local" {
		t.Fatalf("data = %s", answer.Data)
	}
	// The key file is gone once the core has read it.
	if entries, _ := os.ReadDir(c.Dir); len(entries) != 0 {
		t.Fatalf("left in %s: %v", c.Dir, entries)
	}
	answer, err = c.Run(context.Background(), "mobile.fail", nil, 0)
	if err != nil || answer.OK || answer.Error == nil || answer.Error.Code != "nothing_recorded" {
		t.Fatalf("a failed call = %+v, %v", answer, err)
	}
	answer, err = c.Run(context.Background(), "job.wait", map[string]any{"id": "j1"}, 20)
	if err != nil || !strings.Contains(string(answer.Data), `"wait":20`) {
		t.Fatalf("job.wait = %s, %v", answer.Data, err)
	}
	// A command answered as a job that has not ended is waited out.
	answer, err = c.Run(context.Background(), "mobile.slow", nil, 0)
	if err != nil || !answer.OK || string(answer.Data) != `{"waits":2,"wait":50}` || answer.Job == nil || answer.Job.State != "done" {
		t.Fatalf("a slow command = %+v (%s), %v", answer, answer.Data, err)
	}
}

func TestCoreEndsWhenItsInputDoes(t *testing.T) {
	ended := filepath.Join(t.TempDir(), "ended")
	t.Setenv("FAKE_ENDED", ended)
	c := newCore(t, "ok")
	if _, err := c.Run(context.Background(), "mobile.ping", nil, 0); err != nil {
		t.Fatal(err)
	}
	c.Stop()
	if data, _ := os.ReadFile(ended); string(data) != "ended" {
		t.Fatal("the core was not let end by itself")
	}
	// It starts again when needed.
	if answer, err := c.Run(context.Background(), "mobile.ping", nil, 0); err != nil || !answer.OK {
		t.Fatalf("after Stop: %+v, %v", answer, err)
	}
}

func TestCoreStartsAgainAfterItEnded(t *testing.T) {
	c := newCore(t, "ok")
	if _, err := c.Run(context.Background(), "mobile.ping", nil, 0); err != nil {
		t.Fatal(err)
	}
	c.mu.Lock()
	c.proc.Stop() // its holder ended it (the settings changed)
	done := c.proc.Done()
	c.mu.Unlock()
	<-done
	if answer, err := c.Run(context.Background(), "mobile.ping", nil, 0); err != nil || !answer.OK {
		t.Fatalf("after the core ended: %+v, %v", answer, err)
	}
}

func TestCoreSaysWhenMobileAutoIsTooOld(t *testing.T) {
	c := newCore(t, "old")
	_, err := c.Run(context.Background(), "mobile.ping", nil, 0)
	if err == nil || !strings.Contains(err.Error(), "no recording core for Spark") {
		t.Fatalf("Run = %v", err)
	}
	c = newCore(t, "v2")
	_, err = c.Run(context.Background(), "mobile.ping", nil, 0)
	if err == nil || !strings.Contains(err.Error(), "version 2") {
		t.Fatalf("Run = %v", err)
	}
}

func TestListening(t *testing.T) {
	for _, line := range []string{
		`{"ok":true,"data":{"listening":"0.0.0.0:5000","protocol_version":1}}`,
		`{"ok":true,"data":{"listening":"192.168.1.2:5000","protocol_version":1}}`,
		`{"ok":false,"error":{"code":"x","message":"no"}}`,
		`not json`,
	} {
		if _, err := listening([]byte(line)); err == nil {
			t.Errorf("listening(%s) took it", line)
		}
	}
	if addr, err := listening([]byte(`{"ok":true,"data":{"listening":"127.0.0.1:5000","protocol_version":1}}`)); err != nil || addr != "127.0.0.1:5000" {
		t.Fatalf("listening = %q, %v", addr, err)
	}
}

func newServer(t *testing.T, c *Core) *Server {
	t.Helper()
	s := &Server{Core: c, Lang: func() string { return "zh-Hans" }}
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	// A stand-in for the Inspector's build, which tests do not fetch.
	s.files = fstest.MapFS{
		"index.html":        {Data: []byte(`<!doctype html><html><head><script type="module" src="/inspector/assets/index.js"></script></head><body><div id="root"></div></body></html>`)},
		"assets/index.js":   {Data: []byte(`console.log("inspector")`)},
		"locales/en/x.json": {Data: []byte(`{}`)},
	}
	t.Cleanup(s.Close)
	return s
}

func get(t *testing.T, url string, header map[string]string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body)
}

func TestServerServesTheInspectorWithSparksAddon(t *testing.T) {
	s := newServer(t, newCore(t, "ok"))
	code, page := get(t, s.Origin()+"/inspector/", map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Dest": "iframe"})
	if code != 200 || !strings.Contains(page, `<script src="/spark-inspector-addon.js"></script></body>`) {
		t.Fatalf("%d %s", code, page)
	}
	// A route of the Inspector's own is its page.
	if code, page := get(t, s.Origin()+"/inspector/session", nil); code != 200 || !strings.Contains(page, "spark-inspector-addon") {
		t.Fatalf("%d %s", code, page)
	}
	if code, body := get(t, s.Origin()+"/inspector/assets/index.js", nil); code != 200 || !strings.Contains(body, "inspector") {
		t.Fatalf("%d %s", code, body)
	}
	if code, body := get(t, s.Origin()+"/spark-inspector-addon.js", nil); code != 200 || !strings.Contains(body, "spark_lang") {
		t.Fatalf("%d %.100s", code, body)
	}
	if code, _ := get(t, s.Origin()+"/inspector/../../core.go", nil); code != 200 {
		// Cleaned to the page; never a file outside the build.
		t.Fatalf("%d", code)
	}
}

func TestServerPassesTheInspectorsCallsOnWithTheKey(t *testing.T) {
	c := newCore(t, "ok")
	s := newServer(t, c)
	address := s.InspectorURL("rec-1", "sess-9")
	if !strings.Contains(address, "/inspector/?state=") || !strings.Contains(address, "attachSessId") || !strings.HasSuffix(address, "spark_lang=zh-Hans") {
		t.Fatalf("InspectorURL = %s", address)
	}
	if s.InspectorURL("../x", "") != "" {
		t.Fatal("an odd recording id was taken")
	}
	s.mu.Lock()
	token := s.token
	s.mu.Unlock()

	// Before the core runs: a WebDriver error the Inspector can show.
	if code, body := get(t, s.Origin()+"/wd/"+token+"/rec-1/status", nil); code != http.StatusBadGateway || !strings.Contains(body, "not running") {
		t.Fatalf("%d %s", code, body)
	}
	if _, err := c.Run(context.Background(), "mobile.ping", nil, 0); err != nil {
		t.Fatal(err)
	}
	code, body := get(t, s.Origin()+"/wd/"+token+"/rec-1/session/sess-9/source", map[string]string{"Origin": s.Origin(), "Cookie": "a=b", "Sec-Fetch-Site": "same-origin"})
	if code != 200 || !strings.Contains(body, `"path":"/wd/rec-1/session/sess-9/source"`) || !strings.Contains(body, `"origin":""`) || !strings.Contains(body, `"cookie":""`) {
		t.Fatalf("%d %s", code, body)
	}
	// A wrong token, a page of another origin, a cross-site call: refused.
	if code, _ := get(t, s.Origin()+"/wd/wrong/rec-1/status", nil); code != http.StatusNotFound {
		t.Fatalf("a wrong token: %d", code)
	}
	if code, _ := get(t, s.Origin()+"/wd/"+token+"/rec-1/status", map[string]string{"Origin": "http://127.0.0.1:1"}); code != http.StatusForbidden {
		t.Fatalf("another origin: %d", code)
	}
	if code, _ := get(t, s.Origin()+"/wd/"+token+"/rec-1/status", map[string]string{"Sec-Fetch-Site": "cross-site"}); code != http.StatusForbidden {
		t.Fatalf("a cross-site call: %d", code)
	}
	if code, _ := get(t, s.Origin()+"/wd/"+token+"/..%2f/status", nil); code != http.StatusNotFound {
		t.Fatalf("an odd recording: %d", code)
	}
}

func TestServerWithoutTheInspectorsBuild(t *testing.T) {
	s := &Server{Core: newCore(t, "ok")}
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.files = nil
	if s.InspectorURL("rec-1", "") != "" {
		t.Fatal("an Inspector address without the Inspector")
	}
	if code, _ := get(t, s.Origin()+"/inspector/", nil); code != http.StatusNotFound {
		t.Fatalf("%d", code)
	}
}
