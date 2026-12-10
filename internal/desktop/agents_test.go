package desktop

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/chat"
	"engineering-flow-platform-spark/internal/lorica"
	"engineering-flow-platform-spark/internal/store"
)

// folderApp is an app whose lor is the stand-in, with no assistant yet, and
// the folder its projects go under. The assistants a test makes are
// disconnected when it ends.
func folderApp(t *testing.T) (a *App, root string) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	root = t.TempDir()
	if err := st.SaveSettings(store.Settings{LorPath: self, WorkspaceRoot: root}); err != nil {
		t.Fatal(err)
	}
	t.Setenv(mockEnv, "1") // what this test starts as lor is the stand-in
	t.Setenv("MOCKLOR_HOME", t.TempDir())
	a = &App{main: st, hubs: map[string]*chat.Hub{}}
	t.Cleanup(func() {
		a.mu.Lock()
		hubs := a.hubs
		a.mu.Unlock()
		for _, h := range hubs {
			h.Disconnect()
		}
	})
	return a, root
}

// refusedFor wants err to be the refusal of a folder that the assistant holder
// has: it names that assistant and says what the member can do.
func refusedFor(t *testing.T, err error, holder, what string) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s: the folder of %s was given to another assistant", what, holder)
	}
	for _, want := range []string{`the assistant "` + holder + `" already has this project folder`, "choose another folder", "remove that assistant first"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("%s: the refusal does not say %q: %v", what, want, err)
		}
	}
}

// sandboxes are the names of the sandboxes lor has.
func sandboxes(t *testing.T, a *App) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	list, err := a.lor().List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, sb := range list {
		names = append(names, sb.Name)
	}
	return strings.Join(names, " ")
}

// otherWays are other ways to write the path of a folder: with a separator
// at its end, through a folder that is left again, with a separator twice
// and, where this system has links, through a link to it, which is made
// beside the folder.
func otherWays(t *testing.T, folder string) map[string]string {
	t.Helper()
	sep := string(filepath.Separator)
	parent, name := filepath.Dir(folder), filepath.Base(folder)
	ways := map[string]string{
		"a separator at the end":        folder + sep,
		"through a folder and back out": parent + sep + "elsewhere" + sep + ".." + sep + name,
		"a separator twice and a dot":   parent + sep + sep + "." + sep + name,
	}
	link := filepath.Join(parent, "link-to-"+name)
	if err := os.Symlink(folder, link); err != nil {
		t.Logf("no links here, so none is tried: %v", err)
		return ways
	}
	ways["a link"] = link
	ways["a link with a separator at the end"] = link + sep
	return ways
}

// Two assistants over one folder would share its .spark, and each would
// answer the other's tool calls. The folder is refused however its path is
// written, before anything is made, and the dialog offers no command that
// would make the sandbox in a terminal either.
func TestANewAssistantIsNotGivenAFolderAnotherAssistantHas(t *testing.T) {
	a, root := folderApp(t)
	billing := filepath.Join(root, "billing")
	if _, err := a.CreateAgent("first", billing, store.KitChoice{}); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "first")

	_, err := a.CreateAgent("second", billing, store.KitChoice{})
	refusedFor(t, err, "first", "the same path")
	if !strings.Contains(err.Error(), billing) {
		t.Fatalf("the refusal does not say which folder the other assistant has: %v", err)
	}
	for what, path := range otherWays(t, billing) {
		_, err := a.CreateAgent("second", path, store.KitChoice{})
		refusedFor(t, err, "first", what)
		if command := a.CreateCommand("second", path); command != "" {
			t.Fatalf("%s: a command is offered that makes the refused sandbox in a terminal: %s", what, command)
		}
	}
	if _, stored := a.data().Agent("second"); stored {
		t.Fatal("the refused assistant is in the list")
	}
	if names := sandboxes(t, a); names != "first" {
		t.Fatalf("a sandbox was made for the refused assistant: %s", names)
	}

	// Another folder is its own, and so is a command for one.
	payments := filepath.Join(root, "payments")
	if command := a.CreateCommand("second", payments); !strings.Contains(command, payments) {
		t.Fatalf("no command for a folder nobody has: %q", command)
	}
	view, err := a.CreateAgent("second", payments, store.KitChoice{})
	if err != nil || view.Workspace != payments {
		t.Fatalf("a folder nobody has was refused: %+v, %v", view, err)
	}
	connected(t, a, "second")
}

