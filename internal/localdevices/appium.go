// Package localdevices runs the member's own Appium for the phones, emulators
// and simulators on this computer, and checks what they need.
//
// mobile-auto drives a device on this computer through Appium, and lists the
// devices with adb and, on a Mac, Xcode's tools. None of these is Spark's to
// hand on: Google's licence keeps adb from being passed on, Xcode comes from
// Apple, and Appium and its drivers are the member's npm install. So Spark
// finds them, says what is missing and how to get it (Check), and runs the
// member's Appium itself: on the loopback address only, on a port of its own,
// started when a command needs it and stopped when Spark quits or no session
// has used it for a while.
package localdevices

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Appium is the member's Appium as Spark runs it.
type Appium struct {
	LogDir string // where its log goes
	// IdleAfter is how long it may go unused, with no session open, before it
	// is stopped; 15 minutes when zero.
	IdleAfter time.Duration
	// Find, when set, finds the program in place of FindAppium (the tests).
	Find func() (Program, error)
	// checkEvery is how often idleness is checked; a minute when zero.
	checkEvery time.Duration

	mu       sync.Mutex
	port     int
	proc     *process
	state    string // stopped, starting, running, failed
	problem  string
	version  string
	program  string
	used     time.Time
	starting chan struct{} // closed when the start under way is over
	watching bool
	stopped  bool // Stop came while a start was under way
	client   *http.Client
}

// Status is what the member is shown of Appium.
type Status struct {
	State   string `json:"state"` // stopped, starting, running or failed
	URL     string `json:"url"`
	Version string `json:"version"`
	Error   string `json:"error"`
	Program string `json:"program"` // what was run
	Log     string `json:"log"`     // its log file
}

const (
	stopped  = "stopped"
	starting = "starting"
	running  = "running"
	failed   = "failed"
)

func (a *Appium) idleAfter() time.Duration {
	if a.IdleAfter > 0 {
		return a.IdleAfter
	}
	return 15 * time.Minute
}

func (a *Appium) http() *http.Client {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.client == nil {
		// Its own address: never through the system's proxy.
		a.client = &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{Proxy: nil}}
	}
	return a.client
}

func (a *Appium) logFile() string { return filepath.Join(a.LogDir, "appium.log") }

// URL is where Appium answers, or will once started: the port is chosen once
// and kept, so what mobile-auto was told stays true.
func (a *Appium) URL() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.urlLocked()
}

func (a *Appium) urlLocked() string {
	if a.port == 0 {
		a.port = freePort()
	}
	return "http://127.0.0.1:" + strconv.Itoa(a.port)
}

