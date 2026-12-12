package desktop

// Errands: work the main assistant hands to the member's other assistants
// with efp assistant. An errand is a conversation of the other assistant's
// that Spark starts with the main assistant's words, and follows: when its
// turn ends, Spark sends the reply into the main assistant's own
// conversation, marked as that assistant's words. Handing over returns at
// once, so the main assistant's turn stays short and the member can go on
// talking to it. The other assistant's conversation is the member's like any
// other: it is in that assistant's list, marked, and they can read it, answer
// what it asks, stop it or write in it.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"engineering-flow-platform-spark/internal/attach"
	"engineering-flow-platform-spark/internal/chat"
	"engineering-flow-platform-spark/internal/hosttools"
	"engineering-flow-platform-spark/internal/opencode"
	"engineering-flow-platform-spark/internal/schedule"
	"engineering-flow-platform-spark/internal/store"
)

const evErrands = "errands:changed" // the errands, newest first

const (
	maxErrandBrief = 32 << 10 // the main assistant's words for an errand
	maxErrandFiles = 10
	maxErrandTitle = 80
	maxErrandReply = 24 << 10 // of a reply, what the main assistant is given
	// maxErrandsGoing is how many errands may be under way at once: each is a
	// model at work in a sandbox on this computer.
	maxErrandsGoing = 8
	// maxErrandRetry is how much the main assistant is given of what OpenCode
	// says of a model call it retries: a provider's error may be a whole page.
	maxErrandRetry = 200
	// errandRetrySoon is how far off the next try of a model call may be for
	// the errand to count as late and no more. OpenCode's own waits are
	// under a minute; a later time is the model service's, which names one
	// for a limit that was reached, and may be hours or days away.
	errandRetrySoon = 5 * time.Minute
)

// errandAsks are the shell commands an errand's assistant does not run before
// the member allowed them: those that delete files, throw away work that is
// not committed, or overwrite what was pushed. The words of an errand are the
// main assistant's, not the member's, and what such a command takes is gone
// for good; so the conversation of an errand asks, as any conversation asks
// for a permission, and the errand waits for the answer.
//
// The same holds for what is deleted in a system a tool reaches: a branch on
// the remote, what `gh` deletes on GitHub, what `kubectl delete` takes from a
// cluster, and what `aws` deletes or terminates. Each tool is held under its
// own name and behind `efp`, the two ways an assistant runs it.
//
// It catches the usual ways of doing these things and nothing else: a
// program that deletes (python, a script of the project, a shell given the
// command as words with sh -c or eval, rm run by timeout or after a
// variable) is not held, nor is an option in quotes or git checkout of a
// path without --, which reads as a switch of branch. Neither is
// what an assistant creates, changes, merges or starts through a tool (a
// ticket, a page, a pull request merged, a build that deploys): that is the
// work errands are for, and holding each such command would have the member
// answer for all of it. A conversation the member starts themselves has no
// such rules.
var errandAsks = slices.Concat(anyWay("rm", "rmdir", "unlink", "shred", "truncate"), []string{
	"find -delete*", "find * -delete*", "find -exec rm*", "find * -exec rm*", "find -execdir rm*", "find * -execdir rm*",
	"xargs rm*", "xargs * rm*",
}, withGitOptions(
	"git clean*", "git reset --hard*", "git reset * --hard*", "git checkout -- *", "git checkout * -- *", "git checkout .",
	"git restore *",
	"git push --force*", "git push -f*", "git push * --force*", "git push * -f*", "git push +*", "git push * +*",
	"git push -uf*", "git push * -uf*", "git push -qf*", "git push * -qf*", "git push -vf*", "git push * -vf*",
	"git push --mirror*", "git push * --mirror*",
	"git branch -D*", "git branch * -D*", "git branch -df*", "git branch -fd*",
	"git branch *-d* -f*", "git branch *-d* --f*", "git branch *-f* -d*", "git branch *-f* --d*",
	"git stash drop*", "git stash clear*",
	"git push --delete*", "git push -d *", "git push * --delete*", "git push * -d *", "git push * :*",
), behindEfp(
	"gh * delete*", "gh * --delete-branch*", "gh api * DELETE*",
	"kubectl delete*", "kubectl * delete *",
	"aws * delete-*", "aws * terminate-*", "aws s3 rm*", "aws s3 rb*",
))

// anyWay is each command as it is usually run, by its path (/bin/rm, and
// \rm, which OpenCode reads as /rm), in quotes, and behind command or env.
func anyWay(commands ...string) []string {
	var out []string
	for _, c := range commands {
		out = append(out, c+" *", "*/"+c+" *", `"`+c+`" *`, "'"+c+"' *", "command "+c+" *", "env "+c+" *", "env * "+c+" *")
	}
	return out
}

// withGitOptions is each git pattern as it is and with git's options before
// the command that name a folder (-C) or a setting (-c).
func withGitOptions(patterns ...string) []string {
	out := make([]string, 0, 3*len(patterns))
	for _, pattern := range patterns {
		out = append(out, pattern)
		if rest, ok := strings.CutPrefix(pattern, "git "); ok {
			out = append(out, "git -C * "+rest, "git -c * "+rest)
		}
	}
	return out
}

// behindEfp is each pattern as it is and behind `efp`.
func behindEfp(patterns ...string) []string {
	out := make([]string, 0, 2*len(patterns))
	for _, pattern := range patterns {
		out = append(out, pattern, hosttools.Entry+" "+pattern)
	}
	return out
}

// errandAllows are commands errandAsks would hold that take nothing away:
// what is staged is taken back, and the files are as they were. They come
// after: the last rule that matches decides. A commit after -C or -c is not
// among them: OpenCode's * takes spaces too, so "git -C * commit *" would let
// through "git -C . clean -fdx -e commit .". Such a commit whose message
// holds a word such as clean or restore waits for the member; a plain git
// commit is not held at all.
var errandAllows = withGitOptions("git restore --staged *")

// errandAsksAgain are what errandAllows let through that does take
// something away: the same restore of the files themselves as well
// (--worktree, which git takes cut short too, or -W alone or after other
// letters), which throws away what was not committed. They come last.
var errandAsksAgain = withGitOptions("git restore * --w*", "git restore * -W*", "git restore * -?W*", "git restore * -??W*", "git restore * -???W*")

// errandRules are the permission rules of an errand's conversation. Its
// model is not offered subagents (OpenCode's task tool): a subagent works in
// a conversation of its own, which OpenCode (1.19.6) gives the rules of this
// one that deny and none that ask, so what it deletes would be deleted
// unasked.
func errandRules() []opencode.Rule {
	rules := make([]opencode.Rule, 0, len(errandAsks)+len(errandAllows)+len(errandAsksAgain)+1)
	for _, pattern := range errandAsks {
		rules = append(rules, opencode.Rule{Permission: "bash", Pattern: pattern, Action: "ask"})
	}
	for _, pattern := range errandAllows {
		rules = append(rules, opencode.Rule{Permission: "bash", Pattern: pattern, Action: "allow"})
	}
	for _, pattern := range errandAsksAgain {
		rules = append(rules, opencode.Rule{Permission: "bash", Pattern: pattern, Action: "ask"})
	}
	return append(rules, opencode.Rule{Permission: "task", Pattern: "*", Action: "deny"})
}

