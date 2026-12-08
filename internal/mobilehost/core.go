// Package mobilehost runs what the Mobile tab needs on this computer:
// mobile-auto's recording core (`mobile-auto record serve`), which starts and
// holds a device, records what the member does to it through the Appium
// Inspector, compiles recordings into test scripts and replays them; and a
// server on the loopback address that serves the Inspector, bundled with
// Spark, and passes its WebDriver calls on to the core.
//
// The core listens on the loopback address and answers only a caller that
// shows the key Spark gave it when it started; Spark's Go side is its only
// caller. The Inspector page never sees the key: the loopback server adds it.
package mobilehost

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Protocol is the version of record serve's protocol Spark speaks.
const Protocol = 1

// Process is a started program: hosttools.Background.
type Process interface {
	Done() <-chan struct{}
	Stop()
}

// Core is mobile-auto's recording core as Spark runs it: started when the
// Mobile tab first needs it, shared by every assistant, ended when Spark
// quits or the BrowserStack connector's settings change (its holder).
type Core struct {
	// Start starts mobile-auto with these arguments and extra variables;
	// setup is given the command first, to attach its input and output.
	Start func(args, env []string, setup func(*exec.Cmd) error) (Process, error)
	// Dir is a folder of Spark's own, readable by the member alone, for the
	// file that hands the core its key.
	Dir string
	// Env is added to the core's environment (where it keeps artifacts).
	Env []string

	mu       sync.Mutex
	proc     Process
	stdin    io.Closer
	addr     string
	key      string
	said     *tail
	starting chan struct{}
	client   *http.Client
}

// Problem is what the core said went wrong with a call.
type Problem struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Hint    string `json:"hint,omitempty"`
}

// Answer is the core's answer to a call: its data, or what went wrong.
type Answer struct {
	OK    bool            `json:"ok"`
	Data  json.RawMessage `json:"data,omitempty"`
	Error *Problem        `json:"error,omitempty"`
	// Job is the job the core runs the command as: one that has not ended
	// within the wait is answered with it alone (Run waits it out).
	Job *Job `json:"job,omitempty"`
}

// Job is a command the core runs on its own, as job.wait reports it.
type Job struct {
	ID       string          `json:"id"`
	State    string          `json:"state"` // running, done, failed or stopped
	Progress json.RawMessage `json:"progress,omitempty"`
}

func (c *Core) http() *http.Client {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.client == nil {
		c.client = &http.Client{Transport: &http.Transport{Proxy: nil}} // its own address: never through a proxy
	}
	return c.client
}

// running is the core's address and key while it runs.
func (c *Core) running() (addr, key string, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.proc == nil {
		return "", "", false
	}
	select {
	case <-c.proc.Done():
		c.proc = nil
		return "", "", false
	default:
		return c.addr, c.key, true
	}
}

// ensure starts the core unless it runs, and returns its address and key.
func (c *Core) ensure(ctx context.Context) (string, string, error) {
	for {
		if addr, key, ok := c.running(); ok {
			return addr, key, nil
		}
		c.mu.Lock()
		if c.starting != nil {
			wait := c.starting
			c.mu.Unlock()
			select {
			case <-wait:
				continue
			case <-ctx.Done():
				return "", "", ctx.Err()
			}
		}
		done := make(chan struct{})
		c.starting = done
		c.mu.Unlock()

		addr, key, proc, stdin, said, err := c.launch(ctx)
		c.mu.Lock()
		c.starting = nil
		if err == nil {
			c.proc, c.stdin, c.addr, c.key, c.said = proc, stdin, addr, key, said
		}
		c.mu.Unlock()
		close(done)
		return addr, key, err
	}
}

// launch starts the core and waits for the line that says where it listens.
func (c *Core) launch(ctx context.Context) (string, string, Process, io.Closer, *tail, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", "", nil, nil, nil, err
	}
	key := hex.EncodeToString(raw)
	if err := os.MkdirAll(c.Dir, 0o700); err != nil {
		return "", "", nil, nil, nil, err
	}
	keyFile := filepath.Join(c.Dir, "record-serve.key")
	if err := os.WriteFile(keyFile, []byte(key+"\n"), 0o600); err != nil {
		return "", "", nil, nil, nil, err
	}
	// The core reads it as it starts; it is not left lying about.
	defer os.Remove(keyFile)

	said := &tail{max: 32 << 10}
	var stdin io.WriteCloser
	var stdout io.ReadCloser
	proc, err := c.Start([]string{"record", "serve", "--key-file", keyFile, "--listen", "127.0.0.1:0", "--json"}, c.Env,
		func(cmd *exec.Cmd) error {
			var err error
			if stdin, err = cmd.StdinPipe(); err != nil {
				return err
			}
			if stdout, err = cmd.StdoutPipe(); err != nil {
				return err
			}
			cmd.Stderr = said
			return nil
		})
	if err != nil {
		return "", "", nil, nil, nil, err
	}
	lines := make(chan []byte, 1)
	go func() {
		scan := bufio.NewScanner(stdout)
		scan.Buffer(make([]byte, 64<<10), 1<<20)
		first := true
		for scan.Scan() {
			if first {
				line := append([]byte{}, scan.Bytes()...)
				if bytes.HasPrefix(bytes.TrimSpace(line), []byte("{")) {
					first = false
					lines <- line
					continue
				}
			}
			_, _ = said.Write(append(scan.Bytes(), '\n'))
		}
		close(lines)
	}()
	fail := func(err error) (string, string, Process, io.Closer, *tail, error) {
		_ = stdin.Close()
		proc.Stop()
		return "", "", nil, nil, nil, err
	}
	timer := time.NewTimer(45 * time.Second)
	defer timer.Stop()
	select {
	case line, ok := <-lines:
		if !ok {
			<-proc.Done()
			return fail(c.why("mobile-auto's recording core stopped as it started", said))
		}
		addr, err := listening(line)
		if err != nil {
			return fail(err)
		}
		return addr, key, proc, stdin, said, nil
	case <-proc.Done():
		return fail(c.why("mobile-auto's recording core stopped as it started", said))
	case <-timer.C:
		return fail(c.why("mobile-auto's recording core did not start within 45 seconds", said))
	case <-ctx.Done():
		return fail(ctx.Err())
	}
}

