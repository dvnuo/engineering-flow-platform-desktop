package ghrelease

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"engineering-flow-platform-desktop/internal/fakegithub"
)

const (
	token = "a-token-that-must-not-be-printed"
	repo  = "acme/desktop"
)

type bench struct {
	github *fakegithub.GitHub
	client *Client
	dir    string
	out    bytes.Buffer
}

func newBench(t *testing.T) *bench {
	t.Helper()
	github, stop := fakegithub.Start(token)
	t.Cleanup(stop)
	return &bench{github: github, client: &Client{API: github.APIURL + "/", Token: token}, dir: t.TempDir()}
}

func (b *bench) file(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(b.dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func (b *bench) publish(t *testing.T, req Request) (bool, error) {
	t.Helper()
	b.out.Reset()
	return Publish(context.Background(), b.client, req, &b.out)
}

func (b *bench) published(t *testing.T, tag string) map[string]string {
	t.Helper()
	_, _, files, ok := b.github.Published(repo, tag)
	if !ok {
		t.Fatalf("no release %s", tag)
	}
	got := map[string]string{}
	for name, data := range files {
		got[name] = string(data)
	}
	return got
}

func same(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

func TestPublishMakesTheReleaseAndAttachesTheFiles(t *testing.T) {
	b := newBench(t)
	program, statement := b.file(t, "efp-desktop.exe", "MZ the program"), b.file(t, "efp-desktop.release.json", `{"version":"0.5.1"}`)
	done, err := b.publish(t, Request{Repo: repo, Tag: "v0.5.1", Commit: "abc123", Title: "EFP Desktop 0.5.1", Notes: "notes", Files: []string{program, statement}})
	if err != nil || !done {
		t.Fatalf("publish: %v %v", done, err)
	}
	commit, title, _, _ := b.github.Published(repo, "v0.5.1")
	if commit != "abc123" || title != "EFP Desktop 0.5.1" {
		t.Fatalf("the release was made at %q as %q", commit, title)
	}
	want := map[string]string{"efp-desktop.exe": "MZ the program", "efp-desktop.release.json": `{"version":"0.5.1"}`}
	if got := b.published(t, "v0.5.1"); !same(got, want) {
		t.Fatalf("the release holds %v", got)
	}
	for _, line := range []string{"made release v0.5.1 of acme/desktop", "attached efp-desktop.exe", "attached efp-desktop.release.json", "published v0.5.1"} {
		if !strings.Contains(b.out.String(), line) {
			t.Fatalf("the output does not say %q:\n%s", line, b.out.String())
		}
	}
	if strings.Contains(b.out.String(), token) {
		t.Fatal("the token was printed")
	}
}

func TestAReleaseThatHasTheFilesIsLeftAsItIs(t *testing.T) {
	b := newBench(t)
	b.github.Seed(repo, "v0.5.1", map[string][]byte{"efp-desktop.exe": []byte("MZ published"), "efp-desktop.release.json": []byte("{}")})
	before := len(b.github.Calls())
	program, statement := b.file(t, "efp-desktop.exe", "MZ a later build of the same version"), b.file(t, "efp-desktop.release.json", `{"later":true}`)
	req := Request{Repo: repo, Tag: "v0.5.1", Files: []string{program, statement}}
	done, err := b.publish(t, req)
	if err != nil || done {
		t.Fatalf("publish: %v %v", done, err)
	}
	if got := b.published(t, "v0.5.1"); got["efp-desktop.exe"] != "MZ published" {
		t.Fatalf("a published release was changed: %v", got)
	}
	if calls := b.github.Calls()[before:]; len(calls) != 1 || !strings.HasPrefix(calls[0], "GET ") {
		t.Fatalf("more than a look was made: %v", calls)
	}
	if !strings.Contains(b.out.String(), "left as it is") {
		t.Fatalf("the output does not say so: %s", b.out.String())
	}

	// Asked to, the files are attached again.
	req.Replace = true
	if done, err := b.publish(t, req); err != nil || !done {
		t.Fatalf("replace: %v %v", done, err)
	}
	if got := b.published(t, "v0.5.1"); got["efp-desktop.exe"] != "MZ a later build of the same version" || got["efp-desktop.release.json"] != `{"later":true}` {
		t.Fatalf("the files were not replaced: %v", got)
	}
}

func TestAReleaseAnEarlierRunLeftHalfDoneGetsEveryFileAgain(t *testing.T) {
	b := newBench(t)
	b.github.Seed(repo, "v0.5.1", map[string][]byte{"efp-desktop.exe": []byte("MZ from the run that broke off")})
	program, statement := b.file(t, "efp-desktop.exe", "MZ this build"), b.file(t, "efp-desktop.release.json", `{"of":"this build"}`)
	done, err := b.publish(t, Request{Repo: repo, Tag: "v0.5.1", Files: []string{program, statement}})
	if err != nil || !done {
		t.Fatalf("publish: %v %v", done, err)
	}
	want := map[string]string{"efp-desktop.exe": "MZ this build", "efp-desktop.release.json": `{"of":"this build"}`}
	if got := b.published(t, "v0.5.1"); !same(got, want) {
		t.Fatalf("the release holds %v", got)
	}
	if strings.Contains(b.out.String(), "made release") {
		t.Fatal("a release that was there was made again")
	}
}

type failing struct{ err error }

func (f failing) RoundTrip(*http.Request) (*http.Response, error) { return nil, f.err }

func TestWhatGitHubRefusesIsReportedWithoutTheToken(t *testing.T) {
	b := newBench(t)
	program := b.file(t, "efp-desktop.exe", "MZ")
	req := Request{Repo: repo, Tag: "v0.5.1", Files: []string{program}}

	b.client.Token = "another-token"
	_, err := b.publish(t, req)
	if err == nil || !strings.Contains(err.Error(), "401") || !strings.Contains(err.Error(), "Bad credentials") || strings.Contains(err.Error(), "another-token") {
		t.Fatalf("a refused token: %v", err)
	}

	b.client.Token = token
	b.client.HTTP = &http.Client{Transport: failing{errors.New("proxy said no to Bearer " + token)}}
	_, err = b.publish(t, req)
	if err == nil || strings.Contains(err.Error(), token) || !strings.Contains(err.Error(), "proxy said no") {
		t.Fatalf("a failed connection: %v", err)
	}
}

func TestWhatCannotBePublishedIsRefusedBeforeGitHubIsAsked(t *testing.T) {
	b := newBench(t)
	program, empty := b.file(t, "efp-desktop.exe", "MZ"), b.file(t, "empty.json", "")
	good := Request{Repo: repo, Tag: "v0.5.1", Files: []string{program}}
	change := func(edit func(*Request)) Request {
		req := good
		edit(&req)
		return req
	}
	for name, req := range map[string]Request{
		"a repository that is an address": change(func(r *Request) { r.Repo = "https://github.com/acme/desktop" }),
		"a tag with a slash":              change(func(r *Request) { r.Tag = "releases/v1" }),
		"no tag":                          change(func(r *Request) { r.Tag = "" }),
		"no files":                        change(func(r *Request) { r.Files = nil }),
		"a file that is not there":        change(func(r *Request) { r.Files = []string{filepath.Join(b.dir, "missing.exe")} }),
		"an empty file":                   change(func(r *Request) { r.Files = []string{program, empty} }),
		"a folder":                        change(func(r *Request) { r.Files = []string{b.dir} }),
	} {
		if _, err := b.publish(t, req); err == nil {
			t.Errorf("%s was published", name)
		}
	}
	b.client.Token = " "
	if _, err := b.publish(t, good); err == nil {
		t.Error("published without a token")
	}
	if calls := b.github.Calls(); len(calls) != 0 {
		t.Fatalf("GitHub was asked: %v", calls)
	}
}

func TestFilesAreUploadedOnlyWhereTheAPISaysAndOnlyOverItsOwnKindOfConnection(t *testing.T) {
	b := newBench(t)
	program := b.file(t, "efp-desktop.exe", "MZ")
	for _, address := range []string{"", "ftp://uploads.example/x{?name,label}", "/relative{?name,label}"} {
		err := b.client.Attach(context.Background(), &Release{UploadURL: address}, program)
		if err == nil || !strings.Contains(err.Error(), "no usable address") {
			t.Errorf("uploaded to %q: %v", address, err)
		}
	}
}
