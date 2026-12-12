package apppublish

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"engineering-flow-platform-spark/internal/demo/fakegithub"
)

var guide = Guide{
	Text: []byte("# Writing a Spark app\n"),
	Example: fstest.MapFS{
		"efp-app.json": {Data: []byte(`{"name":"Hello","type":"spark"}`)},
		"index.html":   {Data: []byte("<!doctype html>")},
		"icon.png":     {Data: []byte("\x89PNG icon")},
	},
}

func TestSlugs(t *testing.T) {
	for name, want := range map[string]string{
		"Release notes":             "release-notes",
		"  Évidence -- collector! ": "vidence-collector",
		"发布检查":                      "app-",
		"JIRA 2 Confluence":         "jira-2-confluence",
		strings.Repeat("x", 60):     strings.Repeat("x", 40),
	} {
		if got := Slug(name); got != want && !(want == "app-" && strings.HasPrefix(got, "app-") && len(got) == 12) {
			t.Errorf("Slug(%q) = %q, want %q", name, got, want)
		}
	}
	if Slug("发布检查") != Slug(" 发布检查 ") || Slug("发布检查") == Slug("值班表") {
		t.Error("a name in Chinese does not have a folder name of its own")
	}
	if got := RepoName(filepath.Join("p", "apps", "release-notes-2")); got != "spark-app-release-notes-2" {
		t.Errorf("RepoName = %q", got)
	}
}

func TestANewAppOpensAsItIsMade(t *testing.T) {
	project := t.TempDir()
	folder, err := Make(project, "Release notes", "Writes <the> notes", guide)
	if err != nil {
		t.Fatal(err)
	}
	if folder != filepath.Join(project, "apps", "release-notes") {
		t.Fatalf("made in %s", folder)
	}
	manifest, files, err := ReadFolder(folder)
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Name != "Release notes" || manifest.Description != "Writes <the> notes" || manifest.Entry != "index.html" {
		t.Fatalf("manifest %+v", manifest)
	}
	var names []string
	for _, f := range files {
		names = append(names, f.Path)
	}
	if !reflect.DeepEqual(names, []string{"app.js", "efp-app.json", "icon.png", "index.html"}) {
		t.Fatalf("files %v", names)
	}
	page, _ := os.ReadFile(filepath.Join(folder, "index.html"))
	if !strings.Contains(string(page), "Writes &lt;the&gt; notes") {
		t.Fatalf("the description is not escaped:\n%s", page)
	}
	// The guide is beside the apps, for the assistant to read.
	text, err := os.ReadFile(filepath.Join(project, ".spark", "spark-apps.md"))
	if err != nil || !strings.Contains(string(text), "# Writing a Spark app") {
		t.Fatalf("guide: %v %q", err, text)
	}
	if _, err := os.Stat(filepath.Join(project, ".spark", "example-app", "index.html")); err != nil {
		t.Fatal(err)
	}
	// Another app of the same name gets a folder of its own.
	second, err := Make(project, "Release notes", "", guide)
	if err != nil || filepath.Base(second) != "release-notes-2" {
		t.Fatalf("second: %s %v", second, err)
	}
	if got := SandboxPath(project, second); got != "/workspace/apps/release-notes-2" {
		t.Fatalf("SandboxPath = %q", got)
	}
	if got := SandboxPath(project, t.TempDir()); got != "" {
		t.Fatalf("a folder outside the project has a sandbox path: %q", got)
	}
	if _, err := Make(filepath.Join(project, "missing"), "x", "", guide); err == nil {
		t.Fatal("an app was made in a project folder that is not there")
	}
}

