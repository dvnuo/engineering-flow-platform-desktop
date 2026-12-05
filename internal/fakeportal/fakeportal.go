// Package fakeportal imitates the part of the EFP Portal that EFP Desktop
// talks to: the approval of a desktop sign-in, the member's connectors as the
// tools want them configured, the tools for download, and the app's own
// builds. The demo mode runs it inside the app, and the tests check the app
// against it.
//
// Nothing here is a credential of a real system: the addresses end in
// .example and the secrets say that they are made up.
package fakeportal

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"engineering-flow-platform-desktop/internal/platform"
)

type obj = map[string]any

// File is one tool on offer.
type File struct {
	Name   string
	About  string
	Hidden bool
	Config bool
	Zip    bool // served as an archive that holds the program (<name>.exe, or <name> for a Mac) in a folder
	Data   []byte
	Raw    []byte // when set, served as it is: an archive made by the caller
}

// Server is a Portal with one member.
type Server struct {
	// Deny makes the approval page answer as if the member pressed Cancel.
	Deny bool
	// Pace is the pause between the pieces of a download, so that a person
	// can watch it happen.
	Pace time.Duration
	// Tamper names a tool whose download differs from the checksum published for it.
	Tamper string
	// Keep makes a sign-in outlive this server: the demo's Portal starts anew
	// with the app, and the app's sign-in from the last run should still count.
	Keep bool
	// Minimum is the oldest version of the app that is answered; one that is
	// older, or does not say which it is, gets 426 wherever a sign-in counts.
	Minimum string

	mu         sync.Mutex
	builds     map[string]*build // the app's own builds, by platform; "" is Windows
	codes      map[string]string // code -> challenge
	tokens     map[string]bool
	connectors []obj
	files      map[string]File
	order      []string
	Downloads  map[string]int // tool -> times fetched
	mux        *http.ServeMux
}

