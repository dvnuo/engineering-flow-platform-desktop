package desktop

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/chat"
	"engineering-flow-platform-spark/internal/demo/mocklor"
	"engineering-flow-platform-spark/internal/demo/mocktool"
	"engineering-flow-platform-spark/internal/store"
	"engineering-flow-platform-spark/internal/terminal"
)

// The test binary doubles as lor: started with the demo mode's variable set,
// it behaves as the stand-in and never reaches the tests.
func TestMain(m *testing.M) {
	if os.Getenv(mockEnv) == "1" {
		os.Exit(mocklor.Main(os.Args[1:], os.Stdout, os.Stderr))
	}
	// The demo's tools and its Appium (mobile_test.go).
	if name := os.Getenv(mockToolEnv); name != "" {
		os.Exit(mocktool.Main(name, os.Args[1:], os.Stdout, os.Stderr))
	}
	if len(os.Args) > 1 && os.Args[1] == mockAppiumArg {
		os.Exit(mocktool.Appium(os.Args[2:], os.Stdout, os.Stderr))
	}
	// A late lor call after t.Setenv has been restored must never start a
	// second copy of the test suite. Only the test runner passes test flags.
	if len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-") {
		fmt.Fprintln(os.Stderr, "unexpected helper invocation outside a test")
		os.Exit(2)
	}
	os.Exit(m.Run())
}

// terminalApp is an app whose lor is the stand-in, with one running sandbox
// "demo" over a project folder.
func terminalApp(t *testing.T) (*App, string) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	project := t.TempDir()
	if err := st.PutAgent(store.Agent{Name: "demo", Workspace: project}); err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SaveSettings(store.Settings{LorPath: self}); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	t.Setenv(mockEnv, "1") // what this test starts as lor is the stand-in
	t.Setenv("MOCKLOR_HOME", home)
	state, _ := json.Marshal(map[string]any{"sandboxes": map[string]any{"demo": map[string]any{"workspace": project, "state": "running"}}})
	if err := os.WriteFile(filepath.Join(home, "state.json"), state, 0o600); err != nil {
		t.Fatal(err)
	}
	a := &App{main: st, hubs: map[string]*chat.Hub{}}
	t.Cleanup(a.endTerminals)
	return a, project
}

