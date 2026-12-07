package fakeportal

// Publishing from Spark (the Portal's DESKTOP_CONTRACT.md, section 11.3): the
// stand-in registers a repository of the stand-in GitHub that Spark pushed,
// accepts the invitation of its service account, deploys the branch's head
// into a bundle, and lists the app with the others from then on.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
	"time"

	"engineering-flow-platform-spark/internal/demo/fakegithub"
)

const (
	// FakeServiceAccount is the account the stand-in reads app repositories as.
	FakeServiceAccount = "efp-bot"
	// FakeGitHubHost is the GitHub the stand-in reads apps from.
	FakeGitHubHost = "github.com"
	// FakeOwner is the member's username, which an app's manifest lists under owners.
	FakeOwner = "demo"
)

type fakeRelease struct {
	id, kind, status, commit, message, problem string
	started, finished                          time.Time
	polls                                      int
	files                                      map[string][]byte
}

type publishedApp struct {
	id, name, description, visibility, repo string
	created                                 time.Time
	releases                                []*fakeRelease // oldest first
	current                                 *fakeRelease
}

// UseGitHub makes the stand-in read the apps Spark publishes from that GitHub.
func (s *Server) UseGitHub(g *fakegithub.GitHub) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.github = g
}

// Published says what the stand-in deployed of an app published from Spark:
// its name, who may open it, and the files of its current release.
func (s *Server) Published(id string) (name, visibility string, files map[string][]byte, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, app := range s.published {
		if app.id == id && app.current != nil {
			return app.name, app.visibility, app.current.files, true
		}
	}
	return "", "", nil, false
}

func (s *Server) publishRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/desktop/apps/publishing", s.publishing)
	mux.HandleFunc("GET /api/desktop/apps/mine", s.mine)
	mux.HandleFunc("POST /api/desktop/apps", s.publish)
	mux.HandleFunc("GET /api/desktop/apps/{id}/manage", s.manage)
	mux.HandleFunc("PATCH /api/desktop/apps/{id}", s.changeApp)
	mux.HandleFunc("POST /api/desktop/apps/{id}/deploy", s.deploy)
	mux.HandleFunc("GET /api/desktop/apps/{id}/releases/{release}", s.followRelease)
	mux.HandleFunc("POST /api/desktop/apps/{id}/rollback", s.rollBack)
	mux.HandleFunc("DELETE /api/desktop/apps/{id}", s.deleteApp)
}

// publishable answers as the routes do before they look at anything: 404 while apps are off.
func (s *Server) publishable(w http.ResponseWriter, r *http.Request) bool {
	if !s.member(w, r) {
		return false
	}
	if s.NoApps {
		http.NotFound(w, r)
		return false
	}
	return true
}

func refuseCode(w http.ResponseWriter, status int, code, detail string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(obj{"detail": detail, "code": code})
}

func when(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format("2006-01-02T15:04:05Z")
}

func (s *Server) releaseJSON(app *publishedApp, r *fakeRelease) obj {
	steps := []obj{}
	names := []string{"resolve", "manifest", "bundle"}
	for i, name := range names {
		status := "succeeded"
		switch {
		case r.status == "running" && i == len(names)-1:
			status = "running"
		case r.status == "failed" && i == len(names)-1:
			status = "failed"
		}
		steps = append(steps, obj{"name": name, "status": status})
	}
	return obj{
		"id": r.id, "kind": r.kind, "status": r.status, "commit": r.commit, "message": r.message, "by": "Demo Member",
		"started": when(r.started), "finished": when(r.finished), "current": app.current == r, "error": r.problem, "steps": steps,
	}
}

func (s *Server) appJSON(app *publishedApp) obj {
	deploying, commit := "", ""
	for _, r := range app.releases {
		if r.status == "running" {
			deploying = r.id
		}
	}
	if app.current != nil {
		commit = app.current.commit
	}
	return obj{
		"id": app.id, "name": app.name, "description": app.description, "visibility": app.visibility,
		"repo": "https://" + FakeGitHubHost + "/" + app.repo, "ref": "main", "entry_dir": "",
		"enabled": true, "deployed": app.current != nil, "commit": commit, "deploying": deploying,
		"can_roll_back": s.rollbackTarget(app) != nil,
	}
}

// rollbackTarget is the release a rollback returns to: the latest that
// succeeded before the current one, at another commit.
func (s *Server) rollbackTarget(app *publishedApp) *fakeRelease {
	if app.current == nil {
		return nil
	}
	seen := false
	for i := len(app.releases) - 1; i >= 0; i-- {
		r := app.releases[i]
		if r == app.current {
			seen = true
			continue
		}
		if seen && r.status == "succeeded" && r.commit != app.current.commit {
			return r
		}
	}
	return nil
}

