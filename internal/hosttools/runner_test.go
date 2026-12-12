package hosttools

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// The test binary stands in for a tool: with helperEnv set it prints what it
// was given and does what its first argument says.
const helperEnv = "HOSTTOOLS_TEST_TOOL"

// inspectHelper answers as inspect-image does: the question it read, the
// picture's name and where the configuration was, as the model's answer; a
// question that says "refuse" gets inspect-image's error.
func inspectHelper(args []string) int {
	var question, image string
	for i := 0; i+1 < len(args); i++ {
		switch args[i] {
		case "--prompt-file":
			data, _ := os.ReadFile(args[i+1])
			question = string(data)
		case "--image":
			image = args[i+1]
		}
	}
	if strings.Contains(question, "refuse") {
		fmt.Println(`{"ok":false,"error":{"code":"image_too_large","message":"The image is larger than 3145728 bytes.","hint":"Send a smaller one."}}`)
		return 1
	}
	answer := map[string]any{"question": question, "image": filepath.Base(image), "config": os.Getenv("EFP_CONFIG") != ""}
	if strings.Contains(question, "words") {
		answer = nil
	}
	result := map[string]any{"answer": answer, "summary": "a picture"}
	if answer == nil {
		result["answer"] = "In words."
	}
	out, _ := json.Marshal(map[string]any{"ok": true, "data": map[string]any{"model": "vision-1", "result": result}})
	fmt.Println(string(out))
	return 0
}

func TestMain(m *testing.M) {
	if os.Getenv(helperEnv) == "1" {
		os.Exit(helper(os.Args[1:]))
	}
	os.Exit(m.Run())
}

// authTestHelper answers `auth test` as the tools do: it signs in to the
// instance --instance= names when the configuration file has it and its
// credential resolves. "garbled" ends the way a broken tool does, without an
// answer.
func authTestHelper(args []string) int {
	instance := ""
	for _, a := range args {
		if v, ok := strings.CutPrefix(a, "--instance="); ok {
			instance = v
		}
	}
	if instance == "garbled" {
		fmt.Fprintln(os.Stderr, "panic: something broke")
		return 2
	}
	if instance == "proxied" { // a tool whose error names the proxy it went through
		out, _ := json.Marshal(map[string]any{"ok": false, "error": map[string]any{
			"code": "network", "message": "proxyconnect tcp via " + os.Getenv("HTTPS_PROXY") + ": connection refused", "hint": "Check the proxy."}})
		fmt.Println(string(out))
		return 1
	}
	var config map[string]json.RawMessage
	var section struct {
		Instances []struct {
			Name string         `json:"name"`
			Auth map[string]any `json:"auth"`
		} `json:"instances"`
	}
	data, _ := os.ReadFile(os.Getenv("EFP_CONFIG"))
	_ = json.Unmarshal(data, &config)
	_ = json.Unmarshal(config["jira"], &section)
	for _, inst := range section.Instances {
		token, _ := inst.Auth["token"].(string)
		if inst.Name == instance && os.Getenv(strings.Trim(token, "${}")) != "" {
			fmt.Printf("{\n  \"ok\": true,\n  \"instance\": %q,\n  \"data\": {\"displayName\": \"Demo Member\"}\n}\n", instance)
			return 0
		}
	}
	out, _ := json.Marshal(map[string]any{"ok": false, "error": map[string]any{
		"code": "instance_not_found", "message": "No jira instance is named " + instance + ".", "hint": "Run jira auth list --json."}})
	fmt.Println(string(out))
	return 1
}

