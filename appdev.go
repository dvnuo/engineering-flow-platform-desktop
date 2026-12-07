package main

// An app being made is tried beside the conversation of the assistant that
// makes it, and the assistant tries it too, with `efp app`: it opens the app
// there, reads its page and what it logged, clicks and types in it, and takes
// pictures of it, the way a person checks their own work. What the assistant
// asks goes to Spark's page, which holds the app's frame (frontend/src/trial.ts);
// the frame carries it out with Spark's helper (internal/apps/sdk/dev.js).
// While the assistant drives the app, the page keeps it from the member's
// files and connectors and from what only the member's own click may do.

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"engineering-flow-platform-spark/internal/apppublish"
	"engineering-flow-platform-spark/internal/apps"
	"engineering-flow-platform-spark/internal/hosttools"
)

// evAppDev carries what the assistant asks of the app it tries to Spark's page.
const evAppDev = "appdev:command"

// trialState is what Spark keeps of the apps tried beside a conversation: the
// questions the page has not answered yet, and the folder each assistant
// tried last, which `efp app open` opens again when it names none.
type trialState struct {
	mu      sync.Mutex
	waiting map[string]chan trialReply
	last    map[string]string // assistant -> app folder
	send    func(trialAsk)    // to Spark's page; the tests' own stand-in when set
}

type trialReply struct {
	result json.RawMessage
	err    string
}

// trialAsk is one question to the page.
type trialAsk struct {
	ID    string         `json:"id"`
	Agent string         `json:"agent"`
	Op    string         `json:"op"`
	Args  map[string]any `json:"args"`
}

// AppTry opens an app being made in an assistant's project, beside that
// assistant's conversation: as AppOpenFolder does, but only for a folder in
// the assistant's project, with Spark's helper in its pages, and its files
// read so that no link leads out of the folder (what a tried app shows goes
// back to the assistant).
func (a *App) AppTry(agent, folder string) (AppOpening, error) {
	info, ok := a.data().Agent(agent)
	if !ok {
		return AppOpening{}, fmt.Errorf("no assistant named %q", agent)
	}
	folder = filepath.Clean(folder)
	if err := apppublish.Within(info.Workspace, folder); err != nil {
		return AppOpening{}, err
	}
	h, err := a.appsHost()
	if err != nil {
		return AppOpening{}, err
	}
	opened, err := a.openLocal(h, folder, apps.FolderFS(folder), true)
	if err == nil {
		a.trial.mu.Lock()
		if a.trial.last == nil {
			a.trial.last = map[string]string{}
		}
		a.trial.last[agent] = folder
		a.trial.mu.Unlock()
	}
	return opened, err
}

// AppFolderStamp says which version of an app's folder is on disk: it changes
// when a file in it is written, added or removed, and the page then loads the
// app again.
func (a *App) AppFolderStamp(folder string) (string, error) {
	return folderStamp(folder)
}

// The most files a folder's stamp looks at: an app is a few dozen.
const stampFiles = 5000

