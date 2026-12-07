package hosttools

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Builtin is a command Spark answers itself, with no tool's program: efp app,
// with which an assistant tries the app it makes. It reaches the sandbox the
// same way a tool does, and is listed with the tools.
type Builtin struct {
	Command Command
	Run     func(ctx context.Context, call BuiltinCall) int // the exit code
	// Off, when set and true, takes the command away: it is not listed, and
	// a run of it is refused (efp browser, switched off in Spark's settings).
	Off func() bool
}

// Listed says whether the command is there now.
func (b Builtin) Listed() bool { return b.Off == nil || !b.Off() }

// BuiltinCall is one run of a built-in command.
type BuiltinCall struct {
	Args      []string // as the agent gave them: paths are the sandbox's
	Dir       string   // where it was run, on this computer
	Workspace string   // the project folder on this computer
	Stdin     io.Reader
	Stdout    io.Writer
	Stderr    io.Writer
}

// Host turns a path the agent gave, absolute in /workspace or relative to
// where it was run, into the same place on this computer; a path that leads
// out of the project folder has none.
func (c BuiltinCall) Host(guest string) (string, bool) {
	r := Runner{Workspace: c.Workspace}
	if strings.HasPrefix(guest, "/") {
		return r.hostPath(guest)
	}
	path := filepath.Join(c.Dir, filepath.FromSlash(guest))
	rel, err := filepath.Rel(c.Workspace, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", false
	}
	return path, true
}

// Guest is the path the sandbox sees for a place in the project folder.
func (c BuiltinCall) Guest(host string) string {
	rel, err := filepath.Rel(c.Workspace, host)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return host
	}
	if rel == "." {
		return "/workspace"
	}
	return "/workspace/" + filepath.ToSlash(rel)
}

// dirOf is the directory a request was made in, on this computer: the
// project folder when it was made elsewhere in the sandbox.
func (r *Runner) dirOf(req string) string {
	guestDir, _ := os.ReadFile(filepath.Join(req, "cwd"))
	if mapped, ok := r.hostPath(strings.TrimSpace(string(guestDir))); ok {
		if info, err := os.Stat(mapped); err == nil && info.IsDir() {
			return mapped
		}
	}
	return r.Workspace
}

// runBuiltin carries out a built-in command, and stops it as a tool is
// stopped: when it is interrupted in the sandbox, when nobody waits for it any
// more, and when it runs too long.
func (r *Runner) runBuiltin(ctx context.Context, req string, rec *Record, b Builtin, args []string) (int, string) {
	dir := r.dirOf(req)
	rec.Dir = dir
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
	call := BuiltinCall{Args: args, Dir: dir, Workspace: r.Workspace, Stdout: out, Stderr: errOut}
	if in, err := os.Open(filepath.Join(req, "stdin")); err == nil {
		defer in.Close()
		call.Stdin = in
	}

	running, stop := context.WithCancel(ctx)
	defer stop()
	done := make(chan int, 1)
	go func() { done <- b.Run(running, call) }()
	deadline := time.NewTimer(r.timeout())
	defer deadline.Stop()
	look := time.NewTicker(r.poll())
	defer look.Stop()
	waiting := pulse{path: filepath.Join(req, "alive")}
	end := func(code int, why string) (int, string) {
		stop()
		<-done
		fmt.Fprintf(errOut, "efp: %s\n", why)
		return code, why
	}
	for {
		select {
		case code := <-done:
			return code, ""
		case <-ctx.Done():
			return end(ExitCancelled, "stopped: the agent was disconnected from Spark")
		case <-deadline.C:
			return end(ExitTimedOut, fmt.Sprintf("stopped: %s ran longer than %s", rec.Tool, r.timeout()))
		case <-look.C:
			if _, err := os.Stat(filepath.Join(req, "cancel")); err == nil {
				return end(ExitCancelled, "stopped: the command was interrupted")
			}
			if waiting.quietFor() > r.silence() {
				return end(ExitCancelled, "stopped: the command that asked for it is gone")
			}
		}
	}
}
