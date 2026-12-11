// Package fakeportal imitates the part of the EFP Portal that Spark
// talks to: the approval of a desktop sign-in, the member's connectors as the
// tools want them configured, the tools for download, the assistant types
// with their instructions and skills, the list of the member's apps, the
// app's own builds, and the reports of what the app used. The
// demo mode runs it inside the app, and the tests check the app against it.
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
	"encoding/pem"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	exampleapps "engineering-flow-platform-spark/examples/apps"
	"engineering-flow-platform-spark/internal/demo/fakegithub"
	"engineering-flow-platform-spark/internal/platform"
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

// Type is an assistant type on offer. Files is what its kit holds, by the
// path inside the archive: AGENTS.md, instructions/..., portal/welcome.md,
// portal/cards.yaml, skills/...
type Type struct {
	ID          string
	Name        string
	Description string
	Icon        string
	Files       map[string]string
}

// Server is a Portal with one member.
type Server struct {
	// Deny makes the approval page answer as if the member pressed Cancel.
	Deny bool
	// Pace is the pause between the pieces of a download, so that a person
	// can watch it happen.
	Pace time.Duration
	// Tamper names a tool whose download differs from the checksum published
	// for it; "certificates" names the list of certificate authorities.
	Tamper string
	// Keep makes a sign-in outlive this server: the demo's Portal starts anew
	// with the app, and the app's sign-in from the last run should still count.
	Keep bool
	// Minimum is the oldest version of the app that is answered; one that is
	// older, or does not say which it is, gets 426 wherever a sign-in counts.
	Minimum string
	// KitProblem, when set, is why no kit can be made: the kits answer 502 with it.
	KitProblem string
	// NoApps makes this a Portal whose apps are switched off.
	NoApps bool
	// TamperApp makes the Spark apps' bundles differ from the digest the list names.
	TamperApp bool
	// HideApp leaves an app out of the list and answers 404 for its files, as a take-down does.
	HideApp string
	// NoAnyone makes it a Portal that allows no link for anyone.
	NoAnyone bool
	// Member is who signs in, when a test wants somebody else than the
	// demo's member: the name, the account name and, where the Portal says
	// it, the GitHub login.
	Member struct{ Name, Username, GitHubLogin string }
	// Old makes this a Portal from before assistant types and apps
	// were offered to the app: it sends no types and has none of the addresses.
	Old bool
	// FailDeploy makes the deployments of apps published from Spark fail.
	FailDeploy bool
	// Asked is every request for a picker's list (suggestions.go), as it came.
	Asked []string

	mu           sync.Mutex
	certificates []byte // the certificate authorities the tools trust; nil for none
	builds       map[string]*build // the app's own builds, by platform; "" is Windows
	codes      map[string]string // code -> challenge
	tokens     map[string]bool
	connectors []obj
	files      map[string]File
	order      []string
	types      []Type
	Downloads  map[string]int // tool -> times fetched; "kit:<id>" for a type's kit
	// CertificateDownloads is how often the list of certificate authorities was fetched.
	CertificateDownloads int
	shares     map[string]*Share
	forms      map[string]*connectorForm // the connectors the member may change from the app
	reports    []UsageReport
	mux        *http.ServeMux
	// The apps published from Spark (publish.go), read from this GitHub.
	github      *fakegithub.GitHub
	published   []*publishedApp
	nextApp     int
	nextRelease int
}

