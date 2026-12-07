// Package fakegithub is a stand-in for the part of GitHub a release goes
// through: the build publishes one (internal/ghrelease), and the EFP Portal
// later reads the latest and downloads its files. It also keeps the
// repositories Spark publishes apps to (repos.go).
//
// Like GitHub it serves the API on one address and the files on another: the
// API answers a download with a redirect to a link that is its own
// permission, and the files' address refuses a request that carries a token,
// which is how a caller that forwards its token is found out.
package fakegithub

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"time"
)

type asset struct {
	id   int64
	name string
	data []byte
}

type release struct {
	id     int64
	tag    string
	title  string
	notes  string
	commit string
	assets []*asset
}

// GitHub holds the releases. Serve API() and Files() on two addresses and
// say in FilesURL where the second one is.
type GitHub struct {
	Token    string
	APIURL   string
	FilesURL string
	// Login is the account the token belongs to, which owns the
	// repositories made through the API (repos.go); "member" when unset.
	Login string

	mu        sync.Mutex
	next      int64
	releases  map[string][]*release // by owner/name, oldest first
	calls     []string
	repos     map[string]*repository // by owner/name in lower case
	blobsSent int
}

// BlobsSent counts the files whose content was sent to a repository.
func (g *GitHub) BlobsSent() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.blobsSent
}

// New makes an empty GitHub that takes one token.
func New(token string) *GitHub {
	return &GitHub{Token: token, releases: map[string][]*release{}}
}

// Start serves a GitHub on two local addresses until the returned function
// is called.
func Start(token string) (*GitHub, func()) {
	g := New(token)
	api, files := httptest.NewServer(g.API()), httptest.NewServer(g.Files())
	g.APIURL, g.FilesURL = api.URL, files.URL
	return g, func() { api.Close(); files.Close() }
}

// Calls lists what the API was asked, as "METHOD path".
func (g *GitHub) Calls() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.calls...)
}

// Seed puts a release there as an earlier run would have left it.
func (g *GitHub) Seed(repo, tag string, files map[string][]byte) {
	g.mu.Lock()
	defer g.mu.Unlock()
	r := g.add(repo, tag, "", "", "")
	for name, data := range files {
		g.next++
		r.assets = append(r.assets, &asset{id: g.next, name: name, data: data})
	}
}

// Published describes a release: the commit it was made at, its title, and
// its files. ok is false when the repository has no release for the tag.
func (g *GitHub) Published(repo, tag string) (commit, title string, files map[string][]byte, ok bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	r := g.find(repo, tag)
	if r == nil {
		return "", "", nil, false
	}
	files = map[string][]byte{}
	for _, a := range r.assets {
		files[a.name] = a.data
	}
	return r.commit, r.title, files, true
}

func (g *GitHub) add(repo, tag, title, notes, commit string) *release {
	g.next++
	r := &release{id: g.next, tag: tag, title: title, notes: notes, commit: commit}
	g.releases[repo] = append(g.releases[repo], r)
	return r
}

func (g *GitHub) find(repo, tag string) *release {
	for _, r := range g.releases[repo] {
		if r.tag == tag {
			return r
		}
	}
	return nil
}

func (g *GitHub) describe(repo string, r *release) map[string]any {
	assets := []map[string]any{}
	for _, a := range r.assets {
		sum := sha256.Sum256(a.data)
		assets = append(assets, map[string]any{"id": a.id, "name": a.name, "size": len(a.data), "digest": "sha256:" + hex.EncodeToString(sum[:])})
	}
	return map[string]any{
		"id":               r.id,
		"tag_name":         r.tag,
		"name":             r.title,
		"body":             r.notes,
		"target_commitish": r.commit,
		"published_at":     time.Now().UTC().Format(time.RFC3339),
		"html_url":         fmt.Sprintf("%s/%s/releases/tag/%s", g.APIURL, repo, r.tag),
		"upload_url":       fmt.Sprintf("%s/upload/%s/%d{?name,label}", g.APIURL, repo, r.id),
		"assets":           assets,
	}
}

