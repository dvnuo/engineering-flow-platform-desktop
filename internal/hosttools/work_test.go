package hosttools_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"engineering-flow-platform-spark/internal/demo/fakeportal"
	"engineering-flow-platform-spark/internal/portalapi"
)

func (d *desk) kit(id string) (string, error) {
	return d.m.KitFolder(context.Background(), id)
}

func (d *desk) fetched(id string) int {
	return d.portal.Downloads["kit:"+id]
}

func fileText(t *testing.T, folder, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(folder, filepath.FromSlash(name)))
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return string(data)
}

func TestAssistantTypesComeWithTheSignIn(t *testing.T) {
	d := newDesk(t)
	if st := d.m.Status(); st.AssistantTypes == nil || len(st.AssistantTypes) != 0 {
		t.Fatalf("before signing in: %#v", st.AssistantTypes)
	}
	if _, ok := d.m.AssistantType("type-developer"); ok {
		t.Fatal("an assistant type without a sign-in")
	}
	d.signIn()
	types := d.m.Status().AssistantTypes
	if len(types) != 2 || types[0].ID != "type-developer" || types[0].Name != "Developer" ||
		types[0].Description == "" || types[0].Icon != "code" || types[1].ID != "type-analyst" {
		t.Fatalf("types: %+v", types)
	}
	if found, ok := d.m.AssistantType("type-analyst"); !ok || found.Name != "Business analyst" {
		t.Fatalf("looked up: %+v %v", found, ok)
	}
	if _, ok := d.m.AssistantType("type-nobody"); ok {
		t.Fatal("a type the Portal does not offer was found")
	}

	// A type the app could not ask for by its id is not offered.
	d.portal.SetType(fakeportal.Type{ID: "../up", Name: "Up"})
	d.portal.SetType(fakeportal.Type{ID: "nameless", Name: " "})
	if err := d.m.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if types := d.m.Status().AssistantTypes; len(types) != 2 {
		t.Fatalf("types after two that cannot be used: %+v", types)
	}

	d.m.SignOut()
	if types := d.m.Status().AssistantTypes; types == nil || len(types) != 0 {
		t.Fatalf("after signing out: %#v", types)
	}
}

func TestKitIsFetchedOnceAndAgainWhenItChanges(t *testing.T) {
	d := newDesk(t)
	d.signIn()
	folder, err := d.kit("type-developer")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(folder, d.data) {
		t.Fatalf("the kit is in %s, outside the app's own folder", folder)
	}
	if !strings.Contains(fileText(t, folder, "AGENTS.md"), "Developer assistant") ||
		!strings.Contains(fileText(t, folder, "skills/review-pull-request/skill.md"), "name: review-pull-request") ||
		fileText(t, folder, "skills/review-pull-request/checklist.md") == "" ||
		fileText(t, folder, "instructions/git.instructions.md") == "" {
		t.Fatal("the kit's files are not as the Portal has them")
	}
	if d.fetched("type-developer") != 1 {
		t.Fatalf("fetched %d times", d.fetched("type-developer"))
	}

	// Nothing new on the Portal: nothing is fetched, also after a restart.
	if again, err := d.kit("type-developer"); err != nil || again != folder {
		t.Fatalf("asked again: %q %v", again, err)
	}
	d.open()
	if again, err := d.kit("type-developer"); err != nil || again != folder || d.fetched("type-developer") != 1 {
		t.Fatalf("after a restart: %q %v, fetched %d times", again, err, d.fetched("type-developer"))
	}

	// The administrators change the type: the next start has the new set, whole.
	d.portal.SetType(fakeportal.Type{ID: "type-developer", Name: "Developer", Files: map[string]string{
		"AGENTS.md":              "# Developer assistant, second edition\n",
		"skills/deploy/SKILL.md": "---\nname: deploy\ndescription: Deploy a build\n---\n",
	}})
	if again, err := d.kit("type-developer"); err != nil || again != folder {
		t.Fatalf("after a change: %q %v", again, err)
	}
	if !strings.Contains(fileText(t, folder, "AGENTS.md"), "second edition") || fileText(t, folder, "skills/deploy/SKILL.md") == "" {
		t.Fatal("the changed kit was not fetched")
	}
	if _, err := os.Stat(filepath.Join(folder, "skills", "review-pull-request")); !os.IsNotExist(err) {
		t.Fatal("a skill the type no longer has is still there")
	}
	if d.fetched("type-developer") != 2 {
		t.Fatalf("fetched %d times", d.fetched("type-developer"))
	}

	// Two types do not share a folder.
	other, err := d.kit("type-analyst")
	if err != nil || other == folder || !strings.Contains(fileText(t, other, "AGENTS.md"), "Business analyst") {
		t.Fatalf("the other type: %q %v", other, err)
	}
}

