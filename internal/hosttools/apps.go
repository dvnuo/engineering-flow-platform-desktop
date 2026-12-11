package hosttools

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Spark apps are pages that run inside Spark, on the member's own computer;
// the Portal's side of them is internal/portalapi. This is the one way an app
// reaches past its own pages to the member's tools: RunConnector.

// ConnectorRun is one run of a connector's tool for an app.
type ConnectorRun struct {
	App       string // the app's name, for the log
	Connector string // the connector, whose tool of the same name runs
	// Tool is another tool of the connector's to run in place of that one
	// (the AWS connector's aws-auth); "" for the connector's own.
	Tool string
	Args []string // the tool's arguments
	// PathsChecked says the caller held the arguments to the tool's own rules,
	// which keep it to no file outside the app's folders (apps/aws.go): they
	// are not read as paths, so that text such as /aws/service/... stays text.
	PathsChecked bool
	Stdin        string // what the tool reads, when it reads anything
	Dir          string // the folder it runs in: the app's own, empty but for what the app put there
	// Allowed are the folders a path among the arguments may lead into: Dir
	// and the folders the member picked for the app. Any other path is refused.
	Allowed   []string
	Timeout   time.Duration // 5 minutes when zero
	MaxOutput int           // bytes of output and of errors each; 4 MiB when zero
}

// appTools are the tools an app runs besides a connector's own: the AWS
// connector's sign-in.
var appTools = map[string][]string{awsConnector: {awsAuthTool}}

// ConnectorResult is what the tool printed and how it ended.
type ConnectorResult struct {
	Out       string `json:"out"`
	Err       string `json:"err"`
	Exit      int    `json:"exit"`
	Truncated bool   `json:"truncated"` // it printed more than an app is given
	logID     string // the log of a run that failed (runlog.go); "" for none
	// keepFailed keeps the log of a run that answered well but is taken for a
	// failure all the same (a card's Test), with the reason; it gives its id.
	keepFailed func(why string) string
}

// capped keeps the first max bytes written to it and counts the rest.
type capped struct {
	buf  bytes.Buffer
	max  int
	over bool
}

func (c *capped) Write(p []byte) (int, error) {
	if room := c.max - c.buf.Len(); room > 0 {
		if len(p) > room {
			c.buf.Write(p[:room])
			c.over = true
		} else {
			c.buf.Write(p)
		}
	} else if len(p) > 0 {
		c.over = true
	}
	return len(p), nil
}

// RunConnector runs the main tool of one of the member's connectors for an
// app, the way an agent's request runs it (Lookup), with an app's limits: no
// hidden tool, nothing but the tool named after the connector, every argument
// read as a path that must stay inside the allowed folders, the output kept
// in memory and capped, and a shorter time limit. Every run is logged.
func (m *Manager) RunConnector(ctx context.Context, run ConnectorRun) (ConnectorResult, error) {
	tool := run.Connector
	if run.Tool != "" && run.Tool != run.Connector {
		tool = run.Tool
		if !slices.Contains(appTools[run.Connector], tool) {
			return ConnectorResult{}, fmt.Errorf("%s is not a tool an app runs", tool)
		}
	}
	if !safeName(run.Connector) || !safeName(tool) || !m.connectorOffers(run.Connector, tool) {
		return ConnectorResult{}, fmt.Errorf("%s is not a connector an app can use", tool)
	}
	// What is never run for an assistant is not run for an app either.
	if why := refusedCommand(tool, run.Args); why != "" {
		return ConnectorResult{}, errors.New(why)
	}
	if run.Dir == "" {
		return ConnectorResult{}, errors.New("the app has no folder to run the tool in")
	}
	if !run.PathsChecked {
		if place := pathOutside(run.Args, run.Dir, run.Allowed); place != "" {
			return ConnectorResult{}, fmt.Errorf("%q leads outside the folders this app may use; put the text in the tool's input instead", place)
		}
	}
	launch, err := m.Lookup(tool)
	if err != nil {
		return ConnectorResult{}, err
	}
	if launch.Cleanup != nil {
		defer launch.Cleanup()
	}
	timeout := run.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	limit := run.MaxOutput
	if limit <= 0 {
		limit = 4 << 20
	}
	rec := Record{Time: time.Now(), Agent: "app:" + run.App, Tool: tool, Args: clip(run.Args), Dir: run.Dir, hide: launch.Hide}
	started := time.Now()
	defer func() {
		rec.Millis = time.Since(started).Milliseconds()
		m.Log(rec)
	}()
	return captured(ctx, launch, tool, run.Args, run.Dir, run.Stdin, timeout, limit, &rec)
}