const assistantHelp = `efp assistant: hand work to the member's other assistants. Each has a sandbox
and a project folder of its own: you cannot see its files, and it knows nothing
of your conversation.

  efp assistant list
      the other assistants: what each is for, and whether it is busy
  efp assistant send <name> [--title "<a few words>"] [--file <path>]... <<'WORDS'
  <what to do>
  WORDS
      hands that assistant a piece of work (an errand) in a conversation of its
      own, and returns at once with the errand's id. Say everything the work
      needs: the goal, what you already know, what to hand back and where.
      The words are read from standard input, so that they arrive as you
      wrote them. They may also be one argument in quotes (send <name> "<what
      to do>"), but your shell then runs what is between backticks and drops
      what follows a $ before they are sent: not for words that have either.
      --file sends a file or folder of /workspace with it (copied into the
      other assistant's project).
  efp assistant send --to <errand> [--file <path>]... <<'WORDS'
  <what else>
  WORDS
      goes on with an errand that is over, in the same conversation: the other
      assistant still has what was said there
  efp assistant status
      your errands and how each stands
  efp assistant show <errand>
      one errand, with the other assistant's reply
  efp assistant fetch <errand> <path>...
      copies files or folders of the other assistant's /workspace into your
      /workspace/uploads, and prints where they are
  efp assistant stop <errand>
      stops the work

Do not wait for an errand, poll it or sleep: Spark sends the reply into your
conversation when the work is done, marked as that assistant's words. An
assistant that needs a permission or an answer asks the member, who is told.`

// assistantBuiltin is efp assistant: the main assistant's alone.
func (a *App) assistantBuiltin(agent string) hosttools.Builtin {
	return hosttools.Builtin{
		Command: hosttools.Command{
			Name: "assistant", ViaEntry: true,
			About: "hand work to the member's other assistants, each in a sandbox and project folder of its own, and get " +
				"their replies sent into this conversation (`efp assistant --help`)",
		},
		Off: func() bool { return !a.isMain(agent) },
		Run: func(ctx context.Context, call hosttools.BuiltinCall) int {
			if len(call.Args) == 0 || call.Args[0] == "help" || call.Args[0] == "--help" || call.Args[0] == "-h" {
				_, _ = io.WriteString(call.Stdout, assistantHelp+"\n")
				return 0
			}
			out, err := a.assistantCommand(agent, call)
			if out != "" {
				if !strings.HasSuffix(out, "\n") {
					out += "\n"
				}
				_, _ = io.WriteString(call.Stdout, out)
			}
			if err != nil {
				fmt.Fprintf(call.Stderr, "efp assistant %s: %v\n", call.Args[0], err)
				return 1
			}
			return 0
		},
	}
}

func (a *App) assistantCommand(agent string, c hosttools.BuiltinCall) (string, error) {
	sub, rest := c.Args[0], c.Args[1:]
	if err := a.mainOnly(agent, "only the member's main assistant hands work to the others"); err != nil {
		return "", err
	}
	switch sub {
	case "list":
		if len(rest) > 0 {
			return "", errors.New("efp assistant list takes nothing more")
		}
		return a.roster(agent), nil
	case "send":
		p, err := parseScheduleArgs(rest, []string{"title", "file", "to"}, nil)
		if err != nil {
			return "", err
		}
		return a.sendErrand(agent, c, p)
	case "status":
		if len(rest) > 0 {
			return "", errors.New("efp assistant status takes nothing more; efp assistant show <errand> has one errand")
		}
		return a.errandStatus(agent), nil
	case "show", "stop":
		if len(rest) != 1 {
			return "", fmt.Errorf("name one errand: efp assistant %s <errand> (efp assistant status shows them)", sub)
		}
		e, err := a.ownErrand(agent, rest[0])
		if err != nil {
			return "", err
		}
		if sub == "show" {
			return describeErrand(e, a.errandTurn(e), true), nil
		}
		return a.stopErrand(e)
	case "fetch":
		if len(rest) < 2 {
			return "", errors.New("name the errand and what to copy: efp assistant fetch <errand> <path>...")
		}
		e, err := a.ownErrand(agent, rest[0])
		if err != nil {
			return "", err
		}
		return a.fetchFromErrand(agent, e, rest[1:])
	}
	return "", errors.New("there is no such command; efp assistant --help lists them")
}

// ownErrand is one of this main assistant's errands.
func (a *App) ownErrand(agent, id string) (store.Errand, error) {
	e, ok := a.data().Errand(strings.TrimSpace(id))
	if !ok || e.From != agent {
		return store.Errand{}, fmt.Errorf("you have no errand %q; efp assistant status shows yours", id)
	}
	return e, nil
}

// roster lists the other assistants, for the main one to pick from.
func (a *App) roster(main string) string {
	st := a.data()
	going, late := map[string]int{}, map[string]int{}
	for _, e := range st.Errands() {
		if e.From == main && !e.Over() {
			going[e.Agent]++
			if a.errandTurn(e).Retry != "" {
				late[e.Agent]++
			}
		}
	}
	var b strings.Builder
	agents := st.Agents()
	for _, agent := range agents {
		if agent.Name == main {
			continue
		}
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		a.mu.Lock()
		h := a.hubs[agent.Name]
		a.mu.Unlock()
		state := "stopped: Spark starts it when you hand it work"
		if h != nil {
			switch h.Status().State {
			case chat.StateReady:
				state = "running, idle"
				if n := h.Working(); n > 0 {
					state = fmt.Sprintf("running, at work in %d conversation(s) now: work you hand it shares its project folder with them", n)
				}
			case chat.StateStarting:
				state = "starting"
			case chat.StateError:
				state = "it did not start last time: " + h.Status().Detail
			}
		}
		fmt.Fprintf(&b, "%s%s  %s\n", agent.Name, calledNote(agent), state)
		fmt.Fprintf(&b, "    project folder: %s (its /workspace)\n", agent.Workspace)
		if about := a.projectAbout(agent.Workspace); about != "" {
			fmt.Fprintf(&b, "    its README begins: %s\n", about)
		}
		switch agent.Kit.Kind {
		case store.KitType:
			name := agent.Kit.TypeName
			if name == "" {
				name = agent.Kit.TypeID
			}
			fmt.Fprintf(&b, "    instructions and skills: the assistant type %q\n", name)
		case store.KitFolder:
			fmt.Fprintf(&b, "    instructions and skills: from the folder %s\n", filepath.Base(agent.Kit.Folder))
		}
		if n := going[agent.Name]; n > 0 {
			fmt.Fprintf(&b, "    your errands with it: %d under way\n", n)
		}
		if n := late[agent.Name]; n > 0 {
			fmt.Fprintf(&b, "    in %d of them the call to its model is being retried by itself (efp assistant status says why, and what to do)\n", n)
		}
	}
	if b.Len() == 0 {
		return "The member has no other assistant. They make one in Spark's Assistants view (New assistant); say so, and do the work yourself meanwhile."
	}
	head := "The member's other assistants. Hand one work with its words on standard input: efp assistant send <name> <<'WORDS'\n"
	if titled := titledAmong(agents, main); titled != "" {
		head += eitherName(titled) + "\n"
	}
	return head + "\n" + strings.TrimRight(b.String(), "\n")
}