// why is a failure with the last of what the core said.
func (c *Core) why(what string, said *tail) error {
	if last := lastLines(said.String(), 3); last != "" {
		if strings.Contains(last, "unknown command") || strings.Contains(last, `unknown flag: --key-file`) {
			return fmt.Errorf("%s: this mobile-auto has no recording core for Spark (%s). Switch the BrowserStack connector off and on to fetch the newer one the EFP Portal offers", what, last)
		}
		return fmt.Errorf("%s: %s", what, last)
	}
	return errors.New(what)
}

// listening reads the core's first line.
func listening(line []byte) (string, error) {
	var hello struct {
		OK   bool `json:"ok"`
		Data struct {
			Listening string `json:"listening"`
			Protocol  int    `json:"protocol_version"`
		} `json:"data"`
		Error *Problem `json:"error"`
	}
	if err := json.Unmarshal(line, &hello); err != nil {
		return "", fmt.Errorf("mobile-auto's recording core said something Spark does not understand: %.200s", line)
	}
	if !hello.OK {
		if hello.Error != nil {
			return "", fmt.Errorf("mobile-auto's recording core did not start: %s", hello.Error.Message)
		}
		return "", errors.New("mobile-auto's recording core did not start")
	}
	if hello.Data.Protocol != Protocol {
		return "", fmt.Errorf("this mobile-auto's recording core speaks version %d of its protocol, and Spark %d. Update the one that is older: Spark, or mobile-auto (switch the BrowserStack connector off and on)", hello.Data.Protocol, Protocol)
	}
	host, port, err := net.SplitHostPort(hello.Data.Listening)
	if err != nil || host != "127.0.0.1" || port == "" || port == "0" {
		return "", fmt.Errorf("mobile-auto's recording core listens on %q, not on this computer's loopback address", hello.Data.Listening)
	}
	return hello.Data.Listening, nil
}

// Run asks the core to run a command of its protocol and waits for the
// answer; wait, when above zero, is how long a job.wait may hold the answer.
func (c *Core) Run(ctx context.Context, command string, params any, wait int) (Answer, error) {
	body := map[string]any{"command": command, "params": params}
	if params == nil {
		body["params"] = map[string]any{}
	}
	if wait > 0 {
		body["wait_seconds"] = wait
	}
	data, err := json.Marshal(body)
	if err != nil {
		return Answer{}, err
	}
	for attempt := 0; ; attempt++ {
		addr, key, err := c.ensure(ctx)
		if err != nil {
			return Answer{}, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+addr+"/run", bytes.NewReader(data))
		if err != nil {
			return Answer{}, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(KeyHeader, key)
		resp, err := c.http().Do(req)
		if err != nil {
			// The core ended meanwhile (its settings changed): once more, afresh.
			if _, _, ok := c.running(); !ok && attempt == 0 && ctx.Err() == nil {
				continue
			}
			return Answer{}, fmt.Errorf("mobile-auto's recording core did not answer: %w", err)
		}
		answer, err := readAnswer(resp)
		if err != nil || strings.HasPrefix(command, "job.") {
			return answer, err
		}
		// A command that takes longer than the wait goes on as a job: waited
		// out here, so that the caller has its answer.
		for answer.OK && answer.Data == nil && answer.Job != nil && answer.Job.State == "running" {
			if ctx.Err() != nil {
				return Answer{}, fmt.Errorf("mobile-auto's recording core did not finish %s in time", command)
			}
			if answer, err = c.Run(ctx, "job.wait", map[string]any{"id": answer.Job.ID}, 50); err != nil {
				return answer, err
			}
		}
		return answer, nil
	}
}

// KeyHeader carries the key on every call of the core.
const KeyHeader = "X-Mobile-Auto-Key"

func readAnswer(resp *http.Response) (Answer, error) {
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 256<<20))
	if err != nil {
		return Answer{}, err
	}
	var answer Answer
	if err := json.Unmarshal(raw, &answer); err != nil || (!answer.OK && answer.Error == nil) {
		if resp.StatusCode == http.StatusUnauthorized {
			return Answer{}, errors.New("mobile-auto's recording core refused Spark's key")
		}
		return Answer{}, fmt.Errorf("mobile-auto's recording core answered %s: %.200s", resp.Status, raw)
	}
	return answer, nil
}

// Stop ends the core: its input closes, which has it finish the recordings it
// holds and let their devices go; one that has not ended after a while is
// stopped.
func (c *Core) Stop() {
	c.mu.Lock()
	proc, stdin := c.proc, c.stdin
	c.proc, c.stdin = nil, nil
	c.mu.Unlock()
	if proc == nil {
		return
	}
	if stdin != nil {
		_ = stdin.Close()
	}
	select {
	case <-proc.Done():
	case <-time.After(10 * time.Second):
		proc.Stop()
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
	for _, line := range strings.Split(strings.ReplaceAll(said, "\r\n", "\n"), "\n") {
		if s := strings.TrimSpace(line); s != "" {
			lines = append(lines, s)
		}
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, " / ")
}
