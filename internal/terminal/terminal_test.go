package terminal

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// The test binary doubles as the helper in the sandbox: started with this
// variable set, it speaks the helper's lines and never reaches the tests.
func TestMain(m *testing.M) {
	switch kind := os.Getenv("TERMINAL_TEST_HELPER"); kind {
	case "echo", "heartbeat":
		os.Exit(echoHelper(kind == "heartbeat"))
	case "plain":
		// A sandbox that is not there: lor says so and fails.
		fmt.Println("lor: connecting to the sandbox")
		fmt.Fprintln(os.Stderr, "lor: no sandbox named \"gone\"")
		os.Exit(1)
	case "nopython":
		fmt.Println("e python3 is not installed in the sandbox")
		os.Exit(127)
	case "deaf":
		// A sandbox that hangs: it never reads what is typed.
		fmt.Printf("o %s\n", base64.StdEncoding.EncodeToString([]byte("ready\r\n")))
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// echoHelper draws back what is typed in upper case, says each new size and
// ends with the code typed after "exit ", or 129 when Spark closes the
// terminal. Like the helper under lor, it reads its inbox, not standard input.
// Only the heartbeat test turns keepalives into visible terminal output.
func echoHelper(reportBeats bool) int {
	say := func(text string) {
		fmt.Printf("o %s\n", base64.StdEncoding.EncodeToString([]byte(text)))
	}
	fmt.Println("d cmVhZHk=") // a terminal on the way echoing what Spark sent
	fmt.Println("r 80 24")
	say("ready\r\n")
	inbox := os.Getenv("TERMINAL_TEST_INBOX")
	pending := ""
	for next := 1; ; {
		file := filepath.Join(inbox, strconv.Itoa(next))
		data, err := os.ReadFile(file)
		if err != nil {
			if _, err := os.Stat(inbox); err != nil {
				fmt.Println("e the terminal's folder in the project was taken away")
				fmt.Println("x 129")
				return 0
			}
			time.Sleep(5 * time.Millisecond)
			continue
		}
		_ = os.Remove(file)
		next++
		pending += string(data)
		for {
			line, rest, found := strings.Cut(pending, "\n")
			if !found {
				break
			}
			pending = rest
			kind, rest, _ := strings.Cut(line, " ")
			switch kind {
			case "d":
				data, _ := base64.StdEncoding.DecodeString(rest)
				if code, ok := strings.CutPrefix(string(data), "exit "); ok {
					fmt.Printf("x %s\n", strings.TrimSpace(code))
					return 0
				}
				say(strings.ToUpper(string(data)))
			case "r":
				say("size " + rest + "\r\n")
			case "k":
				if reportBeats {
					say("still there\r\n")
				}
			case "q":
				fmt.Println("x 129")
				return 0
			}
		}
	}
}

type recorder struct {
	mu     sync.Mutex
	drawn  bytes.Buffer
	froms  []int64
	code   int
	note   string
	exited chan struct{}
}

func record() (*recorder, Events) {
	r := &recorder{exited: make(chan struct{})}
	return r, Events{
		Output: func(data []byte, from int64) {
			r.mu.Lock()
			defer r.mu.Unlock()
			if from != int64(r.drawn.Len()) {
				panic(fmt.Sprintf("output from %d after %d bytes", from, r.drawn.Len()))
			}
			r.froms = append(r.froms, from)
			r.drawn.Write(data)
		},
		Exit: func(code int, note string) {
			r.mu.Lock()
			r.code, r.note = code, note
			r.mu.Unlock()
			close(r.exited)
		},
	}
}

func (r *recorder) text() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.drawn.String()
}

func (r *recorder) waitFor(t *testing.T, text string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(r.text(), text) {
		if time.Now().After(deadline) {
			t.Fatalf("never drew %q; drew %q", text, r.text())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (r *recorder) waitExit(t *testing.T) {
	t.Helper()
	select {
	case <-r.exited:
	case <-time.After(10 * time.Second):
		t.Fatal("the terminal never ended")
	}
}

// start starts the test binary as the helper of that kind, with an inbox of
// its own; it gives the inbox too.
func start(t *testing.T, kind string, events Events) (*Session, string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	inbox := filepath.Join(t.TempDir(), InboxFolder, InboxName())
	cmd := exec.Command(self)
	cmd.Env = append(os.Environ(), "TERMINAL_TEST_HELPER="+kind, "TERMINAL_TEST_INBOX="+inbox)
	s, err := Start(cmd, inbox, events)
	if err != nil {
		t.Fatal(err)
	}
	return s, inbox
}

// gone waits for the inbox to be taken away.
func gone(t *testing.T, inbox string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(inbox); os.IsNotExist(err) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the inbox %s is still there", inbox)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestTypingResizingAndExit(t *testing.T) {
	r, events := record()
	s, inbox := start(t, "echo", events)
	r.waitFor(t, "ready")
	if strings.Contains(r.text(), "cmVhZHk") || strings.Contains(r.text(), "r 80") {
		t.Fatalf("echoed lines drawn: %q", r.text())
	}
	if err := s.Write([]byte("ls -la\r")); err != nil {
		t.Fatal(err)
	}
	r.waitFor(t, "LS -LA\r")
	// Text that is no line of its own on the way, and every byte value.
	odd := "a\nb\x00\xff\x1b[A 中"
	if err := s.Write([]byte(odd)); err != nil {
		t.Fatal(err)
	}
	r.waitFor(t, strings.ToUpper(odd))
	if err := s.Resize(5000, 0); err != nil { // kept to what a terminal can be
		t.Fatal(err)
	}
	r.waitFor(t, "size 1000 1")
	st := s.State()
	if !st.Running || st.At != int64(len(r.text())) || string(st.Drawn) != r.text() {
		t.Fatalf("state %+v (%q) after drawing %q", st, st.Drawn, r.text())
	}
	if err := s.Write([]byte("exit 7")); err != nil {
		t.Fatal(err)
	}
	r.waitExit(t)
	if r.code != 7 || r.note != "" {
		t.Fatalf("ended with %d %q", r.code, r.note)
	}
	if st := s.State(); st.Running || st.Code != 7 {
		t.Fatalf("state after the end: %+v", st)
	}
	if err := s.Write([]byte("more")); err != ErrEnded {
		t.Fatalf("typing after the end: %v", err)
	}
	gone(t, inbox)
}

// Many messages in a row, a big one among them, arrive whole and in order.
func TestMessagesInOrder(t *testing.T) {
	r, events := record()
	s, inbox := start(t, "echo", events)
	r.waitFor(t, "ready")
	var want strings.Builder
	for i := range 200 {
		text := fmt.Sprintf("<%d>", i)
		if i == 100 {
			// A keepalive can arrive between writes, even on a fast test run.
			if err := s.send(Line('k', nil)); err != nil {
				t.Fatal(err)
			}
			text = strings.Repeat("y", 1<<20)
		}
		want.WriteString(strings.ToUpper(text))
		if err := s.Write([]byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	r.waitFor(t, "<199>")
	if got := r.text(); !strings.HasSuffix(got, want.String()) {
		t.Fatalf("out of order or cut: %d bytes drawn, want %d at the end", len(got), want.Len())
	}
	// Check between writes so a live keepalive cannot look abandoned.
	s.writeMu.Lock()
	parts, err := filepath.Glob(filepath.Join(inbox, "*.part"))
	s.writeMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) > 0 {
		t.Fatalf("left behind: %v", parts)
	}
	s.Close()
	r.waitExit(t)
}

// Spark says now and then that it is still there, so that the helper can
// tell a quiet terminal from a Spark that is gone.
func TestStillThere(t *testing.T) {
	was := beat
	beat = 30 * time.Millisecond
	t.Cleanup(func() { beat = was })
	r, events := record()
	s, _ := start(t, "heartbeat", events)
	r.waitFor(t, "still there")
	s.Close()
	r.waitExit(t)
}

func TestCloseHangsUp(t *testing.T) {
	r, events := record()
	s, inbox := start(t, "echo", events)
	r.waitFor(t, "ready")
	s.Close()
	r.waitExit(t)
	if r.code != 129 {
		t.Fatalf("closed with %d", r.code)
	}
	select {
	case <-s.Done():
	default:
		t.Fatal("not done after Close")
	}
	gone(t, inbox)
}

// A sandbox that hangs, and takes nothing, does not keep Close waiting.
func TestCloseWithASandboxThatHangs(t *testing.T) {
	r, events := record()
	s, inbox := start(t, "deaf", events)
	r.waitFor(t, "ready")
	if err := s.Write(bytes.Repeat([]byte("x"), 8<<20)); err != nil { // far more than a pipe holds
		t.Fatal(err)
	}
	closed := make(chan struct{})
	go func() {
		s.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(20 * time.Second):
		t.Fatal("Close waited on the sandbox")
	}
	r.waitExit(t)
	gone(t, inbox)
}

func TestLorFailing(t *testing.T) {
	r, events := record()
	_, inbox := start(t, "plain", events)
	r.waitExit(t)
	gone(t, inbox)
	if !strings.Contains(r.text(), "lor: connecting to the sandbox\r\n") {
		t.Fatalf("lor's own line not shown: %q", r.text())
	}
	if r.code != 1 || !strings.Contains(r.note, `no sandbox named "gone"`) {
		t.Fatalf("ended with %d %q", r.code, r.note)
	}
}

func TestNoPython(t *testing.T) {
	r, events := record()
	start(t, "nopython", events)
	r.waitExit(t)
	if r.code != 127 || r.note != "python3 is not installed in the sandbox" || !strings.Contains(r.text(), "python3 is not installed") {
		t.Fatalf("ended with %d %q, drew %q", r.code, r.note, r.text())
	}
}

func TestKeepTail(t *testing.T) {
	b := []byte(strings.Repeat("x", 100) + "\n" + strings.Repeat("y", 50))
	if got := string(keepTail(b, 120)); got != strings.Repeat("y", 50) {
		t.Fatalf("cut to %q", got)
	}
	if got := keepTail(b, 1000); len(got) != len(b) {
		t.Fatalf("cut what fits: %d", len(got))
	}
}

func TestArgv(t *testing.T) {
	argv := Argv("/workspace/.spark/terminal.py", "/workspace/.spark/terminal/ab12", 0, 99999)
	want := []string{"bash", "-c", launcher, "spark-terminal", "/workspace/.spark/terminal.py", "2", "1000", "/workspace/.spark/terminal/ab12"}
	if strings.Join(argv, "|") != strings.Join(want, "|") {
		t.Fatalf("argv %q", argv)
	}
	for _, c := range []struct {
		kind    byte
		payload string
		want    string
	}{{'r', "80 24", "r 80 24\n"}, {'d', "ls\r", "d bHMN\n"}, {'k', "", "k\n"}, {'q', "", "q\n"}} {
		if got := string(Line(c.kind, []byte(c.payload))); got != c.want {
			t.Fatalf("line %q, want %q", got, c.want)
		}
	}
	if a, b := InboxName(), InboxName(); a == b || len(a) != 16 {
		t.Fatalf("inbox names %q %q", a, b)
	}
}
