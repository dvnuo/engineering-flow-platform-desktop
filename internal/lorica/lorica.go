// Package lorica wraps the lor command line.
//
// Every call passes an argument vector straight to the executable. Nothing is
// joined into a command line by hand and nothing goes through a shell, so a
// sandbox name or a path can never turn into extra commands.
package lorica

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var nameRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// ValidName reports whether name is a legal sandbox name (the rule lor documents).
func ValidName(name string) bool { return nameRe.MatchString(name) }

// Client runs one lor executable.
type Client struct {
	Path string   // absolute path of lor (lor.exe on Windows)
	Env  []string // extra environment for the child process
}

// Sandbox is one row of `lor ls`.
type Sandbox struct {
	Name   string            `json:"name"`
	State  string            `json:"state"`  // running, stopped or unknown
	Fields map[string]string `json:"fields"` // every column as printed, keyed by lower-case header
}

// Error is a failed lor call together with what lor printed.
type Error struct {
	Verb   string
	Err    error
	Output string
}

func (e *Error) Error() string {
	out := strings.TrimSpace(e.Output)
	if out == "" {
		return fmt.Sprintf("lor %s: %v", e.Verb, e.Err)
	}
	if len(out) > 1200 {
		out = out[:1200] + " ..."
	}
	return fmt.Sprintf("lor %s: %v: %s", e.Verb, e.Err, out)
}

func (e *Error) Unwrap() error { return e.Err }

// Command prepares a lor invocation without starting it.
func (c *Client) Command(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, c.Path, args...)
	if len(c.Env) > 0 {
		cmd.Env = append(os.Environ(), c.Env...)
	}
	hideWindow(cmd)
	return cmd
}

// Output runs lor to completion and returns its standard output.
func (c *Client) Output(ctx context.Context, args ...string) (string, error) {
	if c.Path == "" {
		return "", fmt.Errorf("the path of lor is not set")
	}
	cmd := c.Command(ctx, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		verb := ""
		if len(args) > 0 {
			verb = args[0]
		}
		return stdout.String(), &Error{Verb: verb, Err: err, Output: stderr.String() + "\n" + stdout.String()}
	}
	return stdout.String(), nil
}

// Version returns the first line `lor --version` prints.
func (c *Client) Version(ctx context.Context) (string, error) {
	out, err := c.Output(ctx, "--version")
	if err != nil {
		return "", err
	}
	line, _, _ := strings.Cut(strings.TrimSpace(out), "\n")
	return strings.TrimSpace(line), nil
}

// List returns the sandboxes `lor ls -a` shows.
func (c *Client) List(ctx context.Context) ([]Sandbox, error) {
	out, err := c.Output(ctx, "ls", "-a")
	if err != nil {
		return nil, err
	}
	return ParseList(out), nil
}

// CreateOptions describes a new OpenCode sandbox.
type CreateOptions struct {
	Name      string
	Workspace string // host folder that becomes /workspace
	Memory    string // for example 8g; empty keeps lor's default
	CPUs      int    // 0 keeps lor's default
	KitDir    string // host folder mounted read-only at /mnt/efp; empty for none
}

// CreateArgs is the argument vector that creates the sandbox. `-- --version`
// makes the agent print its version and exit instead of opening its terminal UI.
func CreateArgs(o CreateOptions) []string {
	args := []string{"run", "opencode", "-w", o.Workspace, "--name", o.Name}
	if o.Memory != "" {
		args = append(args, "-m", o.Memory)
	}
	if o.CPUs > 0 {
		args = append(args, "--cpus", strconv.Itoa(o.CPUs))
	}
	if o.KitDir != "" {
		args = append(args, "--mount", "src="+o.KitDir+",dst=/mnt/efp,ro")
	}
	return append(args, "--", "--version")
}

// StartArgs starts an existing sandbox again without opening the agent's
// terminal UI.
func StartArgs(name string) []string { return []string{"run", name, "--", "--version"} }