// New returns a Portal whose member has Image analysis, Jira, Confluence,
// GitHub, Jenkins, HEET and BrowserStack set up, and has not set up the rest.
func New() *Server {
	s := &Server{codes: map[string]string{}, tokens: map[string]bool{}, files: map[string]File{}, Downloads: map[string]int{}}
	// A stand-in for the public authorities: one block, which nothing parses.
	s.certificates = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte("Spark demo stand-in for the public certificate authorities")})
	for _, f := range []File{
		{Name: "inspect-image", About: "Image analysis: read one screenshot, photo, diagram or chart in the project folder with AI Platform's vision model", Config: true},
		{Name: "jira", About: "Jira issues: read, search, comment, move", Config: true},
		{Name: "confluence", About: "Confluence pages: read, search, write", Config: true},
		{Name: "gh", About: "GitHub CLI for GitHub's API: issues, pull requests, Actions runs, releases and gh api. Always name the repository with -R owner/repo", Config: true, Zip: true},
		{Name: "jenkins", About: "Jenkins jobs, builds and logs", Config: true},
		{Name: "nexus", About: "Nexus components and artifacts", Config: true},
		{Name: "splunk", About: "Splunk searches", Config: true},
		{Name: "pgsql", About: "PostgreSQL queries", Config: true},
		{Name: "heet", About: "HEET requests", Config: true},
		{Name: "mobile-auto", About: "BrowserStack App Automate: real Android and iOS devices in BrowserStack's cloud. Start with mobile-auto commands --json", Config: true},
		{Name: "aws-auth", About: "sign in to AWS accounts and EKS clusters", Config: true},
		{Name: "aws", About: "the AWS command line", Zip: true},
		{Name: "kubectl", About: "the Kubernetes command line"},
	} {
		// Stand-ins for programs: text of a size that takes a moment to fetch.
		f.Data = bytes.Repeat([]byte("Spark demo stand-in for "+f.Name+".\n"), 6000)
		s.SetFile(f)
	}
	instance := func(name, address string, secret string) obj {
		return obj{"name": name, "base_url": address, "rest_path": "/rest/api/2",
			"auth": obj{"type": "bearer_token", "token": "${" + secret + "}"}}
	}
	s.connectors = []obj{
		// inspect-image's own configuration file, not a section of the tools'.
		{"id": "image_analysis", "title": "Image analysis", "about": "Screenshots, photos and diagrams, read through AI Platform", "configured": true, "source": "member",
			"tools": []string{"inspect-image"}, "hosts": []string{"https://aip.demo.example", "https://sts.demo.example"},
			"config": obj{"version": 1,
				"inspect_image": obj{"provider": "ai_platform", "defaults": obj{"model": "gpt-5.4"}, "limits": obj{"max_image_bytes": 25 << 20}},
				"ai_platform": obj{
					"chat": obj{"host": "https://aip.demo.example", "uri": "/v1/api/v1/chat/completions"},
					"ib2b": obj{"host": "https://sts.demo.example", "uri": "/dsp/rest-sts/iB2B?_action=translate"},
					"auth": obj{"username": "demo", "password": "${EFPD_S1}", "usercase": "efp-demo"},
				}},
			"secrets": obj{"EFPD_S1": "made-up-ai-platform-password"}},
		{"id": "jira", "title": "Jira", "about": "Issues and projects", "configured": true, "source": "member",
			"tools": []string{"jira"}, "hosts": []string{"https://jira.demo.example"},
			"config":  obj{"version": 1, "jira": obj{"default_instance": "main", "instances": []obj{instance("main", "https://jira.demo.example", "EFPD_S1")}}},
			"secrets": obj{"EFPD_S1": "made-up-jira-token"}},
		{"id": "confluence", "title": "Confluence", "about": "Pages and spaces", "configured": true, "source": "group",
			"tools": []string{"confluence"}, "hosts": []string{"https://wiki.demo.example"},
			"config":  obj{"version": 1, "confluence": obj{"default_instance": "wiki", "instances": []obj{instance("wiki", "https://wiki.demo.example", "EFPD_S1")}}},
			"secrets": obj{"EFPD_S1": "made-up-confluence-token"}},
		{"id": "github", "title": "GitHub", "about": "Repositories, issues and pull requests", "configured": true, "source": "member",
			"tools": []string{"gh"}, "hosts": []string{"https://github.com", "https://api.github.com"},
			"config":  obj{"github": obj{"host": "github.com", "token": "${EFPD_S1}"}},
			"secrets": obj{"EFPD_S1": "made-up-github-token"}},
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
		// mobile-auto's section, which its helpers read after a command ends.
		{"id": "browserstack", "title": "BrowserStack", "about": "Real mobile devices for app tests", "configured": true, "source": "member",
			"tools":   []string{"mobile-auto"},
			"hosts":   []string{"https://api-cloud.browserstack.com", "https://hub.browserstack.com", "https://local-downloads.browserstack.com"},
			"config":  obj{"version": 1, "mobile-auto": obj{"default_provider": "browserstack", "defaults": obj{"platform": "android", "network_mode": "public"}, "browserstack": obj{"username": "demo", "access_key": "${EFPD_S1}"}, "local_devices": obj{"enabled": true}}},
			"secrets": obj{"EFPD_S1": "made-up-browserstack-key"}},
		{"id": "nexus", "title": "Nexus", "about": "Components and artifacts", "configured": false, "source": "", "tools": []string{"nexus"}},
		{"id": "splunk", "title": "Splunk", "about": "Log searches", "configured": false, "source": "", "tools": []string{"splunk"}},
		{"id": "pgsql", "title": "PostgreSQL", "about": "Database queries", "configured": false, "source": "", "tools": []string{"pgsql"}},
		// Set up, so that ASG refresh check (app-7) has accounts: the demo's aws-auth names three.
		{"id": "aws", "title": "AWS", "about": "Accounts and EKS clusters", "configured": true, "source": "member",
			"tools": []string{"aws-auth", "aws", "kubectl"}, "hosts": []string{"https://adfs.demo.example", "https://sts.amazonaws.com"}},
	}

	s.types = []Type{
		{ID: "type-developer", Name: "Developer", Description: "Code, reviews and pull requests", Icon: "code", Files: map[string]string{
			"AGENTS.md":                               "# Developer assistant\n\nYou help a member of the engineering team with their code. Read before you change, and say what you verified.\n",
			"instructions/review.instructions.md":     "# Reviews\n\nReview a change for correctness first, then for clarity.\n",
			"instructions/git.instructions.md":        "# Git\n\nCommit small, and never push without being asked.\n",
			"skills/README.md":                        "# Skills\n",
			"skills/review-pull-request/skill.md":     "---\nname: review-pull-request\ndescription: Review a pull request and list what should change before it is merged\ntriggers: [review, 评审]\n---\n\n# Review a pull request\n\nFollow checklist.md.\n",
			"skills/review-pull-request/checklist.md": "- tests\n- naming\n- error handling\n",
			"skills/write_tests/SKILL.md":             "---\nname: Write Tests\ndescription: Write unit tests for the code the member points at\n---\n\n# Write tests\n",
			"portal/welcome.md":                       demoWelcome,
			"portal/cards.yaml":                       demoCards,
		}},
		{ID: "type-analyst", Name: "Business analyst", Description: "Requirements, stories and roadmaps", Icon: "briefcase", Files: map[string]string{
			"AGENTS.md": "# Business analyst assistant\n\nYou help a member turn what the business needs into requirements a team can build.\n",
			"skills/write-product-requirements/skill.md": "---\nname: write-product-requirements\ndescription: Write a product requirements document from notes and interviews\n---\n\n# Write product requirements\n",
			"skills/break-down-user-stories/skill.md":    "---\nname: break-down-user-stories\ndescription: Break a requirement down into user stories with acceptance criteria\n---\n\n# Break down user stories\n",
		}},
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /desktop/authorize", s.authorize)
	mux.HandleFunc("POST /api/desktop/token", s.issue)
	mux.HandleFunc("DELETE /api/desktop/token", s.revoke)
	mux.HandleFunc("GET /api/desktop/profile", s.profile)
	mux.HandleFunc("GET /api/desktop/tools/{name}", s.download)
	mux.HandleFunc("GET /api/desktop/certificates", s.downloadCertificates)
	mux.HandleFunc("GET /api/desktop/release", s.release)
	mux.HandleFunc("GET /api/desktop/release/{file}", s.program)
	mux.HandleFunc("GET /api/desktop/kits/{id}", s.kit)
	mux.HandleFunc("GET /api/desktop/apps", s.apps)
	mux.HandleFunc("GET /api/desktop/apps/{id}/bundle", s.appBundle)
	mux.HandleFunc("GET /api/desktop/apps/{id}/icon", s.appIcon)
	mux.HandleFunc("GET /api/desktop/shares/{key}", s.shareState)
	mux.HandleFunc("PUT /api/desktop/shares/{key}", s.putShare)
	mux.HandleFunc("PATCH /api/desktop/shares/{key}", s.shareScope)
	mux.HandleFunc("DELETE /api/desktop/shares/{key}", s.unshare)
	mux.HandleFunc("GET /api/desktop/connectors/{id}", s.connectorForm)
	mux.HandleFunc("PUT /api/desktop/connectors/{id}", s.saveConnector)
	mux.HandleFunc("POST /api/desktop/connectors/{id}/mode", s.connectorMode)
	mux.HandleFunc("POST /api/desktop/usage", s.usage)
	mux.HandleFunc("GET /api/desktop/suggestions", s.suggestionSources)
	mux.HandleFunc("GET /api/desktop/suggestions/{source}", s.suggestions)
	s.publishRoutes(mux)
	mux.HandleFunc("GET /", s.page)
	s.mux = mux
	return s
}

