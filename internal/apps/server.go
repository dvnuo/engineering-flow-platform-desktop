package apps

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path"
	"strings"
	"sync"
	"time"
	"unicode"
)

// The server hands an app's pages to its frame from an address of its own,
// http://127.0.0.1:<port>/<run token>/app/<session>/, and nothing else:
//
//   - only on the loopback address, and only to a request that names it as
//     its host (a page elsewhere cannot borrow it through a name of its own);
//   - only under the token of this run of Spark, compared in constant time;
//   - only to the app's own frame: a request that says where it comes from
//     must come from a sandboxed frame (Origin: null), so a page in the
//     member's browser cannot read an app's files even with the address;
//   - every answer with a policy that lets the page load from its own
//     address alone and talk to nothing else (no fetch elsewhere, no frame,
//     no form sent anywhere), so what an app reads leaves only through Spark.
//
// The frame itself is sandboxed without allow-same-origin: it has no origin,
// so it can reach neither Spark's own page nor its bindings, and Spark's page
// lets frames load from this server only. (Spark's own asset server cannot
// serve the frame: WebView2 hands it the frame's page, not what the page loads.)

//go:embed sdk/spark-app.js sdk/spark-app.css sdk/dev.js
var sdkFiles embed.FS

// reserved is the part of an app's address that is Spark's: the SDK and file links.
const reserved = "_spark/"

// Session is one open app: its files, and the links to the member's files it was given.
type Session struct {
	ID     string
	App    string // the app's id
	Name   string
	Owner  string
	Files  fs.FS
	Entry  string
	Ctx    context.Context // ends when the app is closed
	cancel context.CancelFunc

	// Dev is set for an app tried beside the conversation of the assistant
	// that makes it: its pages get Spark's helper (sdk/dev.js), which tells
	// Spark what they log and carries out what the assistant asks of them.
	Dev bool

	// Scheduled is set for a session Spark opened out of sight to do one of
	// the app's tasks on a schedule: no one is watching it.
	Scheduled *Scheduled

	allowed map[string]bool // what the member allowed and the app still asks for

	mu    sync.Mutex
	links map[string]link   // link id -> a file of the member's the page may show
	picks map[string]string // file id -> a file the member picked for the app
}

type link struct {
	path string
	root string // the folder it must stay in, links followed; "" for a file the member picked
}

// Scheduled is what a scheduled session is for, and how its page reports.
type Scheduled struct {
	Task string    // the task's id, as the app declares it
	Name string    // the task's name
	Due  time.Time // the time it came due; zero for a run started by hand
	// Started is told when the page has loaded and asked what to do; Finish
	// once, when it says it is done (ok) or failed, with its own words.
	Started func()
	Finish  func(ok bool, text string)
}

// Allowed says whether the app may use a permission now.
func (s *Session) Allowed(permission string) bool { return s.allowed[permission] }

// pick remembers a file the member picked, for the app to read by its id.
func (s *Session) pick(path string) string {
	id := randomID(8)
	s.mu.Lock()
	s.picks[id] = path
	s.mu.Unlock()
	return id
}

func (s *Session) picked(id string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	path, ok := s.picks[id]
	return path, ok
}

// Server serves the pages of the open apps.
type Server struct {
	token    string
	listener net.Listener
	srv      *http.Server

	mu       sync.Mutex
	sessions map[string]*Session
	previews map[string]*preview // what the preview panel shows (internal/desktop/preview.go)
	opened   uint64              // previews opened so far
}

func randomID(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err) // there is no way on without randomness
	}
	return hex.EncodeToString(b)
}

// Start listens on a free port of the loopback address.
func Start() (*Server, error) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("apps cannot be served on this computer: %w", err)
	}
	s := &Server{token: randomID(24), listener: listener, sessions: map[string]*Session{}}
	s.srv = &http.Server{Handler: s, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = s.srv.Serve(listener) }()
	return s, nil
}

// EndAll closes every open app; the server goes on.
func (s *Server) EndAll() {
	s.mu.Lock()
	for id, sess := range s.sessions {
		sess.cancel()
		delete(s.sessions, id)
	}
	s.mu.Unlock()
}

// Close stops the server and every open app.
func (s *Server) Close() {
	s.EndAll()
	_ = s.srv.Close()
}

// Host is the server's host and port, as a request must name them.
func (s *Server) Host() string { return s.listener.Addr().String() }

// Origin is where every app's frame loads from: what Spark's own page lets frames load.
func (s *Server) Origin() string { return "http://" + s.Host() }

// FramePrefix is the part of every app address that is this run's.
func (s *Server) FramePrefix() string { return s.Origin() + "/" + s.token + "/app/" }

func (s *Server) base(sess *Session) string { return s.FramePrefix() + sess.ID + "/" }

// Open starts a session for an app's files, with what it may use; its address is URL(session).
func (s *Server) Open(app, name, owner string, files fs.FS, entry string, allowed []string) *Session {
	return s.open(app, name, owner, files, entry, allowed, false, nil)
}

