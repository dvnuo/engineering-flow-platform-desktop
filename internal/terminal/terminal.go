// Package terminal runs a shell inside an assistant's sandbox for the
// terminal panel.
//
// The sandbox is reached through `lor exec`, which passes on what the program
// prints but gives it no standard input (only `lor exec -it` connects one,
// and that needs a real console). So the terminal is made inside the sandbox:
// a small Python program (terminal.py, written into the project's .spark
// folder) gives the shell a pseudo terminal there. What it draws comes back
// on lor's output, one message per line; what Spark sends goes through a
// folder of the project the sandbox shares, one file per message, named 1, 2,
// 3 and so on, each written under another name first and then renamed so the
// helper never reads half of one. Lines get through any buffering on the way
// and no byte is read as anything but text:
//
//	to the sandbox    d <base64>        what the member typed or pasted
//	                  r <cols> <rows>   the terminal's new size
//	                  k                 Spark is still there
//	                  q                 Spark closed the terminal
//	from the sandbox  o <base64>        what the terminal drew
//	                  x <code>          the shell ended with this exit code
//	                  e <text>          why it ended, when the shell did not
//	                                    end by itself (no python3, Spark gone)
//
// Any other line from the sandbox (a message of lor's) is shown as it is.
package terminal

import (
	"bufio"
	"bytes"
	"crypto/rand"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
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

// InboxFolder is the folder, in the project's .spark folder, that holds each
// terminal's inbox: the folder its messages go through.
const InboxFolder = "terminal"

// InboxName is a new name for a terminal's inbox, one no other terminal has.
func InboxName() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// launcher runs the helper with python3, or says that the sandbox has none.
const launcher = `command -v python3 >/dev/null 2>&1 || { echo "e python3 is not installed in the sandbox"; exit 127; }; exec python3 "$@"`

// Argv is the program run in the sandbox for a terminal of that size; helper
// is the helper's path there and inbox the folder its messages come through,
// both as the sandbox sees them.
func Argv(helper, inbox string, cols, rows int) []string {
	cols, rows = clamp(cols, rows)
	return []string{"bash", "-c", launcher, "spark-terminal", helper, strconv.Itoa(cols), strconv.Itoa(rows), inbox}
}

func clamp(cols, rows int) (int, int) {
	return min(max(cols, 2), 1000), min(max(rows, 1), 1000)
}

// Line is one message to the sandbox: d for what was typed, r for a size,
// k and q with no payload.
func Line(kind byte, payload []byte) []byte {
	var b bytes.Buffer
	b.WriteByte(kind)
	if kind == 'd' {
		b.WriteByte(' ')
		b.WriteString(base64.StdEncoding.EncodeToString(payload))
	} else if len(payload) > 0 {
		b.WriteByte(' ')
		b.Write(payload)
	}
	b.WriteByte('\n')
	return b.Bytes()
}

// beat is how often Spark says it is still there. The helper hangs the
// terminal up after a minute with no message, so a Spark that is gone does
// not leave the shell running in the sandbox.
var beat = 10 * time.Second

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

	writeMu sync.Mutex // one message at a time, numbered in order
	inbox   string     // the folder messages go through, on this computer
	sent    int        // the number of the last message
	gone    bool       // the shell ended and the folder was taken away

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
// inbox is the folder of Argv's inbox as this computer sees it: Start makes
// it, and it goes away when the shell ends. cmd gets no standard input: lor
// would not pass it on.
func Start(cmd *exec.Cmd, inbox string, events Events) (*Session, error) {
	if err := os.MkdirAll(inbox, 0o755); err != nil {
		return nil, fmt.Errorf("prepare the terminal's folder in the project: %w", err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		_ = os.RemoveAll(inbox)
		return nil, err
	}
	stderr := &errTail{}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		_ = os.RemoveAll(inbox)
		return nil, fmt.Errorf("start the terminal: %w", err)
	}
	s := &Session{cmd: cmd, inbox: inbox, code: -1, wake: make(chan struct{}, 1), done: make(chan struct{}), events: events}
	go s.beat(beat)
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
		s.writeMu.Lock()
		s.gone = true
		_ = os.RemoveAll(inbox) // a helper still running hangs up when it is gone
		s.writeMu.Unlock()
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
	if s.gone {
		return ErrEnded
	}
	// Written under another name and renamed, so that the helper, which
	// looks for the next number, finds a whole message or none.
	n := s.sent + 1
	name := filepath.Join(s.inbox, strconv.Itoa(n))
	part := name + ".part"
	if err := os.WriteFile(part, line, 0o644); err != nil {
		_ = os.Remove(part)
		return fmt.Errorf("pass on to the terminal: %w", err)
	}
	var err error
	for try := 0; try < 3; try++ { // a virus scanner may hold a new file for a moment
		if err = os.Rename(part, name); err == nil {
			s.sent = n
			return nil
		}
		time.Sleep(20 * time.Millisecond)
	}
	_ = os.Remove(part)
	return fmt.Errorf("pass on to the terminal: %w", err)
}

// beat tells the helper now and then that Spark is still there, until the
// shell ends.
func (s *Session) beat(every time.Duration) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-tick.C:
			_ = s.send(Line('k', nil))
		}
	}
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

// Close ends the shell: the helper is told to hang its terminal up, and lor
// is stopped when it is still running a few seconds later (a sandbox that
// hangs). The folder then goes too, which hangs up a helper that missed the
// message.
func (s *Session) Close() {
	_ = s.send(Line('q', nil))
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