// projectAbout is what a project says of itself at the top of its README,
// for the roster: its heading, and the first line of prose under it. A heading
// alone ("Billing service") seldom says what is in the project, and which
// assistant a question belongs to is read off these words.
//
// The README is the sandbox's to write, as all of the project is: it is read
// only when it is a file of the project. A link that leads out of the project
// would put the first line of any file of the member's (a token, a password)
// before the main assistant, and a pipe would hold up the roster and the note
// for as long as nobody writes to it. The project folder is opened as a root,
// so a link put in place of the README after it was looked at does not lead
// out of the project either, and one that lies in another assistant's is
// opened through that one (projectOf).
func (a *App) projectAbout(workspace string) string {
	project := a.projectOf(workspace)
	for _, name := range []string{"README.md", "readme.md", "README", "README.txt"} {
		_, rel, ok := realInside(workspace, filepath.Join(workspace, name))
		if !ok {
			continue
		}
		f, info, err := attach.Open(project, rel)
		if err != nil {
			continue
		}
		var data []byte
		if info.Mode().IsRegular() {
			data, _ = io.ReadAll(io.LimitReader(f, 4<<10))
		}
		f.Close()
		if about := aboutOf(string(data)); about != "" {
			return about
		}
	}
	return ""
}

// aboutOf reads those words off a README's beginning. Lines that are not
// prose (badges, pictures, HTML, tables, rules, code) are passed over; a
// README with no heading gives its first line, and one whose heading is
// followed by another heading gives the first alone.
//
// What is quoted stands on one line of the note. A line ends at any of the
// marks that end one somewhere (a carriage return alone, Unicode's line and
// paragraph separators and the rest), and a control character left in a line
// is a space: a README written with other line ends than Spark's would
// otherwise have its next lines stand on lines of their own in the note,
// headings included, where the note says one line is quoted.
func aboutOf(readme string) string {
	title, code := "", false
	for _, line := range strings.FieldsFunc(readme, lineEnd) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
			code = !code
			continue
		}
		heading := strings.HasPrefix(line, "#")
		line = strings.TrimSpace(strings.TrimLeft(line, "#"))
		if code || line == "" || !utf8.ValidString(line) || !prose(line) {
			continue
		}
		line = strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return ' '
			}
			return r
		}, line)
		switch {
		case title == "" && !heading:
			return cutText(line, aboutMax)
		case title == "":
			title = line
		case heading:
			return cutText(title, aboutMax)
		case strings.ContainsAny(title[len(title)-1:], ".:!?"):
			return cutText(title+" "+line, aboutMax)
		default:
			return cutText(title+": "+line, aboutMax)
		}
	}
	return cutText(title, aboutMax)
}

// aboutMax is how much of a README's beginning the roster has.
const aboutMax = 200

// lineEnd reports whether r ends a line of a README: a newline, a carriage
// return, a vertical tab, a form feed, and Unicode's next line, line
// separator and paragraph separator.
func lineEnd(r rune) bool {
	switch r {
	case '\n', '\r', '\v', '\f', 0x85, 0x2028, 0x2029:
		return true
	}
	return false
}

// prose reports whether a line of a README is words to read: not a badge, a
// picture, HTML, a table, a rule under a heading or between parts.
func prose(line string) bool {
	for _, mark := range []string{"[![", "![", "<", "|", ">"} {
		if strings.HasPrefix(line, mark) {
			return false
		}
	}
	return strings.ContainsFunc(line, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) })
}

// cutText is text cut to at most max bytes at a character's start, with a
// mark when it was cut.
func cutText(text string, max int) string {
	if len(text) <= max {
		return text
	}
	cut := max
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut] + "…"
}

// realInside is path with every link and junction followed, when that is
// still inside root with its links followed: what the sandbox wrote in its
// project may lead anywhere on this computer. It gives the project folder
// with its links followed, and the path below it. The sandbox may change what
// is there right after this looked, so a copy does not rest on it: it opens
// the project folder as a root, which no path leaves (attach.Across), and
// one that lies in another assistant's through that one (projectOf).
func realInside(root, path string) (realRoot, rel string, ok bool) {
	realRoot, err := attach.FollowLinks(root)
	if err != nil {
		return "", "", false
	}
	real, err := attach.FollowLinks(path)
	if err != nil {
		return "", "", false
	}
	if !within(realRoot, real) {
		return "", "", false
	}
	rel, err = filepath.Rel(realRoot, real)
	return realRoot, rel, err == nil
}

func newErrandID() string {
	raw := make([]byte, 3)
	_, _ = rand.Read(raw)
	return hex.EncodeToString(raw)
}