// When the Portal cannot hand a kit out, the copy from last time is what an
// agent starts with, and the reason comes along.
func TestKitFromLastTimeWhenThePortalCannotGiveOne(t *testing.T) {
	d := newDesk(t)
	d.signIn()
	folder, err := d.kit("type-developer")
	if err != nil {
		t.Fatal(err)
	}
	d.portal.SetType(fakeportal.Type{ID: "type-developer", Name: "Developer", Files: map[string]string{"AGENTS.md": "new\n"}})

	check := func(what string, wantErr func(error) bool) {
		t.Helper()
		got, err := d.kit("type-developer")
		if got != folder || err == nil || !wantErr(err) {
			t.Fatalf("%s: folder %q, error %v", what, got, err)
		}
		if !strings.Contains(fileText(t, folder, "AGENTS.md"), "Developer assistant") {
			t.Fatalf("%s: the copy from last time was touched", what)
		}
	}
	says := func(text string) func(error) bool {
		return func(err error) bool { return strings.Contains(err.Error(), text) }
	}

	d.portal.KitProblem = "The skills repository cannot be reached."
	check("the Portal's own problem", says("The skills repository cannot be reached."))
	d.portal.KitProblem = ""

	// An archive with nothing in it is no kit: the copy stays, and stays the
	// one the Portal is asked about next time.
	d.portal.SetType(fakeportal.Type{ID: "type-developer", Name: "Developer", Files: map[string]string{}})
	check("an archive with nothing in it", says("holds nothing"))
	d.portal.SetType(fakeportal.Type{ID: "type-developer", Name: "Developer", Files: map[string]string{"AGENTS.md": "new\n"}})

	d.portal.Minimum = "99.0"
	check("an app too old", func(err error) bool { return errors.Is(err, portalapi.ErrTooOld) })
	d.portal.Minimum = ""

	d.portal.RemoveType("type-developer")
	check("a type that is gone", says("no longer offers this assistant type"))
	d.portal.SetType(fakeportal.Type{ID: "type-developer", Name: "Developer", Files: map[string]string{"AGENTS.md": "new\n"}})

	d.portal.RevokeAll()
	check("a sign-in that ended", func(err error) bool { return errors.Is(err, portalapi.ErrSignedOut) })

	// With no copy there is nothing to start with, and the reason says why.
	if got, err := d.kit("type-analyst"); got != "" || !errors.Is(err, portalapi.ErrSignedOut) {
		t.Fatalf("a kit never fetched, signed out on the Portal: %q %v", got, err)
	}
	d.m.SignOut()
	check("signed out here", says("not signed in"))
	if got, err := d.kit("type-analyst"); got != "" || err == nil || !strings.Contains(err.Error(), "not signed in") {
		t.Fatalf("a kit never fetched, signed out: %q %v", got, err)
	}

	d.signIn()
	d.web.Close()
	check("a Portal that cannot be reached", says("cannot be reached"))

	for _, id := range []string{"", "../type-developer", "a/b", strings.Repeat("x", 200)} {
		if got, err := d.kit(id); got != "" || err == nil {
			t.Errorf("KitFolder(%q) = %q, %v", id, got, err)
		}
	}
}

