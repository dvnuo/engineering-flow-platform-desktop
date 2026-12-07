package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// callee stands in for the App: what a window's page may call.
type callee struct{}

func (callee) Hello(name string, times int) string { return strings.Repeat("hello "+name+" ", times) }
func (callee) Fail() error                         { return errors.New("it went wrong") }
func (callee) Pair(n int) (map[string]int, error)  { return map[string]int{"n": n}, nil }
func (callee) Nothing()                            {}
func (callee) Boom() string                        { panic("a bug") }

func raw(values ...any) []json.RawMessage {
	out := []json.RawMessage{}
	for _, v := range values {
		data, _ := json.Marshal(v)
		out = append(out, data)
	}
	return out
}

func TestDispatchCallsAMethodAsWailsWould(t *testing.T) {
	if got, err := dispatch(callee{}, "Hello", raw("Ann", 2)); err != nil || got != "hello Ann hello Ann " {
		t.Errorf("Hello: %v %v", got, err)
	}
	if got, err := dispatch(callee{}, "Pair", raw(7)); err != nil || got.(map[string]int)["n"] != 7 {
		t.Errorf("Pair: %v %v", got, err)
	}
	if _, err := dispatch(callee{}, "Fail", raw()); err == nil || err.Error() != "it went wrong" {
		t.Errorf("Fail: %v", err)
	}
	if got, err := dispatch(callee{}, "Nothing", raw()); got != nil || err != nil {
		t.Errorf("Nothing: %v %v", got, err)
	}
	for _, bad := range []struct {
		method string
		args   []json.RawMessage
	}{
		{"Missing", raw()},
		{"hello", raw("Ann", 1)}, // not exported
		{"Hello", raw("Ann")},
		{"Hello", raw(1, 2)},
		{"Boom", raw()},
	} {
		if _, err := dispatch(callee{}, bad.method, bad.args); err == nil {
			t.Errorf("%s %s: no error", bad.method, bad.args)
		}
	}
}

// fakeWindow is a window's process, run by the test.
type fakeWindow struct {
	spec   Spec
	events chan [2]string
	ended  chan struct{}
	exit   chan struct{}
}

func TestAWindowHearsTheMainWindowAndCallsIt(t *testing.T) {
	var mu sync.Mutex
	var told []Windows
	started := make(chan *fakeWindow, 4)
	b, err := New(callee{}, Options{
		Changed: func(open Windows) {
			mu.Lock()
			told = append(told, open)
			mu.Unlock()
		},
		Start: func(spec Spec) (int, func(), error) {
			f := &fakeWindow{spec: spec, events: make(chan [2]string, 16), ended: make(chan struct{}), exit: make(chan struct{})}
			started <- f
			return 0, func() { <-f.exit }, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()

	// Nothing answers without the window's secret.
	res, err := http.Post(b.url+"/call", "application/json", strings.NewReader(`{"method":"Nothing","args":[]}`))
	if err != nil || res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("a call without the secret: %v %v", res, err)
	}
	res.Body.Close()

	target := Target{Agent: "repo-helper", Session: "ses_1"}
	if err := b.Open(target, t.TempDir(), "dark"); err != nil {
		t.Fatal(err)
	}
	f := <-started
	if f.spec.Target != target || f.spec.Secret == "" || f.spec.Theme != "dark" || !strings.HasPrefix(f.spec.Bridge, "http://127.0.0.1:") {
		t.Fatalf("the spec: %+v", f.spec)
	}

	ctx := context.Background()
	c := NewClient(f.spec)
	go func() {
		defer close(f.ended)
		req, _ := http.NewRequest(http.MethodGet, f.spec.Bridge+"/events?id="+f.spec.ID, nil)
		req.Header.Set("Authorization", "Bearer "+f.spec.Secret)
		res, err := http.DefaultClient.Do(req)
		if err != nil || res.StatusCode != http.StatusOK {
			return
		}
		defer res.Body.Close()
		readEvents(res.Body, func(name string, data []byte) bool {
			f.events <- [2]string{name, string(data)}
			return name != evQuit
		})
	}()
	wait := func(what string) [2]string {
		t.Helper()
		select {
		case e := <-f.events:
			return e
		case <-time.After(5 * time.Second):
			t.Fatalf("no %s", what)
		}
		return [2]string{}
	}
	deadline := time.Now().Add(5 * time.Second)
	for len(b.List().Open) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if open := b.List().Open; len(open) != 1 || open[0] != target {
		t.Fatalf("open windows: %+v", open)
	}

	// What the main window's page hears, the window hears; not the list of windows.
	b.Publish(EvWindows, Windows{})
	b.Publish("chat:message", map[string]string{"text": "line one\nline two"})
	if e := wait("message"); e[0] != "chat:message" || e[1] != `{"text":"line one\nline two"}` {
		t.Fatalf("the event: %q", e)
	}

	// The window's calls are answered by the main window's methods.
	got, err := c.Call(ctx, "Hello", raw("Bo", 1))
	if err != nil || string(got) != `"hello Bo "` {
		t.Fatalf("a call: %s %v", got, err)
	}
	if _, err := c.Call(ctx, "Fail", nil); err == nil || err.Error() != "it went wrong" {
		t.Fatalf("a failing call: %v", err)
	}

	// Opened again, the conversation's window comes forward; no second one starts.
	if err := b.Open(target, t.TempDir(), ""); err != nil {
		t.Fatal(err)
	}
	if e := wait("focus"); e[0] != evShow {
		t.Fatalf("asked to come forward: %q", e)
	}
	select {
	case <-started:
		t.Fatal("a second window started")
	default:
	}

	// A window that goes on to another conversation says so.
	moved := Target{Agent: "repo-helper", Session: "ses_2"}
	if err := c.Shows(ctx, moved); err != nil {
		t.Fatal(err)
	}
	if open := b.List().Open; len(open) != 1 || open[0] != moved {
		t.Fatalf("after the window moved on: %+v", open)
	}
	if err := b.Open(target, t.TempDir(), ""); err != nil {
		t.Fatal(err)
	}
	if f2 := <-started; f2.spec.Target != target {
		t.Fatalf("the first conversation, again: %+v", f2.spec)
	} else {
		close(f2.exit) // its process ended before it listened
	}

	// Closing the main window closes the window.
	b.Close()
	if e := wait("quit"); e[0] != evQuit {
		t.Fatalf("at the end: %q", e)
	}
	<-f.ended
	close(f.exit)
	if _, err := c.Call(ctx, "Nothing", nil); !errors.Is(err, ErrMainGone) {
		t.Fatalf("a call after the end: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(told) < 3 || len(told[0].Open) != 1 || told[1].Open[0] != moved || len(told[len(told)-1].Open) != 0 {
		t.Fatalf("what the main window was told: %+v", told)
	}
}

func TestReadEventsReadsTheStream(t *testing.T) {
	var got []string
	readEvents(strings.NewReader("event: a\ndata: 1\n\nevent: b\r\ndata: {\"x\":2}\r\n\r\n: a comment\n\nevent: c\ndata: 3\n\n"), func(name string, data []byte) bool {
		got = append(got, name+"="+string(data))
		return name != "b"
	})
	if strings.Join(got, " ") != `a=1 b={"x":2}` {
		t.Fatalf("events: %q", got)
	}
}