// signInHelper answers the tests of the connectors that are one sign-in or
// AWS accounts, as their tools do, or says it is not one of them.
func signInHelper(args []string) (int, bool) {
	answer := func(ok bool, body map[string]any) (int, bool) {
		key := "data"
		if !ok {
			key = "error"
		}
		out, _ := json.Marshal(map[string]any{"ok": ok, key: body})
		fmt.Println(string(out))
		if ok {
			return 0, true
		}
		return 1, true
	}
	switch {
	case slices.Equal(args, []string{"--json", "auth", "test"}):
		// heet, mobile-auto and inspect-image: signed in when the settings
		// were handed over.
		if os.Getenv("EFP_CONFIG") == "" {
			return answer(false, map[string]any{"code": "auth_required", "message": "No settings were handed over.", "hint": "Set the connector up."})
		}
		return answer(true, map[string]any{"authenticated": true})
	case slices.Equal(args, []string{"api", "user", "--jq", ".login"}):
		// gh: GitHub's answer as it is, for the sign-in of this run.
		hosts, _ := os.ReadFile(filepath.Join(os.Getenv("GH_CONFIG_DIR"), "hosts.yml"))
		if !strings.Contains(string(hosts), "made-up-github-token") {
			fmt.Println(`{"message":"Bad credentials","status":"401"}`)
			fmt.Fprintln(os.Stderr, "gh: Bad credentials (HTTP 401)")
			return 1, true
		}
		fmt.Println("demo-member")
		return 0, true
	case len(args) > 0 && args[0] == "login":
		// aws-auth: signs in, then asks AWS who it is (signin_test.go).
		return awsLoginHelper(args[1:]), true
	}
	return 0, false
}

func helper(args []string) int {
	if len(args) > 3 && args[2] == "auth" && args[3] == "test" {
		return authTestHelper(args)
	}
	if code, ok := signInHelper(args); ok {
		return code
	}
	if len(args) > 0 && args[0] == "inspect" {
		return inspectHelper(args)
	}
	if len(args) > 0 && args[0] == "appium-fake" {
		return appiumHelper(args[1:])
	}
	if isConsoleCall(args) {
		return consoleHelper(args)
	}
	dir, _ := os.Getwd()
	fmt.Printf("dir=%s\n", dir)
	fmt.Printf("secret=%s\n", os.Getenv("TOOL_SECRET"))
	for i, a := range args {
		fmt.Printf("arg%d=%s\n", i, a)
	}
	if len(args) == 0 {
		return 0
	}
	switch args[0] {
	case "hosts": // what gh reads as its sign-in while it runs
		data, err := os.ReadFile(filepath.Join(os.Getenv("GH_CONFIG_DIR"), "hosts.yml"))
		fmt.Printf("hosts=%q err=%v\n", data, err)
	case "renew": // what inspect-image does when it gets a new AI Platform token
		path := os.Getenv("EFP_CONFIG")
		data, err := os.ReadFile(path)
		fmt.Printf("config=%s err=%v\n", data, err)
		var config struct {
			AIPlatform struct {
				Auth struct {
					TokenFile string `json:"token_file"`
				} `json:"auth"`
			} `json:"ai_platform"`
		}
		if err := json.Unmarshal(data, &config); err != nil || config.AIPlatform.Auth.TokenFile == "" {
			fmt.Printf("token_file=none err=%v\n", err)
			return 1
		}
		if err := os.WriteFile(path, append(data, '\n'), 0o600); err != nil {
			fmt.Printf("rewrite=%v\n", err)
			return 1
		}
		_ = os.MkdirAll(filepath.Dir(config.AIPlatform.Auth.TokenFile), 0o700)
		if err := os.WriteFile(config.AIPlatform.Auth.TokenFile, []byte("token: made-up-jwt\n"), 0o600); err != nil {
			fmt.Printf("token=%v\n", err)
			return 1
		}
		fmt.Println("renewed")
	case "proxy-env": // a tool that prints its proxy, the way a verbose one or an error would
		for _, name := range []string{"HTTPS_PROXY", "HTTP_PROXY", "NO_PROXY", proxyUserVar, proxyPassVar} {
			fmt.Printf("%s=%s\n", name, os.Getenv(name))
		}
		if u, err := url.Parse(os.Getenv("HTTPS_PROXY")); err == nil && u.User != nil {
			pass, _ := u.User.Password()
			fmt.Printf("decoded=%s:%s\n", u.User.Username(), pass)
			// The password cut in two between writes, as a tool's buffer may do.
			if len(pass) > 2 {
				fmt.Print("split=" + pass[:len(pass)/2])
				_ = os.Stdout.Sync()
				time.Sleep(50 * time.Millisecond)
				fmt.Println(pass[len(pass)/2:])
			}
		}
		fmt.Fprintf(os.Stderr, "proxyconnect tcp: %s: connection refused\n", os.Getenv("HTTPS_PROXY"))
	case "stdin":
		data, _ := io.ReadAll(os.Stdin)
		fmt.Printf("stdin=%s\n", data)
	case "fail":
		fmt.Fprintln(os.Stderr, "it went wrong")
		return 7
	case "sleep":
		time.Sleep(time.Minute)
	case "gate": // say it has started, then wait until the test lets it end
		_ = os.WriteFile(filepath.Join(args[1], "started"), nil, 0o600)
		for started := time.Now(); time.Since(started) < time.Minute; {
			if _, err := os.Stat(filepath.Join(args[1], "go")); err == nil {
				break
			}
			time.Sleep(25 * time.Millisecond)
		}
	case "flood":
		line := strings.Repeat("x", 1023) + "\n"
		for i := 0; i < 64<<10; i++ {
			fmt.Print(line)
		}
	case "mobile-env": // what mobile-auto is handed
		for _, name := range []string{"EFP_CONFIG", "MOBILE_AUTO_STATE_DIR", "MOBILE_AUTO_ARTIFACTS_DIR"} {
			fmt.Printf("%s=%s\n", name, os.Getenv(name))
		}
		var handed []string
		for _, pair := range os.Environ() {
			name, _, _ := strings.Cut(pair, "=")
			handed = append(handed, name)
		}
		fmt.Printf("env=%s\n", strings.Join(handed, ","))
	case "spawn": // start another process and end at once, the way mobile-auto leaves its helpers
		time.Sleep(300 * time.Millisecond) // in its job by now
		cmd := exec.Command(os.Args[0], "sleep")
		cmd.Env = os.Environ()
		if err := cmd.Start(); err != nil {
			return 1
		}
		fmt.Printf("child=%d\n", cmd.Process.Pid)
	case "child": // start another process that outlives this one unless the whole job is stopped
		cmd := exec.Command(os.Args[0], "sleep")
		cmd.Env = os.Environ()
		if err := cmd.Start(); err != nil {
			return 1
		}
		fmt.Printf("child=%d\n", cmd.Process.Pid)
		_ = os.Stdout.Sync()
		time.Sleep(time.Minute)
	}
	return 0
}