func TestAppsAndTasksOfTheMember(t *testing.T) {
	d := newDesk(t)
	ctx := context.Background()
	if list, err := d.m.Portal().Apps(ctx); err == nil || list.Apps == nil || len(list.Apps) != 0 {
		t.Fatalf("apps without a sign-in: %+v %v", list, err)
	}
	if list, err := d.m.Portal().Tasks(ctx); err == nil || list.Tasks == nil || len(list.Tasks) != 0 {
		t.Fatalf("tasks without a sign-in: %+v %v", list, err)
	}
	d.signIn()

	apps, err := d.m.Portal().Apps(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !apps.Enabled || apps.Page != d.web.URL+"/app#/apps" || len(apps.Apps) != 3 {
		t.Fatalf("apps: %+v", apps)
	}
	first, second := apps.Apps[0], apps.Apps[1]
	if first.Name != "Hello Spark" || !first.Mine || first.Owner == "" || first.Entry != "index.html" ||
		strings.Join(first.Permissions, ",") != "files,connector:jira" || first.Page != d.web.URL+"/app#/apps/app-1" {
		t.Fatalf("the first app: %+v", first)
	}
	if second.Mine || second.Owner != "Chan Tai Man" || second.Permissions == nil || len(second.Permissions) != 0 {
		t.Fatalf("the second: %+v", second)
	}
	bundle, err := d.m.Portal().AppBundle(ctx, first)
	if err != nil || int64(len(bundle)) != first.Bundle.Size {
		t.Fatalf("the bundle: %d bytes, %v", len(bundle), err)
	}
	if icon, kind, err := d.m.Portal().AppIcon(ctx, first); err != nil || kind != "image/png" || len(icon) == 0 {
		t.Fatalf("the icon: %s %v", kind, err)
	}
	// What is not what the list named is refused, and so is an app taken down.
	d.portal.TamperApp = true
	if _, err := d.m.Portal().AppBundle(ctx, first); err == nil || !strings.Contains(err.Error(), "not the ones it listed") {
		t.Fatalf("a tampered bundle: %v", err)
	}
	d.portal.TamperApp = false
	d.portal.HideApp = "app-1"
	if _, err := d.m.Portal().AppBundle(ctx, first); !errors.Is(err, portalapi.ErrAppGone) {
		t.Fatalf("a taken-down app: %v", err)
	}
	if apps, _ := d.m.Portal().Apps(ctx); len(apps.Apps) != 2 {
		t.Fatalf("a taken-down app is still listed: %+v", apps)
	}
	d.portal.HideApp = ""

	tasks, err := d.m.Portal().Tasks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if tasks.Page != d.web.URL+"/app#/tasks" || len(tasks.Tasks) != 4 {
		t.Fatalf("tasks: %+v", tasks)
	}
	if task := tasks.Tasks[0]; task.ID != "task-4" || task.Status != "running" || task.Assistant != "Reviewer" ||
		task.Page != d.web.URL+"/app#/tasks/task-4" || !strings.HasSuffix(task.Updated, "Z") || task.Created == "" {
		t.Fatalf("the first task: %+v", task)
	}

	d.portal.NoApps = true
	if apps, err := d.m.Portal().Apps(ctx); err != nil || apps.Enabled || apps.Page != "" || len(apps.Apps) != 0 {
		t.Fatalf("a Portal without apps: %+v %v", apps, err)
	}
}

// A Portal from before the app was offered any of this.
func TestAnOlderPortalHasNoneOfIt(t *testing.T) {
	d := newDesk(t)
	d.portal.Old = true
	d.signIn()
	st := d.m.Status()
	if !st.SignedIn || st.AssistantTypes == nil || len(st.AssistantTypes) != 0 || len(st.Connectors) == 0 {
		t.Fatalf("status: %+v", st)
	}
	ctx := context.Background()
	if _, err := d.m.Portal().Apps(ctx); err == nil || !strings.Contains(err.Error(), "does not offer that") {
		t.Fatalf("apps: %v", err)
	}
	if _, err := d.m.Portal().Tasks(ctx); err == nil || !strings.Contains(err.Error(), "does not offer that") {
		t.Fatalf("tasks: %v", err)
	}
	if got, err := d.kit("type-developer"); got != "" || err == nil {
		t.Fatalf("a kit: %q %v", got, err)
	}
	if !d.m.Status().SignedIn {
		t.Fatal("asking for what an older Portal lacks ended the sign-in")
	}
}

// The lists are where the app may first notice that a sign-in has ended.
func TestAListThatFindsTheSignInEnded(t *testing.T) {
	d := newDesk(t)
	d.signIn()
	d.portal.RevokeAll()
	if _, err := d.m.Portal().Tasks(context.Background()); !errors.Is(err, portalapi.ErrSignedOut) {
		t.Fatalf("tasks: %v", err)
	}
	if st := d.m.Status(); st.SignedIn || st.Error == "" {
		t.Fatalf("status afterwards: %+v", st)
	}

	d.signIn()
	d.portal.Minimum = "99.0"
	if _, err := d.m.Portal().Apps(context.Background()); !errors.Is(err, portalapi.ErrTooOld) {
		t.Fatalf("apps: %v", err)
	}
}

// The lists of the starter cards' fields come from the Portal with the
// sign-in, and none while Spark is not signed in.
func TestStarterListsComeWithTheSignIn(t *testing.T) {
	d := newDesk(t)
	ctx := context.Background()
	if sources, err := d.m.Portal().SuggestionSources(ctx); err != nil || len(sources) != 0 {
		t.Fatalf("before signing in: %v %v", sources, err)
	}
	d.signIn()
	sources, err := d.m.Portal().SuggestionSources(ctx)
	if err != nil || len(sources) < 5 || sources[0].ID != "jira.issues" || !sources[0].Searchable {
		t.Fatalf("sources: %+v %v", sources, err)
	}
	// A list that depends on another field is asked with that field's value.
	paths, err := d.m.Portal().Suggestions(ctx, "github.paths", portalapi.SuggestionAsk{Q: "client", Params: map[string][]string{"repo": {"example/payments"}}})
	if err != nil || paths.State != "ok" || len(paths.Groups) != 1 || paths.Groups[0].Items[0].Value != "src/payments/client.py" {
		t.Fatalf("paths: %+v %v", paths, err)
	}
	if asked := d.portal.Asked; len(asked) != 1 || asked[0] != "/api/desktop/suggestions/github.paths?p.repo=example%2Fpayments&q=client" {
		t.Errorf("asked %v", asked)
	}
	off, err := d.m.Portal().Suggestions(ctx, "confluence.pages", portalapi.SuggestionAsk{})
	if err != nil || off.State != "not_configured" || off.Connector != "confluence" {
		t.Errorf("a connector not set up: %+v %v", off, err)
	}
	d.m.SignOut()
	if sources, err := d.m.Portal().SuggestionSources(ctx); err != nil || len(sources) != 0 {
		t.Fatalf("after signing out: %v %v", sources, err)
	}
}
