// Package mocklor imitates the lor command line closely enough for the app to
// run without Lorica: sandboxes are entries in a file, `lor exec ... curl` is
// carried out against a fake OpenCode server on this machine, and /workspace
// paths map to the sandbox's project folder. The tests use it, and so does the
// app's demo mode. A test that is asked to puts a real OpenCode in the fake
// one's place (real.go).
package mocklor

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"engineering-flow-platform-spark/internal/demo/fakeopencode"
)

type sandbox struct {
	Workspace string `json:"workspace"`
	State     string `json:"state"`
	Port      int    `json:"port"`
}

type state struct {
	Sandboxes map[string]*sandbox `json:"sandboxes"`
}

func home() string {
	if dir := os.Getenv("MOCKLOR_HOME"); dir != "" {
		return dir
	}
	return filepath.Join(os.TempDir(), "spark-mocklor")
}

// lockState keeps the state file to one process from its reading to its
// writing, and returns what lets it go. Processes of the stand-in run at once
// (an agent started in the background while a test makes another), and one
// that read the file before another wrote it would undo that write. A lock
// left by a process killed while it held it is broken after a minute.
func lockState() func() {
	path := filepath.Join(home(), "state.lock")
	if err := os.MkdirAll(home(), 0o700); err != nil {
		return func() {}
	}
	for start := time.Now(); time.Since(start) < 2*time.Minute; time.Sleep(10 * time.Millisecond) {
		if f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600); err == nil {
			_ = f.Close()
			return func() { _ = os.Remove(path) }
		}
		if info, err := os.Stat(path); err == nil && time.Since(info.ModTime()) > time.Minute {
			_ = os.Remove(path)
		}
	}
	return func() {}
}

func load() *state {
	st := &state{Sandboxes: map[string]*sandbox{}}
	for attempt := 0; attempt < 100; attempt++ { // another process may be replacing the file
		data, err := os.ReadFile(filepath.Join(home(), "state.json"))
		if os.IsNotExist(err) {
			return st
		}
		if err == nil && json.Unmarshal(data, st) == nil {
			if st.Sandboxes == nil {
				st.Sandboxes = map[string]*sandbox{}
			}
			return st
		}
		time.Sleep(20 * time.Millisecond)
	}
	return st
}

func (st *state) save() error {
	if err := os.MkdirAll(home(), 0o700); err != nil {
		return err
	}
	data, _ := json.MarshalIndent(st, "", "  ")
	path := filepath.Join(home(), "state.json")
	tmp := path + "." + strconv.Itoa(os.Getpid()) + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	var err error
	for attempt := 0; attempt < 100; attempt++ {
		if err = os.Rename(tmp, path); err == nil {
			return nil
		}
		time.Sleep(20 * time.Millisecond)
	}
	return err
}

// Main runs one lor command and returns its exit code.
func Main(args []string, stdout, stderr io.Writer) int {
	if ms, _ := strconv.Atoi(os.Getenv("MOCKLOR_DELAY_MS")); ms > 0 {
		time.Sleep(time.Duration(ms) * time.Millisecond) // stand-in for lor's own start-up cost
	}
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: lor <command>")
		return 2
	}
	switch args[0] {
	case "--version", "version":
		fmt.Fprintln(stdout, "lor 0.28.0 (demo)")
		return 0
	case "ls":
		return list(args[1:], stdout)
	case "run":
		return run(args[1:], stdout, stderr)
	case "stop":
		return setState(args[1:], "stopped", stderr)
	case "rm":
		return remove(args[1:], stderr)
	case "mount":
		return 0
	case "exec":
		return execIn(args[1:], stdout, stderr)
	}
	fmt.Fprintf(stderr, "lor: unknown command %q\n", args[0])
	return 2
}

func list(args []string, stdout io.Writer) int {
	all := false
	for _, a := range args {
		all = all || a == "-a" || a == "--all"
	}
	st := load()
	var names []string
	for name := range st.Sandboxes {
		names = append(names, name)
	}
	sort.Strings(names)
	fmt.Fprintf(stdout, "%-32s  %-8s  %-9s  %s\n", "NAME", "STATE", "AGENT", "WORKSPACE")
	for _, name := range names {
		sb := st.Sandboxes[name]
		if all || sb.State == "running" {
			fmt.Fprintf(stdout, "%-32s  %-8s  %-9s  %s\n", name, sb.State, "opencode", sb.Workspace)
		}
	}
	return 0
}