type rig struct {
	t         *testing.T
	workspace string
	folder    string
	runner    *Runner
	mu        sync.Mutex
	log       []Record
	stop      context.CancelFunc
	done      chan struct{}
}

func newRig(t *testing.T) *rig {
	t.Helper()
	workspace := t.TempDir()
	// A path the tests can compare against: no 8.3 names, no links.
	if real, err := filepath.EvalSymlinks(workspace); err == nil {
		workspace = real
	}
	g := &rig{t: t, workspace: workspace, folder: filepath.Join(workspace, ".spark"), done: make(chan struct{})}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	g.runner = &Runner{
		Agent: "demo", Folder: g.folder, Workspace: workspace,
		Poll: 20 * time.Millisecond, Linger: 3 * time.Second, // longer than the caller's own pauses between looks
		Lookup: func(tool string) (Launch, error) {
			if tool != "echo" {
				return Launch{}, fmt.Errorf("%s is switched off. The member can switch it on in Spark, under Connectors", tool)
			}
			return Launch{Path: self, Env: append(os.Environ(), helperEnv+"=1", "TOOL_SECRET=s3cret")}, nil
		},
		Log: func(r Record) {
			g.mu.Lock()
			g.log = append(g.log, r)
			g.mu.Unlock()
		},
	}
	return g
}

