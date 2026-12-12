// Package hosttools runs command-line tools on the member's PC for an agent
// that lives in a sandbox.
//
// The sandbox cannot reach the systems the tools talk to, and the PC cannot
// reach into the sandbox; the two share only the project folder. So the
// sandbox gets small commands (`efp <tool> ...` and, for most tools, the tool's
// own name) that write a request into the app's folder in the project and wait
// for the answer there. The app picks requests up, runs the real tool on this
// machine, on the member's own network, and writes the output and the exit
// code back.
//
// A request is a folder <project>/.spark/host/<id>:
//
//	argv    the tool and its arguments, each ended by a NUL byte   (sandbox)
//	cwd     the directory the command was run in                   (sandbox)
//	stdin   what was piped in, when something was                  (sandbox)
//	ack     the app has seen the request                           (app)
//	out     standard output, growing while the tool runs           (app)
//	err     standard error, growing while the tool runs            (app)
//	exit    the exit code; written last, the answer is complete    (app)
//	cancel  the command was interrupted in the sandbox             (sandbox)
//	alive   a counter the waiting command keeps raising            (sandbox)
//
// The sandbox writes the folder under a name that starts with a dot and
// renames it when it is whole, so the app never reads half a request.
package hosttools

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"engineering-flow-platform-spark/internal/attach"
)

// Names inside the app's folder in the project, <project>/.spark.
const (
	RequestsDir = "host"     // requests and answers
	BinDir      = "bin"      // the commands the sandbox runs
	ToolsFile   = "TOOLS.md" // what the agent is told about them
	Entry       = "efp"      // the command every tool can be reached through
)

// guestFolder is the app's folder as the sandbox sees it.
const guestFolder = "/workspace/.spark"

// InstructionsPath is the file, as the sandbox sees it, that tells the agent
// which tools it can run, and that the app's folder is not the project's.
const InstructionsPath = guestFolder + "/" + ToolsFile

// GuestBin is the folder, as the sandbox sees it, that goes on the agent's PATH.
const GuestBin = guestFolder + "/" + BinDir

// toolsHeading opens the note when it lists a tool: the entry command tells
// by the note's first line whether any is switched on.
const toolsHeading = "# Tools that run on the member's PC"

// folderNote is what every agent is told of the app's folder, whatever tools
// it has. An agent asked to tidy a project otherwise takes the folder for the
// project's own clutter, and one that deletes its commands in the middle of a
// turn has no tools for the rest of it. The folder ignores itself in git (its
// .gitignore, which package chat writes), and that keeps it out of a commit
// but not out of a command that takes ignored files as well. -e .spark keeps
// it out of git clean -x and not out of -X, which takes it as one more ignored
// file; the pathspec keeps it out of both.
const folderNote = "# Spark's own folder\n\n" +
	"The .spark folder in the project, " + guestFolder + " here, is Spark's own: its tools and its settings for this assistant, and what its commands save. " +
	"It is not part of the member's project. Leave it out of what you list, search, clean up or commit, and do not change or delete anything in it. " +
	"Read what is there when you are pointed to it, as a skill is pointed to its own files. " +
	"Git ignores the folder already, but not in a command that takes ignored files too: give `git clean -x` or `-X` the pathspec `-- . ':!.spark'`, " +
	"and set work aside with `git stash -u`, never `git stash --all`.\n"

