package appdev

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"engineering-flow-platform-spark/internal/hosttools"
)

const help = `efp app: try the Spark app you are making, in the panel beside the member's
conversation with you, as they will see it. Check your own work with it: open the
app, look at its page and its errors, have its layout measured, use it, and look
at a picture of it.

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
  efp app check               the layout, measured: controls of one row that differ in
                              height or stand at different heights, labels that do not
                              start where their control does, what sticks out or is cut
                              off, what overlaps. Each with what puts it right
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
                              /workspace; read the file to look at it (a GitHub
                              Copilot model sees no pictures: run inspect-image on it)

After each command that acts on the page, what the page logged meanwhile is shown.
While you drive the app, Spark keeps it from the member's files, phones,
connectors and model (their calls fail with "held back") unless the member
allows it in the panel; use sample data, or ask the member to try that part.
`

// Builtin is efp app for an assistant.
func (t *Trial) Builtin(agent string) hosttools.Builtin {
	return hosttools.Builtin{
		Command: hosttools.Command{
			Name: "app", ViaEntry: true,
			About: "try the Spark app you are making, in the panel beside the conversation: open it, read its page and errors, " +
				"have its layout measured, click and type in it, take pictures of it (`efp app --help`)",
		},
		Run: func(ctx context.Context, call hosttools.BuiltinCall) int {
			return t.run(ctx, agent, call)
		},
	}
}