func (g *rig) start() {
	ctx, cancel := context.WithCancel(context.Background())
	g.stop = cancel
	go func() {
		g.runner.Run(ctx)
		close(g.done)
	}()
	g.t.Cleanup(func() {
		cancel()
		<-g.done
	})
	// Run empties the requests folder first; a call made before that is lost.
	time.Sleep(60 * time.Millisecond)
}

func (g *rig) call(ctx context.Context, dir string, stdin []byte, argv ...string) Answer {
	g.t.Helper()
	answer, err := Call(ctx, g.folder, argv, dir, stdin)
	if err != nil {
		g.t.Fatalf("call %v: %v", argv, err)
	}
	return answer
}

func (g *rig) records() []Record {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]Record(nil), g.log...)
}

func lines(text string) map[string]string {
	found := map[string]string{}
	scan := bufio.NewScanner(strings.NewReader(text))
	for scan.Scan() {
		if key, value, ok := strings.Cut(scan.Text(), "="); ok {
			found[key] = value
		}
	}
	return found
}

func TestRunsToolWithArgumentsDirectoryAndInput(t *testing.T) {
	g := newRig(t)
	sub := filepath.Join(g.workspace, "docs", "notes")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	g.start()

	got := g.call(context.Background(), "/workspace/docs/notes", []byte("piped in"),
		"echo", "stdin", "--file=/workspace/a b.json", "/workspace/src/main.go", "@/workspace/body.json", "--jql", "summary ~ \"x y\"", "/etc/passwd", "/workspace/../outside", "body=@/workspace/b.md")
	if got.Exit != 0 {
		t.Fatalf("exit %d, stderr %q", got.Exit, got.Err)
	}
	out := lines(got.Out)
	want := map[string]string{
		"dir":    sub,
		"secret": "s3cret",
		"arg0":   "stdin",
		"arg1":   "--file=" + filepath.Join(g.workspace, "a b.json"),
		"arg2":   filepath.Join(g.workspace, "src", "main.go"),
		"arg3":   "@" + filepath.Join(g.workspace, "body.json"),
		"arg4":   "--jql",
		"arg5":   `summary ~ "x y"`,
		"arg6":   "/etc/passwd",           // not in the shared folder: left alone
		"arg7":   "/workspace/../outside", // climbs out of it: left alone
		"arg8":   "body=@" + filepath.Join(g.workspace, "b.md"),
		"stdin":  "piped in",
	}
	for key, value := range want {
		if !strings.EqualFold(out[key], value) {
			t.Errorf("%s = %q, want %q", key, out[key], value)
		}
	}

	time.Sleep(100 * time.Millisecond)
	log := g.records()
	if len(log) != 1 || log[0].Tool != "echo" || log[0].Exit != 0 || log[0].Agent != "demo" {
		t.Fatalf("log = %+v", log)
	}
	if strings.Contains(fmt.Sprint(log[0]), "s3cret") || strings.Contains(fmt.Sprint(log[0]), "piped in") {
		t.Fatalf("the log holds a secret or the input: %+v", log[0])
	}
}

func TestDirectoryOutsideTheProjectFallsBackToIt(t *testing.T) {
	g := newRig(t)
	g.start()
	for _, dir := range []string{"/tmp", "/workspace/missing", "/workspace/../..", ""} {
		got := g.call(context.Background(), dir, nil, "echo")
		if out := lines(got.Out); !strings.EqualFold(out["dir"], g.workspace) {
			t.Errorf("from %q the tool ran in %q, want %q", dir, out["dir"], g.workspace)
		}
	}
}

func TestPassesExitCodeAndStderr(t *testing.T) {
	g := newRig(t)
	g.start()
	got := g.call(context.Background(), "/workspace", nil, "echo", "fail")
	if got.Exit != 7 || !strings.Contains(got.Err, "it went wrong") {
		t.Fatalf("exit %d, stderr %q", got.Exit, got.Err)
	}
}