// run handles `lor run opencode -w <dir> --name <name> ... -- --version` and
// `lor run <name> -- --version`.
func run(args []string, stdout, stderr io.Writer) int {
	var positional []string
	name, workspace := "", ""
	for i := 0; i < len(args); i++ {
		switch a := args[i]; a {
		case "--":
			i = len(args)
		case "-w", "--workspace":
			i++
			if i < len(args) {
				workspace = args[i]
			}
		case "--name":
			i++
			if i < len(args) {
				name = args[i]
			}
		case "-m", "--memory", "--cpus", "--mount":
			i++
		default:
			positional = append(positional, a)
		}
	}
	// The real lor expects a person at a terminal for `run`. The tests turn
	// this on; the demo does not, because there the stand-in is the app itself,
	// a window program that cannot join a console.
	if os.Getenv("MOCKLOR_NEED_CONSOLE") == "1" && !onConsole() {
		fmt.Fprintln(stderr, "lor: run needs a real console")
		return 69
	}
	if code := startOrMake(name, workspace, positional, stderr); code != 0 {
		return code
	}
	if name != "" && os.Getenv("MOCKLOR_RUN_FAILS") == "1" { // a lor that made the sandbox and then failed, as one whose agent did not come up
		fmt.Fprintln(stderr, "lor: the agent did not start")
		return 1
	}
	return agentScreen(stdout)
}

// startOrMake starts the sandbox `lor run <name>` names, or makes the one
// `lor run opencode -w <dir> --name <name>` does; 0 when it did.
func startOrMake(name, workspace string, positional []string, stderr io.Writer) int {
	defer lockState()()
	st := load()
	if name == "" && len(positional) == 1 { // an existing sandbox, started again
		sb := st.Sandboxes[positional[0]]
		if sb == nil {
			fmt.Fprintf(stderr, "lor: no agent or sandbox named %q\n", positional[0])
			return 1
		}
		sb.State = "running"
		_ = st.save()
		return 0
	}
	if len(positional) != 1 || positional[0] != "opencode" || name == "" || workspace == "" {
		fmt.Fprintln(stderr, "lor: the demo supports `lor run opencode -w <dir> --name <name>`")
		return 2
	}
	if st.Sandboxes[name] != nil {
		fmt.Fprintf(stderr, "lor: sandbox %q already exists\n", name)
		return 1
	}
	if info, err := os.Stat(workspace); err != nil || !info.IsDir() {
		fmt.Fprintf(stderr, "lor: workspace %q is not a folder\n", workspace)
		return 1
	}
	st.Sandboxes[name] = &sandbox{Workspace: workspace, State: "running"}
	if err := st.save(); err != nil {
		fmt.Fprintln(stderr, "lor:", err)
		return 1
	}
	return 0
}

// agentScreen is the agent that `lor run` ends in. Asked for its version it
// prints it and returns; MOCKLOR_RUN_STAYS stands for a lor that opens the
// agent's full screen all the same and stays there until the console closes.
func agentScreen(stdout io.Writer) int {
	if os.Getenv("MOCKLOR_RUN_STAYS") == "1" {
		fmt.Fprintln(stdout, "opencode")
		time.Sleep(time.Hour)
	}
	fmt.Fprintln(stdout, "1.19.3-demo")
	return 0
}

func named(args []string) string {
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			return a
		}
	}
	return ""
}

func setState(args []string, value string, stderr io.Writer) int {
	defer lockState()()
	st := load()
	sb := st.Sandboxes[named(args)]
	if sb == nil {
		fmt.Fprintf(stderr, "lor: no sandbox named %q\n", named(args))
		return 1
	}
	sb.State, sb.Port = value, 0
	_ = st.save()
	return 0
}

func remove(args []string, stderr io.Writer) int {
	defer lockState()()
	st := load()
	name := named(args)
	if st.Sandboxes[name] == nil {
		fmt.Fprintf(stderr, "lor: no sandbox named %q\n", name)
		return 1
	}
	delete(st.Sandboxes, name)
	_ = st.save()
	_ = os.Remove(filepath.Join(home(), name+".conversations.json"))
	return 0
}

// hostPath maps a path inside the sandbox to this machine.
func hostPath(sb *sandbox, guest string) (string, bool) {
	rest, ok := strings.CutPrefix(guest, "/workspace")
	if !ok || (rest != "" && !strings.HasPrefix(rest, "/")) {
		return "", false
	}
	return filepath.Join(sb.Workspace, filepath.FromSlash(rest)), true
}