// freePort is a port of the loopback address nothing listens on now.
func freePort() int {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return 4723 // Appium's own default
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// Touch marks Appium as used now, so it is not stopped for being idle.
func (a *Appium) Touch() {
	a.mu.Lock()
	a.used = time.Now()
	a.mu.Unlock()
}

// Status says how Appium is.
func (a *Appium) Status() Status {
	a.mu.Lock()
	defer a.mu.Unlock()
	st := Status{State: a.state, Version: a.version, Error: a.problem, Program: a.program, Log: a.logFile()}
	if st.State == "" {
		st.State = stopped
	}
	if a.port != 0 {
		st.URL = "http://127.0.0.1:" + strconv.Itoa(a.port)
	}
	return st
}

// Ensure starts Appium unless it runs, and waits until it answers. It
// returns its address.
func (a *Appium) Ensure(ctx context.Context) (string, error) {
	for {
		a.mu.Lock()
		a.used = time.Now()
		switch a.state {
		case running:
			url := a.urlLocked()
			a.mu.Unlock()
			return url, nil
		case starting:
			wait := a.starting
			a.mu.Unlock()
			select {
			case <-wait:
				continue
			case <-ctx.Done():
				return "", ctx.Err()
			}
		}
		find := a.Find
		if find == nil {
			find = FindAppium
		}
		program, err := find()
		if err != nil {
			a.state, a.problem = failed, err.Error()
			a.mu.Unlock()
			return "", err
		}
		a.state, a.problem, a.program = starting, "", strings.Join(append([]string{program.Path}, program.Args...), " ")
		a.starting = make(chan struct{})
		a.stopped = false
		done := a.starting
		a.mu.Unlock()

		url, err := a.start(ctx, program)
		a.mu.Lock()
		switch {
		case a.stopped:
			// The member stopped it while it started.
			if p := a.proc; p != nil {
				a.proc = nil
				defer p.kill()
			}
			a.state, a.problem, a.stopped = stopped, "", false
			url, err = "", errors.New("Appium was stopped as it started")
		case err != nil:
			a.state, a.problem = failed, err.Error()
		default:
			a.state = running
		}
		close(done)
		if !a.watching {
			a.watching = true
			go a.watch()
		}
		a.mu.Unlock()
		return url, err
	}
}

// start runs Appium and waits for it to answer; a port taken meanwhile by
// another program gets it another one, once.
func (a *Appium) start(ctx context.Context, program Program) (string, error) {
	_ = os.MkdirAll(a.LogDir, 0o700)
	for attempt := 0; ; attempt++ {
		a.mu.Lock()
		url := a.urlLocked()
		port := a.port
		a.mu.Unlock()
		out := &tail{max: 16 << 10}
		cmd := program.Command(context.Background(), "--address", "127.0.0.1", "--port", strconv.Itoa(port),
			"--log-no-colors", "--log", a.logFile())
		cmd.Env = environment(program.Node)
		cmd.Stdout, cmd.Stderr = out, out
		p, err := startProcess(cmd)
		if err != nil {
			return "", fmt.Errorf("Appium could not be started: %w", err)
		}
		exited := make(chan struct{})
		go func() {
			_ = cmd.Wait()
			close(exited)
			a.mu.Lock()
			if a.proc == p {
				a.proc = nil
				if a.state == running {
					a.state, a.problem = stopped, lastLines(out.String(), 3)
				}
			}
			a.mu.Unlock()
		}()
		a.mu.Lock()
		a.proc = p
		halted := a.stopped
		a.mu.Unlock()
		if halted {
			return "", errors.New("Appium was stopped as it started") // Ensure ends it
		}

		version, err := a.waitReady(ctx, url, exited)
		if err == nil {
			a.mu.Lock()
			a.version = version
			a.mu.Unlock()
			return url, nil
		}
		p.kill()
		said := out.String()
		if attempt == 0 && strings.Contains(said, "EADDRINUSE") {
			a.mu.Lock()
			a.port = freePort()
			a.mu.Unlock()
			continue
		}
		if line := lastLines(said, 3); line != "" && !errors.Is(err, context.Canceled) {
			return "", fmt.Errorf("%v: %s", err, line)
		}
		return "", err
	}
}

// waitReady waits for Appium's status to answer, and returns its version.
func (a *Appium) waitReady(ctx context.Context, url string, exited <-chan struct{}) (string, error) {
	deadline := time.NewTimer(90 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(300 * time.Millisecond)
	defer tick.Stop()
	for {
		if version, ok := a.status(ctx, url); ok {
			return version, nil
		}
		select {
		case <-exited:
			return "", errors.New("Appium stopped as it started")
		case <-deadline.C:
			return "", errors.New("Appium did not answer within 90 seconds")
		case <-ctx.Done():
			return "", ctx.Err()
		case <-tick.C:
		}
	}
}

// status asks Appium whether it is ready, and its version.
func (a *Appium) status(ctx context.Context, url string) (string, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url+"/status", nil)
	if err != nil {
		return "", false
	}
	resp, err := a.http().Do(req)
	if err != nil {
		return "", false
	}
	defer resp.Body.Close()
	var body struct {
		Value struct {
			Build struct {
				Version string `json:"version"`
			} `json:"build"`
		} `json:"value"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&body) != nil {
		return "", false
	}
	return body.Value.Build.Version, true
}

// sessions is how many sessions Appium has open, or -1 when it does not say.
func (a *Appium) sessions(url string) int {
	resp, err := a.http().Get(url + "/appium/sessions")
	if err != nil {
		return -1
	}
	defer resp.Body.Close()
	var body struct {
		Value []json.RawMessage `json:"value"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&body) != nil {
		return -1
	}
	return len(body.Value)
}

// watch stops Appium once it has gone unused, with no session open, for
// IdleAfter: it holds memory, and the phones it reached stay as it left them.
func (a *Appium) watch() {
	every := a.checkEvery
	if every <= 0 {
		every = time.Minute
	}
	tick := time.NewTicker(every)
	defer tick.Stop()
	for range tick.C {
		a.mu.Lock()
		idle := a.state == running && time.Since(a.used) > a.idleAfter()
		url := a.urlLocked()
		a.mu.Unlock()
		if !idle {
			continue
		}
		if n := a.sessions(url); n == 0 {
			a.Stop()
		} else if n > 0 {
			a.Touch()
		}
	}
}

// Stop ends Appium and what it started.
func (a *Appium) Stop() {
	a.mu.Lock()
	p := a.proc
	a.proc = nil
	if a.state != starting {
		a.state, a.problem = stopped, ""
	} else {
		a.stopped = true // the start under way ends what it started
	}
	a.mu.Unlock()
	if p != nil {
		p.kill()
	}
}

// tail keeps the last max bytes written to it.
type tail struct {
	mu  sync.Mutex
	buf []byte
	max int
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if over := len(t.buf) - t.max; over > 0 {
		t.buf = t.buf[over:]
	}
	return len(p), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}

// lastLines is the last n lines of what a program said that are not empty.
func lastLines(said string, n int) string {
	var lines []string
	for _, line := range bytes.Split([]byte(strings.ReplaceAll(said, "\r\n", "\n")), []byte("\n")) {
		if s := strings.TrimSpace(string(line)); s != "" {
			lines = append(lines, s)
		}
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, " / ")
}