func folderStamp(folder string) (string, error) {
	var count, size int64
	var newest time.Time
	err := filepath.WalkDir(folder, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // a file that went away while it was read
		}
		if d.IsDir() && path != folder && strings.HasPrefix(d.Name(), ".") {
			return filepath.SkipDir
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		count++
		if !d.IsDir() {
			size += info.Size()
		}
		if info.ModTime().After(newest) {
			newest = info.ModTime()
		}
		if count >= stampFiles {
			return filepath.SkipAll
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if count == 0 {
		return "", fmt.Errorf("%s is gone", folder)
	}
	return fmt.Sprintf("%d-%d-%d", count, size, newest.UnixNano()), nil
}

// AppDevAnswer is the page's answer to a question asked with askTrial: what
// came of it as JSON, or why it could not be done.
func (a *App) AppDevAnswer(id, result, problem string) {
	a.trial.mu.Lock()
	ch := a.trial.waiting[id]
	a.trial.mu.Unlock()
	if ch == nil {
		return // asked too long ago, or never
	}
	select {
	case ch <- trialReply{result: json.RawMessage(result), err: problem}:
	default:
	}
}

// askTrial asks Spark's page about the app tried beside the conversation of
// agent, and waits for the answer for as long as within.
func (a *App) askTrial(ctx context.Context, agent, op string, args map[string]any, within time.Duration) (json.RawMessage, error) {
	send := a.trial.send
	if send == nil {
		if a.ctx == nil {
			return nil, errors.New("Spark's window is not open")
		}
		// The main window alone: it holds the app's frame.
		send = func(ask trialAsk) { runtime.EventsEmit(a.ctx, evAppDev, ask) }
	}
	random := make([]byte, 8)
	_, _ = rand.Read(random)
	id := hex.EncodeToString(random)
	ch := make(chan trialReply, 1)
	a.trial.mu.Lock()
	if a.trial.waiting == nil {
		a.trial.waiting = map[string]chan trialReply{}
	}
	a.trial.waiting[id] = ch
	a.trial.mu.Unlock()
	defer func() {
		a.trial.mu.Lock()
		delete(a.trial.waiting, id)
		a.trial.mu.Unlock()
	}()
	if args == nil {
		args = map[string]any{}
	}
	send(trialAsk{ID: id, Agent: agent, Op: op, Args: args})
	timer := time.NewTimer(within)
	defer timer.Stop()
	select {
	case reply := <-ch:
		if reply.err != "" {
			return nil, errors.New(reply.err)
		}
		return reply.result, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timer.C:
		return nil, errors.New("Spark's window did not answer in time; it may be busy. Try again")
	}
}

// ---- efp app ------------------------------------------------------------------

const appHelp = `efp app: try the Spark app you are making, in the panel beside the member's
conversation with you, as they will see it. Check your own work with it: open the
app, look at its page and its errors, use it, and look at a picture of it.

  efp app open [<folder>]     open the app (its folder holds efp-app.json), or load it
                              again; with no folder: the one you are in, or the app
                              you tried last, or the only app you are making
  efp app reload              load it again (it also reloads by itself when its files
                              change)
  efp app logs [--clear]      what it logged since it was loaded: console messages,
                              errors it threw, files it could not load, Spark calls that
                              failed. --clear forgets them
  efp app page                the page as text; [n] marks what can be clicked or typed
                              into
  efp app click <target> [--force]
                              click an element: [n] from efp app page, or a CSS selector
  efp app type <target> <text> [--enter]
                              put text into a field, in place of what is there (a list:
                              the option); --enter presses Enter after it
  efp app press <key>         press a key where the focus is: Enter, Escape, Tab,
                              ArrowDown, a letter
  efp app scroll <target>     down, up, top, bottom, or to an element
  efp app wait <text> [--gone] [--timeout <seconds>]
  efp app wait --selector <css> [--gone] [--timeout <seconds>]
                              wait until the text or element shows (or is gone)
  efp app shot [<file.png>]   a picture of the app as it is on the member's screen, in
                              /workspace/.spark/shots/ unless you name a file in
                              /workspace; read the file to look at it

After each command that acts on the page, what the page logged meanwhile is shown.
While you drive the app, Spark keeps it from the member's files and connectors
(their calls fail with "held back") unless the member allows it in the panel; use
sample data, or ask the member to try that part.
`

// appBuiltin is efp app for an assistant.
func (a *App) appBuiltin(agent string) hosttools.Builtin {
	return hosttools.Builtin{
		Command: hosttools.Command{
			Name: "app", ViaEntry: true,
			About: "try the Spark app you are making, in the panel beside the conversation: open it, read its page and errors, " +
				"click and type in it, take pictures of it (`efp app --help`)",
		},
		Run: func(ctx context.Context, call hosttools.BuiltinCall) int {
			return a.runApp(ctx, agent, call)
		},
	}
}

func (a *App) runApp(ctx context.Context, agent string, c hosttools.BuiltinCall) int {
	if len(c.Args) == 0 || c.Args[0] == "help" || c.Args[0] == "--help" || c.Args[0] == "-h" {
		_, _ = io.WriteString(c.Stdout, appHelp)
		return 0
	}
	sub, rest := c.Args[0], c.Args[1:]
	out, err := a.appSub(ctx, agent, c, sub, rest)
	if out != "" {
		if !strings.HasSuffix(out, "\n") {
			out += "\n"
		}
		_, _ = io.WriteString(c.Stdout, out)
	}
	if err != nil {
		fmt.Fprintf(c.Stderr, "efp app %s: %v\n", sub, err)
		return 1
	}
	return 0
}

// appArgs are the arguments of one efp app command: the words, and the
// options with their values.
type appArgs struct {
	words []string
	flags map[string]string
}

// parseAppArgs reads the arguments. options names the options the command
// takes, "name=" for one followed by a value; any other is refused, so that a
// mistyped one is not taken for done.
func parseAppArgs(args []string, options ...string) (appArgs, error) {
	out := appArgs{flags: map[string]string{}}
	valued, known := map[string]bool{}, map[string]bool{}
	for _, o := range options {
		name, takes := strings.CutSuffix(o, "=")
		known[name], valued[name] = true, takes
	}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			out.words = append(out.words, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(arg, "--") || len(arg) == 2 {
			out.words = append(out.words, arg)
			continue
		}
		name, value, has := strings.Cut(arg[2:], "=")
		if !known[name] {
			return out, fmt.Errorf("there is no option --%s here; efp app --help lists them", name)
		}
		if valued[name] && !has {
			if i+1 >= len(args) {
				return out, fmt.Errorf("--%s needs a value", name)
			}
			i++
			value = args[i]
		}
		out.flags[name] = value
	}
	return out, nil
}

func (p appArgs) has(name string) bool { _, ok := p.flags[name]; return ok }

// pageWait is how long a command that reads or acts on the page may take:
// the page first loads the app again when its files changed (up to 15 s for
// it to load), then the helper has 15 s.
const pageWait = 50 * time.Second

// commandOptions are the options of the commands that act on the page.
var commandOptions = map[string][]string{"click": {"force"}, "type": {"enter"}}

func (a *App) appSub(ctx context.Context, agent string, c hosttools.BuiltinCall, sub string, args []string) (string, error) {
	switch sub {
	case "open":
		p, err := parseAppArgs(args)
		if err != nil {
			return "", err
		}
		folder, err := a.trialFolder(agent, c, p.words)
		if err != nil {
			return "", err
		}
		answer, err := a.askTrial(ctx, agent, "open", map[string]any{"folder": folder, "path": c.Guest(folder)}, 40*time.Second)
		if err != nil {
			return "", err
		}
		return describeOpened(answer, c.Guest(folder)), nil
	case "reload":
		answer, err := a.askTrial(ctx, agent, "reload", nil, 40*time.Second)
		if err != nil {
			return "", err
		}
		return describeOpened(answer, ""), nil
	case "logs":
		p, err := parseAppArgs(args, "clear")
		if err != nil {
			return "", err
		}
		answer, err := a.askTrial(ctx, agent, "logs", map[string]any{"clear": p.has("clear")}, 10*time.Second)
		if err != nil {
			return "", err
		}
		var got struct {
			Logs []trialLog `json:"logs"`
		}
		_ = json.Unmarshal(answer, &got)
		if len(got.Logs) == 0 {
			return "Nothing was logged since the app was loaded.", nil
		}
		return formatLogs(got.Logs), nil
	case "page":
		answer, err := a.askTrial(ctx, agent, "page", nil, pageWait)
		if err != nil {
			return "", err
		}
		var got struct {
			Text string     `json:"text"`
			Logs []trialLog `json:"logs"`
		}
		_ = json.Unmarshal(answer, &got)
		return got.Text + afterwards(got.Logs), nil
	case "click", "type", "press", "scroll":
		p, err := parseAppArgs(args, commandOptions[sub]...)
		if err != nil {
			return "", err
		}
		send := map[string]any{}
		switch sub {
		case "click":
			if len(p.words) != 1 {
				return "", errors.New("name one element: efp app click <[n] or CSS selector>")
			}
			send["target"], send["force"] = p.words[0], p.has("force")
		case "type":
			if len(p.words) != 2 {
				return "", errors.New(`name the field and the text: efp app type <[n] or CSS selector> "<text>"`)
			}
			send["target"], send["text"], send["enter"] = p.words[0], p.words[1], p.has("enter")
		case "press":
			if len(p.words) != 1 {
				return "", errors.New("name one key: efp app press Enter")
			}
			send["key"] = p.words[0]
		case "scroll":
			if len(p.words) != 1 {
				return "", errors.New("say where: efp app scroll down|up|top|bottom|<[n] or CSS selector>")
			}
			send["target"] = p.words[0]
		}
		answer, err := a.askTrial(ctx, agent, sub, send, pageWait)
		if err != nil {
			return "", err
		}
		return describeDone(answer), nil
	case "wait":
		p, err := parseAppArgs(args, "selector=", "timeout=", "gone")
		if err != nil {
			return "", err
		}
		send := map[string]any{"gone": p.has("gone")}
		timeout := 10.0
		if t, ok := p.flags["timeout"]; ok {
			if timeout, err = strconv.ParseFloat(t, 64); err != nil || !(timeout > 0) || math.IsInf(timeout, 0) {
				return "", errors.New("--timeout takes a number of seconds")
			}
			timeout = math.Min(timeout, 60)
		}
		send["timeout"] = timeout
		switch sel, ok := p.flags["selector"]; {
		case ok && len(p.words) == 0:
			send["selector"] = sel
		case !ok && len(p.words) == 1:
			send["text"] = p.words[0]
		default:
			return "", errors.New(`wait for a text or an element: efp app wait "<text>" or efp app wait --selector "<css>"`)
		}
		answer, err := a.askTrial(ctx, agent, "wait", send, time.Duration(timeout*float64(time.Second))+pageWait)
		if err != nil {
			return "", err
		}
		return describeDone(answer), nil
	case "shot":
		p, err := parseAppArgs(args)
		if err != nil {
			return "", err
		}
		if len(p.words) > 1 {
			return "", errors.New("name at most one file: efp app shot [<file.png>]")
		}
		return a.trialShot(ctx, agent, c, p.words)
	}
	return "", fmt.Errorf("there is no such command; efp app --help lists them")
}

// trialFolder is the app folder efp app open means, on this computer: the one
// named, the one the command was run in, the one this assistant tried last,
// or the only app it is making.
func (a *App) trialFolder(agent string, c hosttools.BuiltinCall, words []string) (string, error) {
	isApp := func(folder string) bool {
		info, err := os.Stat(filepath.Join(folder, "efp-app.json"))
		return err == nil && info.Mode().IsRegular()
	}
	switch len(words) {
	case 0:
	case 1:
		folder, ok := c.Host(words[0])
		if !ok {
			return "", fmt.Errorf("%s is not in /workspace: an app is tried from a folder of your project", words[0])
		}
		if !isApp(folder) {
			return "", fmt.Errorf("%s has no efp-app.json", c.Guest(folder))
		}
		return folder, nil
	default:
		return "", errors.New("name one folder: efp app open [<folder>]")
	}
	if isApp(c.Dir) {
		return c.Dir, nil
	}
	a.trial.mu.Lock()
	last := a.trial.last[agent]
	a.trial.mu.Unlock()
	if last != "" && isApp(last) {
		return last, nil
	}
	var mine []string
	if list, err := a.drafts().List(); err == nil {
		for _, d := range list {
			if d.Agent == agent && isApp(d.Folder) {
				mine = append(mine, d.Folder)
			}
		}
	}
	if len(mine) == 1 {
		return mine[0], nil
	}
	if len(mine) == 0 {
		return "", errors.New("name the app's folder, the one that holds its efp-app.json: efp app open apps/<name>")
	}
	names := make([]string, len(mine))
	for i, f := range mine {
		names[i] = c.Guest(f)
	}
	sort.Strings(names)
	return "", fmt.Errorf("you are making %d apps; name one: efp app open <folder>, one of %s", len(mine), strings.Join(names, ", "))
}

// trialLog is one thing the app logged.
type trialLog struct {
	Level string  `json:"level"` // log, info, warn, error, debug; call for a Spark call that failed
	Text  string  `json:"text"`
	At    float64 `json:"at"` // milliseconds since the app was loaded
}

func formatLogs(logs []trialLog) string {
	var b strings.Builder
	for _, l := range logs {
		fmt.Fprintf(&b, "%7.1fs %-5s %s\n", l.At/1000, l.Level, l.Text)
	}
	return b.String()
}

// afterwards is what the page logged while a command was carried out.
func afterwards(logs []trialLog) string {
	if len(logs) == 0 {
		return ""
	}
	return "\n\nMeanwhile the app logged:\n" + formatLogs(logs)
}

func describeDone(answer json.RawMessage) string {
	var got struct {
		Did  string     `json:"did"`
		Logs []trialLog `json:"logs"`
	}
	_ = json.Unmarshal(answer, &got)
	return got.Did + afterwards(got.Logs)
}

func describeOpened(answer json.RawMessage, path string) string {
	var got struct {
		Name  string     `json:"name"`
		Shown bool       `json:"shown"`
		Held  bool       `json:"held"` // the member's switch lets the assistant use files and connectors
		Logs  []trialLog `json:"logs"`
	}
	_ = json.Unmarshal(answer, &got)
	var b strings.Builder
	fmt.Fprintf(&b, "Loaded %s", got.Name)
	if path != "" {
		fmt.Fprintf(&b, " from %s", path)
	}
	b.WriteString(" beside the conversation.")
	if !got.Shown {
		b.WriteString(" The member is looking at something else in Spark now: it shows when they come back to this conversation, and efp app shot works then.")
	}
	if got.Held {
		b.WriteString(" While you drive it, its calls to the member's files and connectors are held back.")
	}
	errs := 0
	for _, l := range got.Logs {
		if l.Level == "error" || l.Level == "call" {
			errs++
		}
	}
	if errs == 0 {
		b.WriteString(" No errors so far.")
	}
	return b.String() + afterwards(got.Logs)
}

// ---- pictures -------------------------------------------------------------------

// trialBox is where the app's frame is on Spark's window, in the page's pixels.
type trialBox struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
	Scale  float64 `json:"scale"` // the window's pixels per page pixel
}

// trialPicture takes a picture of the window and keeps the part box covers, as PNG.
func trialPicture(box trialBox) ([]byte, image.Rectangle, error) {
	shot, err := captureWindow()
	if err != nil {
		return nil, image.Rectangle{}, err
	}
	scale := box.Scale
	if scale <= 0 || math.IsNaN(scale) || scale > 8 {
		scale = 1
	}
	part := image.Rect(
		int(math.Round(box.X*scale)), int(math.Round(box.Y*scale)),
		int(math.Round((box.X+box.Width)*scale)), int(math.Round((box.Y+box.Height)*scale)),
	).Intersect(shot.Bounds())
	if part.Empty() {
		return nil, part, errors.New("the app is not on Spark's window")
	}
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, shot.SubImage(part)); err != nil {
		return nil, part, err
	}
	return buf.Bytes(), part, nil
}