// SetType adds an assistant type, or replaces the one with the same id.
func (s *Server) SetType(t Type) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.types {
		if s.types[i].ID == t.ID {
			s.types[i] = t
			return
		}
	}
	s.types = append(s.types, t)
}

// RemoveType takes an assistant type off offer.
func (s *Server) RemoveType(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := s.types[:0]
	for _, t := range s.types {
		if t.ID != id {
			kept = append(kept, t)
		}
	}
	s.types = kept
}

// kitArchive packs a type's files. Names are sorted and dates fixed, so that
// the archive, and with it the name the Portal gives it, is the same every time.
func kitArchive(t Type) []byte {
	names := make([]string, 0, len(t.Files))
	for name := range t.Files {
		names = append(names, name)
	}
	sort.Strings(names)
	var buf bytes.Buffer
	archive := zip.NewWriter(&buf)
	for _, name := range names {
		header := &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: time.Unix(1700000000, 0)}
		header.SetMode(0o644)
		if out, err := archive.CreateHeader(header); err == nil {
			_, _ = out.Write([]byte(t.Files[name]))
		}
	}
	_ = archive.Close()
	return buf.Bytes()
}

// member answers 404 for an Old Portal, 426 and 401 as the other addresses
// do, and reports whether the request may go on.
func (s *Server) member(w http.ResponseWriter, r *http.Request) bool {
	if s.Old {
		http.NotFound(w, r)
		return false
	}
	if s.tooOld(w, r) {
		return false
	}
	if _, ok := s.signedIn(r); !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return false
	}
	return true
}