// sendErrand hands a piece of work to another assistant, or goes on with an
// errand that is over. It returns once the errand is written down: the
// assistant is started and the words sent behind it.
func (a *App) sendErrand(main string, c hosttools.BuiltinCall, p scheduleArgs) (string, error) {
	st := a.data()
	to := strings.TrimSpace(p.one("to"))
	words := p.words
	target := ""
	var again store.Errand
	if to != "" {
		e, err := a.ownErrand(main, to)
		if err != nil {
			return "", err
		}
		if !e.Over() {
			return "", fmt.Errorf("errand %s is still under way; its reply comes into your conversation by itself", e.ID)
		}
		if e.Session == "" {
			return "", fmt.Errorf("errand %s never reached %s; hand the work over anew", e.ID, e.Agent)
		}
		if p.has("title") {
			return "", errors.New("--title names a new errand; one that goes on keeps its title")
		}
		again, target = e, e.Agent
	} else {
		if len(words) == 0 {
			return "", errors.New(`name the assistant and say what to do on standard input: efp assistant send <name> <<'WORDS' (efp assistant list shows them)`)
		}
		// By its name or by what the member calls it now (titles.go).
		agents := st.Agents()
		called, ok := assistantCalled(agents, words[0])
		if !ok {
			return "", notCalled(agents, main, words[0])
		}
		target, words = called.Name, words[1:]
	}
	info, ok := st.Agent(target)
	switch {
	case !ok:
		return "", fmt.Errorf("the assistant %s is gone", target)
	case target == main:
		return "", errors.New("that is you: do the work yourself, or hand it to another assistant")
	}

	// Standard input is read whenever there is one: words there and an
	// argument besides are two answers to what to do, and taking either
	// would drop the other unsaid. One with nothing on it is none, as is a
	// blank argument: efp passes on whatever was piped in.
	piped := ""
	if c.Stdin != nil {
		data, err := io.ReadAll(io.LimitReader(c.Stdin, maxErrandBrief+1))
		if err != nil {
			return "", err
		}
		piped = string(data)
	}
	brief := piped
	argued := len(words) == 1 && words[0] != "-" && strings.TrimSpace(words[0]) != ""
	switch {
	case len(words) > 1:
		return "", errors.New(`give what to do on standard input (efp assistant send <name> <<'WORDS'), or as one argument in quotes`)
	case argued && strings.TrimSpace(piped) != "":
		return "", errors.New(`what to do was given twice, as an argument and on standard input, and nothing was sent: ` +
			`give it on standard input alone (a title goes in --title; with --to, no assistant is named)`)
	case argued:
		brief = words[0]
	}
	brief = strings.TrimSpace(brief)
	switch {
	case brief == "":
		return "", errors.New(`say what to do, on standard input: efp assistant send <name> <<'WORDS'`)
	case len(brief) > maxErrandBrief:
		return "", fmt.Errorf("what to do is at most %d KB; put the rest in a file and send it with --file", maxErrandBrief>>10)
	case !utf8.ValidString(brief):
		return "", errors.New("what to do is not text")
	}
	title := strings.Join(strings.Fields(p.one("title")), " ")
	if utf8.RuneCountInString(title) > maxErrandTitle {
		return "", fmt.Errorf("a title is at most %d characters", maxErrandTitle)
	}
	if title == "" {
		first, _, _ := strings.Cut(brief, "\n")
		title = string([]rune(strings.Join(strings.Fields(first), " ")))
		if r := []rune(title); len(r) > 60 {
			title = string(r[:60]) + "…"
		}
	}

	if len(p.flags["file"]) > maxErrandFiles {
		return "", fmt.Errorf("at most %d files go with an errand", maxErrandFiles)
	}
	own, _ := st.Agent(main)
	var root string
	var paths []string // below root, the main assistant's project folder
	for _, f := range p.flags["file"] {
		host, ok := c.Host(f)
		if !ok {
			return "", fmt.Errorf("%s is not in /workspace", f)
		}
		realRoot, rel, ok := realInside(own.Workspace, host)
		if !ok {
			return "", fmt.Errorf("%s is not there, or leads out of /workspace", c.Guest(host))
		}
		root, paths = realRoot, append(paths, rel)
	}
	going := 0
	for _, e := range st.Errands() {
		if e.From == main && !e.Over() {
			going++
		}
	}
	if going >= maxErrandsGoing {
		return "", fmt.Errorf("%d errands are under way, which is as many as run at once; wait for one to come back (efp assistant status)", going)
	}

	// The files go into the other assistant's project now: what is sent is
	// what they held when the work was handed over.
	var files []schedule.File
	if len(paths) > 0 {
		attached, err := a.errandFiles(a.projectOf(own.Workspace), root, paths, info)
		if err != nil {
			return "", fmt.Errorf("the files could not be put into %s's project: %w", target, err)
		}
		for _, f := range attached {
			files = append(files, schedule.File{Name: f.Name, Path: f.Path})
		}
	}
	w := a.words()
	prompt := brief + "\n\n" + fmt.Sprintf(w.errandFrom, main, time.Now().In(schedule.Zone).Format("2006-01-02 15:04 Mon"))
	if len(files) > 0 {
		// Last, as the composer puts them, so the conversation shows them as files.
		prompt = schedule.Attached(prompt, w.attachedFiles, files)
	}

	now := time.Now()
	e := again
	if to == "" {
		e = store.Errand{ID: newErrandID(), From: main, Agent: target, Title: title, Started: now}
	}
	e.State, e.Error, e.Reply, e.Ended, e.Told, e.Sent = store.ErrandStarting, "", "", time.Time{}, false, now
	// The scheduled run this turn belongs to waits for the errand, and stops
	// it at its limit; no other run does.
	e.Run = a.runOfTurn()
	e.Turns++
	a.errandMu.Lock()
	if a.errandStarts == nil {
		a.errandStarts = map[string]bool{}
	}
	a.errandStarts[e.ID] = true
	a.followed(e.ID)
	a.errandMu.Unlock()
	if err := st.PutErrand(e); err != nil {
		a.errandMu.Lock()
		delete(a.errandStarts, e.ID)
		a.errandMu.Unlock()
		return "", err
	}
	a.emitErrands()
	go a.startErrand(st, e, info, prompt, a.runGen.Load())

	var b strings.Builder
	if to == "" {
		fmt.Fprintf(&b, "Handed to %s as errand %s %q.", target, e.ID, e.Title)
	} else {
		fmt.Fprintf(&b, "Errand %s %q goes on with %s.", e.ID, e.Title, target)
	}
	b.WriteString(" Spark sends its reply into your conversation when the work is done: do not wait for it, poll it or sleep. ")
	b.WriteString("Tell the member in a sentence what you handed over and to whom, then go on or end your reply.")
	return b.String(), nil
}

// errandFiles puts files of the main assistant's project where the assistant
// an errand goes to reads them, as AttachPaths puts the member's: one that
// lies in that assistant's project already is named where it is, any other is
// copied into its uploads folder. They are given by their place below root,
// the main assistant's project folder with its links followed (realInside),
// which is opened as from.
//
// The member's own files go where their uploads folder leads. These go at a
// model's word, from a folder one sandbox writes into a folder another
// writes: the uploads folder has to be a folder of that project, not a link,
// and the copy stays in the two project folders whatever is put in its way
// meanwhile (attach.Across). A file written through a link would land
// anywhere on this computer, under a name and with a content the model chose.
func (a *App) errandFiles(from attach.Project, root string, paths []string, to store.Agent) ([]Attachment, error) {
	out := []Attachment{}
	// The other's project folder as root is: with its links followed.
	theirs := to.Workspace
	if real, err := attach.FollowLinks(theirs); err == nil {
		theirs = real
	}
	for _, rel := range paths {
		path := filepath.Join(root, rel)
		guest := (hosttools.BuiltinCall{Workspace: root}).Guest(path)
		if within(theirs, path) {
			st, err := os.Stat(path)
			if err != nil {
				return out, fmt.Errorf("%s is not there, or leads out of /workspace", guest)
			}
			out = append(out, inWorkspace(theirs, path, st.IsDir()))
			continue
		}
		name, folder, err := attach.Across(from, rel, a.projectOf(to.Workspace), "uploads")
		var notOpened *attach.NotOpened
		var notProject *attach.ProjectNotOpened
		switch {
		case errors.As(err, &notProject) && notProject.From:
			return out, errors.New(notProject.Of("your"))
		case errors.As(err, &notProject):
			return out, errors.New(notProject.Of("its"))
		case errors.Is(err, attach.ErrNotFolder):
			return out, errors.New("its uploads folder is a link or not a folder, and Spark does not follow it")
		case errors.Is(err, attach.ErrNotFile):
			return out, fmt.Errorf("%s is neither a file nor a folder", guest)
		case errors.Is(err, attach.ErrTooLarge):
			return out, fmt.Errorf("%s %v", guest, err)
		case errors.Is(err, attach.ErrNotThere):
			return out, fmt.Errorf("%s is not there, or leads out of /workspace", guest)
		case errors.As(err, &notOpened):
			return out, fmt.Errorf("%s %v", guest, notOpened)
		case err != nil:
			return out, err
		}
		slash := ""
		if folder {
			slash = "/"
		}
		out = append(out, Attachment{Name: name, Path: "/workspace/uploads/" + name + slash})
	}
	return out, nil
}