// A sandbox made in a terminal over the folder of an assistant is not added,
// and nothing is written into that folder for it. The assistant that has the
// folder keeps it when it is added again, however its path is written.
func TestASandboxIsNotAddedOverAFolderAnotherAssistantHas(t *testing.T) {
	a, root := folderApp(t)
	billing, payments := filepath.Join(root, "billing"), filepath.Join(root, "payments")
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	for name, folder := range map[string]string{"first": billing, "stray": billing, "apart": payments} {
		if err := os.MkdirAll(folder, 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := a.lor().Create(ctx, lorica.CreateOptions{Name: name, Workspace: folder}); err != nil {
			t.Fatal(err)
		}
	}
	// An assistant of before that has not been started here: its folder holds
	// nothing of Spark's yet.
	if err := a.data().PutAgent(store.Agent{Name: "first", Workspace: billing}); err != nil {
		t.Fatal(err)
	}
	ways := otherWays(t, billing)

	_, err := a.AdoptAgent("stray", billing)
	refusedFor(t, err, "first", "the same path")
	for what, path := range ways {
		_, err := a.AdoptAgent("stray", path)
		refusedFor(t, err, "first", what)
	}
	if _, stored := a.data().Agent("stray"); stored {
		t.Fatal("the refused sandbox is in the list of assistants")
	}
	if _, err := os.Stat(filepath.Join(billing, chat.FolderName)); err == nil {
		t.Fatal("something was written into the other assistant's folder")
	}

	for what, path := range ways {
		if _, err := a.AdoptAgent("first", path); err != nil {
			t.Fatalf("%s: an assistant was refused its own folder: %v", what, err)
		}
	}
	connected(t, a, "first")
	_, err = a.AdoptAgent("stray", billing)
	refusedFor(t, err, "first", "once the assistant was added again")

	// Another folder is its own.
	if view, err := a.AdoptAgent("apart", payments); err != nil || view.Workspace != payments {
		t.Fatalf("a sandbox over a folder nobody has was refused: %+v, %v", view, err)
	}
	connected(t, a, "apart")
}

// Removing an assistant is one of the two things the refusal tells the member
// to do. The folder is free then; and the sandbox that stayed behind is not
// added over it once another assistant has it.
func TestTheFolderOfARemovedAssistantIsFreeAgain(t *testing.T) {
	a, root := folderApp(t)
	billing := filepath.Join(root, "billing")
	if _, err := a.CreateAgent("first", billing, store.KitChoice{}); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "first")
	if _, err := a.CreateAgent("second", billing, store.KitChoice{}); err == nil {
		t.Fatal("the folder was given to a second assistant")
	}
	if err := a.RemoveAgent("first", false); err != nil {
		t.Fatal(err)
	}
	if _, err := a.CreateAgent("second", billing, store.KitChoice{}); err != nil {
		t.Fatalf("the folder of a removed assistant was refused: %v", err)
	}
	connected(t, a, "second")
	_, err := a.AdoptAgent("first", billing)
	refusedFor(t, err, "second", "the sandbox of the removed assistant")
}

// A folder inside another assistant's folder, or one that holds it, is a
// folder of its own: each has its own .spark, so no tool call is answered
// twice. What the two share there is the member's files.
func TestAFolderInsideAnotherAssistantsFolderIsNotRefused(t *testing.T) {
	a, root := folderApp(t)
	repo := filepath.Join(root, "repo")
	if _, err := a.CreateAgent("repo", repo, store.KitChoice{}); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "repo")
	if _, err := a.CreateAgent("package", filepath.Join(repo, "packages", "app"), store.KitChoice{}); err != nil {
		t.Fatalf("a folder inside another assistant's folder was refused: %v", err)
	}
	connected(t, a, "package")

	inner := filepath.Join(root, "group", "inner")
	if _, err := a.CreateAgent("inner", inner, store.KitChoice{}); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "inner")
	if _, err := a.CreateAgent("group", filepath.Dir(inner), store.KitChoice{}); err != nil {
		t.Fatalf("a folder that holds another assistant's folder was refused: %v", err)
	}
	connected(t, a, "group")
}