// New returns a Portal whose member has Jira, Confluence, Jenkins and HEET set
// up, and has not set up the rest.
func New() *Server {
	s := &Server{codes: map[string]string{}, tokens: map[string]bool{}, files: map[string]File{}, Downloads: map[string]int{}}
	for _, f := range []File{
		{Name: "jira", About: "Jira issues: read, search, comment, move", Config: true},
		{Name: "confluence", About: "Confluence pages: read, search, write", Config: true},
		{Name: "jenkins", About: "Jenkins jobs, builds and logs", Config: true},
		{Name: "nexus", About: "Nexus components and artifacts", Config: true},
		{Name: "splunk", About: "Splunk searches", Config: true},
		{Name: "pgsql", About: "PostgreSQL queries", Config: true},
		{Name: "heet", About: "HEET requests", Config: true},
		{Name: "aws-auth", About: "sign in to AWS accounts and EKS clusters", Config: true},
		{Name: "aws", About: "the AWS command line", Zip: true},
		{Name: "kubectl", About: "the Kubernetes command line"},
	} {
		// Stand-ins for programs: text of a size that takes a moment to fetch.
		f.Data = bytes.Repeat([]byte("EFP Desktop demo stand-in for "+f.Name+".\n"), 6000)
		s.SetFile(f)
	}
	instance := func(name, address string, secret string) obj {
		return obj{"name": name, "base_url": address, "rest_path": "/rest/api/2",
			"auth": obj{"type": "bearer_token", "token": "${" + secret + "}"}}
	}
	s.connectors = []obj{
		{"id": "jira", "title": "Jira", "about": "Issues and projects", "configured": true, "source": "member",
			"tools": []string{"jira"}, "hosts": []string{"https://jira.demo.example"},
			"config":  obj{"version": 1, "jira": obj{"default_instance": "main", "instances": []obj{instance("main", "https://jira.demo.example", "EFPD_S1")}}},
			"secrets": obj{"EFPD_S1": "made-up-jira-token"}},
		{"id": "confluence", "title": "Confluence", "about": "Pages and spaces", "configured": true, "source": "group",
			"tools": []string{"confluence"}, "hosts": []string{"https://wiki.demo.example"},
			"config":  obj{"version": 1, "confluence": obj{"default_instance": "wiki", "instances": []obj{instance("wiki", "https://wiki.demo.example", "EFPD_S1")}}},
			"secrets": obj{"EFPD_S1": "made-up-confluence-token"}},
		{"id": "jenkins", "title": "Jenkins", "about": "Jobs, builds and logs", "configured": true, "source": "platform",
			"tools": []string{"jenkins"}, "hosts": []string{"https://ci.demo.example"},
			"config": obj{"version": 1, "jenkins": obj{"default_instance": "ci", "instances": []obj{
				{"name": "ci", "base_url": "https://ci.demo.example", "rest_path": "",
					"auth": obj{"type": "basic_api_key", "username": "demo", "api_key": "${EFPD_S1}"}}}}},
			"secrets": obj{"EFPD_S1": "made-up-jenkins-token"}},
		{"id": "heet", "title": "HEET", "about": "HEET requests", "configured": true, "source": "member",
			"tools": []string{"heet"}, "hosts": []string{"https://heet.demo.example"},
			"config":  obj{"version": 1, "heet": obj{"token": "${EFPD_S1}"}},
			"secrets": obj{"EFPD_S1": "made-up-heet-token"}},
		{"id": "nexus", "title": "Nexus", "about": "Components and artifacts", "configured": false, "source": "", "tools": []string{"nexus"}},
		{"id": "splunk", "title": "Splunk", "about": "Log searches", "configured": false, "source": "", "tools": []string{"splunk"}},
		{"id": "pgsql", "title": "PostgreSQL", "about": "Database queries", "configured": false, "source": "", "tools": []string{"pgsql"}},
		{"id": "aws", "title": "AWS", "about": "Accounts and EKS clusters", "configured": false, "source": "",
			"tools": []string{"aws-auth", "aws", "kubectl"}},
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /desktop/authorize", s.authorize)
	mux.HandleFunc("POST /api/desktop/token", s.issue)
	mux.HandleFunc("DELETE /api/desktop/token", s.revoke)
	mux.HandleFunc("GET /api/desktop/profile", s.profile)
	mux.HandleFunc("GET /api/desktop/tools/{name}", s.download)
	mux.HandleFunc("GET /api/desktop/release", s.release)
	mux.HandleFunc("GET /api/desktop/release/{file}", s.program)
	s.mux = mux
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.mux.ServeHTTP(w, r) }

// SetFile adds a tool, or replaces what is served for it.
func (s *Server) SetFile(f File) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, known := s.files[f.Name]; !known {
		s.order = append(s.order, f.Name)
	}
	s.files[f.Name] = f
}

// Configure sets whether the member has set a connector up.
func (s *Server) Configure(id string, yes bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.connectors {
		if c["id"] == id {
			c["configured"] = yes
		}
	}
}

// RevokeAll ends every sign-in, as removing the member's desktops on the Portal would.
func (s *Server) RevokeAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tokens = map[string]bool{}
}

func random() string {
	raw := make([]byte, 24)
	_, _ = rand.Read(raw)
	return base64.RawURLEncoding.EncodeToString(raw)
}

// authorize stands for the page where the member presses Allow: it answers at
// once, as if they had.
func (s *Server) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	port, err := strconv.Atoi(q.Get("port"))
	if err != nil || port < 1024 || port > 65535 || q.Get("challenge") == "" || q.Get("state") == "" {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	back := url.Values{"state": {q.Get("state")}}
	if s.Deny {
		back.Set("error", "denied")
	} else {
		code := random()
		s.mu.Lock()
		s.codes[code] = q.Get("challenge")
		s.mu.Unlock()
		back.Set("code", code)
	}
	http.Redirect(w, r, "http://127.0.0.1:"+strconv.Itoa(port)+"/callback?"+back.Encode(), http.StatusFound)
}

