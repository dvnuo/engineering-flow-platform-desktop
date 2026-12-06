// Package terminal runs a shell inside an assistant's sandbox for the
// terminal panel.
//
// The sandbox is reached through plain pipes (`lor exec`), which are no
// terminal, and whether lor would carry one through is not known. So the
// terminal is made inside the sandbox instead: a small Python program
// (terminal.py, written into the project's .spark folder) gives the shell a
// pseudo terminal there and speaks to Spark in lines of text, one message per
// line each way. Lines get through any buffering on the way and no byte is
// read as anything but text:
//
//	to the sandbox    d <base64>        what the member typed or pasted
//	                  r <cols> <rows>   the terminal's new size
//	from the sandbox  o <base64>        what the terminal drew
//	                  x <code>          the shell ended with this exit code
//	                  e <text>          the terminal could not start (no python3)
//
// Any other line from the sandbox (a message of lor's) is shown as it is.
package terminal

import (
	"bufio"
	"bytes"
	_ "embed"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Helper is the program that makes the terminal inside the sandbox.
//
//go:embed terminal.py
var Helper []byte

// HelperName is its file name in the project's .spark folder.
const HelperName = "terminal.py"

// launcher runs the helper with python3, or says that the sandbox has none.
const launcher = `command -v python3 >/dev/null 2>&1 || { echo "e python3 is not installed in the sandbox"; exit 127; }; exec python3 "$@"`

// Argv is the program run in the sandbox for a terminal of that size; helper
// is the helper's path there.
func Argv(helper string, cols, rows int) []string {
	cols, rows = clamp(cols, rows)
	return []string{"bash", "-c", launcher, "spark-terminal", helper, strconv.Itoa(cols), strconv.Itoa(rows)}
}

func clamp(cols, rows int) (int, int) {
	return min(max(cols, 2), 1000), min(max(rows, 1), 1000)
}

// Line is one message to the sandbox: d for what was typed, r for a size.
func Line(kind byte, payload []byte) []byte {
	var b bytes.Buffer
	b.WriteByte(kind)
	b.WriteByte(' ')
	if kind == 'd' {
		b.WriteString(base64.StdEncoding.EncodeToString(payload))
	} else {
		b.Write(payload)
	}
	b.WriteByte('\n')
	return b.Bytes()
}

// Keep is how much of what a terminal drew is kept, to draw it again for a
// page that opens the terminal later.
const Keep = 256 << 10

// Events are how a session tells what happens. Both are called from the
// session's own goroutines, never at once, Exit last. from is where data
// starts in everything the terminal drew: a page that drew what State gave
// it up to At draws only what goes past that.
type Events struct {
	Output func(data []byte, from int64)
	Exit   func(code int, note string)
}

// Session is one shell in a sandbox.
type Session struct {
	cmd *exec.Cmd

	writeMu sync.Mutex
	in      io.WriteCloser

	mu      sync.Mutex
	drawn   []byte // the last Keep bytes it drew
	pending []byte // drawn and not told yet
	told    int64  // how much was told, from the start
	ended   bool
	code    int
	note    string
	wake    chan struct{}
	done    chan struct{}
	events  Events
}

// errTail keeps the end of what lor printed on its error output.
type errTail struct {
	mu  sync.Mutex
	buf []byte
}

func (t *errTail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > 4<<10 {
		t.buf = t.buf[len(t.buf)-4<<10:]
	}
	return len(p), nil
}

func (t *errTail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.TrimSpace(string(t.buf))
}

// Start starts cmd, a `lor exec` of Argv, and keeps telling what it draws.
func Start(cmd *exec.Cmd, events Events) (*Session, error) {
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr := &errTail{}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start the terminal: %w", err)
	}
	s := &Session{cmd: cmd, in: in, code: -1, wake: make(chan struct{}, 1), done: make(chan struct{}), events: events}
	read := make(chan struct{})
	go func() {
		defer close(read)
		s.read(out)
	}()
	told := make(chan struct{})
	go func() {
		defer close(told)
		s.tell(read)
	}()
	go func() {
		<-read
		err := cmd.Wait()
		<-told
		s.mu.Lock()
		s.ended = true
		if s.code < 0 {
			var exit *exec.ExitError
			switch {
			case err == nil:
				s.code = 0
			case errors.As(err, &exit):
				s.code = exit.ExitCode()
			default:
				s.code = 1
			}
			if s.note == "" && s.code != 0 {
				s.note = stderr.String()
			}
		}
		code, note := s.code, s.note
		s.mu.Unlock()
		close(s.done)
		if s.events.Exit != nil {
			s.events.Exit(code, note)
		}
	}()
	return s, nil
}

