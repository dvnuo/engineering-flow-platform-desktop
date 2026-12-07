// Package apppublish publishes a Spark app made on this computer: its folder
// goes to a private repository of the member's on the GitHub the EFP Portal
// reads apps from, and the Portal deploys it from there (the Portal's
// DESKTOP_CONTRACT.md, section 11.3). Here are the GitHub side of that, which
// runs with the member's GitHub connector, the folder's rules, the new app's
// first files, and what Spark remembers of the apps being made.
//
// Nothing here runs git: the files go up through GitHub's REST API (the Git
// Data API), so no hook or setting of a folder the sandbox writes ever runs
// on this computer.
package apppublish

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// GitHub is the member's GitHub, as their GitHub connector names it.
type GitHub struct {
	Host  string // github.com or the company's GitHub Enterprise host
	Token string
	// API is the REST API's address; "" for the host's own
	// (https://api.github.com, https://<host>/api/v3).
	API  string
	HTTP *http.Client
}

// APIOf is the REST API's address of a GitHub host.
func APIOf(host string) string {
	if strings.EqualFold(host, "github.com") {
		return "https://api.github.com"
	}
	return "https://" + host + "/api/v3"
}

// Problem is GitHub's answer of an error status, with its own message.
type Problem struct {
	Status  int
	Message string
}

func (p *Problem) Error() string {
	if p.Message != "" {
		return fmt.Sprintf("GitHub answered %d: %s", p.Status, p.Message)
	}
	return fmt.Sprintf("GitHub answered %d", p.Status)
}

// ErrToken is GitHub refusing the connector's token.
var ErrToken = errors.New("GitHub refused the GitHub connector's token. The member can check the connector on the EFP Portal")

func (g *GitHub) api() string {
	if g.API != "" {
		return strings.TrimRight(g.API, "/")
	}
	return APIOf(g.Host)
}

func (g *GitHub) client() *http.Client {
	if g.HTTP != nil {
		return g.HTTP
	}
	return http.DefaultClient
}

// call sends one request and reads a JSON answer into out. An error status
// is a *Problem, 401 ErrToken.
func (g *GitHub) call(ctx context.Context, method, path string, body, out any) error {
	var payload io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		payload = bytes.NewReader(data)
	}
	ask, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ask, method, g.api()+path, payload)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+g.Token)
	req.Header.Set("Accept", "application/vnd.github+json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := g.client().Do(req)
	if err != nil {
		return fmt.Errorf("GitHub cannot be reached: %s", strings.ReplaceAll(err.Error(), g.Token, "[token]"))
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return fmt.Errorf("GitHub's answer broke off: %w", err)
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return ErrToken
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		var said struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(data, &said)
		return &Problem{Status: resp.StatusCode, Message: said.Message}
	}
	if out == nil || len(data) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("GitHub's answer could not be read: %w", err)
	}
	return nil
}

func status(err error) int {
	var p *Problem
	if errors.As(err, &p) {
		return p.Status
	}
	return 0
}

func repoPath(owner, name string) string {
	return "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(name)
}

// Login is the account the token belongs to.
func (g *GitHub) Login(ctx context.Context) (string, error) {
	var me struct {
		Login string `json:"login"`
	}
	if err := g.call(ctx, http.MethodGet, "/user", nil, &me); err != nil {
		return "", err
	}
	if me.Login == "" {
		return "", errors.New("GitHub did not say whose the GitHub connector's token is")
	}
	return me.Login, nil
}

// Repo is a repository as GitHub describes it.
type Repo struct {
	FullName      string `json:"full_name"`
	Private       bool   `json:"private"`
	DefaultBranch string `json:"default_branch"`
	HTMLURL       string `json:"html_url"`
}

// Repository reads a repository; found is false when there is none of that name the token can see.
func (g *GitHub) Repository(ctx context.Context, owner, name string) (repo Repo, found bool, err error) {
	err = g.call(ctx, http.MethodGet, repoPath(owner, name), nil, &repo)
	if status(err) == http.StatusNotFound {
		return Repo{}, false, nil
	}
	return repo, err == nil, err
}

// CreateRepository makes a private repository of the token's account, with
// a first commit on its default branch, so that a commit can follow it.
func (g *GitHub) CreateRepository(ctx context.Context, name, description string) (Repo, error) {
	var repo Repo
	err := g.call(ctx, http.MethodPost, "/user/repos", map[string]any{
		"name": name, "description": description, "private": true, "auto_init": true,
		"has_issues": false, "has_projects": false, "has_wiki": false,
	}, &repo)
	if status(err) == http.StatusUnprocessableEntity {
		return Repo{}, fmt.Errorf("GitHub would not make the repository %s: %w", name, err)
	}
	return repo, err
}

type object struct {
	SHA string `json:"sha"`
}