// entryScript is the `efp` command. It is plain POSIX sh: the sandbox image
// decides which shell there is.
const entryScript = `#!/bin/sh
# efp: runs a tool on the member's PC through Spark.
# Written by Spark and rewritten on every connect; do not edit.
home=${EFP_DESKTOP_HOME:-` + guestFolder + `}
dir=$home/` + RequestsDir + `
# Use shell expansion for ordinary tool names (safeName). Leave unusual
# paths, including native Windows separators, to the system's basename.
self=${0##*/}
case "$self" in
  ''|-*|*[!a-zA-Z0-9_-]*) self=$(basename "$0") ;;
esac
if [ "$self" != ` + Entry + ` ]; then
  set -- "$self" "$@"
elif [ $# -eq 0 ] || [ "$1" = list ] || [ "$1" = help ] || [ "$1" = --help ] || [ "$1" = -h ]; then
  if [ "$(head -n 1 "$home/` + ToolsFile + `" 2>/dev/null)" = "` + toolsHeading + `" ]; then cat "$home/` + ToolsFile + `"; else echo "No tools are switched on in Spark."; fi
  exit 0
fi

id=$(date +%s)-$$-$(od -An -N4 -tx1 /dev/urandom 2>/dev/null | tr -d ' \n')
tmp=$dir/.$id
req=$dir/$id
mkdir -p "$tmp" 2>/dev/null || { echo "efp: cannot write to $dir" >&2; exit 126; }
for arg in "$@"; do printf '%s\0' "$arg"; done > "$tmp/argv"
pwd > "$tmp/cwd"
# Only what is piped or redirected in is passed on; a terminal is not read.
if [ -p /dev/stdin ] || [ -f /dev/stdin ]; then cat > "$tmp/stdin"; fi
mv "$tmp" "$req" || { echo "efp: cannot write to $dir" >&2; exit 126; }

trap ': > "$req/cancel" 2>/dev/null' INT TERM HUP

# copy <file> <bytes already shown>: prints what is new, sets $shown.
copy() {
  shown=$2
  [ -f "$1" ] || return 0
  [ -s "$1" ] || return 0
  # Once the exit code is present the files will not grow. Read the
  # remaining bytes directly instead of measuring and clipping each stream.
  if [ -n "$code" ]; then
    tail -c +$(($2 + 1)) "$1"
    return
  fi
  size=$(wc -c < "$1" 2>/dev/null | tr -d ' ')
  [ -n "$size" ] && [ "$size" -gt "$2" ] || return 0
  tail -c +$(($2 + 1)) "$1" | head -c $((size - $2))
  shown=$size
}

out=0
err=0
waited=0
beat=0
while :; do
  # Tell the app that somebody still waits; it stops a tool nobody waits for.
  [ $((beat % 10)) -eq 0 ] && echo "$beat" > "$req/alive" 2>/dev/null
  beat=$((beat + 1))
  # Look for the end first: the output is whole once "exit" is there.
  code=
  if [ -f "$req/exit" ]; then
    # The runner writes a number without a newline: read sets code but
    # returns EOF. Keep the old whole-file read for a newline (there may
    # be more than one line) or a shell that gave us no value at EOF.
    if IFS= read -r code 2>/dev/null < "$req/exit" || [ -z "$code" ]; then
      code=$(cat "$req/exit" 2>/dev/null)
    fi
  fi
  copy "$req/out" "$out"; out=$shown
  copy "$req/err" "$err" >&2; err=$shown
  if [ -n "$code" ]; then
    rm -rf "$req"
    exit "$code"
  fi
  if [ ! -f "$req/ack" ]; then
    waited=$((waited + 1))
    if [ "$waited" -gt 75 ]; then
      rm -rf "$req"
      echo "efp: Spark is not answering. It runs the tools on the member's PC: the app has to be open and this agent connected." >&2
      exit 127
    fi
  fi
  sleep 0.2
done
`

// Command is one command the sandbox gets.
type Command struct {
	Name string // what the agent types
	// ViaEntry is set for a tool that can only be run as `efp <name>`: the
	// sandbox's own rules stop a command of that name.
	ViaEntry bool
	About    string // one line for the agent
}