func TestTheFolderIsReadAsThePortalDeploysIt(t *testing.T) {
	folder, err := Make(t.TempDir(), "Notes", "", Guide{Text: []byte("guide")})
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{
		".env":             "SECRET=1",
		".git/config":      "[core]",
		"node/.cache/x.js": "1",
		"lib/util.js":      "2",
		"docs/readme.md":   "4",
	} {
		path := filepath.Join(folder, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		// Windows writes no name with a "?": there it is not in the folder at all.
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil && !strings.Contains(name, "?") {
			t.Fatal(err)
		}
	}
	for name, want := range map[string]bool{"notes.md": true, "notes.md.": false, "a ": false, "con.txt": false, "COM1": false, "a<b": false, "plan.v2.md": true} {
		if portable(name) != want {
			t.Errorf("portable(%q) = %v", name, !want)
		}
	}
	_, files, err := ReadFolder(folder)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range files {
		names = append(names, f.Path)
	}
	want := []string{"app.js", "docs/readme.md", "efp-app.json", "index.html", "lib/util.js"}
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("kept %v, want %v", names, want)
	}

	// A name not every computer can write is named, not left out. Windows
	// writes no such name, so this is tried elsewhere only.
	if runtime.GOOS != "windows" {
		odd := filepath.Join(folder, "lib", "what?.js")
		if err := os.WriteFile(odd, []byte("3"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, _, err := ReadFolder(folder); err == nil || !strings.Contains(err.Error(), "lib/what?.js") {
			t.Fatalf("an odd name was not named: %v", err)
		}
		_ = os.Remove(odd)
	}

	big := make([]byte, MaxBytes)
	if err := os.WriteFile(filepath.Join(folder, "big.bin"), big, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ReadFolder(folder); err == nil || !strings.Contains(err.Error(), "at most") {
		t.Fatalf("a folder over the limit was read: %v", err)
	}
	if _, _, err := ReadFolder(t.TempDir()); err == nil || !strings.Contains(err.Error(), "efp-app.json") {
		t.Fatalf("a folder without efp-app.json was read: %v", err)
	}
}

func TestAnAppGoesToAPrivateRepositoryOfTheMembers(t *testing.T) {
	hub, stop := fakegithub.Start("member-token")
	defer stop()
	hub.Login = "alice"
	g := &GitHub{Host: "github.example", Token: "member-token", API: hub.APIURL}
	ctx := context.Background()

	if login, err := g.Login(ctx); err != nil || login != "alice" {
		t.Fatalf("login %q %v", login, err)
	}
	if _, found, err := g.Repository(ctx, "alice", "spark-app-notes"); found || err != nil {
		t.Fatalf("found %v %v", found, err)
	}
	repo, err := g.CreateRepository(ctx, "spark-app-notes", "Notes")
	if err != nil || !repo.Private || repo.DefaultBranch != "main" || repo.FullName != "alice/spark-app-notes" {
		t.Fatalf("repo %+v %v", repo, err)
	}

	folder, err := Make(t.TempDir(), "Notes", "Keeps notes", guide)
	if err != nil {
		t.Fatal(err)
	}
	_, files, err := ReadFolder(folder)
	if err != nil {
		t.Fatal(err)
	}
	first, err := g.Push(ctx, "alice", "spark-app-notes", "main", files, "Publish Notes from Spark")
	if err != nil || !first.Changed || first.Sent != 4 {
		t.Fatalf("first push %+v %v", first, err)
	}
	head, held, _ := hub.Head("alice/spark-app-notes")
	if head != first.Commit || len(held) != 4 || held["README.md"] != nil {
		t.Fatalf("the branch holds %d files at %s", len(held), head)
	}

	// The same files again: nothing is committed or sent.
	sent := hub.BlobsSent()
	again, err := g.Push(ctx, "alice", "spark-app-notes", "main", files, "again")
	if err != nil || again.Changed || again.Commit != first.Commit || hub.BlobsSent() != sent {
		t.Fatalf("an unchanged push %+v %v", again, err)
	}

	// One file changed and one gone: only the change goes up, and the gone one leaves the branch.
	var next []File
	for _, f := range files {
		switch f.Path {
		case "app.js":
			next = append(next, File{Path: f.Path, Data: []byte("// changed\n")})
		case "icon.png":
		default:
			next = append(next, f)
		}
	}
	changed, err := g.Push(ctx, "alice", "spark-app-notes", "main", next, "change")
	if err != nil || !changed.Changed || changed.Sent != 1 {
		t.Fatalf("a changed push %+v %v", changed, err)
	}
	_, held, _ = hub.Head("alice/spark-app-notes")
	if string(held["app.js"]) != "// changed\n" || held["icon.png"] != nil || len(held) != 3 {
		t.Fatalf("after the change: %v", held)
	}

	// A push made elsewhere meanwhile is built on, not thrown away.
	hub.Advance("alice/spark-app-notes", map[string][]byte{"efp-app.json": []byte(`{"name":"x","type":"spark"}`)})
	if _, err := g.Push(ctx, "alice", "spark-app-notes", "main", next, "after"); err != nil {
		t.Fatal(err)
	}

	if err := g.Invite(ctx, "alice", "spark-app-notes", "efp-bot"); err != nil {
		t.Fatal(err)
	}
	if got := hub.Invited("alice/spark-app-notes"); got["efp-bot"] != "pull" {
		t.Fatalf("invited %v", got)
	}
	// Inviting again is fine; one who accepted is left as it is.
	hub.Accept("alice/spark-app-notes", "efp-bot")
	if err := g.Invite(ctx, "alice", "spark-app-notes", "efp-bot"); err != nil || len(hub.Invited("alice/spark-app-notes")) != 0 {
		t.Fatalf("invite again: %v %v", err, hub.Invited("alice/spark-app-notes"))
	}

	if _, err := g.CreateRepository(ctx, "spark-app-notes", ""); err == nil {
		t.Fatal("a repository was made twice")
	}
	wrong := &GitHub{Host: "github.example", Token: "other", API: hub.APIURL}
	if _, err := wrong.Login(ctx); !errors.Is(err, ErrToken) {
		t.Fatalf("a refused token: %v", err)
	}
	if APIOf("github.com") != "https://api.github.com" || APIOf("ghe.example:8443") != "https://ghe.example:8443/api/v3" {
		t.Fatal("API addresses")
	}
}

func TestDraftsAreKeptBetweenRuns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "apps", "drafts.json")
	d := OpenDrafts(path)
	if list, err := d.List(); err != nil || len(list) != 0 {
		t.Fatalf("%v %v", list, err)
	}
	a, err := d.Add(Draft{Agent: "demo", Folder: "/p/apps/a", Name: "A"})
	if err != nil || a.ID == "" || a.Created.IsZero() {
		t.Fatalf("%+v %v", a, err)
	}
	b, err := d.Add(Draft{Agent: "demo", Folder: "/p/apps/b", Name: "B"})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Update(a.ID, func(x *Draft) { x.AppID, x.Repo = "app-1", "alice/spark-app-a" }, nil); err != nil {
		t.Fatal(err)
	}
	again := OpenDrafts(path)
	got, err := again.Get(a.ID)
	if err != nil || got.AppID != "app-1" || got.Repo != "alice/spark-app-a" {
		t.Fatalf("%+v %v", got, err)
	}
	list, err := again.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].ID != b.ID {
		t.Fatalf("newest first: %+v", list)
	}
	if err := again.Remove(b.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := again.Get(b.ID); !errors.Is(err, ErrNoDraft) {
		t.Fatalf("removed: %v", err)
	}
	if err := again.Update("nope", func(*Draft) {}, nil); !errors.Is(err, ErrNoDraft) {
		t.Fatalf("update of none: %v", err)
	}
}

func TestDraftsWithTheSameCreationTime(t *testing.T) {
	path := filepath.Join(t.TempDir(), "drafts.json")
	// The existing file has no sequence numbers. Its last entry for an ID wins.
	const old = `[
		{"id":"m","name":"superseded","created":"2026-01-01T00:00:00Z"},
		{"id":"z","created":"2026-01-01T00:00:00Z"},
		{"id":"a","created":"2026-01-01T00:00:00Z"},
		{"id":"m","created":"2026-01-01T00:00:00Z"}
	]`
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	check := func(want ...string) {
		t.Helper()
		list, err := OpenDrafts(path).List()
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, item := range list {
			ids = append(ids, item.ID)
			if item.Name == "superseded" {
				t.Fatal("loaded an older copy of the draft")
			}
		}
		if !reflect.DeepEqual(ids, want) {
			t.Fatalf("newest first: got %v, want %v", ids, want)
		}
	}
	check("m", "a", "z")
	d := OpenDrafts(path)
	add := func(created time.Time) string {
		t.Helper()
		item, err := d.Add(Draft{Created: created})
		if err != nil || !item.Created.Equal(created) {
			t.Fatalf("add at %v: %+v %v", created, item, err)
		}
		return item.ID
	}
	newer := add(at.Add(time.Second))
	first, second := add(at), add(at)
	older := add(at.Add(-time.Second))
	if err := d.Update("z", func(x *Draft) { x.AppID = "published" }, nil); err != nil {
		t.Fatal(err)
	}
	check(newer, second, first, "m", "a", "z", older)
	if err := d.Remove(first); err != nil {
		t.Fatal(err)
	}
	check(newer, second, "m", "a", "z", older)
}

func TestThePublishingMemberIsAnOwnerOfWhatIsSent(t *testing.T) {
	files := []File{{Path: "app.js", Data: []byte("1")}, {Path: "efp-app.json", Data: []byte(`{"type":"spark","name":"Notes","permissions":["files"]}`)}}
	sent, err := WithOwner(files, "alice")
	if err != nil {
		t.Fatal(err)
	}
	want := "{\n  \"name\": \"Notes\",\n  \"owners\": [\n    \"alice\"\n  ],\n  \"permissions\": [\n    \"files\"\n  ],\n  \"type\": \"spark\"\n}\n"
	if string(sent[1].Data) != want || string(sent[0].Data) != "1" {
		t.Fatalf("sent:\n%s", sent[1].Data)
	}
	if !strings.Contains(string(files[1].Data), `"type":"spark"`) || strings.Contains(string(files[1].Data), "owners") {
		t.Fatal("the files given were changed")
	}

	// Named already, in any case: sent as it is. Others listed stay.
	named := []File{{Path: "efp-app.json", Data: []byte(`{"name":"N","owners":["Bob","ALICE"]}`)}}
	if same, err := WithOwner(named, "alice"); err != nil || string(same[0].Data) != string(named[0].Data) {
		t.Fatalf("named: %s %v", same[0].Data, err)
	}
	others := []File{{Path: "efp-app.json", Data: []byte(`{"name":"N","owners":["bob"]}`)}}
	if added, err := WithOwner(others, "alice"); err != nil || !strings.Contains(string(added[0].Data), "\"bob\",\n    \"alice\"") {
		t.Fatalf("others: %s %v", added[0].Data, err)
	}

	for _, bad := range []struct {
		files []File
		owner string
	}{
		{files, ""},
		{[]File{{Path: "app.js"}}, "alice"},
		{[]File{{Path: "efp-app.json", Data: []byte(`[1]`)}}, "alice"},
		{[]File{{Path: "efp-app.json", Data: []byte(`{"owners":"alice"}`)}}, "alice"},
	} {
		if _, err := WithOwner(bad.files, bad.owner); err == nil {
			t.Fatalf("no refusal for %+v", bad)
		}
	}
}

func TestNoLinkInTheProjectLeadsSparkOutOfIt(t *testing.T) {
	project, elsewhere := t.TempDir(), t.TempDir()
	link := func(at string) {
		t.Helper()
		if runtime.GOOS == "windows" {
			// A junction needs no privilege, so this computer can always make one.
			if out, err := exec.Command("cmd", "/c", "mklink", "/J", at, elsewhere).CombinedOutput(); err != nil {
				t.Skipf("no junction: %v %s", err, out)
			}
			return
		}
		if err := os.Symlink(elsewhere, at); err != nil {
			t.Skip(err)
		}
	}
	link(filepath.Join(project, ".spark"))
	if _, err := Make(project, "Notes", "", guide); err == nil || !strings.Contains(err.Error(), "does not follow") {
		t.Fatalf("made through a link: %v", err)
	}
	if entries, _ := os.ReadDir(elsewhere); len(entries) != 0 {
		t.Fatalf("written where the link leads: %v", entries)
	}

	other := t.TempDir()
	if _, err := Make(other, "Notes", "", guide); err != nil {
		t.Fatal(err)
	}
	if err := Within(other, filepath.Join(other, "apps", "notes")); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(other, "apps")); err != nil {
		t.Fatal(err)
	}
	project = other
	link(filepath.Join(project, "apps"))
	if err := Within(project, filepath.Join(project, "apps", "notes")); err == nil {
		t.Fatal("a folder behind a link is within the project")
	}
	if err := Within(project, elsewhere); err == nil {
		t.Fatal("a folder outside the project is within it")
	}
}