// captured runs a tool for an app: its output kept in memory and capped, and
// stopped when the app gives up or the time is up. rec learns how it ended.
func captured(ctx context.Context, launch Launch, tool string, args []string, dir, stdin string,
	timeout time.Duration, limit int, rec *Record) (ran ConnectorResult, err error) {
	out := &capped{max: limit}
	errOut := &capped{max: limit}
	// A run that fails leaves its whole output on this computer (runlog.go).
	pid := 0
	defer func() { ran.logID, ran.keepFailed = launch.keepCaptured(tool, args, dir, rec, out, errOut, pid) }()
	cmd := exec.Command(launch.Path, args...)
	cmd.Dir, cmd.Env = dir, launch.Env
	// The proxy's password is taken out before anything is kept (redact.go).
	flush := redacted(cmd, launch, out, errOut)
	cmd.Stdin = strings.NewReader(stdin)
	proc, err := start(cmd, nil)
	if err != nil {
		rec.Exit, rec.Note = ExitRefused, "could not be started: "+err.Error()
		return ConnectorResult{}, fmt.Errorf("%s could not be started: %w", tool, err)
	}
	defer proc.release()
	pid = cmd.Process.Pid
	done := make(chan error, 1)
	go func() { done <- exitOf(cmd, cmd.Wait()) }()
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	result := func(exit int) ConnectorResult {
		flush()
		rec.Exit = exit
		return ConnectorResult{Out: out.buf.String(), Err: errOut.buf.String(), Exit: exit, Truncated: out.over || errOut.over}
	}
	select {
	case err := <-done:
		var exit *exec.ExitError
		switch {
		case err == nil:
			return result(0), nil
		case errors.As(err, &exit):
			return result(exit.ExitCode()), nil
		default:
			rec.Note = err.Error()
			return result(1), nil
		}
	case <-ctx.Done():
		proc.kill()
		<-done
		rec.Note = "stopped: the app was closed"
		return result(ExitCancelled), nil
	case <-deadline.C:
		proc.kill()
		<-done
		rec.Note = fmt.Sprintf("stopped: %s ran longer than %s", tool, timeout)
		return result(ExitTimedOut), nil
	}
}

// connectorOffers says whether the member's profile has a connector of this
// id that offers a shown tool of that name.
func (m *Manager) connectorOffers(id, tool string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.profile == nil {
		return false
	}
	for _, c := range m.profile.Connectors {
		if c.ID != id {
			continue
		}
		for _, t := range m.offered(c) {
			if t.Name == tool && !t.Hidden {
				return true
			}
		}
	}
	return false
}

// pathOutside names the first argument that, read as a path from dir, leads
// outside every allowed folder, or "" when there is none. As for gh
// ghOutside), every argument is read as a path, so that no option of a tool
// that takes a file can reach one the member did not give the app; text that
// is not a path stays inside dir and is no path at all. The value of an option
// (--option=value, -ovalue) and what follows an @ count as paths too (argPaths).
func pathOutside(args []string, dir string, allowed []string) string {
	for _, arg := range args {
		for _, c := range argPaths(arg) {
			if c == "" {
				continue
			}
			place := ghPlace(c, dir)
			inside := false
			for _, folder := range allowed {
				if folder != "" && within(place, filepath.Clean(folder)) {
					inside = true
					break
				}
			}
			if !inside {
				return arg
			}
		}
	}
	return ""
}