// How often a `lor run` in the hidden console is checked for being done, and
// how long lor then gets to return by itself.
var (
	settlePoll  = 4 * time.Second
	settleGrace = 30 * time.Second
)

// console runs a `lor run` for the named sandbox in a hidden console and
// returns what lor printed there.
func (c *Client) console(ctx context.Context, name string, args []string) (string, error) {
	if c.Path == "" {
		return "", fmt.Errorf("the path of lor is not set")
	}
	if !ValidName(name) {
		return "", fmt.Errorf("invalid sandbox name %q", name)
	}
	running := func(ctx context.Context) bool {
		list, err := c.List(ctx)
		for _, sb := range list {
			if sb.Name == name {
				return err == nil && sb.State == "running"
			}
		}
		return false
	}
	return c.runConsole(ctx, args, running)
}

// Create makes a new sandbox. `lor run` wants a terminal, so it runs in a
// console of the app's own that has no window.
func (c *Client) Create(ctx context.Context, o CreateOptions) (string, error) {
	return c.console(ctx, o.Name, CreateArgs(o))
}

// Start starts a stopped sandbox, the same way.
func (c *Client) Start(ctx context.Context, name string) error {
	_, err := c.console(ctx, name, StartArgs(name))
	return err
}

// Stop stops the whole sandbox and keeps its disk.
func (c *Client) Stop(ctx context.Context, name string) error {
	if !ValidName(name) {
		return fmt.Errorf("invalid sandbox name %q", name)
	}
	_, err := c.Output(ctx, "stop", name)
	return err
}

// Remove deletes the sandbox and its disk. The caller has already asked the user.
func (c *Client) Remove(ctx context.Context, name string) error {
	if !ValidName(name) {
		return fmt.Errorf("invalid sandbox name %q", name)
	}
	_, err := c.Output(ctx, "rm", "-y", name)
	return err
}

// MountKit shares a host folder read-only at /mnt/efp in an existing sandbox.
func (c *Client) MountKit(ctx context.Context, name, hostDir string) error {
	if !ValidName(name) {
		return fmt.Errorf("invalid sandbox name %q", name)
	}
	_, err := c.Output(ctx, "mount", "add", name, "src="+hostDir+",dst=/mnt/efp,ro", "--name", "efp-kit")
	return err
}

// Exec prepares `lor exec <name> -- argv...`: one program inside the sandbox,
// each argument passed on its own.
func (c *Client) Exec(ctx context.Context, name string, argv ...string) *exec.Cmd {
	args := append([]string{"exec", name, "--"}, argv...)
	return c.Command(ctx, args...)
}

// ExecOutput runs a program inside the sandbox and returns what it printed.
func (c *Client) ExecOutput(ctx context.Context, name string, argv ...string) (string, error) {
	if !ValidName(name) {
		return "", fmt.Errorf("invalid sandbox name %q", name)
	}
	args := append([]string{"exec", name, "--"}, argv...)
	return c.Output(ctx, args...)
}

