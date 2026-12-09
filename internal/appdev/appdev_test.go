package appdev

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/hosttools"
)

// pageStandIn answers what efp app asks of Spark's page the way trial.ts
// does, from a script of answers by question, and keeps what it was asked.
type pageStandIn struct {
	mu      sync.Mutex
	asked   []Ask
	answers map[string]string // op -> JSON, or "!why" for a refusal
}

func (p *pageStandIn) install(t *Trial) {
	t.Send = func(ask Ask) error {
		p.mu.Lock()
		p.asked = append(p.asked, ask)
		answer := p.answers[ask.Op]
		p.mu.Unlock()
		go func() {
			if strings.HasPrefix(answer, "!") {
				t.Answer(ask.ID, "", answer[1:])
				return
			}
			t.Answer(ask.ID, answer, "")
		}()
		return nil
	}
}

func (p *pageStandIn) last() Ask {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.asked[len(p.asked)-1]
}

func runAppCommand(t *testing.T, tr *Trial, agent, dir, workspace string, args ...string) (string, string, int) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := tr.run(context.Background(), agent, hosttools.BuiltinCall{Args: args, Dir: dir, Workspace: workspace, Stdout: &out, Stderr: &errOut})
	return out.String(), errOut.String(), code
}

// makeApps puts apps in a project, as an assistant writes them, and says
// their folders.
func makeApps(t *testing.T, project string, names ...string) []string {
	t.Helper()
	var folders []string
	for _, name := range names {
		folder := filepath.Join(project, "apps", name)
		if err := os.MkdirAll(folder, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(folder, "efp-app.json"), []byte(`{"type":"spark","name":"`+name+`","entry":"index.html"}`), 0o644); err != nil {
			t.Fatal(err)
		}
		folders = append(folders, folder)
	}
	return folders
}

func TestEfpAppAsksSparksPageAndSaysWhatCameOfIt(t *testing.T) {
	project := t.TempDir()
	made := makeApps(t, project, "release-notes")
	tr := &Trial{Making: func(agent string) []string {
		if agent == "demo" {
			return made
		}
		return nil
	}}
	page := &pageStandIn{answers: map[string]string{
		"open":  `{"name":"Release notes","shown":true,"held":true,"outOfLine":2,"logs":[{"level":"log","text":"ready","at":12}]}`,
		"check": `{"text":"Layout at 640×480: 2 things are out of line (4 controls, 1 row of them and the words above them were measured).","count":2,"logs":[]}`,
		"page":  `{"text":"page: \"Release notes\" at index.html\n\n[1] button \"Draft\"","logs":[]}`,
		"click": `{"did":"clicked [1] button \"Draft\"","logs":[{"level":"error","text":"TypeError: x is undefined","at":340}]}`,
		"logs":  `{"logs":[{"level":"warn","text":"slow","at":1500},{"level":"call","text":"spark.connector.run failed: held back","at":2100}]}`,
		"wait":  `!"Saved" did not show after 2 s`,
	}}
	page.install(tr)

	// With no folder named, the only app the assistant makes is the one.
	out, errOut, code := runAppCommand(t, tr, "demo", project, project, "open")
	if code != 0 || !strings.Contains(out, "Loaded Release notes from /workspace/apps/release-notes beside the conversation.") ||
		!strings.Contains(out, "held back") || !strings.Contains(out, "No errors so far.") || !strings.Contains(out, "ready") ||
		!strings.Contains(out, "2 things of its layout are out of line: efp app check says which.") {
		t.Fatalf("open: %d %q %q", code, out, errOut)
	}
	if ask := page.last(); ask.Op != "open" || ask.Agent != "demo" || ask.Args["folder"] != made[0] || ask.Args["path"] != "/workspace/apps/release-notes" {
		t.Fatalf("asked: %+v", ask)
	}

	if out, _, code = runAppCommand(t, tr, "demo", project, project, "page"); code != 0 || !strings.Contains(out, `[1] button "Draft"`) {
		t.Fatalf("page: %d %q", code, out)
	}
	// What is out of line is the command's answer, not its failure: the assistant reads it and goes on.
	if out, _, code = runAppCommand(t, tr, "demo", project, project, "check"); code != 0 || !strings.HasPrefix(out, "Layout at 640×480: 2 things are out of line") {
		t.Fatalf("check: %d %q", code, out)
	}
	if ask := page.last(); ask.Op != "check" || ask.Agent != "demo" {
		t.Fatalf("check asked: %+v", ask)
	}
	out, _, code = runAppCommand(t, tr, "demo", project, project, "click", "1")
	if code != 0 || !strings.Contains(out, `clicked [1] button "Draft"`) || !strings.Contains(out, "Meanwhile the app logged:") || !strings.Contains(out, "TypeError: x is undefined") {
		t.Fatalf("click: %d %q", code, out)
	}
	if ask := page.last(); ask.Args["target"] != "1" || ask.Args["force"] != false {
		t.Fatalf("click asked: %+v", ask)
	}
	if out, _, code = runAppCommand(t, tr, "demo", project, project, "logs"); code != 0 || !strings.Contains(out, "warn  slow") || !strings.Contains(out, "   2.1s call  spark.connector.run failed") {
		t.Fatalf("logs: %d %q", code, out)
	}
	if _, _, code = runAppCommand(t, tr, "demo", project, project, "type", "#version", "2.4.0", "--enter"); code != 0 {
		t.Fatalf("type: %d", code)
	}
	if ask := page.last(); ask.Op != "type" || ask.Args["target"] != "#version" || ask.Args["text"] != "2.4.0" || ask.Args["enter"] != true {
		t.Fatalf("type asked: %+v", ask)
	}

	// A refusal of the page is the command's error, in its words.
	_, errOut, code = runAppCommand(t, tr, "demo", project, project, "wait", "Saved", "--timeout", "2")
	if code != 1 || !strings.Contains(errOut, `efp app wait: "Saved" did not show after 2 s`) {
		t.Fatalf("wait: %d %q", code, errOut)
	}
	if ask := page.last(); ask.Args["text"] != "Saved" || ask.Args["timeout"] != 2.0 {
		t.Fatalf("wait asked: %+v", ask)
	}

	// What makes no sense is answered without asking the page.
	before := len(page.asked)
	for _, bad := range [][]string{{"click"}, {"type", "1"}, {"wait"}, {"wait", "--timeout", "soon", "x"}, {"shot", "a.png", "b.png"}, {"dance"}, {"open", "/etc"}, {"check", "--wide"}} {
		if _, errOut, code := runAppCommand(t, tr, "demo", project, project, bad...); code != 1 || errOut == "" {
			t.Fatalf("%v: %d %q", bad, code, errOut)
		}
	}
	if len(page.asked) != before {
		t.Fatalf("the page was asked about nonsense: %+v", page.asked[before:])
	}
	if out, _, code := runAppCommand(t, tr, "demo", project, project, "--help"); code != 0 || !strings.Contains(out, "efp app shot") || !strings.Contains(out, "efp app check") {
		t.Fatalf("help: %d %q", code, out)
	}
}