// OpenDev is Open for an app being made, tried beside its assistant's
// conversation: its pages get Spark's helper.
func (s *Server) OpenDev(app, name, owner string, files fs.FS, entry string, allowed []string) *Session {
	return s.open(app, name, owner, files, entry, allowed, true, nil)
}

// OpenScheduled is Open for one of the app's tasks, run on a schedule with
// no one watching: what needs the member is refused (dispatch.go).
func (s *Server) OpenScheduled(app, name, owner string, files fs.FS, entry string, allowed []string, task *Scheduled) *Session {
	return s.open(app, name, owner, files, entry, allowed, false, task)
}

func (s *Server) open(app, name, owner string, files fs.FS, entry string, allowed []string, dev bool, task *Scheduled) *Session {
	ctx, cancel := context.WithCancel(context.Background())
	sess := &Session{
		ID: randomID(16), App: app, Name: name, Owner: owner, Files: files, Entry: entry, Ctx: ctx, cancel: cancel, Dev: dev,
		Scheduled: task, allowed: map[string]bool{}, links: map[string]link{}, picks: map[string]string{},
	}
	for _, p := range allowed {
		sess.allowed[p] = true
	}
	s.mu.Lock()
	s.sessions[sess.ID] = sess
	s.mu.Unlock()
	return sess
}

// URL is the address of the app's first page.
func (s *Server) URL(sess *Session) string { return s.base(sess) + sess.Entry }

// Session finds an open app.
func (s *Server) Session(id string) (*Session, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[id]
	return sess, ok
}

// End closes an app: its tools are stopped and its links stop working.
func (s *Server) End(id string) {
	s.mu.Lock()
	sess, ok := s.sessions[id]
	delete(s.sessions, id)
	s.mu.Unlock()
	if ok {
		sess.cancel()
	}
}

// EndApp closes every open session of one app (it was taken back or removed).
func (s *Server) EndApp(app string) {
	s.mu.Lock()
	var ended []*Session
	for id, sess := range s.sessions {
		if sess.App == app {
			ended = append(ended, sess)
			delete(s.sessions, id)
		}
	}
	s.mu.Unlock()
	for _, sess := range ended {
		sess.cancel()
	}
}

