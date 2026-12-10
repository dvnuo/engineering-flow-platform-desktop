package mocklor

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// A real OpenCode in place of the stand-in for one.
//
// With MOCKLOR_OPENCODE naming an opencode program on this machine, a
// sandbox's server is that program, started in the sandbox's project folder
// as Spark's own script starts it in a sandbox (internal/chat/hub.go): the
// commands of Spark's tools first on its PATH, and the configuration Spark
// wrote into the project folder, with /workspace read as that folder. The
// rest of lor stays imitated. What runs then is Spark against the OpenCode it
// is used with, and the commands of its tools as an assistant runs them; only
// the sandbox around it is missing, so an assistant's shell is this machine's.
//
// MOCKLOR_OPENCODE_CONFIG names a JSON file that is laid over that
// configuration: the model provider, the model, what the assistant may do.
// The server keeps its data, configuration and state in folders of its own
// under MOCKLOR_HOME, one set for each sandbox as each sandbox has its own,
// so nothing of an OpenCode the person uses on this machine is read or
// written. A key for a model therefore comes from that file or from the
// environment. For a provider that is signed in to and has no key (a ChatGPT
// subscription), MOCKLOR_OPENCODE_AUTH names the file `opencode auth login`
// wrote (auth.json in OpenCode's data folder): every server gets a copy.
// What the servers download is kept in MOCKLOR_OPENCODE_CACHE when that
// names a folder, and otherwise under MOCKLOR_HOME. A
// server is offered no skills of other agents' folders (.claude/skills,
// .agents/skills), in the home folder or in the project. Spark's own script
// does not ask for that, and a sandbox's OpenCode offers those of the
// project: in the skills it offers, this is where a server here differs.

func realOpenCode() string { return os.Getenv("MOCKLOR_OPENCODE") }

// serveReal runs a real `opencode serve` for a sandbox until it ends.
func serveReal(program, name, workspace string, stderr io.Writer) int {
	fail := func(err error) int {
		fmt.Fprintln(stderr, "opencode serve:", err)
		return 1
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fail(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close() // free for the server that is started next

	folder := filepath.Join(workspace, ".spark")
	config, err := realConfig(folder, workspace)
	if err != nil {
		return fail(err)
	}
	// MOCKLOR_OPENCODE_HIDE names paths in the project folder, apart by the
	// list separator, that are taken away just before the server starts: a
	// test has the server miss something that Spark saw there.
	for _, rel := range filepath.SplitList(os.Getenv("MOCKLOR_OPENCODE_HIDE")) {
		if err := os.RemoveAll(filepath.Join(workspace, filepath.FromSlash(rel))); err != nil {
			return fail(err)
		}
	}
	own := filepath.Join(home(), name+".opencode")
	// What it downloads, ripgrep and what it runs a model provider with, is
	// the same for every sandbox. MOCKLOR_OPENCODE_CACHE names a folder for it
	// that outlasts MOCKLOR_HOME, so that it is downloaded once for many runs.
	cache := os.Getenv("MOCKLOR_OPENCODE_CACHE")
	if cache == "" {
		cache = filepath.Join(home(), "opencode-cache")
	}
	if from := os.Getenv("MOCKLOR_OPENCODE_AUTH"); from != "" {
		if err := signIn(from, filepath.Join(own, "data")); err != nil {
			return fail(err)
		}
	}
	env := setEnv(os.Environ(), map[string]string{
		"PATH":                          filepath.Join(folder, "bin") + string(os.PathListSeparator) + os.Getenv("PATH"),
		"EFP_DESKTOP_HOME":              folder, // where the tools' commands find Spark (internal/hosttools/shim.go)
		"OPENCODE_CONFIG_CONTENT":       string(config),
		"OPENCODE_DISABLE_AUTOUPDATE":   "true",
		"OPENCODE_DISABLE_LSP_DOWNLOAD": "true",
		"XDG_DATA_HOME":                 filepath.Join(own, "data"),
		"XDG_CONFIG_HOME":               filepath.Join(own, "config"),
		"XDG_STATE_HOME":                filepath.Join(own, "state"),
		"XDG_CACHE_HOME":                cache,
		// No skills from other agents' folders (.claude/skills and
		// .agents/skills) of this machine's home folder, which may be the
		// person's own: a model is sent the name and description of every
		// skill on offer. It hides those of the project too, which Spark's
		// own script does not.
		"OPENCODE_DISABLE_EXTERNAL_SKILLS": "true",
	})

	cmd := exec.Command(program, "serve", "--hostname", "127.0.0.1", "--port", strconv.Itoa(port))
	cmd.Dir, cmd.Env = workspace, env
	cmd.Stdout, cmd.Stderr = stderr, stderr
	apart(cmd)
	// The thread that starts it is kept: where the server is made to end with
	// this process, it ends with the thread that started it.
	runtime.LockOSThread()
	if err := cmd.Start(); err != nil {
		return fail(err)
	}
	unlock := lockState()
	st := load()
	sb := st.Sandboxes[name]
	if sb == nil {
		unlock()
		_ = cmd.Process.Kill()
		return 1
	}
	sb.Port = port
	err = st.save()
	unlock()
	if err != nil {
		_ = cmd.Process.Kill()
		return fail(err)
	}
	// The server's own process is the one to stop: it outlives a plain request to end.
	_ = os.WriteFile(filepath.Join(home(), name+".pid"), []byte(strconv.Itoa(cmd.Process.Pid)), 0o600)
	_ = cmd.Wait()
	return 0
}

// signIn gives a server the sign-in of an OpenCode on this machine, in the
// data folder it is started with. It is a copy, as each sandbox has its own:
// a server that renews the sign-in does not renew it for the others, so a
// run has to end before the sign-in does. It is a file and not a variable of
// the environment, which every command an assistant runs would be given.
func signIn(from, data string) error {
	content, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	dir := filepath.Join(data, "opencode")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "auth.json"), content, 0o600)
}