func TestRefusesToolThatIsNotOn(t *testing.T) {
	g := newRig(t)
	g.start()
	for _, tool := range []string{"jira", "../echo", "echo.exe", "C:\\Windows\\System32\\cmd.exe", "cmd"} {
		got := g.call(context.Background(), "/workspace", nil, tool, "x")
		if got.Exit != ExitRefused || got.Out != "" || !strings.HasPrefix(got.Err, "efp: ") {
			t.Errorf("%q: exit %d, out %q, stderr %q", tool, got.Exit, got.Out, got.Err)
		}
	}
	if got := g.call(context.Background(), "/workspace", nil, "jira"); !strings.Contains(got.Err, "Connectors") {
		t.Errorf("the refusal does not say what to do: %q", got.Err)
	}
}

func TestABuiltinSwitchedOffIsRefused(t *testing.T) {
	g := newRig(t)
	off := true
	var mu sync.Mutex
	g.runner.Builtins = map[string]Builtin{"browser": {
		Command: Command{Name: "browser"},
		Off: func() bool {
			mu.Lock()
			defer mu.Unlock()
			return off
		},
		Run: func(_ context.Context, c BuiltinCall) int {
			_, _ = c.Stdout.Write([]byte("ran"))
			return 0
		},
	}}
	g.start()
	got := g.call(context.Background(), "/workspace", nil, "browser", "page")
	if got.Exit != ExitRefused || !strings.Contains(got.Err, "switched off in Spark's settings") {
		t.Fatalf("switched off: exit %d, out %q, stderr %q", got.Exit, got.Out, got.Err)
	}
	mu.Lock()
	off = false
	mu.Unlock()
	if got := g.call(context.Background(), "/workspace", nil, "browser", "page"); got.Exit != 0 || got.Out != "ran" {
		t.Fatalf("switched on: exit %d, out %q, stderr %q", got.Exit, got.Out, got.Err)
	}
}

func TestInterruptStopsTheToolAndWhatItStarted(t *testing.T) {
	g := newRig(t)
	g.start()
	ctx, cancel := context.WithCancel(context.Background())
	type result struct {
		answer Answer
		err    error
	}
	done := make(chan result, 1)
	go func() {
		answer, err := Call(ctx, g.folder, []string{"echo", "child"}, "/workspace", nil)
		done <- result{answer, err}
	}()

	// Wait for the tool to say which process it started.
	child := 0
	deadline := time.Now().Add(10 * time.Second)
	for child == 0 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
		entries, _ := os.ReadDir(filepath.Join(g.folder, RequestsDir))
		for _, e := range entries {
			data, _ := os.ReadFile(filepath.Join(g.folder, RequestsDir, e.Name(), "out"))
			if pid := lines(string(data))["child"]; pid != "" {
				child, _ = strconv.Atoi(pid)
			}
		}
	}
	if child == 0 {
		t.Fatal("the tool never started its child")
	}
	began := time.Now()
	cancel() // what the sandbox's command does on Ctrl-C: it writes "cancel"
	if r := <-done; !errors.Is(r.err, context.Canceled) {
		t.Fatalf("call returned %v", r.err)
	}

	deadline = time.Now().Add(5 * time.Second)
	for len(g.records()) == 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	log := g.records()
	if len(log) != 1 || log[0].Exit != ExitCancelled {
		t.Fatalf("log = %+v", log)
	}
	if took := time.Since(began); took > 3*time.Second {
		t.Fatalf("stopping took %s", took)
	}
	if runtime.GOOS == "windows" {
		deadline = time.Now().Add(3 * time.Second)
		for alive(child) && time.Now().Before(deadline) {
			time.Sleep(50 * time.Millisecond)
		}
		if alive(child) {
			t.Fatalf("process %d, started by the tool, is still running", child)
		}
	}
}

func TestStopsToolThatRunsTooLong(t *testing.T) {
	g := newRig(t)
	g.runner.Timeout = 300 * time.Millisecond
	g.start()
	began := time.Now()
	got := g.call(context.Background(), "/workspace", nil, "echo", "sleep")
	if got.Exit != ExitTimedOut || !strings.Contains(got.Err, "ran longer than") {
		t.Fatalf("exit %d, stderr %q", got.Exit, got.Err)
	}
	if took := time.Since(began); took > 5*time.Second {
		t.Fatalf("took %s", took)
	}
}

