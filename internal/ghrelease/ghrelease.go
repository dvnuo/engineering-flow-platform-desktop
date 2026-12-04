// Package ghrelease publishes files as a GitHub release: the release for a
// tag, made when it is not there yet, with the files attached to it.
//
// It speaks GitHub's REST API with nothing but the standard library, so the
// build needs no gh and no curl on its agent. The token is sent to the API
// and to the address the API gives for uploads, and is never printed.
package ghrelease

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// DefaultAPI is github.com's. GitHub Enterprise Server has its own:
// https://<host>/api/v3.
const DefaultAPI = "https://api.github.com"

var (
	repoForm = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}/[A-Za-z0-9._-]{1,100}$`)
	tagForm  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)
)

// Client calls one GitHub with one token.
type Client struct {
	API   string // empty: DefaultAPI
	Token string
	HTTP  *http.Client // nil: http.DefaultClient, which follows the environment's proxy
}

// Asset is a file attached to a release.
type Asset struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// Release is a release as GitHub describes it.
type Release struct {
	ID        int64   `json:"id"`
	Tag       string  `json:"tag_name"`
	Page      string  `json:"html_url"`
	UploadURL string  `json:"upload_url"`
	Assets    []Asset `json:"assets"`
}

func (r *Release) asset(name string) (Asset, bool) {
	for _, a := range r.Assets {
		if a.Name == name {
			return a, true
		}
	}
	return Asset{}, false
}

// Request says what to publish.
type Request struct {
	Repo   string // owner/name
	Tag    string
	Commit string // what a new tag points at; empty: the head of the default branch
	Title  string
	Notes  string
	Files  []string // each is attached under its own file name
	// Replace attaches the files again when the release has them all already.
	// Without it such a release is left as it is: what was published under a
	// tag stays what it was.
	Replace bool
}

func (c *Client) base() string {
	if api := strings.TrimRight(strings.TrimSpace(c.API), "/"); api != "" {
		return api
	}
	return DefaultAPI
}

func (c *Client) client() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

// call sends one request, with a body of the given kind when there is one,
// and reads a JSON answer into `into` when the status is one of `want`. It
// returns the status.
func (c *Client) call(ctx context.Context, method, address, kind string, body io.Reader, size int64, into any, want ...int) (int, error) {
	req, err := http.NewRequestWithContext(ctx, method, address, body)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "efp-release")
	req.Header.Set("Authorization", "Bearer "+c.Token)
	if body != nil {
		req.ContentLength = size
		req.Header.Set("Content-Type", kind)
	}
	resp, err := c.client().Do(req)
	if err != nil {
		return 0, c.quiet(err)
	}
	defer resp.Body.Close()
	answer, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	for _, status := range want {
		if resp.StatusCode != status {
			continue
		}
		if into != nil && len(answer) > 0 {
			if err := json.Unmarshal(answer, into); err != nil {
				return resp.StatusCode, fmt.Errorf("GitHub's answer to %s %s cannot be read: %w", method, shown(address), err)
			}
		}
		return resp.StatusCode, nil
	}
	var said struct {
		Message string `json:"message"`
	}
	_ = json.Unmarshal(answer, &said)
	if said.Message == "" {
		said.Message = http.StatusText(resp.StatusCode)
	}
	return resp.StatusCode, fmt.Errorf("GitHub answered %d to %s %s: %s", resp.StatusCode, method, shown(address), said.Message)
}

// quiet keeps the token out of an error, whatever put it there.
func (c *Client) quiet(err error) error {
	if c.Token == "" || !strings.Contains(err.Error(), c.Token) {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), c.Token, "[token]"))
}

// shown is an address without its query, for messages.
func shown(address string) string {
	if i := strings.IndexByte(address, '?'); i >= 0 {
		return address[:i]
	}
	return address
}

// ByTag finds the release for a tag; nil when there is none.
func (c *Client) ByTag(ctx context.Context, repo, tag string) (*Release, error) {
	var found Release
	status, err := c.call(ctx, http.MethodGet, c.base()+"/repos/"+repo+"/releases/tags/"+url.PathEscape(tag), "", nil, 0, &found, http.StatusOK, http.StatusNotFound)
	if err != nil {
		return nil, err
	}
	if status == http.StatusNotFound {
		return nil, nil
	}
	return &found, nil
}

// Create makes the release for a tag, and the tag itself when it is new.
func (c *Client) Create(ctx context.Context, req Request) (*Release, error) {
	ask := map[string]any{"tag_name": req.Tag, "name": req.Title, "body": req.Notes}
	if req.Commit != "" {
		ask["target_commitish"] = req.Commit
	}
	data, err := json.Marshal(ask)
	if err != nil {
		return nil, err
	}
	var made Release
	if _, err := c.call(ctx, http.MethodPost, c.base()+"/repos/"+req.Repo+"/releases", "application/json", bytes.NewReader(data), int64(len(data)), &made, http.StatusCreated); err != nil {
		return nil, err
	}
	return &made, nil
}

// Remove takes a file off a release.
func (c *Client) Remove(ctx context.Context, repo string, asset Asset) error {
	_, err := c.call(ctx, http.MethodDelete, fmt.Sprintf("%s/repos/%s/releases/assets/%d", c.base(), repo, asset.ID), "", nil, 0, nil, http.StatusNoContent)
	return err
}

// Attach uploads a file to a release under its own name.
func (c *Client) Attach(ctx context.Context, release *Release, file string) error {
	// The API names where uploads go, as a template: ...{?name,label}.
	target, _, _ := strings.Cut(release.UploadURL, "{")
	parsed, err := url.Parse(target)
	api, _ := url.Parse(c.base())
	if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && (api == nil || parsed.Scheme != api.Scheme)) {
		return fmt.Errorf("GitHub named no usable address for uploads: %q", shown(target))
	}
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	query := url.Values{"name": {filepath.Base(file)}}
	_, err = c.call(ctx, http.MethodPost, target+"?"+query.Encode(), "application/octet-stream", f, info.Size(), nil, http.StatusCreated)
	return err
}

// Publish makes sure the release for the tag holds the files. It returns
// false when the release had them all already and was left as it is.
func Publish(ctx context.Context, c *Client, req Request, out io.Writer) (bool, error) {
	if !repoForm.MatchString(req.Repo) {
		return false, fmt.Errorf("%q is not a repository (owner/name)", req.Repo)
	}
	if !tagForm.MatchString(req.Tag) {
		return false, fmt.Errorf("%q is not a tag this tool makes", req.Tag)
	}
	if strings.TrimSpace(c.Token) == "" {
		return false, errors.New("no token for GitHub")
	}
	if len(req.Files) == 0 {
		return false, errors.New("nothing to publish")
	}
	for _, file := range req.Files {
		if info, err := os.Stat(file); err != nil {
			return false, err
		} else if info.IsDir() || info.Size() == 0 {
			return false, fmt.Errorf("%s is not a file with something in it", file)
		}
	}

	release, err := c.ByTag(ctx, req.Repo, req.Tag)
	if err != nil {
		return false, err
	}
	if release == nil {
		if release, err = c.Create(ctx, req); err != nil {
			return false, err
		}
		fmt.Fprintf(out, "made release %s of %s\n", req.Tag, req.Repo)
	}
	have := 0
	for _, file := range req.Files {
		if _, ok := release.asset(filepath.Base(file)); ok {
			have++
		}
	}
	if have == len(req.Files) && !req.Replace {
		fmt.Fprintf(out, "release %s of %s has these files already and is left as it is: %s\n", req.Tag, req.Repo, release.Page)
		return false, nil
	}
	// A release that holds some of the files is what an earlier run left
	// when it broke off. Its files are not known to belong together with
	// these, so every one is put there again.
	for _, file := range req.Files {
		name := filepath.Base(file)
		if old, ok := release.asset(name); ok {
			if err := c.Remove(ctx, req.Repo, old); err != nil {
				return false, err
			}
		}
		if err := c.Attach(ctx, release, file); err != nil {
			return false, fmt.Errorf("%s: %w", name, err)
		}
		fmt.Fprintf(out, "attached %s\n", name)
	}
	fmt.Fprintf(out, "published %s of %s: %s\n", req.Tag, req.Repo, release.Page)
	return true, nil
}
