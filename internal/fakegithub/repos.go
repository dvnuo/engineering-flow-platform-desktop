package fakegithub

// Repositories, as Spark publishes an app to one: the member's own private
// repositories, their files through the Git Data API, and invitations to
// collaborate. Only what that needs. The trees are kept flat, by each file's
// whole path, which is all Spark reads of them.

import (
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
)

type entry struct {
	Path string `json:"path"`
	Mode string `json:"mode"`
	Type string `json:"type"`
	SHA  string `json:"sha"`
}

type commit struct {
	tree    string
	parents []string
	message string
}

type repository struct {
	owner, name, description string
	private                  bool
	branch                   string
	refs                     map[string]string // branch -> commit
	blobs                    map[string][]byte
	trees                    map[string][]entry
	commits                  map[string]commit
	collaborators            map[string]string // login -> permission
	invited                  map[string]string // login -> permission, not accepted yet
}

func (r *repository) full() string { return r.owner + "/" + r.name }

func blobSHA(data []byte) string {
	h := sha1.New()
	h.Write([]byte("blob " + strconv.Itoa(len(data)) + "\x00"))
	h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}

func (r *repository) putTree(entries []entry) string {
	sorted := append([]entry(nil), entries...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Path < sorted[j].Path })
	h := sha1.New()
	for _, e := range sorted {
		fmt.Fprintf(h, "%s %s %s %s\n", e.Mode, e.Type, e.SHA, e.Path)
	}
	sum := hex.EncodeToString(h.Sum(nil))
	r.trees[sum] = sorted
	return sum
}

func (r *repository) putCommit(c commit) string {
	h := sha1.New()
	fmt.Fprintf(h, "%s %s %s %d", c.tree, strings.Join(c.parents, ","), c.message, len(r.commits))
	sum := hex.EncodeToString(h.Sum(nil))
	r.commits[sum] = c
	return sum
}

// commitFiles puts files on a branch in a commit of their own, as a push would.
func (r *repository) commitFiles(files map[string][]byte, message string) string {
	var entries []entry
	for name, data := range files {
		sum := blobSHA(data)
		r.blobs[sum] = data
		entries = append(entries, entry{Path: name, Mode: "100644", Type: "blob", SHA: sum})
	}
	var parents []string
	if head := r.refs[r.branch]; head != "" {
		parents = []string{head}
	}
	sha := r.putCommit(commit{tree: r.putTree(entries), parents: parents, message: message})
	r.refs[r.branch] = sha
	return sha
}

func (g *GitHub) login() string {
	if g.Login != "" {
		return g.Login
	}
	return "member"
}

// AddRepository makes a repository of the member's with these files on its
// default branch, main, as if it had been there before.
func (g *GitHub) AddRepository(name string, private bool, files map[string][]byte) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.newRepository(name, "", private).commitFiles(files, "First commit")
}

func (g *GitHub) newRepository(name, description string, private bool) *repository {
	if g.repos == nil {
		g.repos = map[string]*repository{}
	}
	r := &repository{
		owner: g.login(), name: name, description: description, private: private, branch: "main",
		refs: map[string]string{}, blobs: map[string][]byte{}, trees: map[string][]entry{}, commits: map[string]commit{},
		collaborators: map[string]string{}, invited: map[string]string{},
	}
	g.repos[strings.ToLower(r.full())] = r
	return r
}

// Head is what the repository's default branch holds: its commit and its files.
func (g *GitHub) Head(full string) (sha string, files map[string][]byte, ok bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	r := g.repos[strings.ToLower(full)]
	if r == nil {
		return "", nil, false
	}
	sha = r.refs[r.branch]
	files = map[string][]byte{}
	for _, e := range r.trees[r.commits[sha].tree] {
		files[e.Path] = r.blobs[e.SHA]
	}
	return sha, files, true
}

// Accept makes an invited login a collaborator, as the login accepting its
// invitation does; false when it was not invited.
func (g *GitHub) Accept(full, login string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	r := g.repos[strings.ToLower(full)]
	if r == nil {
		return false
	}
	permission, ok := r.invited[login]
	if !ok {
		return false
	}
	delete(r.invited, login)
	r.collaborators[login] = permission
	return true
}

