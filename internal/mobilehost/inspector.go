package mobilehost

import (
	"bytes"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path"
	"regexp"
	"strings"
	"sync"
)

// The Appium Inspector's web build, the dist-browser folder of the
// appium-inspector-plugin npm package (Apache-2.0), put in inspector/dist by
// frontend/scripts/fetch-inspector.mjs when Spark is built. A build without it
// has no Inspector to show; the Mobile tab says so.
//
//go:embed all:inspector
var bundled embed.FS

//go:embed addon.js
var addon []byte

// inspectorFiles is the Inspector's build, nil when Spark was built without it.
func inspectorFiles() fs.FS {
	sub, err := fs.Sub(bundled, "inspector/dist")
	if err != nil {
		return nil
	}
	if _, err := fs.Stat(sub, "index.html"); err != nil {
		return nil
	}
	return sub
}

// HasInspector says whether this build of Spark holds the Inspector.
func HasInspector() bool { return inspectorFiles() != nil }

// Server serves the Inspector on the loopback address, on an origin of its own
// (no page of Spark's or of an app shares it), and passes the Inspector's
// WebDriver calls on to the recording core, with the core's key added. The
// Inspector's build names its files under /inspector/, so it is served there;
// the calls go under /wd/<token>/, which only the Inspector's address holds.
type Server struct {
	// Core is the recording core the calls go to.
	Core *Core
	// Lang, when set, is the language of Spark's page: the notes the Inspector
	// shows are in it.
	Lang func() string

	mu     sync.Mutex
	ln     net.Listener
	token  string
	origin string
	files  fs.FS
}

// Start listens on the loopback address, on a port of its own.
func (s *Server) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ln != nil {
		return nil
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		ln.Close()
		return err
	}
	s.ln, s.token, s.files = ln, hex.EncodeToString(raw), inspectorFiles()
	s.origin = "http://" + ln.Addr().String()
	go func() { _ = http.Serve(ln, s) }()
	return nil
}

// Origin is where the server answers, "" before Start.
func (s *Server) Origin() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.origin
}

// Close stops listening.
func (s *Server) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ln != nil {
		_ = s.ln.Close()
		s.ln = nil
	}
}

// recordingID is the form of a recording's id in the core.
var recordingID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,79}$`)

// InspectorURL is the Inspector, attached to the session of a recording; ""
// when there is no Inspector or the server has not started.
func (s *Server) InspectorURL(recording, session string) string {
	s.mu.Lock()
	origin, token, files := s.origin, s.token, s.files
	s.mu.Unlock()
	if origin == "" || files == nil || !recordingID.MatchString(recording) {
		return ""
	}
	u, _ := url.Parse(origin)
	port := u.Port()
	state := map[string]any{
		"serverType": "remote",
		"server": map[string]any{"remote": map[string]any{
			"hostname": "127.0.0.1", "port": port, "path": "/wd/" + token + "/" + recording, "ssl": false,
		}},
	}
	if session != "" {
		state["attachSessId"] = session
	}
	data, _ := json.Marshal(state)
	lang := "en"
	if s.Lang != nil {
		lang = s.Lang()
	}
	// The Inspector reads ?state= into its session builder and, with
	// autoStart=1 and a session id, attaches straight away.
	return origin + "/inspector/?state=" + url.QueryEscape(string(data)) + "&autoStart=1&spark_lang=" + url.QueryEscape(lang)
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	origin, token, files := s.origin, s.token, s.files
	s.mu.Unlock()
	switch p := r.URL.Path; {
	case strings.HasPrefix(p, "/wd/"):
		// Calls from a page of another origin (a site in the Browser tab, an
		// app) are refused, whatever they name: only the Inspector, on this
		// origin, drives the device.
		if o := r.Header.Get("Origin"); o != "" && o != origin {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		s.webDriver(w, r, token)
	case p == "/spark-inspector-addon.js":
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(addon)
	case p == "/inspector":
		http.Redirect(w, r, "/inspector/?"+r.URL.RawQuery, http.StatusTemporaryRedirect)
	case strings.HasPrefix(p, "/inspector/") && files != nil:
		s.inspector(w, r, files, strings.TrimPrefix(p, "/inspector/"))
	default:
		http.NotFound(w, r)
	}
}

// inspector serves a file of the Inspector's build; any other path is one of
// its own routes, which its page handles.
func (s *Server) inspector(w http.ResponseWriter, r *http.Request, files fs.FS, name string) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	name = path.Clean("/" + name)[1:]
	if name != "" && name != "index.html" {
		if data, err := fs.ReadFile(files, name); err == nil {
			if kind := mime.TypeByExtension(path.Ext(name)); kind != "" {
				w.Header().Set("Content-Type", kind)
			}
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			_, _ = w.Write(data)
			return
		}
	}
	page, err := fs.ReadFile(files, "index.html")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	// Spark's additions (addon.js); the Inspector's own files stay as published.
	tag := []byte(`<script src="/spark-inspector-addon.js"></script>`)
	if i := bytes.LastIndex(page, []byte("</body>")); i >= 0 {
		page = append(append(append([]byte{}, page[:i]...), tag...), page[i:]...)
	} else {
		page = append(page, tag...)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	// The Inspector talks to its own origin only: the calls to the device.
	w.Header().Set("Content-Security-Policy", "connect-src 'self'; object-src 'none'; base-uri 'self'; form-action 'none'")
	w.Header().Set("Referrer-Policy", "no-referrer")
	_, _ = w.Write(page)
}

// webDriver passes a call of the Inspector, /wd/<token>/<recording>/..., on
// to the recording core's /wd/<recording>/..., with the key.
func (s *Server) webDriver(w http.ResponseWriter, r *http.Request, token string) {
	rest := strings.TrimPrefix(r.URL.Path, "/wd/")
	given, rest, _ := strings.Cut(rest, "/")
	if token == "" || given != token {
		http.NotFound(w, r)
		return
	}
	recording, _, _ := strings.Cut(rest, "/")
	if !recordingID.MatchString(recording) {
		http.NotFound(w, r)
		return
	}
	addr, key, ok := s.Core.running()
	if !ok {
		writeWebDriverError(w, "mobile-auto's recording core is not running: start the recording again in Spark's Mobile tab")
		return
	}
	proxy := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL.Scheme, pr.Out.URL.Host = "http", addr
			pr.Out.URL.Path = "/wd/" + rest
			pr.Out.URL.RawPath = ""
			pr.Out.Host = addr
			for _, h := range []string{"Origin", "Referer", "Cookie", "Sec-Fetch-Site", "Sec-Fetch-Mode", "Sec-Fetch-Dest"} {
				pr.Out.Header.Del(h)
			}
			pr.Out.Header.Set(KeyHeader, key)
		},
		Transport: &http.Transport{Proxy: nil},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			writeWebDriverError(w, "mobile-auto's recording core did not answer: "+err.Error())
		},
	}
	proxy.ServeHTTP(w, r)
}

// writeWebDriverError answers as a WebDriver server does, which the Inspector shows.
func writeWebDriverError(w http.ResponseWriter, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusBadGateway)
	_ = json.NewEncoder(w).Encode(map[string]any{"value": map[string]any{"error": "unknown error", "message": message}})
}