// With no window to ask, a command says so.
func TestEfpAppWithoutSparksWindow(t *testing.T) {
	project := t.TempDir()
	if _, errOut, code := runAppCommand(t, &Trial{}, "demo", project, project, "page"); code != 1 || !strings.Contains(errOut, "window is not open") {
		t.Fatalf("no window: %d %q", code, errOut)
	}
}

func TestEfpAppOpenFindsTheFolderItMeans(t *testing.T) {
	project := t.TempDir()
	made := makeApps(t, project, "one", "two")
	one, two := made[0], made[1]
	tr := &Trial{Making: func(string) []string { return made }}
	call := func(dir string) hosttools.BuiltinCall { return hosttools.BuiltinCall{Dir: dir, Workspace: project} }

	// Two apps and nothing else to go by: it asks which.
	if _, err := tr.folder("demo", call(project), nil); err == nil || !strings.Contains(err.Error(), "/workspace/apps/one") || !strings.Contains(err.Error(), "/workspace/apps/two") {
		t.Fatalf("two apps: %v", err)
	}
	// The folder it is run in.
	if got, err := tr.folder("demo", call(two), nil); err != nil || got != two {
		t.Fatalf("run in two: %q %v", got, err)
	}
	// A folder named, absolute or relative.
	if got, err := tr.folder("demo", call(project), []string{"/workspace/apps/one"}); err != nil || got != one {
		t.Fatalf("named: %q %v", got, err)
	}
	if got, err := tr.folder("demo", call(filepath.Join(project, "apps")), []string{"two"}); err != nil || got != two {
		t.Fatalf("relative: %q %v", got, err)
	}
	// Not an app, or not in the project.
	if _, err := tr.folder("demo", call(project), []string{"/workspace/apps"}); err == nil || !strings.Contains(err.Error(), "has no efp-app.json") {
		t.Fatalf("no manifest: %v", err)
	}
	if _, err := tr.folder("demo", call(project), []string{"../elsewhere"}); err == nil || !strings.Contains(err.Error(), "not in /workspace") {
		t.Fatalf("outside: %v", err)
	}
	// The one tried last, once there was one.
	tr.Tried("demo", one)
	if got, err := tr.folder("demo", call(project), nil); err != nil || got != one {
		t.Fatalf("tried last: %q %v", got, err)
	}
	// A folder that is no longer an app is not one.
	tr.Tried("demo", filepath.Join(project, "apps"))
	if _, err := tr.folder("demo", call(project), nil); err == nil {
		t.Fatal("a folder with no efp-app.json was taken for the app tried last")
	}
}

func TestTheStampOfAFolderChangesWithItsFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<p>one</p>"), 0o644); err != nil {
		t.Fatal(err)
	}
	first, err := FolderStamp(dir)
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := FolderStamp(dir); again != first {
		t.Fatalf("the stamp moved by itself: %q %q", first, again)
	}
	if err := os.WriteFile(filepath.Join(dir, "app.js"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	added, _ := FolderStamp(dir)
	if added == first {
		t.Fatal("a new file did not change the stamp")
	}
	if err := os.WriteFile(filepath.Join(dir, "app.js"), []byte("longer"), 0o644); err != nil {
		t.Fatal(err)
	}
	if written, _ := FolderStamp(dir); written == added {
		t.Fatal("a file written anew did not change the stamp")
	}
	// A hidden folder is not served, so it is not the app; node_modules is.
	for _, sub := range []string{".git", "node_modules"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	base, _ := FolderStamp(dir)
	_ = os.WriteFile(filepath.Join(dir, ".git", "index"), []byte("x"), 0o644)
	if after, _ := FolderStamp(dir); after != base {
		t.Fatal(".git changed the stamp")
	}
	_ = os.WriteFile(filepath.Join(dir, "node_modules", "a.js"), []byte("x"), 0o644)
	if after, _ := FolderStamp(dir); after == base {
		t.Fatal("a file the app may load, in node_modules, did not change the stamp")
	}
	if _, err := FolderStamp(filepath.Join(dir, "gone")); err == nil {
		t.Fatal("a folder that is gone has a stamp")
	}
}

func TestEfpAppArgumentsAreRead(t *testing.T) {
	p, err := parseArgs([]string{"--selector", ".done", "--gone", "--timeout=5", "--", "--literal"}, "selector=", "timeout=", "gone")
	if err != nil {
		t.Fatal(err)
	}
	if p.flags["selector"] != ".done" || !p.has("gone") || p.flags["timeout"] != "5" || len(p.words) != 1 || p.words[0] != "--literal" {
		t.Fatalf("parsed: %+v", p)
	}
	if _, err := parseArgs([]string{"--selector"}, "selector="); err == nil {
		t.Fatal("an option with no value was taken")
	}
	// A mistyped option is refused, not taken for done.
	if _, err := parseArgs([]string{"2", "x", "--entr"}, "enter"); err == nil || !strings.Contains(err.Error(), "no option --entr") {
		t.Fatalf("a mistyped option: %v", err)
	}
	// A single dash is text: a negative number, or a field's value.
	p, _ = parseArgs([]string{"type", "-5"})
	if len(p.words) != 2 || p.words[1] != "-5" {
		t.Fatalf("dash: %+v", p)
	}
}

func TestEfpAppIsWrittenForTheAssistantAndRunByTheRunner(t *testing.T) {
	project := t.TempDir()
	tr := &Trial{}
	b := tr.Builtin("demo")
	if b.Command.Name != "app" || !b.Command.ViaEntry {
		t.Fatalf("command: %+v", b.Command)
	}
	page := &pageStandIn{answers: map[string]string{"page": `{"text":"page: \"\" at index.html"}`}}
	page.install(tr)
	folder := filepath.Join(project, ".spark")
	if err := hosttools.WriteCommands(folder, []hosttools.Command{b.Command}); err != nil {
		t.Fatal(err)
	}
	tools, _ := os.ReadFile(filepath.Join(folder, hosttools.ToolsFile))
	if !strings.Contains(string(tools), "`efp app`") {
		t.Fatalf("TOOLS.md: %s", tools)
	}
	if _, err := os.Stat(filepath.Join(folder, hosttools.BinDir, "app")); err == nil {
		t.Fatal("a command named app was put on the sandbox's PATH")
	}
	logged := 0
	r := &hosttools.Runner{
		Agent: "demo", Folder: folder, Workspace: project, Poll: 20 * time.Millisecond,
		Lookup: func(string) (hosttools.Launch, error) {
			t.Error("efp app was looked up as a tool")
			return hosttools.Launch{}, os.ErrNotExist
		},
		Log:      func(hosttools.Record) { logged++ },
		Builtins: map[string]hosttools.Builtin{"app": b},
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { r.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	time.Sleep(80 * time.Millisecond) // the runner first clears what was left in the folder
	answer, err := hosttools.Call(context.Background(), folder, []string{"app", "page"}, "/workspace", nil)
	if err != nil || answer.Exit != 0 || !strings.Contains(answer.Out, "page:") {
		t.Fatalf("efp app page: %+v %v", answer, err)
	}
	if logged != 0 {
		t.Fatal("efp app went into the tools' log")
	}
}