// ParseList reads the text table `lor ls` prints. lor has no JSON output for
// this, so the parser is forgiving: it takes columns from the header's layout,
// falls back to whitespace, and reports a state it does not recognise as
// "unknown" instead of guessing.
func ParseList(out string) []Sandbox {
	var lines []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r \t")
		if strings.TrimSpace(strings.Trim(line, "─━-=+│|┌┐└┘├┤┬┴┼╭╮╰╯ ")) == "" {
			continue // blank line or table border
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return nil
	}

	header := splitHeader(lines[0])
	nameCol, stateCol := -1, -1
	for i, h := range header {
		switch strings.ToUpper(h.text) {
		case "NAME", "SANDBOX":
			nameCol = i
		case "STATE", "STATUS":
			stateCol = i
		}
	}
	rows := lines[1:]
	if nameCol < 0 { // no header we recognise: every line is data, name first
		header, nameCol, rows = nil, 0, lines
	}

	var list []Sandbox
	seen := map[string]bool{}
	for _, line := range rows {
		cells := splitRow(header, line)
		if nameCol >= len(cells) || !ValidName(cells[nameCol]) {
			cells = strings.Fields(strings.Map(dropBorders, line))
			if nameCol >= len(cells) || !ValidName(cells[nameCol]) {
				continue
			}
		}
		sb := Sandbox{Name: cells[nameCol], Fields: map[string]string{}}
		if seen[sb.Name] {
			continue
		}
		seen[sb.Name] = true
		for i, cell := range cells {
			if i < len(header) {
				sb.Fields[strings.ToLower(header[i].text)] = cell
			}
		}
		state := ""
		if stateCol >= 0 && stateCol < len(cells) {
			state = cells[stateCol]
		} else {
			for i, cell := range cells {
				if i != nameCol && normalizeState(cell) != "unknown" {
					state = cell
					break
				}
			}
		}
		sb.State = normalizeState(state)
		if header == nil && sb.State == "unknown" {
			continue // without a header, a line with no state word is prose, not a row
		}
		list = append(list, sb)
	}
	return list
}

type headerCell struct {
	text  string
	start int // rune offset in the header line
}

func dropBorders(r rune) rune {
	if r == '│' || r == '|' {
		return ' '
	}
	return r
}

func splitHeader(line string) []headerCell {
	runes := []rune(strings.Map(dropBorders, line))
	var cells []headerCell
	i := 0
	for i < len(runes) {
		for i < len(runes) && runes[i] == ' ' {
			i++
		}
		if i >= len(runes) {
			break
		}
		start := i
		// A header label ends at two spaces, a tab, or the end of the line.
		for i < len(runes) {
			if runes[i] == '\t' || (runes[i] == ' ' && (i+1 >= len(runes) || runes[i+1] == ' ')) {
				break
			}
			i++
		}
		cells = append(cells, headerCell{text: strings.TrimSpace(string(runes[start:i])), start: start})
		for i < len(runes) && (runes[i] == ' ' || runes[i] == '\t') {
			i++
		}
	}
	return cells
}

// splitRow cuts a data line at the header's column offsets, which keeps empty
// cells and values with spaces in the right column.
func splitRow(header []headerCell, line string) []string {
	if len(header) == 0 {
		return strings.Fields(strings.Map(dropBorders, line))
	}
	runes := []rune(strings.Map(dropBorders, line))
	cells := make([]string, len(header))
	for i, h := range header {
		if h.start >= len(runes) {
			continue
		}
		end := len(runes)
		if i+1 < len(header) && header[i+1].start < end {
			end = header[i+1].start
		}
		cells[i] = strings.TrimSpace(string(runes[h.start:end]))
	}
	return cells
}

// What a console program sends besides text: window titles, colours and
// cursor movement, character set choices, other two-character escapes.
var escapes = regexp.MustCompile(`\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b\[[0-?]*[ -/]*[@-~]|\x1b[()][0-9A-Za-z]|\x1b[@-_]`)

// plain turns what a program drew in a console into text: no escape
// sequences, no blank lines, and of a line redrawn in place only the last
// drawing.
func plain(drawn string) string {
	drawn = escapes.ReplaceAllString(drawn, "")
	var lines []string
	for _, line := range strings.Split(strings.ReplaceAll(drawn, "\r\n", "\n"), "\n") {
		if i := strings.LastIndex(line, "\r"); i >= 0 {
			line = line[i+1:]
		}
		line = strings.TrimRight(strings.Map(func(r rune) rune {
			if r < ' ' && r != '\t' {
				return -1
			}
			return r
		}, line), " \t")
		if line != "" {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}

func normalizeState(s string) string {
	word, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(s)), " ")
	switch word {
	case "running":
		return "running"
	case "stopped":
		return "stopped"
	default:
		return "unknown"
	}
}
