package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"reflect"
	"sort"
	"sync"
	"time"
)

// A conversation can be opened in a window of its own. Wails v2 draws one
// window per process, so such a window is a second process of this same
// program (window.go). It holds nothing of its own: what its page asks for, it
// asks of this process over a bridge on 127.0.0.1, which answers with the
// same methods the main window's page calls, and what this process tells its
// page reaches the window's page the same way. When this process ends, so do
// its windows.

// windowEnv carries a window's windowSpec to its process: in the environment,
// as the command line can be read by any program.
const windowEnv = "EFP_DESKTOP_WINDOW"

// Events of the windows. The main window's page hears evWindows; a window's
// process acts on the other two itself.
const (
	evWindows    = "windows:changed" // which conversations are open in windows of their own
	evWindowShow = "window:focus"    // the window is asked to come forward
	evWindowQuit = "window:quit"     // the main window is closing
)

// WindowTarget is the conversation a window shows.
type WindowTarget struct {
	Agent   string `json:"agent"`
	Session string `json:"session"`
}

// windowSpec is what a window's process is started with.
type windowSpec struct {
	Bridge string       `json:"bridge"` // http://127.0.0.1:port
	Secret string       `json:"secret"`
	ID     string       `json:"id"`
	Target WindowTarget `json:"target"`
	Data   string       `json:"data"`  // the app's data folder, whose web view data the window shares
	Theme  string       `json:"theme"` // what the window shows before its page has drawn
	Frames string       `json:"frames"` // the origin its page may hold frames from: the apps' server
}

// WindowsOpen is what evWindows says.
type WindowsOpen struct {
	Open []WindowTarget `json:"open"`
}

// bridge serves the windows of one main window.
type bridge struct {
	target  any // what the windows call: the App
	secret  string
	url     string
	srv     *http.Server
	changed func(WindowsOpen) // told when a window opens or closes
	frames  string            // the origin the windows' pages may hold frames from
	start   func(spec windowSpec) (pid int, wait func(), err error)
	telling sync.Mutex // one list told at a time, so the last told is the latest

	mu      sync.Mutex
	peers   map[string]*peer // by window id
	closing chan struct{}
	closed  bool
}

// peer is one window: started, and listening once its page can be told things.
type peer struct {
	target WindowTarget
	pid    int
	events chan bridgeEvent // set while its process listens
	drop   chan struct{}    // closed when it fell too far behind
}

type bridgeEvent struct {
	name string
	data []byte
}

// peerBuffer is how far a window may fall behind before it is closed: its
// page would show a conversation that is no longer so.
const peerBuffer = 8192

func newBridge(target any, changed func(WindowsOpen)) (*bridge, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("a window of its own needs a port on this computer: %w", err)
	}
	b := &bridge{
		target: target, secret: randomHex(32), url: "http://" + ln.Addr().String(), changed: changed,
		start: startWindow, peers: map[string]*peer{}, closing: make(chan struct{}),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /call", b.authed(b.serveCall))
	mux.HandleFunc("GET /events", b.authed(b.serveEvents))
	mux.HandleFunc("POST /shows", b.authed(b.serveShows))
	b.srv = &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = b.srv.Serve(ln) }()
	return b, nil
}

// startWindow starts this program as a window's process.
func startWindow(spec windowSpec) (int, func(), error) {
	program, err := os.Executable()
	if err != nil {
		return 0, nil, err
	}
	data, _ := json.Marshal(spec)
	cmd := exec.Command(program)
	cmd.Env = append(os.Environ(), windowEnv+"="+string(data))
	if err := cmd.Start(); err != nil {
		return 0, nil, fmt.Errorf("the window could not be started: %w", err)
	}
	return cmd.Process.Pid, func() { _ = cmd.Wait() }, nil
}