// read takes the sandbox's lines apart until it stops writing.
func (s *Session) read(out io.Reader) {
	lines := bufio.NewReaderSize(out, 64<<10)
	for {
		line, err := lines.ReadBytes('\n')
		if len(line) > 0 {
			s.take(bytes.TrimRight(line, "\r\n"))
		}
		if err != nil {
			return
		}
	}
}

func (s *Session) take(line []byte) {
	kind, rest := byte(0), line
	if len(line) >= 2 && line[1] == ' ' {
		kind, rest = line[0], line[2:]
	}
	switch kind {
	case 'o':
		data, err := base64.StdEncoding.DecodeString(string(rest))
		if err == nil {
			s.draw(data)
			return
		}
	case 'x':
		if code, err := strconv.Atoi(strings.TrimSpace(string(rest))); err == nil {
			s.mu.Lock()
			s.code = code
			s.mu.Unlock()
			return
		}
	case 'd', 'r':
		return // a terminal on the way echoed what Spark sent
	case 'e':
		s.mu.Lock()
		s.note = strings.TrimSpace(string(rest))
		s.mu.Unlock()
		s.draw([]byte("\x1b[2m" + strings.TrimSpace(string(rest)) + "\x1b[0m\r\n"))
		return
	}
	if len(bytes.TrimSpace(line)) > 0 {
		s.draw(append(append([]byte{}, line...), '\r', '\n'))
	}
}

// draw keeps what the terminal drew and has it told soon, together with what
// follows within a moment: a flood of output is a few events, not thousands.
func (s *Session) draw(data []byte) {
	s.mu.Lock()
	s.drawn = keepTail(append(s.drawn, data...), Keep)
	s.pending = append(s.pending, data...)
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// keepTail cuts what is kept to its last max bytes, at a line's start where
// one is near, so that it does not begin inside a colour change.
func keepTail(b []byte, max int) []byte {
	if len(b) <= max {
		return b
	}
	cut := b[len(b)-max:]
	if i := bytes.IndexByte(cut[:min(len(cut), 4<<10)], '\n'); i >= 0 {
		cut = cut[i+1:]
	}
	return append([]byte(nil), cut...)
}

// tell passes what was drawn on, until reading has stopped and all is told.
func (s *Session) tell(read <-chan struct{}) {
	for {
		stopped := false
		select {
		case <-s.wake:
			time.Sleep(12 * time.Millisecond) // what comes right after goes with it
		case <-read:
			stopped = true
		}
		s.mu.Lock()
		data, from := s.pending, s.told
		s.pending = nil
		s.told += int64(len(data))
		s.mu.Unlock()
		if len(data) > 0 && s.events.Output != nil {
			s.events.Output(data, from)
		}
		if stopped {
			return
		}
	}
}

// ErrEnded is the answer to typing into a terminal whose shell has ended.
var ErrEnded = errors.New("the terminal's shell has ended")

func (s *Session) send(line []byte) error {
	select {
	case <-s.done:
		return ErrEnded
	default:
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if _, err := s.in.Write(line); err != nil {
		return ErrEnded
	}
	return nil
}

// Write passes what the member typed or pasted to the shell.
func (s *Session) Write(data []byte) error {
	if len(data) == 0 {
		return nil
	}
	return s.send(Line('d', data))
}

// Resize tells the terminal its new size.
func (s *Session) Resize(cols, rows int) error {
	cols, rows = clamp(cols, rows)
	return s.send(Line('r', []byte(strconv.Itoa(cols)+" "+strconv.Itoa(rows))))
}

// Close ends the shell: its input closes, which hangs its terminal up, and
// what is still running a few seconds later is stopped. A write that lor does
// not take (a sandbox that hangs) holds the input until lor is stopped, so the
// input is closed on the side and the wait does not depend on it.
func (s *Session) Close() {
	go func() {
		s.writeMu.Lock()
		defer s.writeMu.Unlock()
		_ = s.in.Close()
	}()
	select {
	case <-s.done:
	case <-time.After(5 * time.Second):
		if s.cmd.Process != nil {
			_ = s.cmd.Process.Kill()
		}
		<-s.done
	}
}

// State is what a page needs to show the terminal as it is: whether it runs,
// the end of what it drew and was told up to At, and how it ended.
type State struct {
	Running bool
	Drawn   []byte
	At      int64
	Code    int
	Note    string
}

func (s *Session) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	told := s.drawn[:max(0, len(s.drawn)-len(s.pending))]
	return State{Running: !s.ended, Drawn: append([]byte(nil), told...), At: s.told, Code: s.code, Note: s.note}
}

// Done is closed once the shell has ended and Exit was called.
func (s *Session) Done() <-chan struct{} { return s.done }