// realConfig is the configuration Spark wrote for the server, as a server on
// this machine can read it: a path of the sandbox is the same place in the
// project folder. MOCKLOR_OPENCODE_CONFIG is laid over it.
func realConfig(folder, workspace string) ([]byte, error) {
	config := map[string]any{}
	if data, err := os.ReadFile(filepath.Join(folder, "opencode.json")); err == nil {
		if err := json.Unmarshal(data, &config); err != nil {
			return nil, fmt.Errorf("the configuration Spark wrote: %w", err)
		}
	}
	config, _ = onHost(config, workspace).(map[string]any)
	if path := os.Getenv("MOCKLOR_OPENCODE_CONFIG"); path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		over := map[string]any{}
		if err := json.Unmarshal(data, &over); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		layOver(config, over)
	}
	return json.Marshal(config)
}

// onHost rewrites every path of the sandbox in a configuration.
func onHost(value any, workspace string) any {
	switch v := value.(type) {
	case string:
		if v == "/workspace" || strings.HasPrefix(v, "/workspace/") {
			return filepath.Join(workspace, filepath.FromSlash(strings.TrimPrefix(v, "/workspace")))
		}
	case []any:
		for i := range v {
			v[i] = onHost(v[i], workspace)
		}
	case map[string]any:
		for key := range v {
			v[key] = onHost(v[key], workspace)
		}
	}
	return value
}

// layOver puts over's values into under. A list of over's follows the list
// it meets, so that instructions given this way are read after Spark's.
func layOver(under, over map[string]any) {
	for key, value := range over {
		switch v := value.(type) {
		case map[string]any:
			if below, ok := under[key].(map[string]any); ok {
				layOver(below, v)
				continue
			}
		case []any:
			if below, ok := under[key].([]any); ok {
				under[key] = append(below, v...)
				continue
			}
		}
		under[key] = value
	}
}

func setEnv(env []string, set map[string]string) []string {
	out := make([]string, 0, len(env)+len(set))
	for _, entry := range env {
		key, _, _ := strings.Cut(entry, "=")
		if _, replaced := set[key]; !replaced {
			out = append(out, entry)
		}
	}
	for key, value := range set {
		out = append(out, key+"="+value)
	}
	return out
}

// Reap ends the servers that were started for the sandboxes kept in home and
// are still running: a real OpenCode is a process of its own, which is left
// behind when the lor command that started it is ended first.
func Reap(home string) {
	paths, _ := filepath.Glob(filepath.Join(home, "*.pid"))
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if pid, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil && pid > 0 {
			if process, err := os.FindProcess(pid); err == nil {
				_ = process.Kill()
			}
		}
		_ = os.Remove(path)
	}
}