func refuse(w http.ResponseWriter, status int, detail string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(obj{"detail": detail})
}

func (s *Server) kit(w http.ResponseWriter, r *http.Request) {
	if !s.member(w, r) {
		return
	}
	id := r.PathValue("id")
	s.mu.Lock()
	var found *Type
	for i := range s.types {
		if s.types[i].ID == id {
			found = &s.types[i]
		}
	}
	problem, pace := s.KitProblem, s.Pace
	var data []byte
	if found != nil {
		data = kitArchive(*found)
	}
	s.mu.Unlock()
	switch {
	case found == nil:
		refuse(w, http.StatusNotFound, "Not found")
		return
	case problem != "":
		refuse(w, http.StatusBadGateway, problem)
		return
	}
	sum := sha256.Sum256(data)
	etag := `"` + hex.EncodeToString(sum[:])[:24] + `"`
	w.Header().Set("ETag", etag)
	for _, known := range strings.Split(r.Header.Get("If-None-Match"), ",") {
		if strings.TrimSpace(known) == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}
	s.mu.Lock()
	s.Downloads["kit:"+id]++
	s.mu.Unlock()
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	if pace > 0 {
		time.Sleep(4 * pace) // a moment, so that a person sees it being fetched
	}
	_, _ = w.Write(data)
}