// The pictures efp app shot keeps in a project: older ones go.
const keptShots = 40

func (a *App) trialShot(ctx context.Context, agent string, c hosttools.BuiltinCall, words []string) (string, error) {
	answer, err := a.askTrial(ctx, agent, "box", nil, 10*time.Second)
	if err != nil {
		return "", err
	}
	var box trialBox
	if err := json.Unmarshal(answer, &box); err != nil {
		return "", err
	}
	data, part, err := trialPicture(box)
	if err != nil {
		return "", err
	}
	name := ""
	if len(words) == 1 {
		name = words[0]
	}
	path, err := saveShot(c, name, "app-", data)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s (%d×%d pixels). Read the file to look at it.", path, part.Dx(), part.Dy()), nil
}

// saveShot puts a picture an assistant asked for into its project: into the
// file it named (a .png in /workspace), or else into .spark/shots/ under prefix
// and the time, where the older ones go. It says the path the sandbox sees.
func saveShot(c hosttools.BuiltinCall, named, prefix string, data []byte) (string, error) {
	dir, name := filepath.Join(c.Workspace, ".spark", "shots"), prefix+time.Now().Format("20060102-150405.000")+".png"
	if named != "" {
		path, ok := c.Host(named)
		if !ok {
			return "", fmt.Errorf("%s is not in /workspace", named)
		}
		if !strings.EqualFold(filepath.Ext(path), ".png") {
			return "", errors.New("the picture is a PNG: name a file that ends in .png")
		}
		dir, name = filepath.Dir(path), filepath.Base(path)
	}
	if err := makeWithin(c.Workspace, dir); err != nil {
		return "", err
	}
	// Written under a name of its own, then put in place: a link the sandbox
	// left where the picture goes is replaced, never followed.
	saved, err := writeInto(dir, ".shot-"+name, bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, name)
	if err := os.Rename(filepath.Join(dir, saved), path); err != nil {
		_ = os.Remove(filepath.Join(dir, saved))
		return "", err
	}
	if named == "" {
		pruneShots(dir, prefix, keptShots)
	}
	return c.Guest(path), nil
}

