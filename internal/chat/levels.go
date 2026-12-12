package chat

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"engineering-flow-platform-spark/internal/opencode"
)

// Level is how much an assistant does in a conversation before it asks the
// member, as in Claude Code. Each conversation has one; the member changes
// it at any time, and it holds from the agent's next step.
type Level string

const (
	// LevelPlan has OpenCode's plan agent explore and write a plan: it may
	// write only plan files, and a command that is not read only asks.
	LevelPlan Level = "plan"
	// LevelAsk asks before each change to a file and each command that is not
	// read only.
	LevelAsk Level = "ask"
	// LevelEdits changes the project's files without asking; commands ask as
	// in LevelAsk.
	LevelEdits Level = "edits"
	// LevelAuto changes files without asking, and a small model judges each
	// command that is not read only: it lets it run, stops it with a reason
	// the agent is told, or leaves it to the member (judge.go).
	LevelAuto Level = "auto"
	// LevelBypass adds no question of Spark's own.
	LevelBypass Level = "bypass"
)

// DefaultLevel is the level of a conversation nobody has set one for.
const DefaultLevel = LevelAuto

// Levels are the levels in the order the member's picker shows them and
// Shift+Tab goes through them: Auto, the default, first, as in Claude Code.
var Levels = []Level{LevelAuto, LevelAsk, LevelEdits, LevelPlan, LevelBypass}

// ParseLevel reads a level's name; "" is no level named.
func ParseLevel(s string) (Level, error) {
	for _, l := range Levels {
		if string(l) == s {
			return l, nil
		}
	}
	if s == "" {
		return "", nil
	}
	return "", fmt.Errorf("unknown permission level %q", s)
}

// Agent is the OpenCode agent the messages of a conversation at the level go
// to: OpenCode's plan agent for LevelPlan, its build agent for the others.
func (l Level) Agent() string {
	if l == LevelPlan {
		return "plan"
	}
	return "build"
}

// readOnly are shell commands that only read: no level asks before them.
// OpenCode matches a command with its redirection ("cat a > b"), so
// readOnlyBut, after them, asks for any line that writes to a file, and for
// find's actions that delete or run something. A git command after -C or
// -c is not among them: OpenCode's * takes spaces too, so "git -C * status*"
// would let "git -C . clean -fdx status" through.
var readOnly = []string{
	"ls *", "pwd", "cat *", "head *", "tail *", "wc *", "grep *", "rg *", "tree *", "stat *", "file *",
	"du *", "df *", "which *", "find *",
	"git status*", "git diff*", "git log*", "git show*", "git blame*", "git ls-files*", "git rev-parse*", "git grep*",
}

var readOnlyBut = []string{
	"*>*", "find *-delete*", "find *-exec*", "find *-ok*", "find *-fprint*", "find *-fls*",
}

// planEdits are the files the plan agent may write: its plan, where OpenCode
// puts it in a project that is a git repository and in its data folder.
var planEdits = []string{
	".opencode/plans/*.md", "*/.opencode/plans/*.md", "*/.local/share/opencode/plans/*.md",
}

// levelRules are the rules Spark wants for a level, before they are held to
// what the assistant's own rules allow (RulesFor). Every level says
// something of each permission any level touches, so the rules of the level
// last set decide whatever came before: OpenCode keeps a conversation's
// rules and adds new ones after them.
func levelRules(l Level) []opencode.Rule {
	var rules []opencode.Rule
	add := func(permission, pattern, action string) {
		rules = append(rules, opencode.Rule{Permission: permission, Pattern: pattern, Action: action})
	}
	shell := func(rest string) {
		add("bash", "*", rest)
		for _, p := range readOnly {
			add("bash", p, "allow")
		}
		for _, p := range readOnlyBut {
			add("bash", p, rest)
		}
	}
	switch l {
	case LevelPlan:
		add("edit", "*", "deny")
		for _, p := range planEdits {
			add("edit", p, "allow")
		}
		shell("ask")
		add("webfetch", "*", "ask")
		add("websearch", "*", "ask")
		add("external_directory", "*", "ask")
		// OpenCode keeps a plan in its data folder when the project is no
		// git repository: the plan agent goes there unasked.
		add("external_directory", "*/.local/share/opencode/plans/*", "allow")
		add("task", "*", "deny")
	case LevelAsk, LevelEdits:
		if l == LevelAsk {
			add("edit", "*", "ask")
		} else {
			add("edit", "*", "allow")
		}
		shell("ask")
		add("webfetch", "*", "ask")
		add("websearch", "*", "ask")
		add("external_directory", "*", "ask")
		add("task", "*", "deny")
	case LevelAuto:
		add("edit", "*", "allow")
		shell("ask") // what asks here goes to the judge first
		add("webfetch", "*", "allow")
		add("websearch", "*", "allow")
		add("external_directory", "*", "ask")
		add("task", "*", "deny")
	case LevelBypass:
		add("edit", "*", "allow")
		add("bash", "*", "allow")
		add("webfetch", "*", "allow")
		add("websearch", "*", "allow")
		add("external_directory", "*", "allow")
		add("task", "*", "allow")
	}
	return rules
}