// What exists is one folder when the system says so; what does not exist yet
// is compared by its name, without regard to case under the rule of Windows
// and macOS, where a folder made under either name is the same one.
func TestOneFolderWrittenTwoWays(t *testing.T) {
	dir := t.TempDir()
	billing := filepath.Join(dir, "billing")
	for _, folder := range []string{filepath.Join(billing, "docs"), filepath.Join(dir, "payments")} {
		if err := os.MkdirAll(folder, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for what, path := range otherWays(t, billing) {
		for _, caseless := range []bool{false, true} {
			if !sameFolder(billing, path, caseless) || !sameFolder(path, billing, caseless) {
				t.Errorf("%s is taken for another folder (without regard to case: %v)", what, caseless)
			}
			// A folder not made yet, under one that is there.
			if !sameFolder(filepath.Join(billing, "new"), filepath.Join(path, "new"), caseless) {
				t.Errorf("%s: a folder to be made there is taken for another (without regard to case: %v)", what, caseless)
			}
		}
	}

	// Whether case counts for a folder that exists is the system's to say.
	upper := filepath.Join(dir, "BILLING")
	_, err := os.Stat(upper)
	for _, caseless := range []bool{false, true} {
		if got, want := sameFolder(billing, upper, caseless), err == nil; got != want {
			t.Errorf("billing and BILLING are one folder: %v, but the system says %v", got, want)
		}
	}

	sep := string(filepath.Separator)
	for _, c := range []struct {
		what     string
		a, b     string
		caseless bool
		same     bool
	}{
		{"another folder", billing, filepath.Join(dir, "payments"), true, false},
		{"a folder inside it", billing, filepath.Join(billing, "docs"), true, false},
		{"a folder to be made inside it", billing, filepath.Join(billing, "new"), true, false},
		{"a folder to be made, and one inside that", filepath.Join(billing, "new"), filepath.Join(billing, "new", "deeper"), true, false},
		{"one name to be made, written twice", filepath.Join(dir, "new"), filepath.Join(dir, "new") + sep, false, true},
		{"one name to be made in two cases, where case counts", filepath.Join(dir, "new"), filepath.Join(dir, "New"), false, false},
		{"one name to be made in two cases, where it does not", filepath.Join(dir, "new"), filepath.Join(dir, "New"), true, true},
		{"deeper names in two cases, where case counts", filepath.Join(dir, "Team", "new"), filepath.Join(dir, "team", "NEW"), false, false},
		{"deeper names in two cases, where it does not", filepath.Join(dir, "Team", "new"), filepath.Join(dir, "team", "NEW") + sep, true, true},
		{"two names to be made", filepath.Join(dir, "new"), filepath.Join(dir, "newer"), true, false},
	} {
		if got := sameFolder(c.a, c.b, c.caseless); got != c.same {
			t.Errorf("%s: one folder is %v, want %v (%s and %s)", c.what, got, c.same, c.a, c.b)
		}
		if got := sameFolder(c.b, c.a, c.caseless); got != c.same {
			t.Errorf("%s, the other way round: one folder is %v, want %v", c.what, got, c.same)
		}
	}
}

// Who has a folder, under the rule of Windows on any system: the folders are
// not made, so that their names are what is compared. An assistant that has
// the folder already keeps it, also in a list from before folders were
// checked, where another has it too.
func TestWhoHasAFolder(t *testing.T) {
	dir := t.TempDir()
	agents := []store.Agent{
		{Name: "first", Workspace: filepath.Join(dir, "Billing")},
		{Name: "second", Workspace: filepath.Join(dir, "payments")},
		{Name: "third", Workspace: filepath.Join(dir, "payments")},
	}
	written := filepath.Join(dir, "BILLING") + string(filepath.Separator)
	if holder, taken := folderHolder(agents, "new", written, true); !taken || holder.Name != "first" {
		t.Fatalf("where case does not count, the folder in another case is free: %+v, %v", holder, taken)
	}
	if holder, taken := folderHolder(agents, "new", written, false); taken {
		t.Fatalf("where case counts, the folder in another case is taken by %s", holder.Name)
	}
	if holder, taken := folderHolder(agents, "first", written, true); taken {
		t.Fatalf("an assistant is refused its own folder, for %s", holder.Name)
	}
	for _, name := range []string{"second", "third"} {
		if holder, taken := folderHolder(agents, name, agents[1].Workspace, true); taken {
			t.Fatalf("%s, which shares its folder since before, is refused it for %s", name, holder.Name)
		}
	}
	if holder, taken := folderHolder(agents, "new", agents[1].Workspace, true); !taken || holder.Name != "second" {
		t.Fatalf("a folder two assistants share is free for a third: %+v, %v", holder, taken)
	}
	if holder, taken := folderHolder(agents, "new", filepath.Join(dir, "elsewhere"), true); taken {
		t.Fatalf("a folder nobody has is taken by %s", holder.Name)
	}
}