func (t *Trial) run(ctx context.Context, agent string, c hosttools.BuiltinCall) int {
	if len(c.Args) == 0 || c.Args[0] == "help" || c.Args[0] == "--help" || c.Args[0] == "-h" {
		_, _ = io.WriteString(c.Stdout, help)
		return 0
	}
	sub, rest := c.Args[0], c.Args[1:]
	out, err := t.sub(ctx, agent, c, sub, rest)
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

// args are the arguments of one efp app command: the words, and the options
// with their values.
type args struct {
	words []string
	flags map[string]string
}

// parseArgs reads the arguments. options names the options the command
// takes, "name=" for one followed by a value; any other is refused, so that a
// mistyped one is not taken for done.
func parseArgs(list []string, options ...string) (args, error) {
	out := args{flags: map[string]string{}}
	valued, known := map[string]bool{}, map[string]bool{}
	for _, o := range options {
		name, takes := strings.CutSuffix(o, "=")
		known[name], valued[name] = true, takes
	}
	for i := 0; i < len(list); i++ {
		arg := list[i]
		if arg == "--" {
			out.words = append(out.words, list[i+1:]...)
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
			if i+1 >= len(list) {
				return out, fmt.Errorf("--%s needs a value", name)
			}
			i++
			value = list[i]
		}
		out.flags[name] = value
	}
	return out, nil
}

func (p args) has(name string) bool { _, ok := p.flags[name]; return ok }

// pageWait is how long a command that reads or acts on the page may take:
// the page first loads the app again when its files changed (up to 15 s for
// it to load), then the helper has 15 s.
const pageWait = 50 * time.Second

// commandOptions are the options of the commands that act on the page.
var commandOptions = map[string][]string{"click": {"force"}, "type": {"enter"}}

func (t *Trial) sub(ctx context.Context, agent string, c hosttools.BuiltinCall, sub string, list []string) (string, error) {
	switch sub {
	case "open":
		p, err := parseArgs(list)
		if err != nil {
			return "", err
		}
		folder, err := t.folder(agent, c, p.words)
		if err != nil {
			return "", err
		}
		answer, err := t.ask(ctx, agent, "open", map[string]any{"folder": folder, "path": c.Guest(folder)}, 40*time.Second)
		if err != nil {
			return "", err
		}
		return describeOpened(answer, c.Guest(folder)), nil
	case "reload":
		answer, err := t.ask(ctx, agent, "reload", nil, 40*time.Second)
		if err != nil {
			return "", err
		}
		return describeOpened(answer, ""), nil
	case "logs":
		p, err := parseArgs(list, "clear")
		if err != nil {
			return "", err
		}
		answer, err := t.ask(ctx, agent, "logs", map[string]any{"clear": p.has("clear")}, 10*time.Second)
		if err != nil {
			return "", err
		}
		var got struct {
			Logs []logLine `json:"logs"`
		}
		_ = json.Unmarshal(answer, &got)
		if len(got.Logs) == 0 {
			return "Nothing was logged since the app was loaded.", nil
		}
		return formatLogs(got.Logs), nil
	case "page":
		answer, err := t.ask(ctx, agent, "page", nil, pageWait)
		if err != nil {
			return "", err
		}
		var got struct {
			Text string    `json:"text"`
			Logs []logLine `json:"logs"`
		}
		_ = json.Unmarshal(answer, &got)
		return got.Text + afterwards(got.Logs), nil
	case "check":
		if len(list) > 0 {
			return "", errors.New("it takes nothing: it measures the page as it is now")
		}
		answer, err := t.ask(ctx, agent, "check", nil, pageWait)
		if err != nil {
			return "", err
		}
		var got struct {
			Text string    `json:"text"`
			Logs []logLine `json:"logs"`
		}
		_ = json.Unmarshal(answer, &got)
		return got.Text + afterwards(got.Logs), nil
	case "click", "type", "press", "scroll":
		p, err := parseArgs(list, commandOptions[sub]...)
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
		answer, err := t.ask(ctx, agent, sub, send, pageWait)
		if err != nil {
			return "", err
		}
		return describeDone(answer), nil
	case "wait":
		p, err := parseArgs(list, "selector=", "timeout=", "gone")
		if err != nil {
			return "", err
		}
		send := map[string]any{"gone": p.has("gone")}
		timeout := 10.0
		if v, ok := p.flags["timeout"]; ok {
			if timeout, err = strconv.ParseFloat(v, 64); err != nil || !(timeout > 0) || math.IsInf(timeout, 0) {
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
		answer, err := t.ask(ctx, agent, "wait", send, time.Duration(timeout*float64(time.Second))+pageWait)
		if err != nil {
			return "", err
		}
		return describeDone(answer), nil
	case "shot":
		p, err := parseArgs(list)
		if err != nil {
			return "", err
		}
		if len(p.words) > 1 {
			return "", errors.New("name at most one file: efp app shot [<file.png>]")
		}
		return t.shot(ctx, agent, c, p.words)
	}
	return "", fmt.Errorf("there is no such command; efp app --help lists them")
}

// folder is the app folder efp app open means, on this computer: the one
// named, the one the command was run in, the one this assistant tried last,
// or the only app it is making.
func (t *Trial) folder(agent string, c hosttools.BuiltinCall, words []string) (string, error) {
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
	if last := t.lastTried(agent); last != "" && isApp(last) {
		return last, nil
	}
	var mine []string
	if t.Making != nil {
		for _, folder := range t.Making(agent) {
			if isApp(folder) {
				mine = append(mine, folder)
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

// logLine is one thing the app logged.
type logLine struct {
	Level string  `json:"level"` // log, info, warn, error, debug; call for a Spark call that failed
	Text  string  `json:"text"`
	At    float64 `json:"at"` // milliseconds since the app was loaded
}

func formatLogs(logs []logLine) string {
	var b strings.Builder
	for _, l := range logs {
		fmt.Fprintf(&b, "%7.1fs %-5s %s\n", l.At/1000, l.Level, l.Text)
	}
	return b.String()
}

// afterwards is what the page logged while a command was carried out.
func afterwards(logs []logLine) string {
	if len(logs) == 0 {
		return ""
	}
	return "\n\nMeanwhile the app logged:\n" + formatLogs(logs)
}

func describeDone(answer json.RawMessage) string {
	var got struct {
		Did  string    `json:"did"`
		Logs []logLine `json:"logs"`
	}
	_ = json.Unmarshal(answer, &got)
	return got.Did + afterwards(got.Logs)
}

func describeOpened(answer json.RawMessage, path string) string {
	var got struct {
		Name  string    `json:"name"`
		Shown bool      `json:"shown"`
		Held  bool      `json:"held"`      // the member's switch lets the assistant use files, phones, connectors and model
		Out   int       `json:"outOfLine"` // what the layout check counted as the page stood when it had loaded
		Logs  []logLine `json:"logs"`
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
		b.WriteString(" While you drive it, its calls to the member's files, phones, connectors and model are held back.")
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
	if got.Out == 1 {
		b.WriteString(" One thing of its layout is out of line: efp app check says which.")
	} else if got.Out > 1 {
		fmt.Fprintf(&b, " %d things of its layout are out of line: efp app check says which.", got.Out)
	}
	return b.String() + afterwards(got.Logs)
}