func (s *Server) apps(w http.ResponseWriter, r *http.Request) {
	if !s.member(w, r) {
		return
	}
	if s.NoApps {
		writeJSON(w, obj{"enabled": false, "page": "", "apps": []obj{}})
		return
	}
	list := []obj{}
	for _, app := range s.listed() {
		if app.id == s.HideApp {
			continue
		}
		sum := sha256.Sum256(app.bundle)
		list = append(list, obj{
			"id": app.id, "name": app.name, "description": app.description, "owner": app.owner, "mine": app.mine,
			"version": app.version, "entry": app.entry, "permissions": app.permissions,
			"bundle": obj{"size": len(app.bundle), "sha256": hex.EncodeToString(sum[:]), "url": "/api/desktop/apps/" + app.id + "/bundle"},
			"icon":   "/api/desktop/apps/" + app.id + "/icon?v=1", "page": "/app#/apps/" + app.id,
		})
	}
	writeJSON(w, obj{"enabled": true, "page": "/app#/apps", "apps": list})
}

// sparkApp is a Spark app of the stand-in Portal: the example app, as the
// member's own and as one shared with them.
type sparkApp struct {
	id, name, description, owner string
	mine                         bool
	permissions                  []string
	bundle, icon                 []byte
	version, entry               string
}

// listed are the apps the list holds: the examples, and those published from Spark.
func (s *Server) listed() []sparkApp {
	return append(append([]sparkApp(nil), sparkApps()...), s.publishedApps()...)
}

var (
	sparkOnce sync.Once
	sparkList []sparkApp
)

func sparkApps() []sparkApp {
	sparkOnce.Do(func() {
		hello := exampleapps.Hello()
		bundle := zipOf(hello)
		icon, _ := fs.ReadFile(hello, "icon.png")
		// The three test evidence apps, each of one colleague's.
		evidence := func(id, name, description, version string, files fs.FS, permissions ...string) sparkApp {
			icon, _ := fs.ReadFile(files, "icon.png")
			return sparkApp{id: id, name: name, description: description, owner: "Chan Tai Man", permissions: permissions,
				bundle: zipOf(files), icon: icon, version: version, entry: "index.html"}
		}
		sparkList = []sparkApp{
			{id: "app-1", name: "Hello Spark", description: "A note, a folder and a Jira issue", owner: "Demo Member",
				mine: true, permissions: []string{"files", "connector:jira"}, bundle: bundle, icon: icon, version: "1a2b3c4d5e6f", entry: "index.html"},
			{id: "app-3", name: "Team checklist", description: "The same example, shared by a colleague", owner: "Chan Tai Man",
				permissions: []string{}, bundle: bundle, icon: icon, version: "1a2b3c4d5e6f", entry: "index.html"},
			evidence("app-4", "Phone screenshots", "A phone's screenshots copied and sorted into a folder per test case",
				"7e57e71de4d1", exampleapps.PhoneScreenshots(), "files", "device", "model"),
			evidence("app-5", "Stitch and compress", "A case's screenshots stitched, its recordings compressed",
				"7e57e71de4c2", exampleapps.StitchAndCompress(), "files"),
			evidence("app-6", "Upload evidence", "Each case's evidence checked and uploaded to Zephyr or Confluence",
				"7e57e71de4d3", exampleapps.UploadEvidence(), "files", "model", "connector:jira", "connector:confluence"),
			evidence("app-7", "ASG refresh check", "An Auto Scaling group's instance refresh watched, with a report on Confluence",
				"a5e9c0d1f2b7", exampleapps.AsgRefreshCheck(), "connector:aws", "connector:confluence", "browser", "assistant"),
		}
	})
	return sparkList
}