func answer(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func refuse(w http.ResponseWriter, status int, message string) {
	answer(w, status, map[string]string{"message": message})
}

// API is GitHub's REST API for releases.
func (g *GitHub) API() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		g.mu.Lock()
		defer g.mu.Unlock()
		g.calls = append(g.calls, req.Method+" "+req.URL.Path)
		if req.Header.Get("Authorization") != "Bearer "+g.Token {
			refuse(w, http.StatusUnauthorized, "Bad credentials")
			return
		}
		parts := strings.Split(strings.Trim(req.URL.Path, "/"), "/")
		// upload/<owner>/<name>/<release id>?name=<file>
		if len(parts) == 4 && parts[0] == "upload" && req.Method == http.MethodPost {
			g.upload(w, req, parts[1]+"/"+parts[2], parts[3])
			return
		}
		if g.repositories(w, req, parts) {
			return
		}
		if len(parts) < 4 || parts[0] != "repos" || parts[3] != "releases" {
			refuse(w, http.StatusNotFound, "Not Found")
			return
		}
		repo, rest := parts[1]+"/"+parts[2], parts[4:]
		switch {
		case len(rest) == 0 && req.Method == http.MethodPost:
			g.create(w, req, repo)
		case len(rest) == 1 && rest[0] == "latest" && req.Method == http.MethodGet:
			all := g.releases[repo]
			if len(all) == 0 {
				refuse(w, http.StatusNotFound, "Not Found")
				return
			}
			answer(w, http.StatusOK, g.describe(repo, all[len(all)-1]))
		case len(rest) == 2 && rest[0] == "tags" && req.Method == http.MethodGet:
			if r := g.find(repo, rest[1]); r != nil {
				answer(w, http.StatusOK, g.describe(repo, r))
				return
			}
			refuse(w, http.StatusNotFound, "Not Found")
		case len(rest) == 2 && rest[0] == "assets":
			g.asset(w, req, repo, rest[1])
		default:
			refuse(w, http.StatusNotFound, "Not Found")
		}
	})
}

func (g *GitHub) create(w http.ResponseWriter, req *http.Request, repo string) {
	var ask struct {
		Tag    string `json:"tag_name"`
		Commit string `json:"target_commitish"`
		Title  string `json:"name"`
		Notes  string `json:"body"`
	}
	if err := json.NewDecoder(io.LimitReader(req.Body, 1<<20)).Decode(&ask); err != nil || ask.Tag == "" {
		refuse(w, http.StatusUnprocessableEntity, "Validation Failed")
		return
	}
	if g.find(repo, ask.Tag) != nil {
		refuse(w, http.StatusUnprocessableEntity, "Validation Failed: already_exists")
		return
	}
	answer(w, http.StatusCreated, g.describe(repo, g.add(repo, ask.Tag, ask.Title, ask.Notes, ask.Commit)))
}

func (g *GitHub) upload(w http.ResponseWriter, req *http.Request, repo, releaseID string) {
	name := req.URL.Query().Get("name")
	for _, r := range g.releases[repo] {
		if strconv.FormatInt(r.id, 10) != releaseID {
			continue
		}
		for _, a := range r.assets {
			if a.name == name {
				refuse(w, http.StatusUnprocessableEntity, "Validation Failed: already_exists")
				return
			}
		}
		data, err := io.ReadAll(req.Body)
		if err != nil || name == "" || int64(len(data)) != req.ContentLength || req.Header.Get("Content-Type") != "application/octet-stream" {
			refuse(w, http.StatusBadRequest, "Bad upload")
			return
		}
		g.next++
		r.assets = append(r.assets, &asset{id: g.next, name: name, data: data})
		answer(w, http.StatusCreated, map[string]any{"id": g.next, "name": name, "size": len(data)})
		return
	}
	refuse(w, http.StatusNotFound, "Not Found")
}

func (g *GitHub) asset(w http.ResponseWriter, req *http.Request, repo, id string) {
	for _, r := range g.releases[repo] {
		for i, a := range r.assets {
			if strconv.FormatInt(a.id, 10) != id {
				continue
			}
			switch {
			case req.Method == http.MethodDelete:
				r.assets = append(r.assets[:i], r.assets[i+1:]...)
				w.WriteHeader(http.StatusNoContent)
			case req.Method == http.MethodGet && req.Header.Get("Accept") == "application/octet-stream":
				// The file itself is somewhere else, behind a link that needs no token.
				w.Header().Set("Location", fmt.Sprintf("%s/file/%d?signed=%s", g.FilesURL, a.id, g.signature(a.id)))
				w.WriteHeader(http.StatusFound)
			default:
				answer(w, http.StatusOK, map[string]any{"id": a.id, "name": a.name, "size": len(a.data)})
			}
			return
		}
	}
	refuse(w, http.StatusNotFound, "Not Found")
}

func (g *GitHub) signature(id int64) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s/%d", g.Token, id)))
	return hex.EncodeToString(sum[:8])
}

// Files is where the files of the releases are downloaded from. A request
// must come by a link the API made, and must not carry a token.
func (g *GitHub) Files() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		g.mu.Lock()
		defer g.mu.Unlock()
		if req.Header.Get("Authorization") != "" {
			http.Error(w, "a token was sent to the files' address", http.StatusBadRequest)
			return
		}
		id, err := strconv.ParseInt(strings.TrimPrefix(req.URL.Path, "/file/"), 10, 64)
		if err != nil || req.URL.Query().Get("signed") != g.signature(id) {
			http.Error(w, "not a link the API made", http.StatusForbidden)
			return
		}
		for _, all := range g.releases {
			for _, r := range all {
				for _, a := range r.assets {
					if a.id == id {
						w.Header().Set("Content-Type", "application/octet-stream")
						w.Header().Set("Content-Length", strconv.Itoa(len(a.data)))
						_, _ = w.Write(a.data)
						return
					}
				}
			}
		}
		http.NotFound(w, req)
	})
}