func TestStopsToolThatPrintsTooMuch(t *testing.T) {
	g := newRig(t)
	g.runner.MaxOutput = 1 << 20
	g.start()
	got := g.call(context.Background(), "/workspace", nil, "echo", "flood")
	if got.Exit != 1 || !strings.Contains(got.Err, "printed more than") {
		t.Fatalf("exit %d, stderr %q", got.Exit, got.Err)
	}
	if len(got.Out) > 48<<20 {
		t.Fatalf("%d bytes came through", len(got.Out))
	}
}

func TestRequestsLeftBehindAreNotRun(t *testing.T) {
	g := newRig(t)
	left := filepath.Join(g.folder, RequestsDir, "1700000000-1-deadbeef")
	if err := os.MkdirAll(left, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(left, "argv"), []byte("echo\x00fail\x00"), 0o644); err != nil {
		t.Fatal(err)
	}
	g.start()
	time.Sleep(200 * time.Millisecond)
	if _, err := os.Stat(left); !os.IsNotExist(err) {
		t.Fatalf("the old request is still there (%v)", err)
	}
	if log := g.records(); len(log) != 0 {
		t.Fatalf("an old request was run: %+v", log)
	}
}

func TestHalfWrittenAndOddFoldersAreIgnored(t *testing.T) {
	g := newRig(t)
	g.start()
	for _, name := range []string{".1700000000-1-deadbeef", "a b", "x"} {
		dir := filepath.Join(g.folder, RequestsDir, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(dir, "argv"), []byte("echo\x00"), 0o644)
	}
	time.Sleep(200 * time.Millisecond)
	if log := g.records(); len(log) != 0 {
		t.Fatalf("ran %+v", log)
	}
}

func TestDisconnectStopsRunningTools(t *testing.T) {
	g := newRig(t)
	g.start()
	done := make(chan Answer, 1)
	go func() {
		answer, _ := Call(context.Background(), g.folder, []string{"echo", "sleep"}, "/workspace", nil)
		done <- answer
	}()
	time.Sleep(400 * time.Millisecond)
	g.stop()
	select {
	case <-g.done:
	case <-time.After(5 * time.Second):
		t.Fatal("the runner did not stop")
	}
	log := g.records()
	if len(log) != 1 || log[0].Exit != ExitCancelled {
		t.Fatalf("log = %+v", log)
	}
}

func TestStopsToolNobodyWaitsFor(t *testing.T) {
	g := newRig(t)
	g.runner.Silence = 400 * time.Millisecond
	g.start()
	// A request whose command wrote one sign of life and was then killed.
	requests := filepath.Join(g.folder, RequestsDir)
	tmp, req := filepath.Join(requests, ".1700000000-7-0a0b0c0d"), filepath.Join(requests, "1700000000-7-0a0b0c0d")
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(tmp, "argv"), []byte("echo\x00sleep\x00"), 0o644)
	_ = os.WriteFile(filepath.Join(tmp, "cwd"), []byte("/workspace\n"), 0o644)
	_ = os.WriteFile(filepath.Join(tmp, "alive"), []byte("0\n"), 0o644)
	if err := os.Rename(tmp, req); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for len(g.records()) == 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	log := g.records()
	if len(log) != 1 || log[0].Exit != ExitCancelled || !strings.Contains(log[0].Note, "is gone") {
		t.Fatalf("log = %+v", log)
	}
}