// head is the commit at the top of a branch. A repository GitHub has only
// just made may need a moment before its first commit shows.
func (g *GitHub) head(ctx context.Context, owner, name, branch string) (string, error) {
	var ref struct {
		Object object `json:"object"`
	}
	path := repoPath(owner, name) + "/git/ref/heads/" + branchPath(branch)
	for try := 0; ; try++ {
		err := g.call(ctx, http.MethodGet, path, nil, &ref)
		switch {
		case err == nil && ref.Object.SHA != "":
			return ref.Object.SHA, nil
		case err == nil:
			return "", fmt.Errorf("GitHub named no commit for the branch %s", branch)
		case (status(err) == http.StatusNotFound || status(err) == http.StatusConflict) && try < 5:
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(time.Duration(try+1) * 400 * time.Millisecond):
			}
		case status(err) == http.StatusNotFound || status(err) == http.StatusConflict:
			return "", fmt.Errorf("the repository %s/%s has no branch %s", owner, name, branch)
		default:
			return "", err
		}
	}
}

func branchPath(branch string) string {
	parts := strings.Split(branch, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}

// Pushed is what a push did.
type Pushed struct {
	Commit  string // the commit at the top of the branch now
	Changed bool   // false: the branch held these files already, and nothing was committed
	Sent    int    // the files whose content went up; the others GitHub had
}

// Push makes the branch hold exactly these files, in one commit on top of
// what it holds now: files the folder no longer has are gone from it. Only
// content GitHub does not have yet is sent. The branch only moves forward:
// when it changed meanwhile, the push fails and nothing is lost.
func (g *GitHub) Push(ctx context.Context, owner, name, branch string, files []File, message string) (Pushed, error) {
	repo := repoPath(owner, name)
	parent, err := g.head(ctx, owner, name, branch)
	if err != nil {
		return Pushed{}, err
	}
	var commit struct {
		Tree object `json:"tree"`
	}
	if err := g.call(ctx, http.MethodGet, repo+"/git/commits/"+parent, nil, &commit); err != nil {
		return Pushed{}, err
	}
	have := map[string]bool{}
	var tree struct {
		Tree []struct {
			Type string `json:"type"`
			SHA  string `json:"sha"`
		} `json:"tree"`
		Truncated bool `json:"truncated"`
	}
	if err := g.call(ctx, http.MethodGet, repo+"/git/trees/"+commit.Tree.SHA+"?recursive=1", nil, &tree); err != nil {
		return Pushed{}, err
	}
	if !tree.Truncated {
		for _, entry := range tree.Tree {
			if entry.Type == "blob" {
				have[entry.SHA] = true
			}
		}
	}

	out := Pushed{}
	entries := make([]map[string]string, 0, len(files))
	for _, f := range files {
		sum := BlobSHA(f.Data)
		if !have[sum] {
			var blob object
			body := map[string]string{"content": base64.StdEncoding.EncodeToString(f.Data), "encoding": "base64"}
			if err := g.call(ctx, http.MethodPost, repo+"/git/blobs", body, &blob); err != nil {
				return Pushed{}, fmt.Errorf("%s could not be sent: %w", f.Path, err)
			}
			if blob.SHA != sum {
				return Pushed{}, fmt.Errorf("GitHub kept %s as other content than was sent", f.Path)
			}
			have[sum] = true
			out.Sent++
		}
		entries = append(entries, map[string]string{"path": f.Path, "mode": "100644", "type": "blob", "sha": sum})
	}
	var made object
	// No base tree: the new tree is these files and nothing else.
	if err := g.call(ctx, http.MethodPost, repo+"/git/trees", map[string]any{"tree": entries}, &made); err != nil {
		return Pushed{}, err
	}
	if made.SHA == commit.Tree.SHA {
		out.Commit = parent
		return out, nil
	}
	var next object
	if err := g.call(ctx, http.MethodPost, repo+"/git/commits", map[string]any{"message": message, "tree": made.SHA, "parents": []string{parent}}, &next); err != nil {
		return Pushed{}, err
	}
	err = g.call(ctx, http.MethodPatch, repo+"/git/refs/heads/"+branchPath(branch), map[string]any{"sha": next.SHA, "force": false}, nil)
	if status(err) == http.StatusUnprocessableEntity || status(err) == http.StatusConflict {
		return Pushed{}, fmt.Errorf("the branch %s of %s/%s changed while Spark was sending the files; publish again", branch, owner, name)
	}
	if err != nil {
		return Pushed{}, err
	}
	out.Commit, out.Changed = next.SHA, true
	return out, nil
}

// Invite makes login a read-only collaborator of the repository: GitHub
// sends an invitation, which the account accepts. One that is a collaborator
// already, or invited, is left as it is.
func (g *GitHub) Invite(ctx context.Context, owner, name, login string) error {
	err := g.call(ctx, http.MethodPut, repoPath(owner, name)+"/collaborators/"+url.PathEscape(login), map[string]string{"permission": "pull"}, nil)
	if status(err) == http.StatusNotFound {
		return fmt.Errorf("GitHub knows no account %s to invite to %s/%s, or the GitHub connector's token may not invite anyone to it", login, owner, name)
	}
	return err
}