func drawn(t *testing.T, v TerminalView) string {
	t.Helper()
	data, err := base64.StdEncoding.DecodeString(v.Drawn)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// waitDrawn opens the terminal again until it has drawn text.
func waitDrawn(t *testing.T, a *App, text string) TerminalView {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		v, err := a.TerminalOpen("demo", 80, 24)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(drawn(t, v), text) {
			return v
		}
		if time.Now().After(deadline) {
			t.Fatalf("never drew %q; drew %q", text, drawn(t, v))
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestTerminalInTheDemoSandbox(t *testing.T) {
	a, project := terminalApp(t)
	if err := os.MkdirAll(filepath.Join(project, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "notes.txt"), []byte("hello from the project\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	v, err := a.TerminalOpen("demo", 100, 30)
	if err != nil {
		t.Fatal(err)
	}
	// The helper was put where the sandbox sees it.
	helper, err := os.ReadFile(filepath.Join(project, chat.FolderName, terminal.HelperName))
	if err != nil || string(helper) != string(terminal.Helper) {
		t.Fatalf("helper in the project: %v", err)
	}
	waitDrawn(t, a, "demo@demo")
	if again, _ := a.TerminalOpen("demo", 80, 24); again.ID != v.ID {
		t.Fatalf("a second page got another terminal: %s, %s", again.ID, v.ID)
	}
	for _, line := range []string{"ls\r", "cat notes.txt\r", "stty size\r"} {
		if err := a.TerminalWrite(v.ID, line); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.TerminalResize(v.ID, 120, 40); err != nil {
		t.Fatal(err)
	}
	if err := a.TerminalWrite(v.ID, "stty size\r"); err != nil {
		t.Fatal(err)
	}
	got := waitDrawn(t, a, "40 120")
	for _, want := range []string{"notes.txt", "src", "hello from the project", "30 100"} {
		if !strings.Contains(drawn(t, got), want) {
			t.Fatalf("missing %q in %q", want, drawn(t, got))
		}
	}

	// exit ends the shell; the terminal stays as it ended until restarted.
	if err := a.TerminalWrite(v.ID, "exit 4\r"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		ended, _ := a.TerminalOpen("demo", 80, 24)
		if !ended.Running {
			if ended.Code != 4 || ended.ID != v.ID {
				t.Fatalf("ended as %+v", ended)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the shell never ended")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := a.TerminalWrite(v.ID, "ls\r"); err == nil {
		t.Fatal("typing into an ended terminal went through")
	}
	fresh, err := a.TerminalRestart("demo", v.ID, 80, 24)
	if err != nil || fresh.ID == v.ID || !fresh.Running {
		t.Fatalf("restart: %+v %v", fresh, err)
	}
	// A second window asking to replace the same ended shell gets the new one.
	again, err := a.TerminalRestart("demo", v.ID, 80, 24)
	if err != nil || again.ID != fresh.ID || !again.Running {
		t.Fatalf("second restart of the ended shell: %+v %v (want %s)", again, err, fresh.ID)
	}
	a.TerminalEnd("demo")
	if err := a.TerminalWrite(fresh.ID, "ls\r"); err == nil {
		t.Fatal("typing into a closed terminal went through")
	}
}

// A plain `lor exec` gives the program in the sandbox no standard input: it
// reads the end of its input at once. A terminal that took that as Spark going
// away hung its shell up as soon as it started ("The shell ended (exit code
// 129)"). It has to stay open, and take what is typed, without any.
func TestTerminalLivesWithoutStandardInput(t *testing.T) {
	a, _ := terminalApp(t)
	v, err := a.TerminalOpen("demo", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	waitDrawn(t, a, "demo@demo")
	time.Sleep(time.Second)
	if now, _ := a.TerminalOpen("demo", 80, 24); !now.Running || now.ID != v.ID {
		t.Fatalf("the shell ended on its own: exit code %d, note %q", now.Code, now.Note)
	}
	if err := a.TerminalWrite(v.ID, "pwd\r"); err != nil {
		t.Fatal(err)
	}
	waitDrawn(t, a, "/workspace\r\n")
}

func TestTerminalNeedsAnAssistant(t *testing.T) {
	a, _ := terminalApp(t)
	if _, err := a.TerminalOpen("nobody", 80, 24); err == nil {
		t.Fatal("opened a terminal for no assistant")
	}
}

func TestProjectFiles(t *testing.T) {
	a, project := attachApp(t)
	writeFiles(t, project, map[string]string{
		"b.txt": "bb", "A.md": "a", "src/main.go": "package main", "Zeta/x": "", ".git/HEAD": "x",
		".spark/serve.sh": "x", ".env": "SECRET=1", "Thumbs.db": "",
	})
	list, err := a.ProjectFiles("demo", "/workspace")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range list.Entries {
		names = append(names, e.Name)
	}
	if strings.Join(names, ",") != "src,Zeta,.env,A.md,b.txt" {
		t.Fatalf("listed %v", names)
	}
	if e := list.Entries[4]; e.Path != "/workspace/b.txt" || e.Dir || e.Size != 2 || e.Modified == 0 {
		t.Fatalf("entry %+v", e)
	}
	sub, err := a.ProjectFiles("demo", "/workspace/src/")
	if err != nil || len(sub.Entries) != 1 || sub.Entries[0].Path != "/workspace/src/main.go" {
		t.Fatalf("src: %+v %v", sub, err)
	}
	for _, outside := range []string{"/workspace/..", "/workspace/../x", "/etc", "C:/Windows"} {
		if _, err := a.ProjectFiles("demo", outside); err == nil {
			t.Fatalf("listed %s", outside)
		}
	}
	if _, err := a.ProjectFiles("demo", "/workspace/missing"); err == nil {
		t.Fatal("listed a folder that is not there")
	}

	// A .spark of the project's own, deeper down, is listed.
	writeFiles(t, project, map[string]string{"src/.spark/notes.md": "n"})
	if sub, err = a.ProjectFiles("demo", "/workspace/src"); err != nil || len(sub.Entries) != 2 || sub.Entries[0].Name != ".spark" {
		t.Fatalf("src with its own .spark: %+v %v", sub, err)
	}

	// Past the limit, folders are kept and files are cut.
	many := map[string]string{"big/zz-folder/x": ""}
	for i := range listUpTo + 5 {
		many[fmt.Sprintf("big/a%05d.txt", i)] = ""
	}
	writeFiles(t, project, many)
	big, err := a.ProjectFiles("demo", "/workspace/big")
	if err != nil || !big.More || len(big.Entries) != listUpTo || big.Entries[0].Name != "zz-folder" || !big.Entries[0].Dir {
		t.Fatalf("big folder: more %v, %d entries, first %+v, %v", big.More, len(big.Entries), big.Entries[0], err)
	}
}
