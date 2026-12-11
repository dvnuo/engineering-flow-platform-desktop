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
	// Project folders go under the folder Lorica shares them from
	// (projectsRoot): a folder of the test's own here, on every system.
	root = filepath.Join(t.TempDir(), "workspace")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	was := projectsRootOf
	projectsRootOf = func(string) string { return root }
	t.Cleanup(func() { projectsRootOf = was })
	if err := st.SaveSettings(store.Settings{LorPath: self}); err != nil {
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
	if _, err := a.CreateAgent("first", billing, "", store.KitChoice{}); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "first")

	_, err := a.CreateAgent("second", billing, "", store.KitChoice{})
	refusedFor(t, err, "first", "the same path")
	if !strings.Contains(err.Error(), billing) {
		t.Fatalf("the refusal does not say which folder the other assistant has: %v", err)
	}
	for what, path := range otherWays(t, billing) {
		_, err := a.CreateAgent("second", path, "", store.KitChoice{})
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
	view, err := a.CreateAgent("second", payments, "", store.KitChoice{})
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
	if _, err := a.CreateAgent("first", billing, "", store.KitChoice{}); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "first")
	if _, err := a.CreateAgent("second", billing, "", store.KitChoice{}); err == nil {
		t.Fatal("the folder was given to a second assistant")
	}
	if err := a.RemoveAgent("first", false); err != nil {
		t.Fatal(err)
	}
	if _, err := a.CreateAgent("second", billing, "", store.KitChoice{}); err != nil {
		t.Fatalf("the folder of a removed assistant was refused: %v", err)
	}
	connected(t, a, "second")
	_, err := a.AdoptAgent("first", billing)
	refusedFor(t, err, "second", "the sandbox of the removed assistant")
}

// A folder that is refused is not made either: the assistant that has it may
// have lost it for now (a drive that is not plugged in, a folder moved away),
// and it is not for a refused New agent to put an empty one in its place.
// The system has no such folder to compare, so its name decides: written in
// another case it is the same folder under the rule of Windows and macOS, and
// another folder where case counts. Both rules are tried on every system.
func TestARefusedFolderThatIsNotThereIsNotMade(t *testing.T) {
	before := caselessFolders
	t.Cleanup(func() { caselessFolders = before })
	for _, rule := range []struct {
		name     string
		caseless bool
	}{{"where case counts", false}, {"where case does not count", true}} {
		// Each rule has an app of its own, which is over before the next begins.
		t.Run(rule.name, func(t *testing.T) {
			caselessFolders = rule.caseless
			a, root := folderApp(t)
			gone, shouted := filepath.Join(root, "Gone"), filepath.Join(root, "GONE")
			if err := a.data().PutAgent(store.Agent{Name: "first", Workspace: gone}); err != nil {
				t.Fatal(err)
			}
			_, err := a.CreateAgent("second", gone, "", store.KitChoice{})
			refusedFor(t, err, "first", "a folder that is not there")
			if _, err := os.Stat(gone); err == nil {
				t.Fatal("the refused folder was made")
			}

			command := a.CreateCommand("second", shouted)
			_, err = a.CreateAgent("second", shouted, "", store.KitChoice{})
			if !rule.caseless {
				if err != nil || !strings.Contains(command, shouted) {
					t.Fatalf("a folder of another name was refused: %v, and the command for it is %q", err, command)
				}
				connected(t, a, "second")
				return
			}
			refusedFor(t, err, "first", "a folder that is not there, written in another case")
			if command != "" {
				t.Fatalf("a command is offered for the refused folder: %s", command)
			}
			for _, folder := range []string{gone, shouted} {
				if _, err := os.Stat(folder); err == nil {
					t.Fatalf("the refused folder was made: %s", folder)
				}
			}
		})
	}
}

