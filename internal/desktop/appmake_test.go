package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/chat"
	"engineering-flow-platform-spark/internal/store"
	"engineering-flow-platform-spark/internal/usage"
)

// demoApp is an App in the demo mode, signed in to the stand-in Portal, with
// one assistant whose project is a fresh folder.
func demoApp(t *testing.T) (*App, string) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := st.Settings()
	s.Demo = true
	if err := st.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	a := &App{main: st, hubs: map[string]*chat.Hub{}, used: usage.Open(st.Dir(), Version, "windows-amd64")}
	t.Cleanup(a.resetTools)
	project := t.TempDir()
	if err := a.data().PutAgent(store.Agent{Name: "demo", Workspace: project}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.PortalSignIn(); err != nil {
		t.Fatal(err)
	}
	before := releasePoll
	releasePoll = 10 * time.Millisecond
	t.Cleanup(func() { releasePoll = before })
	return a, project
}

func TestAnAppIsMadePublishedAndManagedFromSpark(t *testing.T) {
	a, project := demoApp(t)

	ready := a.AppPublishReady()
	if !ready.Ready || ready.Account != "demo-member" || ready.ServiceAccount != "efp-bot" || ready.GitHubHost != "github.com" ||
		strings.Join(ready.Visibilities, ",") != "private,public,platform" {
		t.Fatalf("ready: %+v", ready)
	}

	made, err := a.AppNew("demo", "Release notes", "Writes the notes")
	if err != nil {
		t.Fatal(err)
	}
	if made.Path != "/workspace/apps/release-notes" || made.Name != "Release notes" || made.Problem != "" || made.Folder != filepath.Join(project, "apps", "release-notes") {
		t.Fatalf("made: %+v", made)
	}
	if _, err := os.Stat(filepath.Join(project, ".spark", "spark-apps.md")); err != nil {
		t.Fatal("the guide is not in the project:", err)
	}

	first, err := a.AppPublish(made.ID, "public")
	if err != nil {
		t.Fatal(err)
	}
	if first.Release.Status != "succeeded" || !first.App.Deployed || first.App.Visibility != "public" || first.App.Name != "Release notes" ||
		first.App.Repo != "https://github.com/demo-member/spark-app-release-notes" {
		t.Fatalf("published: %+v", first)
	}
	drafts, _ := a.AppDrafts()
	if len(drafts) != 1 || drafts[0].Repo != "demo-member/spark-app-release-notes" || drafts[0].AppID != first.App.ID || drafts[0].Published == 0 {
		t.Fatalf("drafts: %+v", drafts)
	}

	// It is among the member's apps at once, and opens.
	list, err := a.AppList()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, card := range list.Apps {
		found = found || (card.ID == first.App.ID && card.Mine && card.Name == "Release notes")
	}
	if !found {
		t.Fatalf("not listed: %+v", list.Apps)
	}
	if err := a.AppAllow(first.App.ID); err != nil {
		t.Fatal(err)
	}
	opened, err := a.AppOpen(first.App.ID)
	if err != nil || opened.Ask || opened.URL == "" {
		t.Fatalf("open: %+v %v", opened, err)
	}
	a.AppClose(opened.Session)

	// Published again unchanged: the same app, no new commit.
	again, err := a.AppPublish(made.ID, "private")
	if err != nil || again.App.ID != first.App.ID || again.Release.Commit != first.Release.Commit || again.App.Visibility != "public" {
		t.Fatalf("again: %+v %v", again, err)
	}

	// The assistant changes the app; publishing sends the change, and the version before can be returned to.
	if err := os.WriteFile(filepath.Join(made.Folder, "app.js"), []byte("// written by the assistant\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	changed, err := a.AppPublish(made.ID, "")
	if err != nil || changed.Release.Commit == first.Release.Commit || !changed.App.CanRollBack {
		t.Fatalf("changed: %+v %v", changed, err)
	}
	view, err := a.AppManage(first.App.ID)
	if err != nil || len(view.Releases) != 3 || !view.Releases[0].Current || view.Releases[0].Commit != changed.Release.Commit {
		t.Fatalf("manage: %+v %v", view, err)
	}
	back, err := a.AppRollBack(first.App.ID)
	if err != nil || back.App.Commit != first.Release.Commit || back.Releases[0].Kind != "rollback" {
		t.Fatalf("rollback: %+v %v", back, err)
	}
	redeployed, err := a.AppDeploy(first.App.ID)
	if err != nil || redeployed.App.Commit != changed.Release.Commit {
		t.Fatalf("deploy: %+v %v", redeployed, err)
	}

	shared, err := a.AppSetVisibility(first.App.ID, "platform")
	if err != nil || shared.Visibility != "platform" {
		t.Fatalf("visibility: %+v %v", shared, err)
	}
	if _, err := a.AppSetVisibility(first.App.ID, "anyone"); err == nil || !strings.Contains(err.Error(), "only you, your group or every member") {
		t.Fatalf("anyone: %v", err)
	}

	// Another app of the same name, in another project, gets a repository of its own.
	other := t.TempDir()
	if err := a.data().PutAgent(store.Agent{Name: "second", Workspace: other}); err != nil {
		t.Fatal(err)
	}
	twin, err := a.AppNew("second", "Release notes", "")
	if err != nil {
		t.Fatal(err)
	}
	published, err := a.AppPublish(twin.ID, "private")
	if err != nil || published.App.ID == first.App.ID || published.App.Repo != "https://github.com/demo-member/spark-app-release-notes-2" {
		t.Fatalf("twin: %+v %v", published, err)
	}
	mine, err := a.AppMine()
	if err != nil || len(mine) != 2 {
		t.Fatalf("mine: %+v %v", mine, err)
	}

	// Deleted on the Portal: the draft is published anew next time, as a new app.
	if err := a.AppDelete(first.App.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := a.AppManage(first.App.ID); err == nil {
		t.Fatal("a deleted app is still managed")
	}
	drafts, _ = a.AppDrafts()
	for _, d := range drafts {
		if d.ID == made.ID && (d.AppID != "" || d.Published != 0 || d.Repo == "") {
			t.Fatalf("after the delete: %+v", d)
		}
	}
	anew, err := a.AppPublish(made.ID, "private")
	if err != nil || anew.App.ID == first.App.ID || anew.App.Repo != first.App.Repo {
		t.Fatalf("anew: %+v %v", anew, err)
	}

	// Forgotten here: it leaves the list, its folder stays.
	if err := a.AppDraftForget(made.ID); err != nil {
		t.Fatal(err)
	}
	if drafts, _ = a.AppDrafts(); len(drafts) != 1 || drafts[0].ID != twin.ID {
		t.Fatalf("after forgetting: %+v", drafts)
	}
	if _, err := os.Stat(made.Folder); err != nil {
		t.Fatal("the folder went with the draft:", err)
	}
}

func TestAnAppThatCannotBePublishedSaysWhy(t *testing.T) {
	a, project := demoApp(t)
	made, err := a.AppNew("demo", "Broken", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(made.Folder, "efp-app.json"), []byte(`{"name":"Broken","type":"static"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	drafts, _ := a.AppDrafts()
	if len(drafts) != 1 || !strings.Contains(drafts[0].Problem, `"type": "spark"`) {
		t.Fatalf("drafts: %+v", drafts)
	}
	if _, err := a.AppPublish(made.ID, "private"); err == nil || !strings.Contains(err.Error(), `"type": "spark"`) {
		t.Fatalf("published: %v", err)
	}
	if err := os.RemoveAll(made.Folder); err != nil {
		t.Fatal(err)
	}
	if drafts, _ = a.AppDrafts(); !drafts[0].Missing {
		t.Fatalf("a gone folder: %+v", drafts)
	}
	if _, err := a.AppPublish(made.ID, "private"); err == nil || !strings.Contains(err.Error(), "is gone") {
		t.Fatalf("published a gone folder: %v", err)
	}
	if _, err := a.AppNew("nobody", "x", ""); err == nil {
		t.Fatal("an app was made for an assistant there is not")
	}
	if _, err := a.AppPublish("nope", "private"); err == nil {
		t.Fatal("an app there is not was published")
	}
	_ = project
}