// ownApp is the app a request names, with s.mu held: nil, answered, for none.
func (s *Server) ownApp(w http.ResponseWriter, r *http.Request) *publishedApp {
	id := r.PathValue("id")
	for _, app := range s.published {
		if app.id == id {
			return app
		}
	}
	refuseCode(w, http.StatusNotFound, "app_not_found", "That app was not found.")
	return nil
}

func (s *Server) publishing(w http.ResponseWriter, r *http.Request) {
	if !s.publishable(w, r) {
		return
	}
	writeJSON(w, obj{"github_host": FakeGitHubHost, "service_account": FakeServiceAccount, "owner": FakeOwner, "visibilities": []string{"private", "public", "platform"}})
}

func (s *Server) mine(w http.ResponseWriter, r *http.Request) {
	if !s.publishable(w, r) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	list := []obj{}
	for i := len(s.published) - 1; i >= 0; i-- {
		list = append(list, s.appJSON(s.published[i]))
	}
	writeJSON(w, obj{"apps": list})
}

// startRelease deploys the branch's head, or a rollback's commit: it runs
// until the release is next asked for.
func (s *Server) startRelease(app *publishedApp, kind string, from *fakeRelease) (*fakeRelease, string) {
	for _, r := range app.releases {
		if r.status == "running" {
			return nil, "A deployment of this app is already under way."
		}
	}
	s.nextRelease++
	release := &fakeRelease{id: fmt.Sprintf("rel-%d", s.nextRelease), kind: kind, status: "running", started: time.Now()}
	if from != nil {
		release.commit, release.message, release.files = from.commit, from.message, from.files
	} else {
		sha, files, ok := s.github.Head(app.repo)
		if !ok || !s.github.Reads(app.repo, FakeServiceAccount) {
			return nil, "The service account cannot read " + app.repo + "."
		}
		release.commit, release.files = sha, files
		release.message = "Publish from Spark"
		if s.FailDeploy {
			release.problem = "The stand-in Portal was told to fail this deployment."
		}
	}
	app.releases = append(app.releases, release)
	return release, ""
}

// advance ends a running release the second time it is looked at, as a real
// deployment ends after a while.
func (s *Server) advance(app *publishedApp, release *fakeRelease) {
	if release.status != "running" {
		return
	}
	release.polls++
	if release.polls < 2 {
		return
	}
	release.finished = time.Now()
	if release.problem != "" {
		release.status = "failed"
		return
	}
	release.status = "succeeded"
	app.current = release
	if manifest := release.files["efp-app.json"]; manifest != nil {
		var m struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		}
		if json.Unmarshal(manifest, &m) == nil && m.Name != "" && release.kind == "deploy" {
			app.name, app.description = m.Name, m.Description
		}
	}
}

func (s *Server) publish(w http.ResponseWriter, r *http.Request) {
	if !s.publishable(w, r) {
		return
	}
	var ask struct {
		RepoURL    string `json:"repo_url"`
		Ref        string `json:"ref"`
		EntryDir   string `json:"entry_dir"`
		Visibility string `json:"visibility"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&ask) != nil {
		refuse(w, http.StatusUnprocessableEntity, "The request could not be read.")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	u, err := url.Parse(ask.RepoURL)
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if err != nil || u.Host != FakeGitHubHost || len(parts) != 2 || s.github == nil {
		refuseCode(w, http.StatusUnprocessableEntity, "repo_url_invalid", "That is not a repository of the GitHub apps are read from.")
		return
	}
	full := parts[0] + "/" + parts[1]
	if !s.github.Reads(full, FakeServiceAccount) && !s.github.Accept(full, FakeServiceAccount) {
		refuseCode(w, http.StatusUnprocessableEntity, "repo_not_readable", "The service account efp-bot cannot read "+full+". Add it as a read-only collaborator.")
		return
	}
	status := http.StatusOK
	var app *publishedApp
	for _, existing := range s.published {
		if strings.EqualFold(existing.repo, full) {
			app = existing
		}
	}
	if app == nil {
		if ask.Visibility == "" {
			ask.Visibility = "private"
		}
		if ask.Visibility != "private" && ask.Visibility != "public" && ask.Visibility != "platform" {
			refuseCode(w, http.StatusUnprocessableEntity, "visibility_invalid", "A Spark app is opened by members: only you, your group or every member.")
			return
		}
		_, files, _ := s.github.Head(full)
		var m struct {
			Name        string   `json:"name"`
			Description string   `json:"description"`
			Type        string   `json:"type"`
			Owners      []string `json:"owners"`
		}
		if json.Unmarshal(files["efp-app.json"], &m) != nil || m.Type != "spark" {
			refuseCode(w, http.StatusUnprocessableEntity, "not_spark", `Its efp-app.json does not say "type": "spark".`)
			return
		}
		if !slices.ContainsFunc(m.Owners, func(o string) bool { return strings.EqualFold(o, FakeOwner) }) {
			refuseCode(w, http.StatusForbidden, "not_listed_as_owner", "Your username "+FakeOwner+" is not listed under owners in efp-app.json. Add it there and push the change, then try again.")
			return
		}
		s.nextApp++
		app = &publishedApp{id: fmt.Sprintf("pub-%d", s.nextApp), name: m.Name, description: m.Description, visibility: ask.Visibility, repo: full, created: time.Now()}
		s.published = append(s.published, app)
		status = http.StatusCreated
	}
	release, problem := s.startRelease(app, "deploy", nil)
	if problem != "" {
		refuseCode(w, http.StatusConflict, "deploy_in_progress", problem)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(obj{"app": s.appJSON(app), "release": s.releaseJSON(app, release)})
}

func (s *Server) manage(w http.ResponseWriter, r *http.Request) {
	if !s.publishable(w, r) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	app := s.ownApp(w, r)
	if app == nil {
		return
	}
	releases := []obj{}
	for i := len(app.releases) - 1; i >= 0; i-- {
		releases = append(releases, s.releaseJSON(app, app.releases[i]))
	}
	writeJSON(w, obj{"app": s.appJSON(app), "releases": releases})
}

func (s *Server) changeApp(w http.ResponseWriter, r *http.Request) {
	if !s.publishable(w, r) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	app := s.ownApp(w, r)
	if app == nil {
		return
	}
	var ask struct {
		Visibility *string `json:"visibility"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&ask)
	if ask.Visibility != nil {
		switch *ask.Visibility {
		case "private", "public", "platform":
			app.visibility = *ask.Visibility
		default:
			refuseCode(w, http.StatusUnprocessableEntity, "visibility_invalid", "A Spark app is opened by members: only you, your group or every member.")
			return
		}
	}
	writeJSON(w, obj{"app": s.appJSON(app)})
}

