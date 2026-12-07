package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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
	asked   []trialAsk
	answers map[string]string // op -> JSON, or "!why" for a refusal
}

func (p *pageStandIn) install(a *App) {
	a.trial.send = func(ask trialAsk) {
		p.mu.Lock()
		p.asked = append(p.asked, ask)
		answer := p.answers[ask.Op]
		p.mu.Unlock()
		go func() {
			if strings.HasPrefix(answer, "!") {
				a.AppDevAnswer(ask.ID, "", answer[1:])
				return
			}
			a.AppDevAnswer(ask.ID, answer, "")
		}()
	}
}

func (p *pageStandIn) last() trialAsk {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.asked[len(p.asked)-1]
}

func runAppCommand(t *testing.T, a *App, agent, dir, workspace string, args ...string) (string, string, int) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := a.runApp(context.Background(), agent, hosttools.BuiltinCall{Args: args, Dir: dir, Workspace: workspace, Stdout: &out, Stderr: &errOut})
	return out.String(), errOut.String(), code
}

func TestEfpAppAsksSparksPageAndSaysWhatCameOfIt(t *testing.T) {
	a, project := demoApp(t)
	made, err := a.AppNew("demo", "Release notes", "Writes the notes")
	if err != nil {
		t.Fatal(err)
	}
	page := &pageStandIn{answers: map[string]string{
		"open":  `{"name":"Release notes","shown":true,"held":true,"logs":[{"level":"log","text":"ready","at":12}]}`,
		"page":  `{"text":"page: \"Release notes\" at index.html\n\n[1] button \"Draft\"","logs":[]}`,
		"click": `{"did":"clicked [1] button \"Draft\"","logs":[{"level":"error","text":"TypeError: x is undefined","at":340}]}`,
		"logs":  `{"logs":[{"level":"warn","text":"slow","at":1500},{"level":"call","text":"spark.connector.run failed: held back","at":2100}]}`,
		"wait":  `!"Saved" did not show after 2 s`,
	}}
	page.install(a)

	// With no folder named, the only app the assistant makes is the one.
	out, errOut, code := runAppCommand(t, a, "demo", project, project, "open")
	if code != 0 || !strings.Contains(out, "Loaded Release notes from /workspace/apps/release-notes beside the conversation.") ||
		!strings.Contains(out, "held back") || !strings.Contains(out, "No errors so far.") || !strings.Contains(out, "ready") {
		t.Fatalf("open: %d %q %q", code, out, errOut)
	}
	if ask := page.last(); ask.Op != "open" || ask.Agent != "demo" || ask.Args["folder"] != made.Folder || ask.Args["path"] != "/workspace/apps/release-notes" {
		t.Fatalf("asked: %+v", ask)
	}

	if out, _, code = runAppCommand(t, a, "demo", project, project, "page"); code != 0 || !strings.Contains(out, `[1] button "Draft"`) {
		t.Fatalf("page: %d %q", code, out)
	}
	out, _, code = runAppCommand(t, a, "demo", project, project, "click", "1")
	if code != 0 || !strings.Contains(out, `clicked [1] button "Draft"`) || !strings.Contains(out, "Meanwhile the app logged:") || !strings.Contains(out, "TypeError: x is undefined") {
		t.Fatalf("click: %d %q", code, out)
	}
	if ask := page.last(); ask.Args["target"] != "1" || ask.Args["force"] != false {
		t.Fatalf("click asked: %+v", ask)
	}
	if out, _, code = runAppCommand(t, a, "demo", project, project, "logs"); code != 0 || !strings.Contains(out, "warn  slow") || !strings.Contains(out, "   2.1s call  spark.connector.run failed") {
		t.Fatalf("logs: %d %q", code, out)
	}
	if _, _, code = runAppCommand(t, a, "demo", project, project, "type", "#version", "2.4.0", "--enter"); code != 0 {
		t.Fatalf("type: %d", code)
	}
	if ask := page.last(); ask.Op != "type" || ask.Args["target"] != "#version" || ask.Args["text"] != "2.4.0" || ask.Args["enter"] != true {
		t.Fatalf("type asked: %+v", ask)
	}

	// A refusal of the page is the command's error, in its words.
	_, errOut, code = runAppCommand(t, a, "demo", project, project, "wait", "Saved", "--timeout", "2")
	if code != 1 || !strings.Contains(errOut, `efp app wait: "Saved" did not show after 2 s`) {
		t.Fatalf("wait: %d %q", code, errOut)
	}
	if ask := page.last(); ask.Args["text"] != "Saved" || ask.Args["timeout"] != 2.0 {
		t.Fatalf("wait asked: %+v", ask)
	}

	// What makes no sense is answered without asking the page.
	before := len(page.asked)
	for _, bad := range [][]string{{"click"}, {"type", "1"}, {"wait"}, {"wait", "--timeout", "soon", "x"}, {"shot", "a.png", "b.png"}, {"dance"}, {"open", "/etc"}} {
		if _, errOut, code := runAppCommand(t, a, "demo", project, project, bad...); code != 1 || errOut == "" {
			t.Fatalf("%v: %d %q", bad, code, errOut)
		}
	}
	if len(page.asked) != before {
		t.Fatalf("the page was asked about nonsense: %+v", page.asked[before:])
	}
	if out, _, code := runAppCommand(t, a, "demo", project, project, "--help"); code != 0 || !strings.Contains(out, "efp app shot") {
		t.Fatalf("help: %d %q", code, out)
	}
}