// open shows a conversation in a window of its own: the one that shows it
// already comes forward, or a new one is started.
func (b *bridge) open(target WindowTarget, data, theme string) error {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return errors.New("Spark is closing")
	}
	for _, p := range b.peers {
		if p.target != target {
			continue
		}
		// Windows lets a process bring its own window forward only when the
		// one in front allows it.
		if p.pid > 0 {
			allowForeground(p.pid)
		}
		if p.events != nil {
			select {
			case p.events <- bridgeEvent{name: evWindowShow, data: []byte("null")}:
			default:
			}
		}
		b.mu.Unlock()
		return nil // one that is still opening comes forward by itself
	}
	id := randomHex(12)
	p := &peer{target: target}
	b.peers[id] = p
	b.mu.Unlock()

	pid, wait, err := b.start(windowSpec{Bridge: b.url, Secret: b.secret, ID: id, Target: target, Data: data, Theme: theme, Frames: b.frames})
	if err != nil {
		b.forget(id, p)
		return err
	}
	b.mu.Lock()
	p.pid = pid
	b.mu.Unlock()
	go func() {
		wait()
		b.forget(id, p)
	}()
	return nil
}

// forget takes a window that ended off the list.
func (b *bridge) forget(id string, p *peer) {
	b.mu.Lock()
	listened := false
	if b.peers[id] == p {
		delete(b.peers, id)
		listened = p.events != nil
	}
	b.mu.Unlock()
	if listened {
		b.tell()
	}
}

// tell says which conversations are open in windows of their own.
func (b *bridge) tell() {
	if b.changed == nil {
		return
	}
	b.telling.Lock()
	defer b.telling.Unlock()
	b.changed(b.list())
}

func (b *bridge) list() WindowsOpen {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := WindowsOpen{Open: []WindowTarget{}}
	for _, p := range b.peers {
		if p.events != nil {
			out.Open = append(out.Open, p.target)
		}
	}
	sort.Slice(out.Open, func(i, j int) bool {
		a, c := out.Open[i], out.Open[j]
		return a.Agent < c.Agent || (a.Agent == c.Agent && a.Session < c.Session)
	})
	return out
}

// publish passes an event of the main window's page on to every window.
func (b *bridge) publish(name string, payload any) {
	if name == evWindows {
		return // the windows' own list is for the main window
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.peers) == 0 {
		return
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return
	}
	for _, p := range b.peers {
		if p.events == nil {
			continue
		}
		select {
		case p.events <- bridgeEvent{name: name, data: data}:
		default:
			close(p.drop)
			p.events = nil
		}
	}
}

// close tells every window that the main window is closing, and stops.
func (b *bridge) close() {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	b.closed = true
	close(b.closing)
	b.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = b.srv.Shutdown(ctx)
}