// RulesFor are the rules a conversation at level l is given, on top of base,
// the rules of the agent its messages go to (the sandbox's configuration
// with OpenCode's own). No rule of Spark's lets through what base does not:
// each of Spark's rules is held to what base says of the same thing, the
// stricter of the two (deny, then ask, then allow). always are the rules the
// member allowed for this conversation ("always"), held the same way. At
// LevelBypass base follows whole, so the conversation does just what base
// says, what base allows for something named included. Then come again
// base's rules that deny or ask for something named, so that none of
// Spark's broad rules covers them, and last extra, the conversation's own
// (the main assistant's), which only deny. Subagents are not offered at a
// level that asks: OpenCode (1.19.6) gives a subagent's conversation the
// rules of this one that deny and none that ask, so it would do unasked what
// this one asks for.
func RulesFor(l Level, base, always, extra []opencode.Rule) []opencode.Rule {
	out := hold(levelRules(l), base)
	out = append(out, hold(always, base)...)
	if l == LevelBypass {
		out = append(out, base...)
	}
	for _, r := range base {
		if r.Action != "allow" && r.Pattern != "*" {
			out = append(out, r)
		}
	}
	return append(out, extra...)
}

// hold gives each rule the stricter of its action and what base says of it.
func hold(rules, base []opencode.Rule) []opencode.Rule {
	out := make([]opencode.Rule, 0, len(rules))
	for _, r := range rules {
		r.Action = stricter(r.Action, Evaluate(r.Permission, r.Pattern, base))
		out = append(out, r)
	}
	return out
}

var strictness = map[string]int{"allow": 0, "ask": 1, "deny": 2}

func stricter(a, b string) string {
	if strictness[b] > strictness[a] {
		return b
	}
	return a
}

// Evaluate is what OpenCode (1.19.6) does for permission and pattern under
// the rules: the last rule that matches both decides, and with none it asks.
func Evaluate(permission, pattern string, rules ...[]opencode.Rule) string {
	action := "ask"
	for _, list := range rules {
		for _, r := range list {
			if Wildcard(permission, r.Permission) && Wildcard(pattern, r.Pattern) {
				action = r.Action
			}
		}
	}
	return action
}

// Wildcard is OpenCode's (1.19.6) match of s against pattern: * is any run of
// characters, spaces too, and ? one; a pattern that ends in " *" also
// matches without what follows; \ counts as /, and case does not count.
func Wildcard(s, pattern string) bool {
	s = strings.ReplaceAll(s, `\`, "/")
	var b strings.Builder
	for _, r := range strings.ReplaceAll(pattern, `\`, "/") {
		switch r {
		case '*':
			b.WriteString(".*")
		case '?':
			b.WriteString(".")
		default:
			b.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	expr := b.String()
	if rest, ok := strings.CutSuffix(expr, " .*"); ok {
		expr = rest + "( .*)?"
	}
	re, err := regexp.Compile("(?si)^" + expr + "$")
	return err == nil && re.MatchString(s)
}

// Asked says how a request that OpenCode asked for came about: base says
// whether the assistant's own rules ask for one of its patterns (or deny
// it), which no level of Spark's lets through and Spark's own judge never
// answers. Otherwise only Spark's rules asked.
func Asked(p opencode.Permission, base []opencode.Rule) (byBase bool) {
	patterns := p.Patterns
	if len(patterns) == 0 {
		patterns = []string{"*"}
	}
	for _, pattern := range patterns {
		if Evaluate(p.Tool, pattern, base) != "allow" {
			return true
		}
	}
	return false
}

// rulesMark names the rules a conversation was given, so they are given
// again when what they rest on changes (the assistant's own rules, after
// its configuration changed).
func rulesMark(rules []opencode.Rule) string {
	b, _ := json.Marshal(rules)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}
