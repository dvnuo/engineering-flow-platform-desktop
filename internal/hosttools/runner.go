package hosttools

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"engineering-flow-platform-spark/internal/attach"
)

// Exit codes the app itself answers with, next to whatever a tool returns.
const (
	ExitTimedOut  = 124 // the tool ran longer than the app lets one run
	ExitRefused   = 126 // the tool is not switched on, not installed, or could not be started
	ExitCancelled = 130 // the command was interrupted in the sandbox, or the agent disconnected
)

// Launch is how to start a tool right now.
type Launch struct {
	Path string   // the executable
	Env  []string // the whole environment of the process
	// facts is what the log of a failed run says besides its output
	// (runlog.go); nil keeps no log.
	facts *runFacts
	// Cleanup, when set, removes what was made for this one run once it has
	// ended (gh's sign-in).
	Cleanup func()
	// Hold, when set, keeps what the tool leaves running for the agent after
	// a command (mobile-auto's helpers) until the connector's settings change,
	// it is switched off, or the member signs out.
	Hold *holder
	// Prepare, when set, is run with the tool's arguments before it starts
	// (mobile-auto: the member's Appium, for a phone on this computer). What
	// goes wrong is told on the tool's error output and the tool runs anyway:
	// it says itself what it could not reach.
	Prepare func(ctx context.Context, args []string) error
	// SignIns, when set, is what is known of the sign-ins made with the
	// connector's settings as they are (aws-auth's): it says which sign-in an
	// assistant asks for is not run, and is told how each one ended (signin.go).
	SignIns *signIns
	// Hide are the forms of the proxy's password the tool was given, which
	// are taken out of what it prints (redact.go); empty for none.
	Hide []string
}

// hidingWait is how long a tool that was handed a password may leave its
// output open after it ended (a program it started and left running): its
// output then passes through a redactor, which waits for the end of it.
const hidingWait = 5 * time.Second

// redacted sets cmd's output to stdout and stderr, through redactors when
// the launch hides something; the func passes on what the redactors held
// back, and is called once the tool has ended.
func redacted(cmd *exec.Cmd, launch Launch, stdout, stderr io.Writer) (flush func()) {
	if len(launch.Hide) == 0 {
		cmd.Stdout, cmd.Stderr = stdout, stderr
		return func() {}
	}
	out, errOut := newRedactor(stdout, launch.Hide), newRedactor(stderr, launch.Hide)
	cmd.Stdout, cmd.Stderr = out, errOut
	cmd.WaitDelay = hidingWait
	return func() {
		out.Flush()
		errOut.Flush()
	}
}

// exitOf is how a tool ended, as Wait says it: an output a program it left
// running kept open past hidingWait is no failure of the tool's.
func exitOf(cmd *exec.Cmd, err error) error {
	if errors.Is(err, exec.ErrWaitDelay) && cmd.ProcessState != nil && cmd.ProcessState.Success() {
		return nil
	}
	return err
}

// Record is one line of the log of what was run.
type Record struct {
	Time   time.Time `json:"time"`
	Agent  string    `json:"agent"`
	Tool   string    `json:"tool"`
	Args   []string  `json:"args"`
	Dir    string    `json:"dir"`
	Exit   int       `json:"exit"`
	Millis int64     `json:"ms"`
	Note   string    `json:"note,omitempty"` // why it was refused or ended early

	// hide are the forms of the proxy's password the run was handed
	// (Launch.Hide): they are taken out of the record even when the setting
	// has changed by the time it is written.
	hide []string
}

// Runner answers the requests of one agent.
type Runner struct {
	Agent     string
	Folder    string // the app's folder in the project, <project>/.spark
	Workspace string // the project folder, which the sandbox sees as /workspace

	// Lookup says how to start a tool. Its error is what the agent is told,
	// so it should say what the member can do about it.
	Lookup func(tool string) (Launch, error)
	// Log receives every request once it has ended; nil for none.
	Log func(Record)
	// Builtins are commands Spark answers itself, by name; they come before
	// any tool of the same name and are not logged.
	Builtins map[string]Builtin

	// Limits; zero means the default.
	Poll      time.Duration // how often to look for requests (150 ms)
	Timeout   time.Duration // how long one tool may run (30 minutes)
	MaxOutput int64         // how much one tool may print (16 MiB)
	Linger    time.Duration // how long an answer waits to be collected (1 minute)
	Silence   time.Duration // how long the waiting command may show no sign of life (30 seconds)
}