// startErrand starts the other assistant, opens the errand's conversation and
// sends the words. What goes wrong ends the errand, and the main assistant is
// told as of any other end.
// errandsConversation says a conversation is an errand's, whether the errand
// is under way or long over: it was made with an errand's rules and keeps
// them. In such a conversation "always" is not an answer. OpenCode keeps what
// was allowed "always" for the whole assistant until it is started again, so
// one "always" under a request to delete a file would let every later errand
// of that assistant delete unasked, which is what the rules are there to
// stop. An errand dropped from the list (store.maxErrands) is not known here
// any more.
func errandsConversation(st *store.Store, agent, session string) bool {
	if session == "" {
		return false
	}
	for _, e := range st.Errands() {
		if e.Agent == agent && e.Session == session {
			return true
		}
	}
	return false
}

func (a *App) startErrand(st *store.Store, e store.Errand, info store.Agent, prompt string, gen int64) {
	defer func() {
		a.errandMu.Lock()
		delete(a.errandStarts, e.ID)
		a.errandMu.Unlock()
		a.emitErrands()
	}()
	fail := func(err error) {
		_, _, _ = st.UpdateErrand(e.ID, func(x *store.Errand) bool {
			if x.State != store.ErrandStarting {
				return false // stopped meanwhile
			}
			x.State, x.Error, x.Ended = store.ErrandFailed, err.Error(), time.Now()
			return true
		})
	}
	h, err := a.hub(e.Agent)
	if err != nil {
		fail(err)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), startWait+time.Minute)
	defer cancel()
	if err := hubReady(ctx, h); err != nil {
		fail(err)
		return
	}
	// Spark switched its assistants meanwhile (the demo mode, another lor):
	// this errand belongs to the ones it had.
	if a.runGen.Load() != gen {
		fail(errDropped)
		return
	}
	session := e.Session
	if session != "" {
		if has, known := h.Has(session); known && !has {
			fail(fmt.Errorf("the conversation of this errand was deleted; hand the work to %s anew", e.Agent))
			return
		}
	} else {
		// An OpenCode that does not take a conversation's own rules runs
		// the errand without them, as every errand ran before there were any.
		made, _, err := h.CreateSessionWith(errandRules())
		if err != nil {
			fail(err)
			return
		}
		session = made.ID
		// Named before the first message, so OpenCode keeps the name.
		_ = h.RenameSession(session, e.From+" · "+e.Title)
	}
	now, ok, _ := st.UpdateErrand(e.ID, func(x *store.Errand) bool {
		if x.State != store.ErrandStarting {
			return false
		}
		x.Session = session
		return true
	})
	if !ok || now.State != store.ErrandStarting {
		return // stopped before it was sent
	}
	// The brief begins a turn of its own. An errand that goes on does so in
	// a conversation the member can open and talk in: while a turn of theirs
	// runs there, or waits for them, more work is not put into it. Its work
	// is done in the conversation, under its rules: a brief that begins with
	// a command that may run as a subagent is sent as written (SendHere).
	err = h.SendHere(byMain, true, session, prompt, info.Model, info.Effort)
	if errors.Is(err, chat.ErrInTurn) {
		err = fmt.Errorf("the conversation of this errand is in a turn that is not yours: the member is talking to %s there. "+
			"Nothing was sent. Send it again when that turn is over, or hand the work over anew", e.Agent)
	}
	if err != nil {
		fail(err)
		return
	}
	_, _, _ = st.UpdateErrand(e.ID, func(x *store.Errand) bool {
		if x.State != store.ErrandStarting {
			return false
		}
		x.State, x.Sent = store.ErrandWorking, time.Now()
		return true
	})
}

// stopErrand stops an errand's work. The main assistant did it itself, and
// needs no word of it.
func (a *App) stopErrand(e store.Errand) (string, error) {
	if e.Over() {
		return fmt.Sprintf("Errand %s is over already (%s).", e.ID, e.State), nil
	}
	_, _, err := a.data().UpdateErrand(e.ID, func(x *store.Errand) bool {
		if x.Over() {
			return false
		}
		x.State, x.Ended, x.Told = store.ErrandStopped, time.Now(), true
		return true
	})
	if err != nil {
		return "", err
	}
	if e.Session != "" {
		a.mu.Lock()
		h := a.hubs[e.Agent]
		a.mu.Unlock()
		if h != nil && h.Status().State == chat.StateReady {
			_ = h.Abort(e.Session)
		}
	}
	a.emitErrands()
	return fmt.Sprintf("Stopped errand %s %q. What %s had done so far stays in its project and its conversation.", e.ID, e.Title, e.Agent), nil
}

// fetchFromErrand copies files of the other assistant's project into the
// main assistant's uploads folder, which has to be a folder of its project
// and not a link: see errandFiles.
func (a *App) fetchFromErrand(main string, e store.Errand, paths []string) (string, error) {
	st := a.data()
	own, _ := st.Agent(main)
	other, ok := st.Agent(e.Agent)
	if !ok {
		return "", fmt.Errorf("the assistant %s is gone", e.Agent)
	}
	if len(paths) > maxErrandFiles {
		return "", fmt.Errorf("at most %d paths at a time", maxErrandFiles)
	}
	var b strings.Builder
	for _, guest := range paths {
		rel := strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(guest)), "/workspace")
		rel = strings.TrimPrefix(rel, "/")
		host := filepath.Join(other.Workspace, filepath.FromSlash(rel))
		if rel == "" || !within(other.Workspace, host) {
			return b.String(), fmt.Errorf("%s is not a path in %s's /workspace", guest, e.Agent)
		}
		_, rel, ok = realInside(other.Workspace, host)
		if !ok {
			return b.String(), fmt.Errorf("%s is not in %s's /workspace, or leads out of it", guest, e.Agent)
		}
		name, folder, err := attach.Across(a.projectOf(other.Workspace), rel, a.projectOf(own.Workspace), "uploads")
		var notOpened *attach.NotOpened
		var notProject *attach.ProjectNotOpened
		switch {
		case errors.As(err, &notProject) && notProject.From:
			return b.String(), errors.New(notProject.Of(e.Agent + "'s"))
		case errors.As(err, &notProject):
			return b.String(), errors.New(notProject.Of("your"))
		case errors.Is(err, attach.ErrNotFolder):
			return b.String(), errors.New("/workspace/uploads is a link or not a folder, and Spark does not follow it")
		case errors.Is(err, attach.ErrNotFile):
			return b.String(), fmt.Errorf("%s is neither a file nor a folder", guest)
		case errors.Is(err, attach.ErrTooLarge):
			return b.String(), fmt.Errorf("%s %v", guest, err)
		case errors.Is(err, attach.ErrNotThere):
			return b.String(), fmt.Errorf("%s is not in %s's /workspace, or leads out of it", guest, e.Agent)
		case errors.As(err, &notOpened):
			return b.String(), fmt.Errorf("%s %v", guest, notOpened)
		case err != nil:
			return b.String(), err
		}
		slash := ""
		if folder {
			slash = "/"
		}
		fmt.Fprintf(&b, "/workspace/uploads/%s%s\n", name, slash)
	}
	return b.String(), nil
}