// makeWithin makes dir, a folder in project, with no link or junction on the
// way down to it: the sandbox writes the project.
func makeWithin(project, dir string) error {
	rel, err := filepath.Rel(project, dir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return fmt.Errorf("%s is not inside the project folder", dir)
	}
	if rel == "." {
		return nil
	}
	at := project
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		at = filepath.Join(at, part)
		info, err := os.Lstat(at)
		if errors.Is(err, fs.ErrNotExist) {
			if err := os.Mkdir(at, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
				return err
			}
			info, err = os.Lstat(at)
		}
		if err != nil {
			return err
		}
		if info.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 || !info.IsDir() {
			return fmt.Errorf("%s is a link or not a folder, and Spark does not follow it", at)
		}
	}
	return nil
}

// pruneShots keeps the newest pictures named with prefix in dir and removes the rest.
func pruneShots(dir, prefix string, keep int) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var shots []os.DirEntry
	for _, e := range entries {
		if e.Type().IsRegular() && strings.HasPrefix(e.Name(), prefix) && strings.HasSuffix(e.Name(), ".png") {
			shots = append(shots, e)
		}
	}
	if len(shots) <= keep {
		return
	}
	sort.Slice(shots, func(i, j int) bool { return shots[i].Name() < shots[j].Name() })
	for _, e := range shots[:len(shots)-keep] {
		_ = os.Remove(filepath.Join(dir, e.Name()))
	}
}

// AppTrialPicture takes a picture of the app tried beside the conversation of
// agent, with the member's marks on it, and puts it in the project's uploads
// folder for a message to that assistant.
func (a *App) AppTrialPicture(agent string, box trialBox) (Attachment, error) {
	data, _, err := trialPicture(box)
	if err != nil {
		return Attachment{}, err
	}
	return a.AttachData(agent, "app-marks.png", base64.StdEncoding.EncodeToString(data))
}