func execIn(args []string, stdout, stderr io.Writer) int {
	name, argv := "", []string(nil)
	for i, a := range args {
		if a == "--" {
			argv = args[i+1:]
			break
		}
		if !strings.HasPrefix(a, "-") && name == "" {
			name = a
		}
	}
	sb, code := wake(name, stderr)
	if sb == nil {
		return code
	}
	if len(argv) == 0 {
		fmt.Fprintln(stderr, "lor: exec needs a command after --")
		return 2
	}
	switch argv[0] {
	case "true":
		return 0
	case "cat":
		for _, guest := range argv[1:] {
			path, ok := hostPath(sb, guest)
			if !ok {
				fmt.Fprintf(stderr, "cat: %s: No such file or directory\n", guest)
				return 1
			}
			data, err := os.ReadFile(path)
			if err != nil {
				fmt.Fprintf(stderr, "cat: %s: No such file or directory\n", guest)
				return 1
			}
			_, _ = stdout.Write(data)
		}
		return 0
	case "bash":
		if cols, rows, inbox, ok := helperArgs(argv); ok {
			return terminal(name, sb, cols, rows, inbox, stdout)
		}
		if len(argv) > 0 && strings.HasSuffix(argv[len(argv)-1], "/serve.sh") {
			return serve(name, sb.Workspace, stderr)
		}
		// The script that stops the running server.
		if len(argv) == 3 && argv[1] == "-c" && strings.Contains(argv[2], "spark-serve.pid") {
			if data, err := os.ReadFile(filepath.Join(home(), name+".pid")); err == nil {
				if pid, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil {
					if process, err := os.FindProcess(pid); err == nil {
						_ = process.Kill()
					}
				}
				_ = os.Remove(filepath.Join(home(), name+".pid"))
			}
			return 0
		}
	case "curl":
		return curl(sb, argv[1:], stdout, stderr)
	}
	fmt.Fprintf(stderr, "bash: %s: command not found (demo sandbox)\n", argv[0])
	return 127
}

// wake is the sandbox called name, started when it is stopped, as exec
// starts one; nil and the exit code when there is none or it stays stopped.
func wake(name string, stderr io.Writer) (*sandbox, int) {
	defer lockState()()
	st := load()
	sb := st.Sandboxes[name]
	if sb == nil {
		fmt.Fprintf(stderr, "lor: no sandbox named %q\n", name)
		return nil, 1
	}
	if sb.State != "running" {
		if os.Getenv("MOCKLOR_EXEC_NO_WAKE") == "1" { // a lor whose exec leaves a stopped sandbox stopped
			fmt.Fprintf(stderr, "lor: sandbox %q is not running\n", name)
			return nil, 69
		}
		sb.State = "running" // exec wakes a stopped sandbox
		_ = st.save()
	}
	return sb, 0
}

// serve is the fake `opencode serve`: it runs until this process is killed.
// Asked to, it is a real one (real.go).
func serve(name, workspace string, stderr io.Writer) int {
	if program := realOpenCode(); program != "" {
		return serveReal(program, name, workspace, stderr)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fmt.Fprintln(stderr, "opencode serve:", err)
		return 1
	}
	unlock := lockState()
	st := load()
	sb := st.Sandboxes[name]
	if sb == nil {
		unlock()
		return 1
	}
	sb.Port = listener.Addr().(*net.TCPAddr).Port
	err = st.save()
	unlock()
	if err != nil {
		fmt.Fprintln(stderr, "opencode serve:", err)
		return 1
	}
	_ = os.WriteFile(filepath.Join(home(), name+".pid"), []byte(strconv.Itoa(os.Getpid())), 0o600)
	server := fakeopencode.New()
	server.StatePath = filepath.Join(home(), name+".conversations.json")
	server.HostFolder = filepath.Join(workspace, ".spark")
	server.NoRules = os.Getenv("MOCKLOR_NO_RULES") == "1"
	if asks := os.Getenv("MOCKLOR_BASE_ASKS"); asks != "" {
		server.BaseAsks = strings.Split(asks, ",")
	}
	if ms, _ := strconv.Atoi(os.Getenv("MOCKLOR_PACE_MS")); ms > 0 {
		server.Pace = time.Duration(ms) * time.Millisecond
	}
	server.Load()
	fmt.Fprintln(stderr, "opencode server listening on http://127.0.0.1:4096")
	_ = http.Serve(listener, server)
	return 0
}