func TestWriteCommands(t *testing.T) {
	folder := filepath.Join(t.TempDir(), ".spark")
	commands := []Command{
		{Name: "jira", About: "Jira issues, searches and comments"},
		{Name: "aws", ViaEntry: true, About: "the AWS command line"},
		{Name: "../evil"},
	}
	if err := WriteCommands(folder, commands); err != nil {
		t.Fatal(err)
	}
	names := func() string {
		entries, _ := os.ReadDir(filepath.Join(folder, BinDir))
		var list []string
		for _, e := range entries {
			list = append(list, e.Name())
		}
		return strings.Join(list, ",")
	}
	if got := names(); got != "efp,jira" {
		t.Fatalf("commands = %s", got)
	}
	// The note lists them, and says whose the folder they are in is.
	theFolder := []string{"/workspace/.spark here, is Spark's own", "not part of the member's project",
		"Leave it out of what you list, search, clean up or commit", "do not change or delete anything in it",
		"`git clean -x` or `-X` the pathspec `-- . ':!.spark'`", "never `git stash --all`"}
	note, _ := os.ReadFile(filepath.Join(folder, ToolsFile))
	for _, want := range append([]string{"- `jira`: Jira issues", "- `efp aws`: the AWS command line", "never ask for"}, theFolder...) {
		if !strings.Contains(string(note), want) {
			t.Errorf("the note lacks %q:\n%s", want, note)
		}
	}
	script, _ := os.ReadFile(filepath.Join(folder, BinDir, "jira"))
	if strings.Contains(string(script), "\r") {
		t.Fatal("the command has Windows line endings; sh would not run it")
	}

	// Switching everything off takes the commands away, and the tools out of
	// the note. Whose the folder is, it says with no tool as well.
	if err := WriteCommands(folder, nil); err != nil {
		t.Fatal(err)
	}
	if got := names(); got != "efp" {
		t.Fatalf("commands = %s", got)
	}
	note, _ = os.ReadFile(filepath.Join(folder, ToolsFile))
	if strings.Contains(string(note), "jira") || strings.Contains(string(note), "Tools that run") {
		t.Fatalf("the note still says %q", note)
	}
	for _, want := range theFolder {
		if !strings.Contains(string(note), want) {
			t.Errorf("the note with no tool lacks %q:\n%s", want, note)
		}
	}
}

// The command the sandbox runs, carried out by a real sh against the runner.
func TestSandboxCommandEndToEnd(t *testing.T) {
	sh := findSh()
	if sh == "" {
		t.Skip("no sh on this machine")
	}
	g := newRig(t)
	// Use the production retention window for a real shell. Between
	// reading the first bytes and checking for exit again, the shell
	// can start several processes, especially on Windows.
	g.runner.Linger = 0
	if err := WriteCommands(g.folder, []Command{{Name: "echo"}, {Name: "off"}}); err != nil {
		t.Fatal(err)
	}
	g.start()
	home := filepath.ToSlash(g.folder)
	// The command line is given to sh in a file: a quote in an argument does
	// not survive being handed to sh.exe by Windows.
	run := func(stdin string, line string) (string, string, int) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		file := filepath.Join(t.TempDir(), "line.sh")
		if err := os.WriteFile(file, []byte("exec sh \"$EFP_DESKTOP_HOME\"/bin/"+line+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(ctx, sh, filepath.ToSlash(file))
		cmd.Env = append(os.Environ(), "EFP_DESKTOP_HOME="+home)
		cmd.Dir = g.workspace
		var out, errOut strings.Builder
		cmd.Stdout, cmd.Stderr = &out, &errOut
		if stdin != "" {
			cmd.Stdin = strings.NewReader(stdin)
		}
		err := cmd.Run()
		code := 0
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			code = exit.ExitCode()
		} else if err != nil {
			t.Fatalf("sh: %v", err)
		}
		return out.String(), errOut.String(), code
	}

	// Under its own name, with arguments that need quoting, and piped input.
	out, errOut, code := run("from a pipe", `echo stdin 'two words' 'quote"s' '*'`)
	got := lines(out)
	if code != 0 || got["arg0"] != "stdin" || got["arg1"] != "two words" || got["arg2"] != `quote"s` || got["arg3"] != "*" || got["stdin"] != "from a pipe" {
		t.Fatalf("exit %d\nout: %s\nerr: %s", code, out, errOut)
	}
	// Through the entry command, with a failing tool: exit code and stderr come back.
	out, errOut, code = run("", "efp echo fail")
	if code != 7 || !strings.Contains(errOut, "it went wrong") || lines(out)["arg0"] != "fail" {
		t.Fatalf("exit %d\nout: %s\nerr: %s", code, out, errOut)
	}
	// A tool that is not on.
	_, errOut, code = run("", "off x")
	if code != ExitRefused || !strings.Contains(errOut, "switched off") {
		t.Fatalf("exit %d, err: %s", code, errOut)
	}
	// The entry command alone lists what there is.
	out, _, code = run("", "efp")
	if code != 0 || !strings.Contains(out, "`echo`") {
		t.Fatalf("exit %d, out: %s", code, out)
	}
	// With no tool switched on it says so, though the note is not empty then.
	if err := WriteCommands(g.folder, nil); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"efp", "efp list"} {
		if out, _, code = run("", line); code != 0 || strings.TrimSpace(out) != "No tools are switched on in Spark." {
			t.Fatalf("%s with no tool: exit %d, out: %s", line, code, out)
		}
	}
	// Nothing is left behind.
	time.Sleep(200 * time.Millisecond)
	if left, _ := os.ReadDir(filepath.Join(g.folder, RequestsDir)); len(left) != 0 {
		t.Fatalf("%d request folders left", len(left))
	}
}