// errandStatus lists the main assistant's errands: the ones under way, then
// the latest that are over.
func (a *App) errandStatus(main string) string {
	list := a.ownErrands(main)
	if len(list) == 0 {
		return "You have handed over no work yet. efp assistant send <name> <<'WORDS' does, with what to do on standard input."
	}
	var b strings.Builder
	shown := 0
	for _, e := range list {
		if e.Over() && shown >= 12 {
			continue
		}
		shown++
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString(describeErrand(e, a.errandTurn(e), false))
	}
	return b.String()
}

// ownErrands are a main assistant's errands: those under way first, then the
// others, each newest first.
func (a *App) ownErrands(main string) []store.Errand {
	var list []store.Errand
	for _, e := range a.data().Errands() {
		if e.From == main {
			list = append(list, e)
		}
	}
	slices.SortStableFunc(list, func(x, y store.Errand) int {
		if x.Over() != y.Over() {
			if x.Over() {
				return 1
			}
			return -1
		}
		return y.Sent.Compare(x.Sent)
	})
	return list
}

// errandTurn is how the turn of an errand under way stands, for what it says
// of a model call that is retried (Standing.Retry, RetryNext). The model side
// pushed back (a rate limit, an overload, a usage limit) and OpenCode retries
// by itself: the errand is late, and a main assistant that is not told so
// takes it for stuck, and stops it or sends it again, which adds to what the
// model is asked. It is read from the conversation when asked for and is not
// a state of the errand: a retry comes and goes within a turn, and what was
// written down of it would be old by the time it is read. An errand that is
// not being worked on has none, and neither has an assistant that is not
// connected: nothing is known of its turn.
func (a *App) errandTurn(e store.Errand) chat.Standing {
	if e.State != store.ErrandWorking {
		return chat.Standing{}
	}
	a.mu.Lock()
	h := a.hubs[e.Agent]
	a.mu.Unlock()
	if h == nil {
		return chat.Standing{}
	}
	turn := h.Standing(e.Session)
	if !turn.Connected || !turn.Busy {
		return chat.Standing{}
	}
	turn.Retry = strings.TrimSpace(turn.Retry)
	return turn
}

// describeErrand says how an errand stands, for the main assistant. turn is
// how its turn stands now (errandTurn), for a model call that is retried.
func describeErrand(e store.Errand, turn chat.Standing, whole bool) string {
	var b strings.Builder
	state, advice := e.State, ""
	switch e.State {
	case store.ErrandStarting:
		state = "on its way to " + e.Agent
	case store.ErrandWorking:
		state = e.Agent + " works on it"
		// The words are OpenCode's, or the model service's that it passes on:
		// on one line and in quotes, so that they read as a report and not
		// as Spark's. What Spark says of them holds whatever they are: the
		// same report is made of a service that is busy for seconds, of a
		// limit that lasts days and of one only the member can lift.
		why := cutText(strings.Join(strings.Fields(turn.Retry), " "), maxErrandRetry)
		switch {
		case why == "":
		case time.Until(turn.RetryNext) > errandRetrySoon:
			state += fmt.Sprintf(", but its model does not answer: the call to it is retried by itself, next at %s, reported as %q",
				turn.RetryNext.In(schedule.Zone).Format("2006-01-02 15:04"), why)
			advice = "The errand stands still until then, and nothing of it is lost. Sending it again does not hurry it. " +
				"Tell the member what is reported and when the next try is: it is for them to say whether to wait, " +
				"to do what is reported, or to have the errand stopped (efp assistant stop " + e.ID + ")."
		default:
			state += fmt.Sprintf(", but its model answers late: the call to it is being retried by itself, reported as %q", why)
			advice = "Nothing of it is lost. Do not stop it or send it again to hurry it: that only adds to what the model is asked. " +
				"If what is reported names a limit that was reached or something the member has to do, tell the member; otherwise wait."
		}
	case store.ErrandWaiting:
		state = e.Agent + " waits for the member to answer what it asked"
	case store.ErrandDone:
		state = "done"
	case store.ErrandFailed:
		state = "failed: " + e.Error
	case store.ErrandStopped:
		state = "stopped"
	}
	fmt.Fprintf(&b, "%s  %s\n", e.ID, e.Title)
	fmt.Fprintf(&b, "    handed to %s %s; %s\n", e.Agent, e.Sent.In(schedule.Zone).Format("2006-01-02 15:04"), state)
	if advice != "" {
		fmt.Fprintf(&b, "    %s\n", advice)
	}
	if whole && e.Reply != "" {
		fmt.Fprintf(&b, "    reply:\n%s\n", indent(e.Reply, "      "))
	}
	return strings.TrimRight(b.String(), "\n")
}

// ListErrands returns the errands as the page lists them, newest first:
// without the replies, which the page shows in their conversations.
func (a *App) ListErrands() []store.Errand {
	list := a.data().Errands()
	slices.SortStableFunc(list, func(x, y store.Errand) int { return y.Sent.Compare(x.Sent) })
	for i := range list {
		list[i].Reply = ""
	}
	return list
}

func (a *App) emitErrands() { a.emit(evErrands, a.ListErrands()) }

// watchErrands follows the errands under way.
func (a *App) watchErrands(ctx context.Context) {
	tick := time.NewTicker(followEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			a.checkErrands()
			a.settleMainRules() // an assistant that was not connected when it was made the main one, or stopped being it
		}
	}
}

// checkErrands looks at each errand that is not over, or not told of yet:
// how its conversation stands, and whether the main assistant can be given
// the outcome now. The assistant of an errand of the main assistant's that
// an earlier run of Spark left under way is started once, as it is when work
// is handed to it; otherwise one that is not running is not started for an
// errand: what it was doing is found when it is connected again. An outcome
// waits for the main assistant to run.
func (a *App) checkErrands() {
	a.errandMu.Lock()
	defer a.errandMu.Unlock()
	st := a.data()
	changed := false
	for _, e := range st.Errands() {
		if e.Over() && e.Told {
			continue
		}
		if !e.Over() {
			if a.followErrand(st, e) {
				changed = true
			}
			e, _ = st.Errand(e.ID)
		}
		if e.Over() && !e.Told {
			if a.tellMain(st, e) {
				changed = true
			}
		}
	}
	if changed {
		a.emitErrands()
	}
}