// WriteCommands puts the entry command and the given tools' commands into the
// app's folder in the project, and the note that tells the agent about them.
// Commands that are no longer listed are removed, so switching a tool off
// takes it away from the agent at once. notes are what else Spark tells this
// agent (the main assistant's part, internal/desktop): they follow the tools
// in the same file, which OpenCode reads again on every turn, so a change of
// them reaches the agent with no restart.
func WriteCommands(folder string, commands []Command, notes ...string) error {
	bin := filepath.Join(folder, BinDir)
	// The sandbox writes these folders: one it made a link or a junction
	// would have the scripts written, and other files removed, where it leads.
	for _, dir := range []string{folder, bin, filepath.Join(folder, RequestsDir)} {
		if err := attach.RealFolder(dir); err != nil {
			return fmt.Errorf("the project's .spark folder, or a folder in it, %w", err)
		}
	}
	if err := os.MkdirAll(bin, 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(folder, RequestsDir), 0o755); err != nil {
		return err
	}
	if err := writeScript(filepath.Join(bin, Entry), entryScript); err != nil {
		return err
	}
	keep := map[string]bool{Entry: true}
	for _, c := range commands {
		if c.ViaEntry || !safeName(c.Name) || c.Name == Entry {
			continue
		}
		keep[c.Name] = true
		// The same script under the tool's name: it looks at what it was called as.
		if err := writeScript(filepath.Join(bin, c.Name), entryScript); err != nil {
			return err
		}
	}
	old, err := os.ReadDir(bin)
	if err != nil {
		return err
	}
	for _, e := range old {
		if !keep[e.Name()] {
			_ = os.Remove(filepath.Join(bin, e.Name()))
		}
	}
	text := instructions(commands)
	for _, note := range notes {
		if note = strings.TrimSpace(note); note != "" {
			if text != "" {
				text += "\n"
			}
			text += note + "\n"
		}
	}
	return replaceFile(filepath.Join(folder, ToolsFile), []byte(text))
}

// replaceFile puts data in place of the file at path whole: the agent's
// server reads the tools' file at any moment, and a file written in place is
// empty or cut short while it is written. On Windows it is written in place:
// there a file a reader has open cannot be replaced, and a reader that opens
// it while it is replaced is refused, which is worse than finding it empty.
// Where a rename is refused elsewhere, it is written in place too.
func replaceFile(path string, data []byte) error {
	if runtime.GOOS == "windows" {
		return os.WriteFile(path, data, 0o644)
	}
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return os.WriteFile(path, data, 0o644)
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Chmod(0o644)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return os.WriteFile(path, data, 0o644)
	}
	return nil
}

func writeScript(path, text string) error {
	if old, err := os.ReadFile(path); err == nil && string(old) == text {
		return nil
	}
	return os.WriteFile(path, []byte(text), 0o755)
}

// instructions is what the agent reads: which tools there are and how they
// differ from a command of the sandbox, and whose the app's folder is. The
// second it is told always, so the note is never empty.
func instructions(commands []Command) string {
	if len(commands) == 0 {
		return folderNote
	}
	list := append([]Command(nil), commands...)
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	var b strings.Builder
	b.WriteString(toolsHeading + "\n\n")
	b.WriteString("These commands are carried out by Spark on the member's own computer and network, not in this sandbox. ")
	b.WriteString("They are already signed in: never ask for, print or pass credentials. Run them with the shell tool like any other command.\n\n")
	for _, c := range list {
		call := c.Name
		if c.ViaEntry {
			call = Entry + " " + c.Name
		}
		fmt.Fprintf(&b, "- `%s`", call)
		if c.About != "" {
			fmt.Fprintf(&b, ": %s", c.About)
		}
		b.WriteString("\n")
	}
	b.WriteString("\nEvery one of them can also be run as `" + Entry + " <tool> <arguments>`; a tool shown with that prefix must be. ")
	b.WriteString("`<tool> --help` shows its commands.\n\n")
	b.WriteString("Files: the tools see the project folder, so give paths inside /workspace (relative paths work). ")
	b.WriteString("They cannot read or write anywhere else in the sandbox, such as /tmp or the home folder. ")
	b.WriteString("Input piped into a command is passed on.\n")
	for _, c := range list {
		if c.Name == mobileAutoTool {
			b.WriteString("\nmobile-auto keeps what it collects in " + guestFolder + "/" + filepath.ToSlash(mobileAutoArtifacts) + ". ")
			b.WriteString("The paths it prints are the member's PC's, and its observations stay there: to look at the screen, ")
			b.WriteString("take `mobile-auto screenshot --run-id <run> --out shots/now.png` and open the file in /workspace ")
			b.WriteString("(a GitHub Copilot model sees no pictures: on one, run inspect-image on the file instead). ")
			b.WriteString("A device it starts stays held for the run until `mobile-auto run finish`.\n")
		}
	}
	b.WriteString("\n" + folderNote)
	return b.String()
}

func safeName(name string) bool {
	if name == "" || len(name) > 64 {
		return false
	}
	for _, r := range name {
		ok := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_'
		if !ok {
			return false
		}
	}
	return true
}