// Reads says whether login may read the repository: its owner, a
// collaborator, or anyone when it is public.
func (g *GitHub) Reads(full, login string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	r := g.repos[strings.ToLower(full)]
	if r == nil {
		return false
	}
	_, collaborator := r.collaborators[login]
	return !r.private || r.owner == login || collaborator
}

// Invited lists the logins invited to the repository and not accepted yet, with what they were offered.
func (g *GitHub) Invited(full string) map[string]string {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := map[string]string{}
	if r := g.repos[strings.ToLower(full)]; r != nil {
		for login, permission := range r.invited {
			out[login] = permission
		}
	}
	return out
}

// Advance puts a commit on top of the repository's branch, as a push from
// somewhere else would.
func (g *GitHub) Advance(full string, files map[string][]byte) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if r := g.repos[strings.ToLower(full)]; r != nil {
		r.commitFiles(files, "From elsewhere")
	}
}

func (g *GitHub) describeRepo(r *repository) map[string]any {
	return map[string]any{
		"full_name": r.full(), "name": r.name, "private": r.private, "default_branch": r.branch,
		"description": r.description, "html_url": "https://github.example/" + r.full(),
	}
}

// repositories answers the API's requests about repositories; false for one
// it does not know, which the releases then take.
func (g *GitHub) repositories(w http.ResponseWriter, req *http.Request, parts []string) bool {
	switch {
	case len(parts) == 1 && parts[0] == "user" && req.Method == http.MethodGet:
		answer(w, http.StatusOK, map[string]string{"login": g.login()})
		return true
	case len(parts) == 2 && parts[0] == "user" && parts[1] == "repos" && req.Method == http.MethodPost:
		var ask struct {
			Name        string `json:"name"`
			Description string `json:"description"`
			Private     bool   `json:"private"`
			AutoInit    bool   `json:"auto_init"`
		}
		if json.NewDecoder(io.LimitReader(req.Body, 1<<20)).Decode(&ask) != nil || ask.Name == "" {
			refuse(w, http.StatusUnprocessableEntity, "Validation Failed")
			return true
		}
		if g.repos[strings.ToLower(g.login()+"/"+ask.Name)] != nil {
			refuse(w, http.StatusUnprocessableEntity, "Repository creation failed: name already exists on this account")
			return true
		}
		r := g.newRepository(ask.Name, ask.Description, ask.Private)
		if ask.AutoInit {
			r.commitFiles(map[string][]byte{"README.md": []byte("# " + ask.Name + "\n")}, "Initial commit")
		}
		answer(w, http.StatusCreated, g.describeRepo(r))
		return true
	case len(parts) < 3 || parts[0] != "repos" || (len(parts) > 3 && parts[3] == "releases"):
		return false
	}
	r := g.repos[strings.ToLower(parts[1]+"/"+parts[2])]
	if r == nil || (r.private && r.owner != g.login()) {
		refuse(w, http.StatusNotFound, "Not Found")
		return true
	}
	rest := parts[3:]
	var raw []byte
	if req.Body != nil && req.Method != http.MethodGet {
		raw, _ = io.ReadAll(io.LimitReader(req.Body, 64<<20))
	}
	read := func(out any) bool {
		if json.Unmarshal(raw, out) != nil {
			refuse(w, http.StatusBadRequest, "Problems parsing JSON")
			return false
		}
		return true
	}
	switch {
	case len(rest) == 0 && req.Method == http.MethodGet:
		answer(w, http.StatusOK, g.describeRepo(r))
	case len(rest) >= 4 && rest[0] == "git" && rest[1] == "ref" && rest[2] == "heads" && req.Method == http.MethodGet:
		sha := r.refs[strings.Join(rest[3:], "/")]
		if sha == "" {
			refuse(w, http.StatusNotFound, "Not Found")
			return true
		}
		answer(w, http.StatusOK, map[string]any{"object": map[string]string{"sha": sha, "type": "commit"}})
	case len(rest) == 3 && rest[0] == "git" && rest[1] == "commits" && req.Method == http.MethodGet:
		c, ok := r.commits[rest[2]]
		if !ok {
			refuse(w, http.StatusNotFound, "Not Found")
			return true
		}
		answer(w, http.StatusOK, map[string]any{"sha": rest[2], "tree": map[string]string{"sha": c.tree}, "message": c.message})
	case len(rest) == 3 && rest[0] == "git" && rest[1] == "trees" && req.Method == http.MethodGet:
		entries, ok := r.trees[rest[2]]
		if !ok {
			refuse(w, http.StatusNotFound, "Not Found")
			return true
		}
		answer(w, http.StatusOK, map[string]any{"sha": rest[2], "tree": entries, "truncated": false})
	case len(rest) == 2 && rest[0] == "git" && rest[1] == "blobs" && req.Method == http.MethodPost:
		var blob struct {
			Content  string `json:"content"`
			Encoding string `json:"encoding"`
		}
		if !read(&blob) {
			return true
		}
		data, err := base64.StdEncoding.DecodeString(blob.Content)
		if blob.Encoding != "base64" || err != nil {
			refuse(w, http.StatusUnprocessableEntity, "Validation Failed")
			return true
		}
		sum := blobSHA(data)
		r.blobs[sum] = data
		g.blobsSent++
		answer(w, http.StatusCreated, map[string]string{"sha": sum})
	case len(rest) == 2 && rest[0] == "git" && rest[1] == "trees" && req.Method == http.MethodPost:
		var tree struct {
			Tree     []entry `json:"tree"`
			BaseTree string  `json:"base_tree"`
		}
		if !read(&tree) {
			return true
		}
		if tree.BaseTree != "" {
			refuse(w, http.StatusUnprocessableEntity, "this stand-in makes whole trees only")
			return true
		}
		for _, e := range tree.Tree {
			if _, ok := r.blobs[e.SHA]; !ok || e.Type != "blob" {
				refuse(w, http.StatusUnprocessableEntity, "Validation Failed: tree.sha "+e.SHA+" is not a valid blob")
				return true
			}
		}
		answer(w, http.StatusCreated, map[string]string{"sha": r.putTree(tree.Tree)})
	case len(rest) == 2 && rest[0] == "git" && rest[1] == "commits" && req.Method == http.MethodPost:
		var made struct {
			Message string   `json:"message"`
			Tree    string   `json:"tree"`
			Parents []string `json:"parents"`
		}
		if !read(&made) {
			return true
		}
		if _, ok := r.trees[made.Tree]; !ok {
			refuse(w, http.StatusUnprocessableEntity, "Tree SHA does not exist")
			return true
		}
		answer(w, http.StatusCreated, map[string]string{"sha": r.putCommit(commit{tree: made.Tree, parents: made.Parents, message: made.Message})})
	case len(rest) >= 4 && rest[0] == "git" && rest[1] == "refs" && rest[2] == "heads" && req.Method == http.MethodPatch:
		var move struct {
			SHA   string `json:"sha"`
			Force bool   `json:"force"`
		}
		if !read(&move) {
			return true
		}
		branch := strings.Join(rest[3:], "/")
		next, ok := r.commits[move.SHA]
		if !ok {
			refuse(w, http.StatusUnprocessableEntity, "Object does not exist")
			return true
		}
		if !move.Force && (len(next.parents) == 0 || next.parents[0] != r.refs[branch]) {
			refuse(w, http.StatusUnprocessableEntity, "Update is not a fast forward")
			return true
		}
		r.refs[branch] = move.SHA
		answer(w, http.StatusOK, map[string]any{"object": map[string]string{"sha": move.SHA}})
	case len(rest) == 2 && rest[0] == "collaborators" && req.Method == http.MethodPut:
		var invite struct {
			Permission string `json:"permission"`
		}
		if !read(&invite) {
			return true
		}
		login := rest[1]
		if _, ok := r.collaborators[login]; ok || login == r.owner {
			w.WriteHeader(http.StatusNoContent)
			return true
		}
		r.invited[login] = invite.Permission
		answer(w, http.StatusCreated, map[string]any{"id": len(r.invited), "permissions": invite.Permission})
	default:
		refuse(w, http.StatusNotFound, "Not Found")
	}
	return true
}