func TestEfpAppOpenFindsTheFolderItMeans(t *testing.T) {
	a, project := demoApp(t)
	one, err := a.AppNew("demo", "One", "")
	if err != nil {
		t.Fatal(err)
	}
	two, err := a.AppNew("demo", "Two", "")
	if err != nil {
		t.Fatal(err)
	}
	call := func(dir string) hosttools.BuiltinCall { return hosttools.BuiltinCall{Dir: dir, Workspace: project} }

	// Two apps and nothing else to go by: it asks which.
	if _, err := a.trialFolder("demo", call(project), nil); err == nil || !strings.Contains(err.Error(), "/workspace/apps/one") || !strings.Contains(err.Error(), "/workspace/apps/two") {
		t.Fatalf("two apps: %v", err)
	}
	// The folder it is run in.
	if got, err := a.trialFolder("demo", call(two.Folder), nil); err != nil || got != two.Folder {
		t.Fatalf("run in two: %q %v", got, err)
	}
	// A folder named, absolute or relative.
	if got, err := a.trialFolder("demo", call(project), []string{"/workspace/apps/one"}); err != nil || got != one.Folder {
		t.Fatalf("named: %q %v", got, err)
	}
	if got, err := a.trialFolder("demo", call(filepath.Join(project, "apps")), []string{"two"}); err != nil || got != two.Folder {
		t.Fatalf("relative: %q %v", got, err)
	}
	// Not an app, or not in the project.
	if _, err := a.trialFolder("demo", call(project), []string{"/workspace/apps"}); err == nil || !strings.Contains(err.Error(), "has no efp-app.json") {
		t.Fatalf("no manifest: %v", err)
	}
	if _, err := a.trialFolder("demo", call(project), []string{"../elsewhere"}); err == nil || !strings.Contains(err.Error(), "not in /workspace") {
		t.Fatalf("outside: %v", err)
	}
	// The one tried last, once there was one.
	if _, err := a.AppTry("demo", one.Folder); err != nil {
		t.Fatal(err)
	}
	if got, err := a.trialFolder("demo", call(project), nil); err != nil || got != one.Folder {
		t.Fatalf("tried last: %q %v", got, err)
	}
}