// Link makes an address for one of the member's files, for the app's page to
// show; root, when given, is the folder the file must still be in when served.
func (s *Server) Link(sess *Session, file, root string) string {
	id := randomID(12)
	sess.mu.Lock()
	sess.links[id] = link{path: file, root: root}
	sess.mu.Unlock()
	return s.base(sess) + reserved + "file/" + id + "/" + path.Base(strings.ReplaceAll(file, `\`, "/"))
}

// policy lets an app's page load from its own address only and send nothing anywhere.
func policy(base string) string {
	return strings.Join([]string{
		"default-src 'none'",
		"script-src " + base + " 'unsafe-inline'",
		"style-src " + base + " 'unsafe-inline'",
		"img-src " + base + " data: blob:",
		"media-src " + base + " data: blob:",
		"font-src " + base + " data:",
		"connect-src " + base,
		"frame-src 'none'",
		"worker-src 'none'",
		"object-src 'none'",
		"form-action 'none'",
		"base-uri 'none'",
	}, "; ")
}

var mimeTypes = map[string]string{
	".html": "text/html; charset=utf-8", ".htm": "text/html; charset=utf-8",
	".js": "text/javascript; charset=utf-8", ".mjs": "text/javascript; charset=utf-8",
	".css": "text/css; charset=utf-8", ".json": "application/json", ".map": "application/json",
	".txt": "text/plain; charset=utf-8", ".md": "text/plain; charset=utf-8", ".csv": "text/csv; charset=utf-8",
	".svg": "image/svg+xml", ".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif",
	".webp": "image/webp", ".ico": "image/x-icon", ".bmp": "image/bmp",
	".woff": "font/woff", ".woff2": "font/woff2", ".ttf": "font/ttf", ".otf": "font/otf",
	".mp4": "video/mp4", ".webm": "video/webm", ".mov": "video/quicktime", ".mp3": "audio/mpeg", ".wav": "audio/wav", ".ogg": "audio/ogg",
	".pdf": "application/pdf", ".wasm": "application/wasm", ".xml": "application/xml",
}

// mimeOf is the type of a file by its name, from a table of Spark's own: what
// a computer's settings say about .js is not always text/javascript.
func mimeOf(name string) string {
	if t, ok := mimeTypes[strings.ToLower(path.Ext(name))]; ok {
		return t
	}
	return "application/octet-stream"
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", "no-store")
	if r.Host != s.Host() {
		http.Error(w, "not here", http.StatusMisdirectedRequest)
		return
	}
	// A sandboxed frame has no origin: everything it loads is a request from elsewhere.
	h.Set("Access-Control-Allow-Origin", "*")
	// No web page may read what is served here, apps' pages or previews.
	origin := r.Header.Get("Origin")
	if strings.HasPrefix(origin, "http://") || strings.HasPrefix(origin, "https://") {
		http.Error(w, "not for this page", http.StatusForbidden)
		return
	}
	if r.Method == http.MethodOptions {
		h.Set("Access-Control-Allow-Methods", "GET, HEAD")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "read only", http.StatusMethodNotAllowed)
		return
	}
	// /<token>/app/<session>/<file> or /<token>/preview/<id>/<file>
	rest := strings.TrimPrefix(r.URL.Path, "/")
	token, rest, _ := strings.Cut(rest, "/")
	if subtle.ConstantTimeCompare([]byte(token), []byte(s.token)) != 1 {
		http.NotFound(w, r)
		return
	}
	kind, rest, _ := strings.Cut(rest, "/")
	sessionID, file, _ := strings.Cut(rest, "/")
	if kind == "preview" {
		// The browser's own PDF viewer asks from an origin of its own.
		s.servePreview(w, r, sessionID, file)
		return
	}
	// An app's page is asked for by its sandboxed frame alone.
	if origin != "" && origin != "null" {
		http.Error(w, "not for this page", http.StatusForbidden)
		return
	}
	sess, ok := s.Session(sessionID)
	if kind != "app" || !ok {
		http.NotFound(w, r)
		return
	}
	h.Set("Content-Security-Policy", policy(s.base(sess)))
	if file == "" {
		file = sess.Entry
	}
	if strings.HasPrefix(file, reserved) {
		s.serveSpark(w, r, sess, strings.TrimPrefix(file, reserved))
		return
	}
	if !validName(file) {
		http.NotFound(w, r)
		return
	}
	data, err := fs.ReadFile(sess.Files, file)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if sess.Dev && strings.HasPrefix(mimeOf(file), "text/html") {
		data = withHelper(data, s.base(sess)+reserved+devScript)
	}
	h.Set("Content-Type", mimeOf(file))
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
}

// devScript is the helper put into the pages of an app being tried.
const devScript = "dev.js"

// withHelper puts the helper's script into a page as its first script: in
// its head, or before anything else when it has none, so that it hears what
// the page's own scripts log from their first line.
func withHelper(page []byte, src string) []byte {
	tag := []byte(`<script src="` + html.EscapeString(src) + `"></script>`)
	at := 0
	lower := asciiLower(page)
	for _, name := range []string{"head", "html"} {
		if i := openTag(lower, name); i >= 0 {
			if end := bytes.IndexByte(lower[i:], '>'); end >= 0 {
				at = i + end + 1
				break
			}
		}
	}
	if at == 0 {
		// A page with neither: after its doctype, if it has one.
		if trimmed := bytes.TrimLeftFunc(lower, isSpace); bytes.HasPrefix(trimmed, []byte("<!doctype")) {
			start := len(lower) - len(trimmed)
			if end := bytes.IndexByte(lower[start:], '>'); end >= 0 {
				at = start + end + 1
			}
		}
	}
	out := make([]byte, 0, len(page)+len(tag))
	out = append(out, page[:at]...)
	out = append(out, tag...)
	return append(out, page[at:]...)
}

// isSpace says whether a character is space between parts of a page: what
// may stand before its doctype, a byte-order mark too.
func isSpace(r rune) bool { return unicode.IsSpace(r) || r == 0xFEFF }

// asciiLower lowers A to Z alone, so that every byte stays where it was.
func asciiLower(page []byte) []byte {
	out := make([]byte, len(page))
	for i, c := range page {
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		out[i] = c
	}
	return out
}

// openTag finds the first <name ...> tag in a page written in lower case:
// <head> or <head lang=..>, not <header>.
func openTag(lower []byte, name string) int {
	from := 0
	for {
		i := bytes.Index(lower[from:], []byte("<"+name))
		if i < 0 {
			return -1
		}
		i += from
		next := i + 1 + len(name)
		if next >= len(lower) {
			return -1
		}
		switch lower[next] {
		case '>', '/':
			return i
		}
		if isSpace(rune(lower[next])) {
			return i
		}
		from = next
	}
}

// serveSpark answers the addresses that are Spark's: the SDK, and the member's files the app was given links to.
func (s *Server) serveSpark(w http.ResponseWriter, r *http.Request, sess *Session, rest string) {
	if rest == devScript && !sess.Dev {
		http.NotFound(w, r)
		return
	}
	switch rest {
	case "spark-app.js", "spark-app.css", devScript:
		data, err := sdkFiles.ReadFile("sdk/" + rest)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", mimeOf(rest))
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
		return
	}
	id, _, ok := strings.Cut(strings.TrimPrefix(rest, "file/"), "/")
	if !ok || !strings.HasPrefix(rest, "file/") {
		http.NotFound(w, r)
		return
	}
	sess.mu.Lock()
	target, ok := sess.links[id]
	sess.mu.Unlock()
	if !ok || (target.root != "" && !inside(target.path, target.root)) {
		http.NotFound(w, r)
		return
	}
	file := target.path
	f, err := os.Open(file)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	// Shown, never run: a page among the member's files gets no script.
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; img-src 'self'; media-src 'self'; style-src 'unsafe-inline'")
	w.Header().Set("Content-Type", mimeOf(file))
	http.ServeContent(w, r, "", info.ModTime(), f)
}

// readAll reads at most limit bytes, and says when there was more.
func readAll(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("too large")
	}
	return data, nil
}