// zipOfFiles packs files by their paths, as zipOf does.
func zipOfFiles(files map[string][]byte) []byte {
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	var buf bytes.Buffer
	out := zip.NewWriter(&buf)
	for _, name := range names {
		f, err := out.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)})
		if err == nil {
			_, _ = f.Write(files[name])
		}
	}
	_ = out.Close()
	return buf.Bytes()
}

// zipOf packs an app's files as the Portal does: plain files, one fixed time.
func zipOf(files fs.FS) []byte {
	var buf bytes.Buffer
	out := zip.NewWriter(&buf)
	_ = fs.WalkDir(files, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(files, path)
		if err != nil {
			return err
		}
		header := &zip.FileHeader{Name: path, Method: zip.Deflate, Modified: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)}
		f, err := out.CreateHeader(header)
		if err != nil {
			return err
		}
		_, err = f.Write(data)
		return err
	})
	_ = out.Close()
	return buf.Bytes()
}

func (s *Server) sparkApp(w http.ResponseWriter, r *http.Request) (sparkApp, bool) {
	if !s.member(w, r) {
		return sparkApp{}, false
	}
	id := r.PathValue("id")
	for _, app := range s.listed() {
		if app.id == id && id != s.HideApp && !s.NoApps {
			return app, true
		}
	}
	http.NotFound(w, r)
	return sparkApp{}, false
}

func (s *Server) appBundle(w http.ResponseWriter, r *http.Request) {
	app, ok := s.sparkApp(w, r)
	if !ok {
		return
	}
	data := app.bundle
	if s.TamperApp {
		data = append(append([]byte{}, data[:len(data)-1]...), data[len(data)-1]^0xff)
	}
	w.Header().Set("Content-Type", "application/zip")
	_, _ = w.Write(data)
}

func (s *Server) appIcon(w http.ResponseWriter, r *http.Request) {
	app, ok := s.sparkApp(w, r)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "image/png")
	_, _ = w.Write(app.icon)
}

// page stands for every page of the Portal the app sends a browser to.
func (s *Server) page(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(`<!doctype html><html lang="en"><head><meta charset="utf-8"><title>EFP Portal (demo)</title>` +
		`<meta name="viewport" content="width=device-width, initial-scale=1"><style>` +
		`body{font:15px/1.6 system-ui,"Segoe UI",sans-serif;margin:0;min-height:100vh;display:grid;place-items:center;background:#fff;color:#212121}` +
		`main{max-width:28rem;padding:2rem}h1{font-size:1.15rem;margin:0 0 .4rem}p{margin:0;color:#606060}` +
		`@media(prefers-color-scheme:dark){body{background:#191919;color:#f5f5f5}p{color:#b8b8b8}}</style></head>` +
		`<body><main><h1>The demo has no Portal behind it</h1><p>With a real EFP Portal this is the page Spark opened: ` +
		`an app, a task, a shared conversation, or your settings.</p></main></body></html>`))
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