func TestAnAppIsTriedOnlyFromItsAssistantsProject(t *testing.T) {
	a, project := demoApp(t)
	made, err := a.AppNew("demo", "Mine", "")
	if err != nil {
		t.Fatal(err)
	}
	opened, err := a.AppTry("demo", made.Folder)
	if err != nil || opened.Ask || opened.Session == "" || !opened.App.Local {
		t.Fatalf("tried: %+v %v", opened, err)
	}
	h, _ := a.appsHost()
	sess, ok := h.server.Session(opened.Session)
	if !ok || !sess.Dev {
		t.Fatal("a tried app does not get Spark's helper")
	}
	// From a folder on this computer, as before, it asks first and gets no helper.
	plain, err := a.AppOpenFolder(made.Folder)
	if err != nil || !plain.Ask {
		t.Fatalf("from a folder: %+v %v", plain, err)
	}
	if err := a.AppAllow(plain.App.ID); err != nil {
		t.Fatal(err)
	}
	if plain, err = a.AppOpenFolder(made.Folder); err != nil || plain.Session == "" {
		t.Fatalf("from a folder, allowed: %+v %v", plain, err)
	}
	if sess, ok := h.server.Session(plain.Session); !ok || sess.Dev {
		t.Fatal("an app opened from a folder got the helper")
	}

	elsewhere := t.TempDir()
	if err := os.WriteFile(filepath.Join(elsewhere, "efp-app.json"), []byte(`{"type":"spark","name":"Other","entry":"index.html"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := a.AppTry("demo", elsewhere); err == nil || !strings.Contains(err.Error(), "not inside the project folder") {
		t.Fatalf("outside the project: %v", err)
	}
	if _, err := a.AppTry("nobody", made.Folder); err == nil {
		t.Fatal("an assistant that does not exist tried an app")
	}
	_ = project
}

func TestTheStampOfAFolderChangesWithItsFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<p>one</p>"), 0o644); err != nil {
		t.Fatal(err)
	}
	first, err := folderStamp(dir)
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := folderStamp(dir); again != first {
		t.Fatalf("the stamp moved by itself: %q %q", first, again)
	}
	if err := os.WriteFile(filepath.Join(dir, "app.js"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	added, _ := folderStamp(dir)
	if added == first {
		t.Fatal("a new file did not change the stamp")
	}
	if err := os.WriteFile(filepath.Join(dir, "app.js"), []byte("longer"), 0o644); err != nil {
		t.Fatal(err)
	}
	if written, _ := folderStamp(dir); written == added {
		t.Fatal("a file written anew did not change the stamp")
	}
	// A hidden folder is not served, so it is not the app; node_modules is.
	for _, sub := range []string{".git", "node_modules"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	base, _ := folderStamp(dir)
	_ = os.WriteFile(filepath.Join(dir, ".git", "index"), []byte("x"), 0o644)
	if after, _ := folderStamp(dir); after != base {
		t.Fatal(".git changed the stamp")
	}
	_ = os.WriteFile(filepath.Join(dir, "node_modules", "a.js"), []byte("x"), 0o644)
	if after, _ := folderStamp(dir); after == base {
		t.Fatal("a file the app may load, in node_modules, did not change the stamp")
	}
	if _, err := folderStamp(filepath.Join(dir, "gone")); err == nil {
		t.Fatal("a folder that is gone has a stamp")
	}
}

func TestPicturesGoOnlyIntoTheProjectAndOldOnesGo(t *testing.T) {
	project := t.TempDir()
	if err := makeWithin(project, filepath.Join(project, ".spark", "shots")); err != nil {
		t.Fatal(err)
	}
	if err := makeWithin(project, filepath.Dir(project)); err == nil {
		t.Fatal("a folder outside the project was made")
	}
	// A link the sandbox left on the way is not followed.
	outside := t.TempDir()
	link := filepath.Join(project, "pictures")
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, outside).CombinedOutput(); err != nil {
			t.Skipf("no junction: %v %s", err, out)
		}
	} else if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	if err := makeWithin(project, filepath.Join(link, "shots")); err == nil || !strings.Contains(err.Error(), "does not follow it") {
		t.Fatalf("through a link: %v", err)
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Fatalf("something was made outside the project: %v", entries)
	}

	shots := filepath.Join(project, ".spark", "shots")
	for i := 0; i < 5; i++ {
		name := filepath.Join(shots, "app-2026120"+string(rune('1'+i))+"-120000.png")
		if err := os.WriteFile(name, []byte("png"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(filepath.Join(shots, "mine.png"), []byte("kept"), 0o644)
	pruneShots(shots, "app-", 3)
	entries, _ := os.ReadDir(shots)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if strings.Join(names, ",") != "app-20261203-120000.png,app-20261204-120000.png,app-20261205-120000.png,mine.png" {
		t.Fatalf("kept: %v", names)
	}
}

func TestEfpAppArgumentsAreRead(t *testing.T) {
	p, err := parseAppArgs([]string{"--selector", ".done", "--gone", "--timeout=5", "--", "--literal"}, "selector=", "timeout=", "gone")
	if err != nil {
		t.Fatal(err)
	}
	if p.flags["selector"] != ".done" || !p.has("gone") || p.flags["timeout"] != "5" || len(p.words) != 1 || p.words[0] != "--literal" {
		t.Fatalf("parsed: %+v", p)
	}
	if _, err := parseAppArgs([]string{"--selector"}, "selector="); err == nil {
		t.Fatal("an option with no value was taken")
	}
	// A mistyped option is refused, not taken for done.
	if _, err := parseAppArgs([]string{"2", "x", "--entr"}, "enter"); err == nil || !strings.Contains(err.Error(), "no option --entr") {
		t.Fatalf("a mistyped option: %v", err)
	}
	// A single dash is text: a negative number, or a field's value.
	p, _ = parseAppArgs([]string{"type", "-5"})
	if len(p.words) != 2 || p.words[1] != "-5" {
		t.Fatalf("dash: %+v", p)
	}
}

func TestEfpAppIsWrittenForTheAssistantAndRunByTheRunner(t *testing.T) {
	a, project := demoApp(t)
	b := a.appBuiltin("demo")
	if b.Command.Name != "app" || !b.Command.ViaEntry {
		t.Fatalf("command: %+v", b.Command)
	}
	page := &pageStandIn{answers: map[string]string{"page": `{"text":"page: \"\" at index.html"}`}}
	page.install(a)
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