// followErrand brings one errand's state in line with its conversation, and
// says whether it changed.
func (a *App) followErrand(st *store.Store, e store.Errand) bool {
	set := func(state, problem, reply string) bool {
		_, _, err := st.UpdateErrand(e.ID, func(x *store.Errand) bool {
			if x.Over() || x.State == state {
				return false
			}
			x.State = state
			if state == store.ErrandDone || state == store.ErrandFailed || state == store.ErrandStopped {
				x.Error, x.Reply, x.Ended = problem, reply, time.Now()
			}
			return true
		})
		return err == nil
	}
	if _, ok := st.Agent(e.Agent); !ok {
		return set(store.ErrandFailed, "the assistant was removed from Spark", "")
	}
	if e.State == store.ErrandStarting {
		if a.errandStarts[e.ID] {
			return false
		}
		// Spark ended while it was being sent.
		return set(store.ErrandFailed, "Spark was closed before the work reached the assistant", "")
	}
	// Spark ended while it was under way, or switched its assistants (the
	// demo mode, another lor) and back: nothing else starts its assistant,
	// and the turn may have ended meanwhile, or been cut off. Only for the
	// main assistant's own: one that is no longer the main one has nobody
	// to hear of its errands.
	if !a.follows(e.ID) {
		if main, ok := st.Main(); ok && main.Name == e.From {
			a.followed(e.ID)
			go a.wakeErrand(st, e, a.runGen.Load())
			return false
		}
	}
	a.mu.Lock()
	h := a.hubs[e.Agent]
	a.mu.Unlock()
	if h == nil {
		return false
	}
	stand := h.Standing(e.Session)
	if !stand.Connected {
		return false
	}
	switch {
	case stand.Waiting():
		if a.refusedFor(e, stand) {
			a.refuseErrand(e.ID, func() {
				// The member may have spoken into the turn since the look.
				// Answer only the requests of that look, never a later turn's.
				if now := h.Standing(e.Session); now.Connected && now.Waiting() && a.refusedFor(e, now) {
					refuse(h, stand)
				}
			})
			return false
		}
		if e.State == store.ErrandWaiting {
			return false
		}
		if !set(store.ErrandWaiting, "", "") {
			return false
		}
		// While the window is hidden the member hears of it as of any
		// conversation that waits (background.go).
		if !a.inTray.Load() {
			w := a.words()
			go a.notify(fmt.Sprintf(w.errandWaitingTitle, a.shownNameOf(e.Agent)), fmt.Sprintf(w.errandWaitingBody, e.Title), e.Agent, e.Session)
		}
		return true
	case stand.Busy:
		return e.State != store.ErrandWorking && set(store.ErrandWorking, "", "")
	}
	// Not in a turn. A conversation this connection has not read says
	// nothing yet of how its turn ended: read it, and look again.
	if !stand.Whole {
		a.readErrand(st, h, e)
		return false
	}
	reply := cutText(strings.TrimSpace(stand.Reply), maxErrandReply)
	switch {
	case stand.Error != "":
		return set(store.ErrandFailed, stand.Error, reply)
	case stand.Stopped:
		return set(store.ErrandStopped, "", reply)
	case !stand.Ended && stand.Failed != "":
		// OpenCode failed the turn with no reply to say it: a model it
		// cannot run. Its first line says why; the rest is where in
		// OpenCode it happened.
		why, _, _ := strings.Cut(strings.TrimSpace(stand.Failed), "\n")
		return set(store.ErrandFailed, cutText(strings.TrimSpace(why), maxErrandRetry), reply)
	case !stand.Ended && !stand.Replied:
		// Its server ended after the work went in and before the turn
		// began: nothing of it was done, and it can be sent again.
		return set(store.ErrandFailed, errandNotBegun, "")
	case !stand.Ended:
		// Its server ended in the middle of the turn: the assistant was
		// stopped, or its sandbox or this computer started again. What it
		// had written by then goes with it.
		return set(store.ErrandFailed, "the assistant stopped before the reply was done", reply)
	}
	return set(store.ErrandDone, "", reply)
}

// refuseErrand sends the answers outside errandMu, one set at a time for
// each errand. While the sandbox is answering, another look still sees the
// same requests waiting. The caller holds errandMu.
func (a *App) refuseErrand(id string, answer func()) {
	if a.errandRefuse[id] {
		return
	}
	if a.errandRefuse == nil {
		a.errandRefuse = map[string]bool{}
	}
	a.errandRefuse[id] = true
	go func() {
		answer()
		a.errandMu.Lock()
		delete(a.errandRefuse, id)
		a.errandMu.Unlock()
	}()
}

// errandAssistantStopped is why an errand left under way was stopped when
// Spark started: the member had stopped its assistant (wakeErrand).
const errandAssistantStopped = "its assistant was stopped by the member, and Spark does not start it again for an errand"

// errandNotBegun is why an errand failed whose turn never began: the main
// assistant reads it after "failed with <assistant>: ".
const errandNotBegun = "the work was not begun, because the assistant stopped before its turn began; nothing of it was done, so it can be sent again"

// errandReadTries is how many reads of an errand's conversation fail in a
// row before the errand fails; errandReadWaitMax is the longest wait between
// two of them.
const (
	errandReadTries   = 8
	errandReadWaitMax = 4 * time.Minute
)

// errandReadWait is the wait after the first read of an errand's
// conversation that failed, doubled after each one that fails after it, up
// to errandReadWaitMax. A test makes it less.
var errandReadWait atomic.Int64

func init() { errandReadWait.Store(int64(2 * followEvery)) }

// readMiss is how the reads of an errand's conversation failed in a row: how
// many, in which run of Spark, and when the next may be made.
type readMiss struct {
	gen   int64
	count int
	next  time.Time
}

// readErrand reads an errand's conversation from the sandbox, for
// followErrand to look at again, one read at a time. One that is not there
// any more ends the errand. A read that fails is made again after a wait
// that grows with each one that fails, and after errandReadTries the errand
// fails: the whole conversation is not fetched again every followEvery. The
// caller holds errandMu.
func (a *App) readErrand(st *store.Store, h *chat.Hub, e store.Errand) {
	if a.errandRead[e.ID] {
		return
	}
	gen := a.runGen.Load()
	if miss, ok := a.errandMiss[e.ID]; ok && miss.gen == gen && time.Now().Before(miss.next) {
		return
	}
	if a.errandRead == nil {
		a.errandRead = map[string]bool{}
	}
	a.errandRead[e.ID] = true
	go func() {
		var err error
		defer func() {
			a.errandMu.Lock()
			delete(a.errandRead, e.ID)
			failed := a.missed(e.ID, gen, err)
			a.errandMu.Unlock()
			if failed {
				a.endUnread(st, e)
			}
		}()
		if has, known := h.Has(e.Session); known && !has {
			changed := false
			_, _, _ = st.UpdateErrand(e.ID, func(x *store.Errand) bool {
				if x.Over() || x.Session != e.Session {
					return false
				}
				x.State, x.Error, x.Ended = store.ErrandFailed, "its conversation was deleted", time.Now()
				changed = true
				return true
			})
			if changed {
				a.emitErrands()
			}
			return
		}
		err = h.Read(e.Session)
	}()
}