func (b *bridge) authed(next http.HandlerFunc) http.HandlerFunc {
	want := []byte("Bearer " + b.secret)
	return func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), want) != 1 {
			http.Error(w, "not a window of this app", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

// bridgeCall is a method call of a window's page, and bridgeAnswer its answer.
type bridgeCall struct {
	Method string            `json:"method"`
	Args   []json.RawMessage `json:"args"`
}

type bridgeAnswer struct {
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
}

func (b *bridge) serveCall(w http.ResponseWriter, r *http.Request) {
	var call bridgeCall
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<20)).Decode(&call); err != nil {
		http.Error(w, "a call the bridge cannot read", http.StatusBadRequest)
		return
	}
	var answer bridgeAnswer
	result, err := dispatch(b.target, call.Method, call.Args)
	if err != nil {
		answer.Error = err.Error()
	} else if answer.Result, err = json.Marshal(result); err != nil {
		answer.Error = err.Error()
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(answer)
}

// serveShows hears that a window went on to another conversation: a fork of
// its own, or a new one.
func (b *bridge) serveShows(w http.ResponseWriter, r *http.Request) {
	var shows struct {
		ID     string       `json:"id"`
		Target WindowTarget `json:"target"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&shows); err != nil {
		http.Error(w, "a change the bridge cannot read", http.StatusBadRequest)
		return
	}
	b.mu.Lock()
	p := b.peers[shows.ID]
	moved := p != nil && p.target != shows.Target
	if moved {
		p.target = shows.Target
	}
	listening := p != nil && p.events != nil
	b.mu.Unlock()
	if p == nil {
		http.Error(w, "no such window", http.StatusNotFound)
		return
	}
	if moved && listening {
		b.tell()
	}
	w.WriteHeader(http.StatusNoContent)
}

// serveEvents streams to a window what the main window's page is told, as
// server-sent events, until the window or the main window ends.
func (b *bridge) serveEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "no streaming here", http.StatusInternalServerError)
		return
	}
	id := r.URL.Query().Get("id")
	events := make(chan bridgeEvent, peerBuffer)
	drop := make(chan struct{})
	b.mu.Lock()
	p := b.peers[id]
	if p == nil || p.events != nil || b.closed {
		b.mu.Unlock()
		http.Error(w, "no such window", http.StatusNotFound)
		return
	}
	p.events, p.drop = events, drop
	b.mu.Unlock()
	b.tell()
	defer func() {
		b.mu.Lock()
		gone := b.peers[id] == p
		if gone {
			delete(b.peers, id)
		}
		b.mu.Unlock()
		if gone {
			b.tell()
		}
	}()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()
	out := bufio.NewWriter(w)
	send := func(e bridgeEvent) bool {
		fmt.Fprintf(out, "event: %s\ndata: %s\n\n", e.name, e.data)
		if out.Flush() != nil {
			return false
		}
		flusher.Flush()
		return true
	}
	for {
		select {
		case e := <-events:
			if !send(e) {
				return
			}
		case <-drop:
			return
		case <-b.closing:
			send(bridgeEvent{name: evWindowQuit, data: []byte("null")})
			return
		case <-r.Context().Done():
			return
		}
	}
}

var errorType = reflect.TypeOf((*error)(nil)).Elem()

// dispatch calls an exported method of target by name, with arguments in
// JSON, the way Wails calls a bound method for the page.
func dispatch(target any, method string, args []json.RawMessage) (result any, err error) {
	m := reflect.ValueOf(target).MethodByName(method)
	if method == "" || !m.IsValid() {
		return nil, fmt.Errorf("the app has no %s", method)
	}
	t := m.Type()
	if t.IsVariadic() || len(args) != t.NumIn() {
		return nil, fmt.Errorf("%s takes %d arguments, not %d", method, t.NumIn(), len(args))
	}
	in := make([]reflect.Value, len(args))
	for i, raw := range args {
		v := reflect.New(t.In(i))
		if err := json.Unmarshal(raw, v.Interface()); err != nil {
			return nil, fmt.Errorf("%s, argument %d: %w", method, i+1, err)
		}
		in[i] = v.Elem()
	}
	defer func() {
		if p := recover(); p != nil {
			result, err = nil, fmt.Errorf("%s failed: %v", method, p)
		}
	}()
	out := m.Call(in)
	switch {
	case len(out) == 0:
		return nil, nil
	case len(out) == 1 && t.Out(0) == errorType:
		return nil, errorOf(out[0])
	case len(out) == 1:
		return out[0].Interface(), nil
	case len(out) == 2 && t.Out(1) == errorType:
		return out[0].Interface(), errorOf(out[1])
	}
	return nil, fmt.Errorf("%s answers in a way a window cannot take", method)
}

// randomHex is n random bytes, in hex.
func randomHex(n int) string {
	raw := make([]byte, n)
	_, _ = rand.Read(raw)
	return hex.EncodeToString(raw)
}

func errorOf(v reflect.Value) error {
	if v.IsNil() {
		return nil
	}
	return v.Interface().(error)
}

// OpenWindow shows a conversation in a window of its own, or brings forward
// the window that shows it.
func (a *App) OpenWindow(agent, session string) error {
	if _, ok := a.data().Agent(agent); !ok {
		return fmt.Errorf("no assistant named %q", agent)
	}
	if session == "" {
		return errors.New("a conversation opens in a window of its own once it has begun")
	}
	b, err := a.windows()
	if err != nil {
		return err
	}
	return b.open(WindowTarget{Agent: agent, Session: session}, a.main.Dir(), a.main.Settings().Theme)
}

// windows is the bridge of the windows, started with the first of them.
func (a *App) windows() (*bridge, error) {
	a.bridgeMu.Lock()
	defer a.bridgeMu.Unlock()
	if b := a.bridge.Load(); b != nil {
		return b, nil
	}
	b, err := newBridge(a, func(open WindowsOpen) { a.emit(evWindows, open) })
	if err != nil {
		return nil, err
	}
	// The preview panel's frames come from the apps' server, as in the main window.
	if h, err := a.appsHost(); err == nil {
		b.frames = h.server.Origin()
	}
	a.bridge.Store(b)
	return b, nil
}