// Reconfigure replaces a connector's settings, as a change on the Portal's
// Connectors page would; the app sees it at its next look at the profile.
func (s *Server) Reconfigure(id string, config, secrets map[string]any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.connectors {
		if c["id"] == id {
			c["config"], c["secrets"] = config, secrets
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
	writeJSON(w, obj{"token": token, "user": s.whoSignsIn()})
}

// whoSignsIn is the member as the Portal names them: the demo's member
// unless the server was given another. A GitHub login is sent only where
// there is one, as a Portal that does not know it sends none.
func (s *Server) whoSignsIn() obj {
	who := obj{"username": "demo", "name": "Demo Member"}
	if s.Member.Username != "" || s.Member.Name != "" {
		who = obj{"username": s.Member.Username, "name": s.Member.Name}
	}
	if s.Member.GitHubLogin != "" {
		who["github_login"] = s.Member.GitHubLogin
	}
	return who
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
	answer := obj{"user": s.whoSignsIn(), "settings_url": "/app/settings",
		"connectors": s.connectors, "tools": tools}
	if !s.Old {
		types := []obj{}
		for _, t := range s.types {
			types = append(types, obj{"id": t.ID, "name": t.Name, "description": t.Description, "icon": t.Icon})
		}
		answer["assistant_types"] = types
		answer["certificates"] = nil
		if s.certificates != nil {
			sum := sha256.Sum256(s.certificates)
			answer["certificates"] = obj{"size": len(s.certificates), "sha256": hex.EncodeToString(sum[:]), "url": platform.WithQuery("/api/desktop/certificates", on)}
		}
	}
	data, _ := json.Marshal(answer)
	s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(data)
}

// SetCertificates sets the list of certificate authorities the Portal hands
// out; nil makes it a Portal with none.
func (s *Server) SetCertificates(data []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.certificates = data
}

func (s *Server) downloadCertificates(w http.ResponseWriter, r *http.Request) {
	if s.tooOld(w, r) {
		return
	}
	if _, ok := s.signedIn(r); !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	s.mu.Lock()
	data, tamper := s.certificates, s.Tamper == "certificates"
	s.CertificateDownloads++
	s.mu.Unlock()
	if data == nil {
		http.NotFound(w, r)
		return
	}
	if tamper {
		data = append([]byte(nil), data...)
		data[len(data)/2] ^= 0xff
	}
	send(w, r, data, 0)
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
	program []byte
	served  []byte // what a download gets; differs from program when tampered with
	version string
}

// Offer puts a Windows build of the app itself on offer, the way a deployment
// does with what the app's own build made: the program and its version. The
// Portal adds the size and the checksum it finds.
func (s *Server) Offer(program []byte, version string) {
	s.OfferFor("", program, version)
}

// OfferFor puts a build on offer for a platform: for a Mac, a zip of the app.
func (s *Server) OfferFor(on string, file []byte, version string) {
	if platform.IsWindows(on) {
		on = ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.builds == nil {
		s.builds = map[string]*build{}
	}
	s.builds[on] = &build{program: file, served: file, version: version}
	s.Downloads["app"] = 0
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
		"minimum": minimum, "platform": named, "url": "/api/desktop/release/" + platform.AppFile(on)})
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
		s.Downloads["app"]++
	}
	s.mu.Unlock()
	if b == nil {
		http.NotFound(w, r)
		return
	}
	send(w, r, b.served, pace)
}

var agentVersion = regexp.MustCompile(`\bSpark/(\d+(?:\.\d+){1,3})`)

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
	_, _ = w.Write([]byte(`{"detail":"This version of Spark is too old for this Portal."}`))
	return true
}

// UsageReport is one report of what the app used, as the stand-in received it.
type UsageReport struct {
	Member bool // it came with a sign-in
	Body   obj
}

// Reports lists the reports of what the app used, in the order they came.
func (s *Server) Reports() []UsageReport {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]UsageReport{}, s.reports...)
}