// missed counts a read of an errand's conversation made in run gen: err is
// why it failed, nil when it did not. A read not made because the assistant
// was not connected is not counted. It says the errand is to fail: the read
// failed errandReadTries times in a row. The caller holds errandMu.
func (a *App) missed(id string, gen int64, err error) bool {
	if errors.Is(err, chat.ErrNotConnected) {
		return false
	}
	miss, ok := a.errandMiss[id]
	if err == nil || ok && miss.gen != gen {
		delete(a.errandMiss, id)
		miss = readMiss{}
		if err == nil {
			return false
		}
	}
	miss.gen, miss.count = gen, miss.count+1
	if miss.count >= errandReadTries {
		delete(a.errandMiss, id)
		return true
	}
	wait := time.Duration(errandReadWait.Load()) << (miss.count - 1)
	if wait <= 0 || wait > errandReadWaitMax {
		wait = errandReadWaitMax
	}
	miss.next = time.Now().Add(wait)
	if a.errandMiss == nil {
		a.errandMiss = map[string]readMiss{}
	}
	a.errandMiss[id] = miss
	return false
}

// endUnread fails an errand whose conversation could not be read from the
// sandbox errandReadTries times in a row.
func (a *App) endUnread(st *store.Store, e store.Errand) {
	changed := false
	_, _, _ = st.UpdateErrand(e.ID, func(x *store.Errand) bool {
		if x.Over() || x.Session != e.Session {
			return false
		}
		x.State, x.Error, x.Ended = store.ErrandFailed, "its conversation could not be read from the sandbox", time.Now()
		changed = true
		return true
	})
	if changed {
		a.emitErrands()
	}
}

// follows says this run of Spark follows an errand: it was handed over or
// went on in this run, or its assistant was started for it (wakeErrand).
// The caller holds errandMu.
func (a *App) follows(id string) bool {
	gen, ok := a.errandLive[id]
	return ok && gen == a.runGen.Load()
}

// followed marks an errand as one this run follows. The caller holds
// errandMu.
func (a *App) followed(id string) {
	if a.errandLive == nil {
		a.errandLive = map[string]int64{}
	}
	a.errandLive[id] = a.runGen.Load()
}

// wakeErrand starts the assistant of an errand that was under way when
// Spark ended, as startErrand does, for followErrand to find out how its
// turn stands. One that does not start ends the errand; one the member
// stopped meanwhile does not, and its errand is followed once it runs. One
// the member had stopped before (stoppedByMember) is left stopped, and its
// errand is stopped with that said.
func (a *App) wakeErrand(st *store.Store, e store.Errand, gen int64) {
	if a.stoppedByMember(e.Agent) {
		if a.runGen.Load() != gen {
			return
		}
		changed := false
		_, _, _ = st.UpdateErrand(e.ID, func(x *store.Errand) bool {
			if x.Over() {
				return false
			}
			x.State, x.Error, x.Ended = store.ErrandStopped, errandAssistantStopped, time.Now()
			changed = true
			return true
		})
		if changed {
			a.emitErrands()
		}
		return
	}
	h, err := a.hub(e.Agent)
	if err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), startWait+time.Minute)
		err = hubReady(ctx, h)
		cancel()
	}
	if err == nil || a.runGen.Load() != gen || errors.Is(err, errStopped) || errors.Is(err, context.Canceled) {
		return
	}
	changed := false
	_, _, _ = st.UpdateErrand(e.ID, func(x *store.Errand) bool {
		if x.Over() {
			return false
		}
		x.State, x.Ended = store.ErrandFailed, time.Now()
		x.Error = fmt.Sprintf("the assistant did not start again: %v", err)
		changed = true
		return true
	})
	if changed {
		a.emitErrands()
	}
}

// tellMain sends an errand's outcome into the main assistant's conversation,
// and says whether it did. A message sent while the main assistant is in a
// turn joins that turn, which is what an errand's reply is for.
func (a *App) tellMain(st *store.Store, e store.Errand) bool {
	told := func() bool {
		_, _, err := st.UpdateErrand(e.ID, func(x *store.Errand) bool { x.Told = true; return true })
		return err == nil
	}
	h, main := a.mainReady()
	if main.Name != e.From {
		return told() // the one that handed it over is no longer the main assistant
	}
	if h == nil {
		return false
	}
	session, err := a.mainConversation(h, main.Name)
	if err != nil {
		return false
	}
	// The message says what came of it, in a line; what the assistant said
	// goes with it for the main assistant to read, folded under the message.
	w := a.words()
	var shown strings.Builder
	switch e.State {
	case store.ErrandFailed:
		fmt.Fprintf(&shown, w.errandFailed, e.ID, e.Title, e.Agent, e.Error)
	case store.ErrandStopped:
		fmt.Fprintf(&shown, w.errandStopped, e.ID, e.Title, e.Agent)
	default:
		fmt.Fprintf(&shown, w.errandDone, e.ID, e.Title, e.Agent)
	}
	shown.WriteString("\n\n")
	fmt.Fprintf(&shown, w.errandBy, e.Agent, time.Now().In(schedule.Zone).Format("2006-01-02 15:04 Mon"))
	reply := ""
	if e.Reply != "" {
		reply = fmt.Sprintf(w.errandReply, e.Agent, e.ID) + "\n\n" + e.Reply
	}
	// The main assistant's own stop sends no message (stopErrand): one that
	// was stopped and is told of here was stopped where it ran. A model that
	// is not told so starts the work again.
	switch {
	case e.State == store.ErrandStopped && e.Error == errandAssistantStopped:
		reply = strings.TrimSpace(fmt.Sprintf(w.errandMemberStop, e.Agent) + "\n\n" + reply)
	case e.State == store.ErrandStopped:
		reply = strings.TrimSpace(w.errandStoppedBy + "\n\n" + reply)
	}
	// What the turn does now is at another assistant's word, and belongs to
	// the scheduled run that handed the errand over, if one did.
	by := byErrand
	if e.Run != "" {
		by = byRun(e.Run)
	}
	// The conversation draws the message as what came of the errand, by the
	// mark, and not as the member's words; the model reads the words alone.
	mark := &opencode.ErrandMark{ID: e.ID, Agent: e.Agent, Title: e.Title, State: e.State, Error: e.Error}
	if err := h.SendNote(by, session.ID, mark, fmt.Sprintf(w.errandReplyTitle, e.Agent), shown.String(), reply, a.modelFor(main), main.Effort); err != nil {
		return false
	}
	return told()
}