var requestID = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z-]{5,79}$`)

func (r *Runner) poll() time.Duration {
	if r.Poll > 0 {
		return r.Poll
	}
	return 150 * time.Millisecond
}

func (r *Runner) timeout() time.Duration {
	if r.Timeout > 0 {
		return r.Timeout
	}
	return 30 * time.Minute
}

func (r *Runner) maxOutput() int64 {
	if r.MaxOutput > 0 {
		return r.MaxOutput
	}
	return 16 << 20
}

func (r *Runner) linger() time.Duration {
	if r.Linger > 0 {
		return r.Linger
	}
	return time.Minute
}

func (r *Runner) silence() time.Duration {
	if r.Silence > 0 {
		return r.Silence
	}
	return 30 * time.Second
}

// Run answers requests until ctx ends. Requests that were left in the folder
// before it started are dropped, never run: nobody is waiting for them, and a
// folder that came with a copied project must not start anything.
func (r *Runner) Run(ctx context.Context) {
	dir := filepath.Join(r.Folder, RequestsDir)
	// The sandbox writes .spark and its request folder: one it made a link
	// or a junction leads elsewhere on this computer, and nothing is
	// removed, read or answered there. It is looked at again each time.
	safe := func() bool { return attach.RealFolder(r.Folder) == nil && attach.RealFolder(dir) == nil }
	if safe() {
		_ = os.MkdirAll(dir, 0o755)
		if old, err := os.ReadDir(dir); err == nil && safe() {
			for _, e := range old {
				_ = os.RemoveAll(filepath.Join(dir, e.Name()))
			}
		}
	}

	var running sync.WaitGroup
	defer running.Wait()
	seen := map[string]bool{}
	tick := time.NewTicker(r.poll())
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if !safe() {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		present := map[string]bool{}
		for _, e := range entries {
			id := e.Name()
			if !e.IsDir() || !requestID.MatchString(id) {
				continue // not a request, or one still being written
			}
			present[id] = true
			if seen[id] {
				continue
			}
			seen[id] = true
			running.Add(1)
			go func() {
				defer running.Done()
				r.serve(ctx, filepath.Join(dir, id))
			}()
		}
		for id := range seen {
			if !present[id] {
				delete(seen, id)
			}
		}
	}
}

// serve carries out one request and writes its answer.
func (r *Runner) serve(ctx context.Context, req string) {
	started := time.Now()
	_ = os.WriteFile(filepath.Join(req, "ack"), nil, 0o644)

	rec := Record{Time: started, Agent: r.Agent}
	code, note := r.run(ctx, req, &rec)
	rec.Exit, rec.Note, rec.Millis = code, note, time.Since(started).Milliseconds()
	_, builtin := r.Builtins[rec.Tool]

	// The exit code goes in under its final name in one step: the sandbox
	// takes its presence to mean that the output is complete.
	tmp := filepath.Join(req, "exit.tmp")
	if err := os.WriteFile(tmp, []byte(strconv.Itoa(code)), 0o644); err == nil {
		_ = os.Rename(tmp, filepath.Join(req, "exit"))
	}
	if r.Log != nil && !builtin {
		r.Log(rec)
	}

	// The sandbox removes the folder when it has read the answer. One that
	// is still there later belongs to a command that is gone.
	select {
	case <-ctx.Done():
	case <-time.After(r.linger()):
	}
	_ = os.RemoveAll(req)
}

// refuse answers a request that is not run, in words meant for the agent.
func refuse(req, why string) (int, string) {
	_ = os.WriteFile(filepath.Join(req, "err"), []byte("efp: "+why+"\n"), 0o644)
	return ExitRefused, why
}

func (r *Runner) run(ctx context.Context, req string, rec *Record) (code int, note string) {
	argv, err := readArgs(filepath.Join(req, "argv"))
	if err != nil {
		return refuse(req, "the request could not be read: "+err.Error())
	}
	tool, args := argv[0], argv[1:]
	rec.Tool, rec.Args = tool, clip(args)
	if !safeName(tool) {
		return refuse(req, "not a tool name: "+strconv.Quote(tool))
	}
	if why := refusedCommand(tool, args); why != "" {
		return refuse(req, why)
	}
	if b, ok := r.Builtins[tool]; ok {
		if !b.Listed() {
			return refuse(req, "efp "+tool+" is switched off in Spark's settings")
		}
		return r.runBuiltin(ctx, req, rec, b, args)
	}
	// A sign-in to AWS waits for its turn before anything else, so that it
	// runs with the connector's settings as they are when its turn comes
	// (signin.go).
	asked, signsIn := signInAsked(tool, args)
	if signsIn {
		if asked.format != "" {
			return refuse(req, asked.unknownFormat())
		}
		if code, why := r.awaitSignIn(ctx, req); why != "" {
			_, _ = refuse(req, why)
			return code, why
		}
		defer func() { <-signInTurn }()
	}
	launch, err := r.Lookup(tool)
	if err != nil {
		return refuse(req, err.Error())
	}
	if launch.Cleanup != nil {
		defer launch.Cleanup()
	}
	rec.hide = launch.Hide

	dir := r.dirOf(req)
	rec.Dir = dir
	for i, a := range args {
		args[i] = r.translate(a)
	}
	if tool == ghTool {
		if place := ghOutside(args, dir, r.Workspace); place != "" {
			return refuse(req, "gh reads and writes files in the project folder only, and "+strconv.Quote(place)+
				" leads outside it. Text that starts with / or holds .. can go in a file under /workspace instead (--body-file)")
		}
	}
	if tool == inspectImageTool {
		if place := inspectImageOutside(args, dir, r.Workspace); place != "" {
			return refuse(req, "inspect-image reads and writes files in the project folder only, and "+strconv.Quote(place)+
				" leads outside it. Copy the image into /workspace first")
		}
	}
	if tool == mobileAutoTool {
		if place := mobileAutoOutside(args, dir, r.Workspace); place != "" {
			return refuse(req, "mobile-auto reads and writes files in the project folder only, and "+strconv.Quote(place)+
				" leads outside it. Copy the file into /workspace first, or write under /workspace")
		}
		artifacts, err := r.mobileAutoArtifactsEnv()
		if err != nil {
			return refuse(req, err.Error())
		}
		launch.Env = append(withoutVars(launch.Env, "MOBILE_AUTO_ARTIFACTS_DIR"), artifacts)
	}
	if signsIn && launch.SignIns != nil {
		// It is its turn: a sign-in that was rejected while it waited is known by now.
		if why := launch.SignIns.refusal(asked, time.Now()); why != "" {
			return refuse(req, why)
		}
		// However it ends, what aws-auth has said of it by then is taken note
		// of before the turn goes to the next.
		defer func() { launch.SignIns.learn(readSignIn(asked, printedTo(filepath.Join(req, "out"))), time.Now()) }()
	}

	out, err := os.Create(filepath.Join(req, "out"))
	if err != nil {
		return refuse(req, "the answer could not be written: "+err.Error())
	}
	defer out.Close()
	errOut, err := os.Create(filepath.Join(req, "err"))
	if err != nil {
		return refuse(req, "the answer could not be written: "+err.Error())
	}
	defer errOut.Close()

	if launch.Prepare != nil {
		if err := launch.Prepare(ctx, args); err != nil {
			fmt.Fprintf(errOut, "efp: %v\n", err)
		}
	}
	// A run that fails leaves its whole answer on this computer (runlog.go).
	pid := 0
	defer func() { launch.keepAnswer(req, tool, args, dir, rec, code, note, pid) }()

	cmd := exec.Command(launch.Path, args...)
	cmd.Dir, cmd.Env = dir, launch.Env
	// What the tool prints goes straight into the answer, which the sandbox
	// reads as it grows; through a redactor when it was handed a password.
	flush := redacted(cmd, launch, out, errOut)
	defer flush()
	if in, err := os.Open(filepath.Join(req, "stdin")); err == nil {
		defer in.Close()
		cmd.Stdin = in
	}
	// mobile-auto leaves helpers running for the agent (mobileauto.go).
	proc, err := start(cmd, launch.Hold)
	if err != nil {
		fmt.Fprintf(errOut, "efp: %s could not be started: %v\n", tool, err)
		return ExitRefused, "could not be started: " + err.Error()
	}
	defer proc.release()
	pid = cmd.Process.Pid

	done := make(chan error, 1)
	go func() { done <- exitOf(cmd, cmd.Wait()) }()
	deadline := time.NewTimer(r.timeout())
	defer deadline.Stop()
	look := time.NewTicker(r.poll())
	defer look.Stop()
	waiting := pulse{path: filepath.Join(req, "alive")}

	stop := func(code int, why string) (int, string) {
		proc.kill()
		<-done
		flush()
		fmt.Fprintf(errOut, "efp: %s\n", why)
		return code, why
	}
	for {
		select {
		case err := <-done:
			flush()
			if err != nil && tool == ghTool {
				ghHint(errOut)
			}
			var exit *exec.ExitError
			switch {
			case err == nil:
				return 0, ""
			case errors.As(err, &exit):
				return exit.ExitCode(), ""
			default:
				fmt.Fprintf(errOut, "efp: %v\n", err)
				return 1, err.Error()
			}
		case <-ctx.Done():
			return stop(ExitCancelled, "stopped: the agent was disconnected from Spark")
		case <-deadline.C:
			return stop(ExitTimedOut, fmt.Sprintf("stopped: %s ran longer than %s", tool, r.timeout()))
		case <-look.C:
			if _, err := os.Stat(filepath.Join(req, "cancel")); err == nil {
				return stop(ExitCancelled, "stopped: the command was interrupted")
			}
			if waiting.quietFor() > r.silence() {
				return stop(ExitCancelled, "stopped: the command that asked for it is gone")
			}
			if size(out)+size(errOut) > r.maxOutput() {
				return stop(1, fmt.Sprintf("stopped: %s printed more than %d MiB; narrow the request", tool, r.maxOutput()>>20))
			}
		}
	}
}

// pulse follows the counter the waiting command keeps raising. The counter is
// compared by what it says, not by when it was written: the sandbox's clock
// and the way the shared folder keeps times are not this machine's.
type pulse struct {
	path string
	last string
	at   time.Time // when the counter last changed; zero until it was seen once
}

// quietFor is how long the counter has stood still. A command that never
// wrote one is not judged.
func (p *pulse) quietFor() time.Duration {
	if data, err := os.ReadFile(p.path); err == nil && len(data) > 0 && string(data) != p.last {
		p.last, p.at = string(data), time.Now()
	}
	if p.at.IsZero() {
		return 0
	}
	return time.Since(p.at)
}

func size(f *os.File) int64 {
	info, err := f.Stat()
	if err != nil {
		return 0
	}
	return info.Size()
}

// readArgs reads NUL-terminated arguments; the first is the tool.
func readArgs(path string) ([]string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.Size() > 1<<20 {
		return nil, errors.New("the arguments are longer than 1 MiB")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	data = bytes.TrimSuffix(data, []byte{0})
	if len(data) == 0 {
		return nil, errors.New("no tool was named")
	}
	parts := bytes.Split(data, []byte{0})
	argv := make([]string, len(parts))
	for i, p := range parts {
		argv[i] = string(p)
	}
	return argv, nil
}

// clip keeps the log readable: long arguments and long lists are cut.
func clip(args []string) []string {
	const most, longest = 40, 300
	out := make([]string, 0, min(len(args), most))
	for i, a := range args {
		if i == most {
			out = append(out, fmt.Sprintf("… %d more", len(args)-most))
			break
		}
		if len(a) > longest {
			a = a[:longest] + "…"
		}
		out = append(out, a)
	}
	return out
}

// hostPath turns a path of the sandbox into the same place on this machine.
// Only the project folder is shared, so only paths in /workspace have one;
// a path that climbs out of it has none.
func (r *Runner) hostPath(guest string) (string, bool) {
	const root = "/workspace"
	if guest != root && !strings.HasPrefix(guest, root+"/") {
		return "", false
	}
	rel := strings.TrimPrefix(strings.TrimPrefix(guest, root), "/")
	path := filepath.Join(r.Workspace, filepath.FromSlash(rel))
	inside, err := filepath.Rel(r.Workspace, path)
	if err != nil || inside == ".." || strings.HasPrefix(inside, ".."+string(filepath.Separator)) {
		return "", false
	}
	return path, true
}

// translate rewrites an argument that names a file of the sandbox, alone or
// as the value of an option (--file=/workspace/a.yaml, @/workspace/body.json).
func (r *Runner) translate(arg string) string {
	if path, ok := r.hostPath(arg); ok {
		return path
	}
	if strings.HasPrefix(arg, "@") {
		if path, ok := r.hostPath(arg[1:]); ok {
			return "@" + path
		}
	}
	if i := strings.IndexByte(arg, '='); i > 0 && strings.HasPrefix(arg, "-") {
		if path, ok := r.hostPath(arg[i+1:]); ok {
			return arg[:i+1] + path
		}
	}
	// A field read from a file: gh api -F body=@/workspace/body.md.
	if i := strings.Index(arg, "=@"); i > 0 && !strings.HasPrefix(arg, "-") {
		if path, ok := r.hostPath(arg[i+2:]); ok {
			return arg[:i+2] + path
		}
	}
	return arg
}