// A folder inside another assistant's folder, or one that holds it, is
// refused, both ways, as written, in another case where case does not count,
// and through a link; the refusal names the other assistant. A sandbox made
// over one is not added either. One beside it is free.
func TestAFolderInsideAnotherAssistantsFolderIsRefused(t *testing.T) {
	a, root := folderApp(t)
	repo := filepath.Join(root, "repo")
	if _, err := a.CreateAgent("repo", repo, "", store.KitChoice{}); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "repo")
	inside := map[string]string{"as written": filepath.Join(repo, "packages", "app")}
	if caselessFolders {
		inside["in other letters"] = filepath.Join(strings.ToUpper(repo), "packages")
	}
	if link := filepath.Join(root, "to-repo"); folderLink(t, repo, link) {
		inside["through a link"] = filepath.Join(link, "packages")
	}
	for what, folder := range inside {
		_, err := a.CreateAgent("package", folder, "", store.KitChoice{})
		if err == nil || !strings.Contains(err.Error(), `lies inside the project folder of the assistant "repo"`) {
			t.Errorf("%s: a folder inside another assistant's folder: %v", what, err)
		}
		if command := a.CreateCommand("package", folder); command != "" {
			t.Errorf("%s: a command is offered for it: %s", what, command)
		}
	}
	inner := filepath.Join(root, "group", "inner")
	if _, err := a.CreateAgent("inner", inner, "", store.KitChoice{}); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "inner")
	for what, folder := range map[string]string{"its parent": filepath.Dir(inner), "in other letters": strings.ToUpper(filepath.Dir(inner))} {
		if what == "in other letters" && !caselessFolders {
			continue
		}
		_, err := a.CreateAgent("group", folder, "", store.KitChoice{})
		if err == nil || !strings.Contains(err.Error(), `holds the project folder of the assistant "inner"`) {
			t.Errorf("%s: a folder that holds another assistant's folder: %v", what, err)
		}
	}
	// A sandbox made in a terminal over a folder inside is not added.
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	stray := filepath.Join(repo, "stray")
	if err := os.MkdirAll(stray, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := a.lor().Create(ctx, lorica.CreateOptions{Name: "stray", Workspace: stray}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.AdoptAgent("stray", stray); err == nil || !strings.Contains(err.Error(), `"repo"`) {
		t.Errorf("a sandbox over a folder inside another assistant's was added: %v", err)
	}
	if _, stored := a.data().Agent("stray"); stored {
		t.Fatal("the refused sandbox is in the list")
	}
	// A folder beside it, whose name begins with the other's, is free.
	if _, err := a.CreateAgent("beside", repo+"-tools", "", store.KitChoice{}); err != nil {
		t.Fatalf("a folder beside another assistant's was refused: %v", err)
	}
	connected(t, a, "beside")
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

// Nothing of a path is there when its drive is not plugged in or its share
// cannot be reached. A test cannot unplug a drive, so here the system's
// answer is put aside for one that finds nothing anywhere. Two such paths are
// one folder when they are one name, under the rule for case. So the folder
// of an assistant whose drive is away is refused for that assistant, as it is
// while the drive is there, and no command is offered for it.
func TestAFolderOnADriveThatIsNotThere(t *testing.T) {
	a, root := folderApp(t)
	before := statPath
	t.Cleanup(func() { statPath = before })
	statPath = func(path string) (os.FileInfo, error) {
		return nil, &os.PathError{Op: "stat", Path: path, Err: os.ErrNotExist}
	}
	sep := string(filepath.Separator)
	billing, payments := filepath.Join(root, "Billing"), filepath.Join(root, "payments")
	if found, rest := existingPart(billing + sep); found != nil || rest != billing {
		t.Fatalf("of a path on a drive that is not there, a part was found (%v) or not all of it is left to compare: %s", found != nil, rest)
	}
	for _, c := range []struct {
		what     string
		other    string
		caseless bool
		same     bool
	}{
		{"the same path", billing, false, true},
		{"a separator at the end", billing + sep, false, true},
		{"another case, where case counts", filepath.Join(root, "BILLING"), false, false},
		{"another case, where it does not", filepath.Join(root, "BILLING"), true, true},
		{"another folder", payments, true, false},
		{"a folder inside it", filepath.Join(billing, "docs"), true, false},
	} {
		if got := sameFolder(billing, c.other, c.caseless); got != c.same {
			t.Errorf("%s: one folder is %v, want %v", c.what, got, c.same)
		}
		if got := sameFolder(c.other, billing, c.caseless); got != c.same {
			t.Errorf("%s, the other way round: one folder is %v, want %v", c.what, got, c.same)
		}
	}

	if err := a.data().PutAgent(store.Agent{Name: "first", Workspace: billing}); err != nil {
		t.Fatal(err)
	}
	_, err := a.CreateAgent("second", billing+sep, "", store.KitChoice{})
	refusedFor(t, err, "first", "a folder on a drive that is not there")
	if command := a.CreateCommand("second", billing); command != "" {
		t.Fatalf("a command is offered for the refused folder: %s", command)
	}
	if command := a.CreateCommand("second", payments); !strings.Contains(command, payments) {
		t.Fatalf("no command for a folder nobody has on that drive: %q", command)
	}
}
