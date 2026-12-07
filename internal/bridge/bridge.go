// Package bridge joins Spark's main window and the windows of one
// conversation. Wails v2 draws one window per process, so a conversation in a
// window of its own is a second process of the same program. It holds
// nothing of its own: what its page asks for, it asks of the main window's
// process over a bridge on 127.0.0.1 (Server), which answers with the same
// methods the main window's page calls, and what the main window's page is
// told reaches the window's page the same way (Client). When the main
// window's process ends, so do its windows.
package bridge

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
	"sort"
	"strings"
	"sync"
	"time"

	"engineering-flow-platform-spark/internal/nativewin"
)

// Env carries a window's Spec to its process: in the environment, as the
// command line can be read by any program.
const Env = "EFP_DESKTOP_WINDOW"

// Events of the windows. The main window's page hears EvWindows; a window's
// process acts on the other two itself.
const (
	EvWindows = "windows:changed" // which conversations are open in windows of their own
	evShow    = "window:focus"    // the window is asked to come forward
	evQuit    = "window:quit"     // the main window is closing
)

// Target is the conversation a window shows.
type Target struct {
	Agent   string `json:"agent"`
	Session string `json:"session"`
}

// Spec is what a window's process is started with.
type Spec struct {
	Bridge string `json:"bridge"` // http://127.0.0.1:port
	Secret string `json:"secret"`
	ID     string `json:"id"`
	Target Target `json:"target"`
	Data   string `json:"data"`   // the app's data folder, whose web view data the window shares
	Theme  string `json:"theme"`  // what the window shows before its page has drawn
	Frames string `json:"frames"` // the origin its page may hold frames from: the apps' server
}

// Windows is what EvWindows says.
type Windows struct {
	Open []Target `json:"open"`
}

// Options are what a Server needs besides what its windows call.
type Options struct {
	// Frames is the origin the windows' pages may hold frames from.
	Frames string
	// Changed is told when a window opens, closes or goes on to another
	// conversation.
	Changed func(Windows)
	// Start starts a window's process; nil starts this program again.
	Start func(spec Spec) (pid int, wait func(), err error)
}

// Server serves the windows of one main window.
type Server struct {
	target  any // what the windows call: the App
	secret  string
	url     string
	srv     *http.Server
	changed func(Windows)
	frames  string
	start   func(spec Spec) (pid int, wait func(), err error)
	telling sync.Mutex // one list told at a time, so the last told is the latest

	mu      sync.Mutex
	peers   map[string]*peer // by window id
	closing chan struct{}
	closed  bool
}

// peer is one window: started, and listening once its page can be told things.
type peer struct {
	target Target
	pid    int
	events chan event    // set while its process listens
	drop   chan struct{} // closed when it fell too far behind
}

type event struct {
	name string
	data []byte
}

// peerBuffer is how far a window may fall behind before it is closed: its
// page would show a conversation that is no longer so.
const peerBuffer = 8192

// New starts the bridge of a main window whose methods are target's.
func New(target any, o Options) (*Server, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("a window of its own needs a port on this computer: %w", err)
	}
	b := &Server{
		target: target, secret: randomHex(32), url: "http://" + ln.Addr().String(), changed: o.Changed,
		frames: o.Frames, start: o.Start, peers: map[string]*peer{}, closing: make(chan struct{}),
	}
	if b.start == nil {
		b.start = startWindow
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
func startWindow(spec Spec) (int, func(), error) {
	program, err := os.Executable()
	if err != nil {
		return 0, nil, err
	}
	data, _ := json.Marshal(spec)
	cmd := exec.Command(program)
	cmd.Env = append(os.Environ(), Env+"="+string(data))
	if err := cmd.Start(); err != nil {
		return 0, nil, fmt.Errorf("the window could not be started: %w", err)
	}
	return cmd.Process.Pid, func() { _ = cmd.Wait() }, nil
}

// Open shows a conversation in a window of its own: the one that shows it
// already comes forward, or a new one is started. data is the app's data
// folder and theme the one the window shows before its page has drawn.
func (b *Server) Open(target Target, data, theme string) error {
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
			nativewin.AllowForeground(p.pid)
		}
		if p.events != nil {
			select {
			case p.events <- event{name: evShow, data: []byte("null")}:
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

	pid, wait, err := b.start(Spec{Bridge: b.url, Secret: b.secret, ID: id, Target: target, Data: data, Theme: theme, Frames: b.frames})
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
func (b *Server) forget(id string, p *peer) {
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
func (b *Server) tell() {
	if b.changed == nil {
		return
	}
	b.telling.Lock()
	defer b.telling.Unlock()
	b.changed(b.List())
}

// List says which conversations are open in windows of their own.
func (b *Server) List() Windows {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := Windows{Open: []Target{}}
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

// Publish passes an event of the main window's page on to every window.
func (b *Server) Publish(name string, payload any) {
	if name == EvWindows {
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
		case p.events <- event{name: name, data: data}:
		default:
			close(p.drop)
			p.events = nil
		}
	}
}

// Close tells every window that the main window is closing, and stops.
func (b *Server) Close() {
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

func (b *Server) authed(next http.HandlerFunc) http.HandlerFunc {
	want := []byte("Bearer " + b.secret)
	return func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), want) != 1 {
			http.Error(w, "not a window of this app", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

// call is a method call of a window's page, and answer its answer.
type call struct {
	Method string            `json:"method"`
	Args   []json.RawMessage `json:"args"`
}

type answer struct {
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
}

func (b *Server) serveCall(w http.ResponseWriter, r *http.Request) {
	var c call
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<20)).Decode(&c); err != nil {
		http.Error(w, "a call the bridge cannot read", http.StatusBadRequest)
		return
	}
	var out answer
	result, err := dispatch(b.target, c.Method, c.Args)
	if err != nil {
		out.Error = err.Error()
	} else if out.Result, err = json.Marshal(result); err != nil {
		out.Error = err.Error()
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

// serveShows hears that a window went on to another conversation: a fork of
// its own, or a new one.
func (b *Server) serveShows(w http.ResponseWriter, r *http.Request) {
	var shows struct {
		ID     string `json:"id"`
		Target Target `json:"target"`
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
func (b *Server) serveEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "no streaming here", http.StatusInternalServerError)
		return
	}
	id := r.URL.Query().Get("id")
	events := make(chan event, peerBuffer)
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
	send := func(e event) bool {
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
			send(event{name: evQuit, data: []byte("null")})
			return
		case <-r.Context().Done():
			return
		}
	}
}

// randomHex is n random bytes, in hex.
func randomHex(n int) string {
	raw := make([]byte, n)
	_, _ = rand.Read(raw)
	return hex.EncodeToString(raw)
}

// Host is where the bridge listens, host:port: an address of Spark's own,
// which the browser beside a conversation refuses.
func (b *Server) Host() string { return strings.TrimPrefix(b.url, "http://") }