func (s *Server) deploy(w http.ResponseWriter, r *http.Request) {
	if !s.publishable(w, r) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	app := s.ownApp(w, r)
	if app == nil {
		return
	}
	release, problem := s.startRelease(app, "deploy", nil)
	if problem != "" {
		refuseCode(w, http.StatusConflict, "deploy_in_progress", problem)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(obj{"release": s.releaseJSON(app, release)})
}

func (s *Server) followRelease(w http.ResponseWriter, r *http.Request) {
	if s.Pace > 0 {
		time.Sleep(8 * s.Pace) // a moment, so that a person sees it run
	}
	if !s.publishable(w, r) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	app := s.ownApp(w, r)
	if app == nil {
		return
	}
	for _, release := range app.releases {
		if release.id == r.PathValue("release") {
			s.advance(app, release)
			writeJSON(w, obj{"app": s.appJSON(app), "release": s.releaseJSON(app, release)})
			return
		}
	}
	refuseCode(w, http.StatusNotFound, "release_not_found", "That release was not found.")
}

func (s *Server) rollBack(w http.ResponseWriter, r *http.Request) {
	if !s.publishable(w, r) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	app := s.ownApp(w, r)
	if app == nil {
		return
	}
	target := s.rollbackTarget(app)
	if target == nil {
		refuseCode(w, http.StatusConflict, "no_previous_release", "There is no earlier release to return to.")
		return
	}
	release, problem := s.startRelease(app, "rollback", target)
	if problem != "" {
		refuseCode(w, http.StatusConflict, "deploy_in_progress", problem)
		return
	}
	writeJSON(w, obj{"app": s.appJSON(app), "release": s.releaseJSON(app, release)})
}

func (s *Server) deleteApp(w http.ResponseWriter, r *http.Request) {
	if !s.publishable(w, r) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	app := s.ownApp(w, r)
	if app == nil {
		return
	}
	kept := s.published[:0]
	for _, other := range s.published {
		if other != app {
			kept = append(kept, other)
		}
	}
	s.published = kept
	writeJSON(w, obj{"ok": true})
}

// publishedApps are the published apps that have a release to open, as the list holds them.
func (s *Server) publishedApps() []sparkApp {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []sparkApp
	for _, app := range s.published {
		if app.current == nil {
			continue
		}
		files := map[string][]byte{}
		for name, data := range app.current.files {
			if !hiddenPath(name) {
				files[name] = data
			}
		}
		var m struct {
			Permissions []string `json:"permissions"`
			Entry       string   `json:"entry"`
		}
		_ = json.Unmarshal(files["efp-app.json"], &m)
		if m.Permissions == nil {
			m.Permissions = []string{}
		}
		out = append(out, sparkApp{
			id: app.id, name: app.name, description: app.description, owner: "Demo Member", mine: true,
			permissions: m.Permissions, bundle: zipOfFiles(files), icon: files["icon.png"],
			version: app.current.commit[:12], entry: m.Entry,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].id < out[j].id })
	return out
}

func hiddenPath(name string) bool {
	for _, part := range strings.Split(name, "/") {
		if strings.HasPrefix(part, ".") {
			return true
		}
	}
	return false
}