// usage takes a report of what the app used: with a sign-in for its member,
// without one for its installation alone. A sign-in it shows must be good.
func (s *Server) usage(w http.ResponseWriter, r *http.Request) {
	if s.Old {
		http.NotFound(w, r)
		return
	}
	if s.tooOld(w, r) {
		return
	}
	member := r.Header.Get("Authorization") != ""
	if _, ok := s.signedIn(r); member && !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	var body obj
	if err := json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&body); err != nil {
		refuse(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	calls, _ := body["calls"].([]any)
	if installation, _ := body["installation"].(string); installation == "" {
		refuse(w, http.StatusBadRequest, "Invalid usage report")
		return
	}
	s.mu.Lock()
	s.reports = append(s.reports, UsageReport{Member: member, Body: body})
	s.mu.Unlock()
	writeJSON(w, obj{"accepted": len(calls), "known": 0, "refused": 0, "dropped": 0})
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}

// Share is a conversation the app shared, as the stand-in keeps it.
type Share struct {
	Token    string
	Scope    string
	Copy     json.RawMessage // what the app sent, scope and images included
	Messages int
	Images   int
	Created  time.Time
	Updated  time.Time
}

// SharedCopy returns what the app last sent for a conversation, and whether it was shared.
func (s *Server) SharedCopy(key string) (Share, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	found, ok := s.shares[key]
	if !ok {
		return Share{}, false
	}
	return *found, true
}

func (s *Server) shareAnswer(found *Share) obj {
	answer := obj{"shared": false, "group_name": "Demo team", "anyone_enabled": !s.NoAnyone}
	if found != nil {
		answer["shared"] = true
		answer["url"] = "/share/" + found.Token
		answer["scope"] = found.Scope
		answer["created_at"] = found.Created.UTC().Format("2006-01-02T15:04:05Z")
		answer["updated_at"] = found.Updated.UTC().Format("2006-01-02T15:04:05Z")
		answer["message_count"] = found.Messages
	}
	return answer
}

func (s *Server) scopeProblem(scope string) string {
	switch scope {
	case "group", "members":
		return ""
	case "anyone":
		if s.NoAnyone {
			return "Sharing with anyone is turned off on this Portal"
		}
		return ""
	}
	return "Choose who can open the link: your group, the Portal's members, or anyone."
}

func (s *Server) shareState(w http.ResponseWriter, r *http.Request) {
	if !s.member(w, r) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	writeJSON(w, s.shareAnswer(s.shares[r.PathValue("key")]))
}

func (s *Server) putShare(w http.ResponseWriter, r *http.Request) {
	if !s.member(w, r) {
		return
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, 32<<20))
	if err != nil {
		refuse(w, http.StatusBadRequest, "The shared conversation could not be read.")
		return
	}
	var sent struct {
		Scope    string `json:"scope"`
		Messages []obj  `json:"messages"`
		Images   []struct {
			FileID string `json:"file_id"`
			Data   string `json:"data"`
		} `json:"images"`
	}
	if json.Unmarshal(data, &sent) != nil || sent.Messages == nil {
		refuse(w, http.StatusBadRequest, "The shared conversation could not be read.")
		return
	}
	if problem := s.scopeProblem(sent.Scope); problem != "" {
		refuse(w, http.StatusBadRequest, problem)
		return
	}
	for _, image := range sent.Images {
		content, err := base64.StdEncoding.DecodeString(image.Data)
		sum := sha256.Sum256(content)
		if err != nil || hex.EncodeToString(sum[:]) != image.FileID {
			refuse(w, http.StatusBadRequest, "The shared conversation could not be read.")
			return
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.shares == nil {
		s.shares = map[string]*Share{}
	}
	key := r.PathValue("key")
	found := s.shares[key]
	now := time.Now()
	if found == nil {
		found = &Share{Token: randomToken(), Created: now}
		s.shares[key] = found
	}
	found.Scope, found.Copy, found.Messages, found.Images, found.Updated = sent.Scope, data, len(sent.Messages), len(sent.Images), now
	writeJSON(w, s.shareAnswer(found))
}

func (s *Server) shareScope(w http.ResponseWriter, r *http.Request) {
	if !s.member(w, r) {
		return
	}
	var sent struct {
		Scope string `json:"scope"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&sent)
	s.mu.Lock()
	defer s.mu.Unlock()
	found := s.shares[r.PathValue("key")]
	if found == nil {
		refuse(w, http.StatusNotFound, "This conversation is not shared")
		return
	}
	if problem := s.scopeProblem(sent.Scope); problem != "" {
		refuse(w, http.StatusBadRequest, problem)
		return
	}
	found.Scope = sent.Scope
	writeJSON(w, s.shareAnswer(found))
}

func (s *Server) unshare(w http.ResponseWriter, r *http.Request) {
	if !s.member(w, r) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key := r.PathValue("key")
	if s.shares[key] == nil {
		refuse(w, http.StatusNotFound, "This conversation is not shared")
		return
	}
	delete(s.shares, key)
	w.WriteHeader(http.StatusNoContent)
}

func randomToken() string {
	raw := make([]byte, 24)
	_, _ = rand.Read(raw)
	return base64.RawURLEncoding.EncodeToString(raw)
}