func findSh() string {
	if runtime.GOOS != "windows" {
		path, _ := exec.LookPath("sh")
		return path
	}
	for _, path := range []string{`C:\Program Files\Git\usr\bin\sh.exe`, `C:\Program Files\Git\bin\sh.exe`} {
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	return ""
}

// A .spark folder, or a request folder in it, that the sandbox made a link
// or a junction is not written through: no commands are written there, and
// nothing is removed, read or answered where it leads. The error names no
// path of this computer's.
func TestALinkedSparkFolderIsNotWrittenThrough(t *testing.T) {
	link := func(target, at string) {
		t.Helper()
		if runtime.GOOS == "windows" {
			if out, err := exec.Command("cmd", "/c", "mklink", "/J", at, target).CombinedOutput(); err != nil {
				t.Fatalf("no junction: %v %s", err, out)
			}
			return
		}
		if err := os.Symlink(target, at); err != nil {
			t.Fatal(err)
		}
	}
	look := func(dir string) []string {
		var found []string
		_ = filepath.WalkDir(dir, func(path string, _ os.DirEntry, err error) error {
			if err == nil && path != dir {
				rel, _ := filepath.Rel(dir, path)
				found = append(found, filepath.ToSlash(rel))
			}
			return nil
		})
		return found
	}
	for _, at := range []string{"", RequestsDir} {
		project, elsewhere := t.TempDir(), t.TempDir()
		spark := filepath.Join(project, ".spark")
		target := elsewhere
		if at != "" {
			if err := os.MkdirAll(spark, 0o755); err != nil {
				t.Fatal(err)
			}
		} else {
			target = filepath.Join(elsewhere, "inner")
		}
		// What the member keeps there, and a request the sandbox wrote.
		for _, file := range []string{filepath.Join(target, RequestsDir, "abcdef-123", "args.json"), filepath.Join(target, "abcdef-456", "args.json")} {
			if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte(`["efp","assistant","list"]`), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		before := look(elsewhere)
		link(target, filepath.Join(spark, at))
		err := WriteCommands(spark, nil, "a note")
		if err == nil || !strings.Contains(err.Error(), "is a link or a junction") || strings.Contains(err.Error(), elsewhere) {
			t.Fatalf("%q: commands written through a link: %v", at, err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		(&Runner{Agent: "hand", Folder: spark, Workspace: project, Poll: 20 * time.Millisecond}).Run(ctx)
		cancel()
		if after := look(elsewhere); !slices.Equal(after, before) {
			t.Fatalf("%q: what the link leads to was changed: %v, was %v", at, after, before)
		}
	}
}