// curl carries out the subset of curl the app uses.
func curl(sb *sandbox, args []string, stdout, stderr io.Writer) int {
	method, url, bodyRef, format := "GET", "", "", ""
	stream := false
	headers := http.Header{}
	maxTime := 0
	for i := 0; i < len(args); i++ {
		next := func() string {
			i++
			if i < len(args) {
				return args[i]
			}
			return ""
		}
		switch a := args[i]; a {
		case "-sS", "-s", "-S":
		case "-N":
			stream = true
		case "--noproxy":
			next()
		case "--max-time":
			maxTime, _ = strconv.Atoi(next())
		case "-X":
			method = next()
		case "-H":
			if key, value, ok := strings.Cut(next(), ":"); ok {
				headers.Set(strings.TrimSpace(key), strings.TrimSpace(value))
			}
		case "--data-binary":
			bodyRef = next()
		case "-w":
			format = next()
		default:
			url = a
		}
	}
	rest, ok := strings.CutPrefix(url, "http://127.0.0.1:4096")
	// MOCKLOR_CURL_FAILS names requests that time out, as "GET /session/status"
	// separated by commas, the path without its query: a server, or a lor,
	// that does not answer one request in time.
	if path, _, _ := strings.Cut(rest, "?"); ok && os.Getenv("MOCKLOR_CURL_FAILS") != "" {
		for _, failing := range strings.Split(os.Getenv("MOCKLOR_CURL_FAILS"), ",") {
			if strings.TrimSpace(failing) == method+" "+path {
				fmt.Fprintln(stderr, "curl: (28) Operation timed out")
				return 28
			}
		}
	}
	// MOCKLOR_CURL_HANGS names requests, as MOCKLOR_CURL_FAILS does, that
	// get no answer: curl waits out its --max-time (a minute without one), or
	// until it is stopped, and then times out.
	if path, _, _ := strings.Cut(rest, "?"); ok && os.Getenv("MOCKLOR_CURL_HANGS") != "" {
		for _, hanging := range strings.Split(os.Getenv("MOCKLOR_CURL_HANGS"), ",") {
			if strings.TrimSpace(hanging) == method+" "+path {
				wait := time.Minute
				if maxTime > 0 {
					wait = time.Duration(maxTime) * time.Second
				}
				time.Sleep(wait)
				fmt.Fprintln(stderr, "curl: (28) Operation timed out")
				return 28
			}
		}
	}
	if !ok || sb.Port == 0 {
		fmt.Fprintln(stderr, "curl: (7) Failed to connect to 127.0.0.1 port 4096: Connection refused")
		return 7
	}
	if part := os.Getenv("MOCKLOR_CURL_FAILS"); part != "" && method == "GET" && strings.Contains(rest, part) {
		// A sandbox that does not answer one request: it times out.
		fmt.Fprintln(stderr, "curl: (28) Operation timed out after 60000 milliseconds with 0 bytes received")
		return 28
	}
	var body io.Reader
	if bodyRef != "" {
		path, ok := hostPath(sb, strings.TrimPrefix(bodyRef, "@"))
		if !ok {
			fmt.Fprintf(stderr, "curl: (26) Failed to open %s\n", bodyRef)
			return 26
		}
		data, err := os.ReadFile(path)
		if err != nil {
			fmt.Fprintf(stderr, "curl: (26) Failed to open %s\n", bodyRef)
			return 26
		}
		body = strings.NewReader(string(data))
	}
	req, err := http.NewRequest(method, "http://127.0.0.1:"+strconv.Itoa(sb.Port)+rest, body)
	if err != nil {
		fmt.Fprintln(stderr, "curl: (3)", err)
		return 3
	}
	headers.Del("Content-Length")
	req.Header = headers
	client := &http.Client{}
	if maxTime > 0 && !stream {
		client.Timeout = time.Duration(maxTime) * time.Second
	}
	resp, err := client.Do(req)
	if err != nil {
		if strings.Contains(err.Error(), "refused") || strings.Contains(err.Error(), "connectex") {
			fmt.Fprintln(stderr, "curl: (7) Failed to connect to 127.0.0.1 port 4096: Connection refused")
			return 7
		}
		fmt.Fprintln(stderr, "curl: (28)", err)
		return 28
	}
	defer resp.Body.Close()
	if stream && os.Getenv("MOCKLOR_HOLD_STREAM") == "1" {
		// A lor that does not pass output through until the program ends.
		_, _ = io.Copy(io.Discard, resp.Body)
		return 0
	}
	buf := make([]byte, 32<<10)
	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := stdout.Write(buf[:n]); werr != nil {
				return 23
			}
		}
		if err != nil {
			break
		}
	}
	if format != "" {
		format = strings.ReplaceAll(format, `\n`, "\n")
		format = strings.ReplaceAll(format, "%{http_code}", strconv.Itoa(resp.StatusCode))
		fmt.Fprint(stdout, format)
	}
	return 0
}