func (s *Server) issue(w http.ResponseWriter, r *http.Request) {
	if s.tooOld(w, r) {
		return
	}
	var body struct{ Code, Verifier, Name string }
	if json.NewDecoder(r.Body).Decode(&body) != nil {
		http.Error(w, `{"detail":"bad request"}`, http.StatusBadRequest)
		return
	}
	sum := sha256.Sum256([]byte(body.Verifier))
	s.mu.Lock()
	challenge, ok := s.codes[body.Code]
	delete(s.codes, body.Code) // a code works once
	valid := ok && challenge == base64.RawURLEncoding.EncodeToString(sum[:])
	token := ""
	if valid {
		token = "efpd_" + random()
		s.tokens[token] = true
	}
	s.mu.Unlock()
	if !valid {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"detail":"The sign-in code is not valid or has expired."}`))
		return
	}
	writeJSON(w, obj{"token": token, "user": obj{"username": "demo", "name": "Demo Member"}})
}

func (s *Server) signedIn(r *http.Request) (string, bool) {
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	s.mu.Lock()
	defer s.mu.Unlock()
	return token, token != "" && (s.tokens[token] || s.Keep && strings.HasPrefix(token, "efpd_"))
}

func (s *Server) revoke(w http.ResponseWriter, r *http.Request) {
	token, ok := s.signedIn(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	s.mu.Lock()
	delete(s.tokens, token)
	s.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

// asked is the platform a request names, as the key the builds are kept
// under: "" for Windows, which is also what an app that names none is.
func asked(r *http.Request) string {
	name := r.URL.Query().Get("platform")
	if platform.IsWindows(name) {
		return ""
	}
	return name
}

// payload is what a tool's download consists of, for a platform.
func payload(f File, on string) []byte {
	if f.Raw != nil {
		return f.Raw
	}
	if !f.Zip {
		return f.Data
	}
	var buf bytes.Buffer
	archive := zip.NewWriter(&buf)
	// Dates are fixed so that the archive, and with it its checksum, is the same every time.
	for _, entry := range []struct {
		name string
		data []byte
	}{{f.Name + "/README.txt", []byte("demo\n")}, {f.Name + "/" + platform.Executable(f.Name, on), f.Data}} {
		header := &zip.FileHeader{Name: entry.name, Method: zip.Store, Modified: time.Unix(1700000000, 0)}
		header.SetMode(0o755) // a Mac runs only what is marked as a program
		out, err := archive.CreateHeader(header)
		if err == nil {
			_, _ = out.Write(entry.data)
		}
	}
	_ = archive.Close()
	return buf.Bytes()
}

func (s *Server) profile(w http.ResponseWriter, r *http.Request) {
	if s.tooOld(w, r) {
		return
	}
	if _, ok := s.signedIn(r); !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	on := asked(r)
	s.mu.Lock()
	tools := []obj{}
	for _, name := range s.order {
		f := s.files[name]
		data := payload(f, on)
		sum := sha256.Sum256(data)
		kind := ""
		if f.Zip {
			kind = "zip"
		}
		tools = append(tools, obj{"name": f.Name, "about": f.About, "hidden": f.Hidden, "config": f.Config,
			"size": len(data), "sha256": hex.EncodeToString(sum[:]), "archive": kind, "url": platform.WithQuery("/api/desktop/tools/"+f.Name, on)})
	}
	answer := obj{"user": obj{"username": "demo", "name": "Demo Member"}, "settings_url": "/app/settings",
		"connectors": s.connectors, "tools": tools}
	data, _ := json.Marshal(answer)
	s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(data)
}

func (s *Server) download(w http.ResponseWriter, r *http.Request) {
	if s.tooOld(w, r) {
		return
	}
	if _, ok := s.signedIn(r); !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	s.mu.Lock()
	f, ok := s.files[r.PathValue("name")]
	if ok {
		s.Downloads[f.Name]++
	}
	pace, tamper := s.Pace, s.Tamper
	s.mu.Unlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	data := payload(f, asked(r))
	if tamper == f.Name {
		data = append([]byte(nil), data...)
		data[len(data)/2] ^= 0xff
	}
	send(w, r, data, pace)
}

// send writes a download in pieces, with a pause between them when asked.
func send(w http.ResponseWriter, r *http.Request, data []byte, pace time.Duration) {
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	const pieces = 12
	step := len(data)/pieces + 1
	for start := 0; start < len(data); start += step {
		if _, err := w.Write(data[start:min(len(data), start+step)]); err != nil {
			return
		}
		if pace > 0 {
			if flusher, ok := w.(http.Flusher); ok {
				flusher.Flush()
			}
			select {
			case <-r.Context().Done():
				return
			case <-time.After(pace):
			}
		}
	}
}

// build is a build of the app itself on offer.
type build struct {
	program   []byte
	served    []byte // what a download gets; differs from program when tampered with
	version   string
	signature string
}

// Offer puts a Windows build of the app itself on offer, the way a deployment
// does with what the app's own build made: the program, its version, and that
// build's signature. The Portal adds the size and the checksum it finds.
func (s *Server) Offer(program []byte, version, signature string) {
	s.OfferFor("", program, version, signature)
}

// OfferFor puts a build on offer for a platform: for a Mac, a zip of the app.
func (s *Server) OfferFor(on string, file []byte, version, signature string) {
	if platform.IsWindows(on) {
		on = ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.builds == nil {
		s.builds = map[string]*build{}
	}
	s.builds[on] = &build{program: file, served: file, version: version, signature: signature}
	s.Downloads["efp-desktop"] = 0
}

// Withdraw takes the app's builds off offer.
func (s *Server) Withdraw() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.builds = nil
}

// Swap makes the download of the app's build another file than the one on
// offer, as someone who can change the Portal's files could.
func (s *Server) Swap(served []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, b := range s.builds {
		b.served = served
	}
}

// The two addresses of the app's own builds need no sign-in: an app that can
// no longer sign in must still find the build that can.
func (s *Server) release(w http.ResponseWriter, r *http.Request) {
	on := asked(r)
	s.mu.Lock()
	b, minimum := s.builds[on], s.Minimum
	s.mu.Unlock()
	if b == nil {
		http.NotFound(w, r)
		return
	}
	named := on
	if named == "" {
		named = platform.Windows
	}
	sum := sha256.Sum256(b.program)
	writeJSON(w, obj{"version": b.version, "size": len(b.program), "sha256": hex.EncodeToString(sum[:]),
		"signature": b.signature, "minimum": minimum, "platform": named, "url": "/api/desktop/release/" + platform.AppFile(on)})
}

func (s *Server) program(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	var b *build
	for on, offered := range s.builds {
		if platform.AppFile(on) == r.PathValue("file") {
			b = offered
		}
	}
	pace := s.Pace
	if b != nil {
		s.Downloads["efp-desktop"]++
	}
	s.mu.Unlock()
	if b == nil {
		http.NotFound(w, r)
		return
	}
	send(w, r, b.served, pace)
}

var agentVersion = regexp.MustCompile(`\bEFP-Desktop/(\d+(?:\.\d+){1,3})`)

// older says whether version a comes before version b; missing parts count as 0.
func older(a, b string) bool {
	left, right := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < 4; i++ {
		var l, r int
		if i < len(left) {
			l, _ = strconv.Atoi(left[i])
		}
		if i < len(right) {
			r, _ = strconv.Atoi(right[i])
		}
		if l != r {
			return l < r
		}
	}
	return false
}

// tooOld answers 426 to an app older than Minimum, and reports that it did.
func (s *Server) tooOld(w http.ResponseWriter, r *http.Request) bool {
	s.mu.Lock()
	minimum := s.Minimum
	s.mu.Unlock()
	if minimum == "" {
		return false
	}
	found := agentVersion.FindStringSubmatch(r.Header.Get("User-Agent"))
	if found != nil && !older(found[1], minimum) {
		return false
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUpgradeRequired)
	_, _ = w.Write([]byte(`{"detail":"This version of EFP Desktop is too old for this Portal."}`))
	return true
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}
