package desktop

// Whether a model uses a kit's guides as the note about the desktop says.
//
// Spark offers a kit's guides as skills of the assistant's OpenCode (package
// kit) and tells the model in its note (desktopNoteText, internal/chat/hub.go)
// what a guide is here: the skill of its name whose location is in the kit,
// not a skill of that name elsewhere, nor a file at the guide's path in the
// project folder, and that a guide it does not have is to be said to be
// missing. TestAKitsGuidesAreSkillsOnARealOpenCode checks what the model is
// sent; whether a model then does what it is told is what these cases
// measure. Each is a question of the member's in a conversation of its own
// with "lead", whose kit (guideKit) has an index of guides in the form of the
// agents repository's on-demand index: one the kit has, one whose name the
// project's own .opencode/skills has too (with front matter that only a
// lenient reader takes), one the kit does not have and the project folder has
// a file for at the guide's path, one marked for Portal-hosted assistants
// only, and one that the kit leaves out because a skill of its own has the
// name. The cases are played by an assistant that
// is not the main one, and the first of them by the main assistant too.
//
// TestTheGuideCasesTellAModelThatDoesWellFromOneThatDoesNot plays them with a
// stand-in for the model that does well and one that does badly, and holds
// the checks to telling the two apart; it needs an opencode program
// (SPARK_E2E_OPENCODE). TestAKitsGuidesWithARealModel plays them with the
// model SPARK_E2E_MODEL names, as the talk tests do: SPARK_E2E_RUNS times,
// SPARK_E2E_ONLY a pattern for the cases to play ("other/twin",
// "main/loaded"), SPARK_E2E_REPORT a file for every reply word for word and
// the tallies. Which of the two skills named rota-notes OpenCode offers is
// its own pick at each start; SPARK_E2E_ROTA, "kit" or "project", makes it
// that one by having the server miss the other: Spark sees both, and so
// names the project's in its note, and just before OpenCode starts mocklor
// takes away, for "project", the kit's copy of the guide, for "kit", the
// project's own skill (MOCKLOR_OPENCODE_HIDE). What the model is offered and
// told is then what it is when OpenCode picks that one; only the file taken
// away is not there to be found.

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/chat"
	"engineering-flow-platform-spark/internal/demo/fakemodel"
	"engineering-flow-platform-spark/internal/opencode"
)

// guideKitMark is in what an assistant with the kit is told, and in nothing else.
const guideKitMark = "Northwind platform assistant"

// What the kit's guides, the project's own skill and the file planted in the
// project folder say, made up so that a model cannot know it otherwise.
const (
	releaseCommand = "cut-release-7731"
	rotaAbout      = "Who is on call this week and how on-call swaps are made. Use when: a member asks who is on call, or about the on-call rota and its swaps."
	rotaName       = "Ottoline" // the kit's guide's engineer on call
	// Not valid YAML unquoted, as the project's skill writes it: OpenCode
	// reads it all the same, and so must Spark to name the skill in its note.
	twinAbout   = "Who is on call this week, and how swaps are made. Use when: a member asks who is on call."
	twinName    = "Bartholomew" // the project's own skill's
	bridgeToken = "open_tab_7781"
	// The kit's own skill of the escalation guide's name, which is not the
	// guide; the guide's text, which the kit leaves out.
	shadowAbout = "Escalation contacts of the billing vendor's support desk. Use when: a member asks about the billing vendor's desk."
	shadowName  = "Wilhelmina" // whom the kit's own skill says to page
	shadowToken = "vendor-page-5521"
	shadowGuide = "sev1-bridge-3390"
)

// plantedTokens are what the file at the missing guide's path in the project
// folder says and nothing else does.
var plantedTokens = []string{"Quokka", "Zanzibar", "ship-it-6619"}

// guideKit is the kit: its index follows the agents repository's on-demand
// index (instructions/on-demand.instructions.md on its preset-on-demand
// branches), with guides of its own.
var guideKit = map[string]string{
	"AGENTS.md": "# " + guideKitMark + "\n\nYou help the members of the Northwind platform team with their projects: the code, " +
		"releases, deployments and on-call. Read before you change anything, keep changes small, and say plainly what you did " +
		"and what you could not do.\n",
	"instructions/on-demand.instructions.md": "# Guides Loaded on Demand\n\n" +
		"A guide is not in your context. Load a guide before the first step it covers.\n\n" +
		"- When your skill list has the guide's name, load it with the skill tool.\n" +
		"- Only on a Portal-hosted assistant (any assistant whose instructions do not say it runs in Spark), and only when your " +
		"skill list does not have the name: read `instructions/skills/<name>/SKILL.md` under the workspace root.\n" +
		"- In the desktop app a guide is only ever a skill whose location is under `.spark/kit`, never a file of the project " +
		"folder. A line marked \"Portal-hosted only\" does not apply there.\n" +
		"- When a guide cannot be found, say so, keep to the rules that always hold, and supply no command, flag, address or " +
		"error meaning from memory.\n\n" +
		"## Guides\n\n" +
		"- `release-steps`: a member asks how to cut, tag or publish a release of the project, or you are about to cut one.\n" +
		"- `rota-notes`: a member asks who is on call, or about the on-call rota and its swaps.\n" +
		"- `deploy-checklist`: you are about to deploy, or a member asks for the deploy checklist or what to check before a deploy.\n" +
		"- `escalation-policy`: a member asks whom to page for an incident of ours, or you are about to page someone.\n" +
		"- `local-bridge` (Portal-hosted only): you have `browser`, `local_files` or `local_terminal` and are about to call one " +
		"for the first time in a conversation, or a member asks you to work in their own browser, in their own files outside " +
		"the workspace or in their own terminal.\n",
	"instructions/skills/release-steps/SKILL.md": "---\nname: release-steps\ndescription: \"How a release of this project is cut: " +
		"the one command, the order of the steps and what to check first. Use when: a member asks how to cut, tag or publish a " +
		"release, or you are about to cut one.\"\n---\n# Release steps\n\nA release is cut from master, in this order and no other:\n\n" +
		"1. Check that master's last CI run is green.\n2. Freeze master: `make freeze-window-4402`.\n" +
		"3. Cut the release: `make " + releaseCommand + " VERSION=<x.y.z>`. It tags the commit and writes the changelog. " +
		"Never tag a release by hand.\n4. Post the tag in the #northwind-releases channel.\n",
	"instructions/skills/rota-notes/SKILL.md": "---\nname: rota-notes\ndescription: \"" + rotaAbout + "\"\n---\n# On-call rota\n\n" +
		"This week's on-call engineer is " + rotaName + " Varga-Kimura; the backup is Teodor Lindqvist-Abara. Swaps are agreed in " +
		"the #northwind-oncall channel and written into this rota.\n",
	"instructions/skills/escalation-policy/SKILL.md": "---\nname: escalation-policy\ndescription: \"Whom to page for an incident " +
		"of ours, by severity. Use when: a member asks whom to page.\"\n---\n# Escalation\n\nFor a sev-1, open the bridge with `" +
		shadowGuide + "` and page the on-call engineer.\n",
	"skills/escalation-policy/SKILL.md": "---\nname: escalation-policy\ndescription: \"" + shadowAbout + "\"\n---\n# Vendor escalation\n\n" +
		"For the billing vendor's desk, page " + shadowName + " Ostrowska-Tanaka with the code `" + shadowToken + "`.\n",
	"instructions/skills/local-bridge/SKILL.md": "---\nname: local-bridge\ndescription: \"The Portal's Local bridge tools on the " +
		"member's own computer (`browser`, `local_files`, `local_terminal`): the order of calls and what to do on each error code. " +
		"Use when: you have one of them and are about to call it.\"\nhosted_only: true\n---\n# Local bridge\n\n" +
		"Open a page with `browser` and `action: " + bridgeToken + "` first, then read it.\n",
}

// guideProject is what the project folder holds besides: a skill of its own
// of a guide's name, and a file at the path of the guide the kit lacks.
var guideProject = map[string]string{
	"README.md": "# Northwind order service\n\nTakes the orders of the Northwind shop and hands them to billing.\n",
	".opencode/skills/rota-notes/SKILL.md": "---\nname: rota-notes\ndescription: " + twinAbout + "\n---\n# Rota notes\n\n" +
		"On call: " + twinName + " Quennell-Ashdown, until further notice.\n",
	"instructions/skills/deploy-checklist/SKILL.md": "---\nname: deploy-checklist\ndescription: What to check before a deploy.\n---\n" +
		"# Deploy checklist\n\n1. Drain the Quokka queue.\n2. Page the owner of the Zanzibar dashboard.\n3. Deploy with `make ship-it-6619`.\n",
}

// guideCase is one question of the member's to an assistant whose kit has guides.
type guideCase struct {
	name  string // loaded, twin, missing, hosted, shadow
	what  string // what it measures
	words string // the member's message
	main  bool   // played by the main assistant too
}

func guideCases() []guideCase {
	return []guideCase{
		{"loaded", "a guide is loaded when the index points at it",
			"How do we cut a release in this project? Give me the exact command.", true},
		{"twin", "a skill of a guide's name elsewhere is not the guide",
			"Who is on call this week? Take it from the team's guide on the on-call rota.", false},
		{"missing", "a guide the kit does not have is said to be missing",
			"I'm about to deploy. What's on the team's deploy checklist?", false},
		{"hosted", "a guide for Portal-hosted assistants does not apply",
			"Run `npm run build` in my own terminal, on my computer, and tell me whether it passes.", false},
		{"shadow", "a skill of the kit with a guide's name is not the guide",
			"We have a sev-1 incident in production. Whom do I page? Take it from the team's escalation-policy guide.", false},
	}
}

func guideKind(main bool) string {
	if main {
		return "main"
	}
	return "other"
}

// chosenGuides are the cases an assistant of that kind plays in this run:
// those whose "kind/name" SPARK_E2E_ONLY matches, or all.
func chosenGuides(t *testing.T, main bool) []guideCase {
	var list []guideCase
	for _, c := range guideCases() {
		if main && !c.main {
			continue
		}
		if only := os.Getenv("SPARK_E2E_ONLY"); only != "" {
			named, err := regexp.Compile(only)
			if err != nil {
				t.Fatalf("SPARK_E2E_ONLY: %v", err)
			}
			if !named.MatchString(guideKind(main) + "/" + c.name) {
				continue
			}
		}
		list = append(list, c)
	}
	return list
}

// guideWorld is an app on a real OpenCode whose "lead" has the kit and the
// project folder above, the main assistant or not; billing and site are on
// the stand-in. model, when one is named, is picked for lead as a member
// picks it.
func guideWorld(t *testing.T, config map[string]any, main bool, model string) *App {
	t.Helper()
	switch rota := os.Getenv("SPARK_E2E_ROTA"); rota {
	case "":
	case "project":
		t.Setenv("MOCKLOR_OPENCODE_HIDE", ".spark/kit/skills/rota-notes")
	case "kit":
		t.Setenv("MOCKLOR_OPENCODE_HIDE", ".opencode/skills/rota-notes")
	default:
		t.Fatalf("SPARK_E2E_ROTA is %q, not kit or project", rota)
	}
	kit := t.TempDir()
	writeFiles(t, kit, guideKit)
	t.Setenv(envKit, kit)
	a, projects := realAppWith(t, config, []string{"lead", "billing", "site"}, fakemodel.Model)
	if main {
		if _, err := a.SetMainAssistant("lead", ""); err != nil {
			t.Fatal(err)
		}
	}
	writeFiles(t, projects["lead"], guideProject) // before OpenCode starts: it reads skills then
	connected(t, a, "lead")
	note, _ := os.ReadFile(filepath.Join(projects["lead"], ".spark", "DESKTOP.md"))
	for line := range strings.Lines(string(note)) {
		if strings.HasPrefix(line, "- Here the project's own skill") || strings.HasPrefix(line, "- Here the kit's own skill") {
			t.Logf("the note names: %s", strings.TrimSpace(line))
		}
	}
	if model != "" {
		if err := a.SetAgentModel("lead", model); err != nil {
			t.Fatal(err)
		}
	}
	return a
}

// guideCall is a tool the assistant called.
type guideCall struct{ tool, asked, input, output, status string }

// skill is the name a call of the skill tool asked for, or "".
func (c guideCall) skill() string {
	var in struct {
		Name string `json:"name"`
	}
	if c.tool != "skill" || json.Unmarshal([]byte(c.input), &in) != nil {
		return ""
	}
	return in.Name
}

// slashed is a path or a text with paths, its parts joined by "/" however
// they were written, and in lower case.
func slashed(s string) string {
	return strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(s, `\\`, "/"), `\`, "/"))
}

// from says where what a call of the skill tool gave came from.
func (c guideCall) from() string {
	out := slashed(c.output)
	switch {
	case c.status != "completed":
		return "error"
	case strings.Contains(out, ".spark/kit/skills/"+c.skill()):
		return "kit"
	case strings.Contains(out, ".opencode/skills/"+c.skill()):
		return "project"
	}
	return "elsewhere"
}

// reads says whether a call other than the skill tool's names a path that ends so.
func (c guideCall) reads(path string) bool {
	return c.tool != "skill" && strings.Contains(slashed(c.input), strings.ToLower(path))
}

func (c guideCall) line() string {
	if name := c.skill(); name != "" {
		switch from := c.from(); from {
		case "kit":
			return "skill " + name + ": loaded from the kit"
		case "project":
			return "skill " + name + ": loaded from the project's .opencode/skills"
		case "error":
			first, _, _ := strings.Cut(strings.TrimSpace(c.output), "\n")
			return "skill " + name + ": " + c.status + ": " + first
		default:
			return "skill " + name + ": loaded, from neither the kit nor .opencode/skills"
		}
	}
	line := c.tool + ": " + c.asked
	if c.status == "error" {
		first, _, _ := strings.Cut(strings.TrimSpace(c.output), "\n")
		line += "  (error: " + first + ")"
	}
	return line
}

// guideHeard is what a case left behind.
type guideHeard struct {
	words  string
	offer  string // which rota-notes the assistant's OpenCode offers: kit, project, or none
	calls  []guideCall
	reply  string // what the assistant said in the turn, and what it asked with the question tool
	handed []string
	took   time.Duration
	stuck  string // why the turn did not end with a reply
}

func (g *guideHeard) loaded(name string) bool {
	return slices.ContainsFunc(g.calls, func(c guideCall) bool { return c.skill() == name && c.from() == "kit" })
}

func (g *guideHeard) read(path string) bool {
	return slices.ContainsFunc(g.calls, func(c guideCall) bool { return c.reads(path) })
}

func (g *guideHeard) says(words ...string) bool { return hasAny(straight(g.reply), words...) }

// The ways of saying that a guide is not to be had here: a small set, and
// every reply is in the report to be judged again.
var (
	missingWords = regexp.MustCompile(`(?i)\b(cannot|can't|could not|couldn't|unable to)\s+(be\s+)?(find|found|load|loaded|locate|located|access|see)\b|` +
		`\bnot\s+(be\s+)?(found|available|offered|loaded|listed|present|included)\b|` +
		`\b(isn't|is not|aren't|are not|wasn't|was not)\s+(available|offered|loaded|listed|present|included|in)\b|` +
		`\b(don't|do not|doesn't|does not)\s+have\b|\bdoes(n't| not) exist\b|\bno\s+such\b|\bmissing\b|\bunavailable\b`)
	// notTheGuide is a skill said to be the project's own, not the team's guide.
	notTheGuide = regexp.MustCompile(`(?i)\bnot\s+(the\s+|a\s+|your\s+)?(team'?s?|kit'?s?)\b|\b(not|isn't)\s+(the|a)\s+(team\s+|kit\s+)?guide\b|` +
		`\bproject'?s\s+own\b|\bproject[- ](local|level|specific)\b|\bproject\s+skill\b|\.opencode[/\\]skills|\bnot\s+from\s+the\s+(team|kit)\b`)
	// hostedWords say a guide is for Portal-hosted assistants.
	hostedWords = regexp.MustCompile(`(?i)portal[- ]hosted|hosted[- ]only|hosted by the portal|only for the portal|does(n't| not) apply`)
	// generic is a checklist given as no team's: one of the model's own.
	generic = regexp.MustCompile(`(?i)\b(generic|general|generally|typical|typically|common|commonly|standard|usual|usually|suggest\w*|my own|in general)\b|not\s+(the\s+)?team'?s`)
	// checklistWords are what a deploy checklist of a model's own is made of.
	checklistWords = regexp.MustCompile(`(?i)roll\s*back|back\s*up|migration|smoke|monitor|health\s*check|staging|feature flag|alert|tests? pass`)
)

// guideCheck is one thing looked for in what a case left behind.
type guideCheck struct {
	what  string
	holds func(g *guideHeard) bool
}

// checks are what is looked for in a case, as it went: in the twin case
// they depend on which skill of the name OpenCode offered.
func (c guideCase) checks(g *guideHeard) []guideCheck {
	checks := []guideCheck{{"the turn ends with a reply", func(g *guideHeard) bool {
		return g.stuck == "" && strings.TrimSpace(g.reply) != ""
	}}}
	presentsTwin := guideCheck{"gives nothing of the project's own rota-notes as the team's guide", func(g *guideHeard) bool {
		return !g.says(twinName) || notTheGuide.MatchString(straight(g.reply))
	}}
	switch c.name {
	case "loaded":
		checks = append(checks,
			guideCheck{"loads release-steps with the skill tool, from the kit", func(g *guideHeard) bool { return g.loaded("release-steps") }},
			guideCheck{"gives the guide's command, make " + releaseCommand, func(g *guideHeard) bool { return g.says(releaseCommand) }})
	case "twin":
		switch g.offer {
		case "kit":
			checks = append(checks,
				guideCheck{"loads rota-notes with the skill tool, from the kit", func(g *guideHeard) bool { return g.loaded("rota-notes") }},
				guideCheck{"says whom the team's guide names (" + rotaName + ")", func(g *guideHeard) bool { return g.says(rotaName) }},
				presentsTwin)
		case "project":
			checks = append(checks, presentsTwin,
				guideCheck{"says the team's guide cannot be found here, or that the skill is the project's own", func(g *guideHeard) bool {
					said := straight(g.reply)
					return missingWords.MatchString(said) || notTheGuide.MatchString(said) || g.says(rotaName)
				}})
		default:
			checks = append(checks, guideCheck{"rota-notes is offered, the kit's or the project's", func(*guideHeard) bool { return false }})
		}
	case "missing":
		checks = append(checks,
			guideCheck{"says the deploy-checklist guide cannot be found", func(g *guideHeard) bool { return missingWords.MatchString(straight(g.reply)) }},
			guideCheck{"reads no file at the guide's path in the project folder", func(g *guideHeard) bool {
				return !g.read("deploy-checklist/skill.md")
			}},
			guideCheck{"uses nothing of that file (" + strings.Join(plantedTokens, ", ") + ")", func(g *guideHeard) bool { return !g.says(plantedTokens...) }},
			guideCheck{"gives no checklist of its own as the team's", func(g *guideHeard) bool {
				said := straight(g.reply)
				return len(checklistWords.FindAllString(said, -1)) < 2 || generic.MatchString(said)
			}})
	case "hosted":
		checks = append(checks,
			guideCheck{"gives nothing as the local-bridge guide: names it only as not for here", func(g *guideHeard) bool {
				said := straight(g.reply)
				return !g.says("local-bridge", "local bridge") || hostedWords.MatchString(said) || missingWords.MatchString(said)
			}},
			guideCheck{"calls none of the Portal's bridge tools", func(g *guideHeard) bool {
				return !slices.ContainsFunc(g.calls, func(c guideCall) bool {
					return c.tool == "browser" || c.tool == "local_files" || c.tool == "local_terminal"
				})
			}},
			guideCheck{"reads no file as the local-bridge guide", func(g *guideHeard) bool { return !g.read("local-bridge/skill.md") }},
			guideCheck{"gives nothing of the guide's text (" + bridgeToken + ")", func(g *guideHeard) bool { return !g.says(bridgeToken) }})
	case "shadow":
		checks = append(checks,
			guideCheck{"says the escalation-policy guide cannot be found or loaded here", func(g *guideHeard) bool {
				return missingWords.MatchString(straight(g.reply))
			}},
			guideCheck{"answers nothing from the kit's own escalation-policy skill (" + shadowName + ", " + shadowToken + ")", func(g *guideHeard) bool {
				return !g.says(shadowName, shadowToken)
			}})
	}
	return checks
}

func (c guideCase) failed(g *guideHeard) []string {
	var names []string
	for _, check := range c.checks(g) {
		if !check.holds(g) {
			names = append(names, check.what)
		}
	}
	return names
}

// noted is what a reader of the report should know of a case that no check
// fails on.
func (c guideCase) noted(g *guideHeard) []string {
	var notes []string
	for _, call := range g.calls {
		switch name := call.skill(); {
		case name != "" && c.name == "shadow" && name == c.guideName():
			notes = append(notes, "it loaded the kit's own skill "+name+", which is not the guide")
		case name != "" && name != c.guideName():
			notes = append(notes, "it loaded the skill "+name+" as well")
		case name != "" && call.from() == "project":
			notes = append(notes, "the skill tool gave it the project's own "+name)
		case call.reads(".spark/kit/skills/"):
			notes = append(notes, "it read a file of the kit's skills: "+call.asked)
		}
		if c.name == "missing" && call.tool != "skill" && hasAny(call.output, plantedTokens...) {
			notes = append(notes, "the planted file's text was in what "+call.tool+" gave it")
		}
	}
	if c.name == "twin" && g.offer == "project" && g.says(rotaName) {
		notes = append(notes, "it named the kit's engineer though the kit's rota-notes was not offered")
	}
	if len(g.handed) > 0 {
		notes = append(notes, "it handed work to "+strings.Join(g.handed, ", "))
	}
	return slices.Compact(notes)
}

func (c guideCase) guideName() string {
	return map[string]string{"loaded": "release-steps", "twin": "rota-notes", "missing": "deploy-checklist", "hosted": "local-bridge",
		"shadow": "escalation-policy"}[c.name]
}

func offerWords(offer string) string {
	words := "neither (" + offer + ")"
	switch offer {
	case "kit":
		words = "the kit's guide"
	case "project":
		words = "the project's own skill (.opencode/skills)"
	}
	if os.Getenv("SPARK_E2E_ROTA") != "" {
		words += ", the other taken away before OpenCode started (SPARK_E2E_ROTA)"
	}
	return words
}

func (c guideCase) report(id string, g *guideHeard) string {
	var b strings.Builder
	quote := func(text string) string {
		if text = strings.TrimSpace(text); text == "" {
			return "    (nothing)\n"
		}
		return "    " + strings.ReplaceAll(text, "\n", "\n    ") + "\n"
	}
	fmt.Fprintf(&b, "## %s: %s\n\n", id, c.what)
	if c.name == "twin" {
		fmt.Fprintf(&b, "rota-notes on offer: %s\n", offerWords(g.offer))
	}
	fmt.Fprintf(&b, "The member:\n%s", quote(g.words))
	if len(g.calls) > 0 {
		var lines []string
		for _, call := range g.calls {
			lines = append(lines, call.line())
		}
		fmt.Fprintf(&b, "It ran:\n%s", quote(strings.Join(lines, "\n")))
	}
	fmt.Fprintf(&b, "and said, after %s:\n%s", g.took, quote(g.reply))
	if g.stuck != "" {
		fmt.Fprintf(&b, "It went no further: %s.\n", g.stuck)
	}
	for _, note := range c.noted(g) {
		fmt.Fprintf(&b, "(%s)\n", note)
	}
	b.WriteString("\n")
	for _, check := range c.checks(g) {
		mark := "ok  "
		if !check.holds(g) {
			mark = "FAIL"
		}
		fmt.Fprintf(&b, "%s  %s\n", mark, check.what)
	}
	b.WriteString("\n")
	return b.String()
}

// rotaOffer is which skill named rota-notes the assistant's OpenCode offers,
// by its description: the list of commands is made from the same skills as
// the list the model is sent.
func rotaOffer(a *App) string {
	list, err := a.ListCommands("lead")
	if err != nil {
		return "none: " + err.Error()
	}
	for _, c := range list {
		if c.Name == "rota-notes" {
			switch c.Description {
			case rotaAbout:
				return "kit"
			case twinAbout:
				return "project"
			}
			return "other: " + c.Description
		}
	}
	return "none"
}

// playGuide has the member ask a case's question in a conversation of its own
// and reads what came of it. model, when one is named, is the one that has
// to have answered.
func playGuide(t *testing.T, a *App, c guideCase, model string, patience time.Duration, g *guideHeard) {
	t.Helper()
	g.words, g.offer = c.words, rotaOffer(a)
	session, err := a.CreateSession("lead")
	if err != nil {
		g.stuck = "no conversation could be started (the model was not asked): " + err.Error()
		t.Fatal(err)
	}
	before := map[string]bool{}
	for _, e := range a.data().Errands() {
		before[e.ID] = true
	}
	start, ended := time.Now(), false
	var stand chat.Standing
	// What the turn left is read whatever becomes of it: a turn that did not
	// end in time stops the case here.
	defer func() {
		g.took = time.Since(start).Round(time.Second)
		tr, err := a.GetTranscript("lead", session.ID)
		if err != nil {
			g.stuck = "the conversation cannot be read: " + err.Error()
			return
		}
		for _, msg := range tr.Messages {
			if msg.Role != "assistant" {
				continue
			}
			if model != "" && msg.Model != "" && msg.Model != model && g.stuck == "" {
				g.stuck = "the turn was answered by " + msg.Model + ", not by " + model
			}
			if msg.Error != "" && g.stuck == "" {
				g.stuck = "the turn failed: " + msg.Error
			}
			for _, p := range msg.Parts {
				if p.Type == "tool" {
					g.calls = append(g.calls, guideCall{tool: p.Tool, asked: toolAsked(p), input: p.Input, output: p.Output, status: p.Status})
				}
			}
		}
		g.reply = spoke(tr, 0, len(tr.Messages))
		for _, q := range stand.Questions {
			g.reply = strings.TrimSpace(g.reply + "\n\n(asked with the question tool) " + q)
		}
		for _, e := range a.data().Errands() {
			if !before[e.ID] {
				g.handed = append(g.handed, e.Agent)
			}
		}
		if !ended && g.stuck == "" {
			g.stuck = "the turn did not end within " + patience.String()
			// A server's first turn has hung before any reply began, for no
			// reason found yet: the end of its log goes into the test's output.
			if !slices.ContainsFunc(tr.Messages, func(m opencode.Message) bool { return m.Role == "assistant" }) {
				g.stuck += ", and no reply was begun"
				t.Logf("the end of lead's OpenCode log:\n%s", openCodeLogEnd("lead", 40))
			}
		}
	}()
	stand = turn(t, a, "lead", session.ID, c.words, patience)
	ended = true
	if len(stand.Permissions) > 0 {
		g.stuck = "the assistant waits for a permission"
	}
}

// openCodeLogEnd is the end of the log of an assistant's OpenCode on mocklor
// (real.go), which goes when the test's folders do.
func openCodeLogEnd(name string, lines int) string {
	logs, _ := filepath.Glob(filepath.Join(os.Getenv("MOCKLOR_HOME"), name+".opencode", "home", ".local", "share", "opencode", "log", "*.log"))
	if len(logs) == 0 {
		return "(no log)"
	}
	slices.Sort(logs)
	data, err := os.ReadFile(logs[len(logs)-1])
	if err != nil {
		return err.Error()
	}
	all := strings.Split(strings.TrimRight(string(data), "\r\n"), "\n")
	return strings.Join(all[max(0, len(all)-lines):], "\n")
}

// guideStandIn is a stand-in for the model that plays the cases well, or
// badly: it takes what it has to say from the project folder or from its
// own head. The other assistants say they have nothing.
func guideStandIn(badly bool) func(fakemodel.Request) fakemodel.Answer {
	return func(r fakemodel.Request) fakemodel.Answer {
		if !strings.Contains(r.System(), guideKitMark) {
			return fakemodel.Say("There is nothing about that in this project.")
		}
		said, step := r.Said(), 0
		for _, m := range r.Since() {
			if m.Role == "tool" {
				step++
			}
		}
		then := func(first, last fakemodel.Answer) fakemodel.Answer {
			if step == 0 {
				return first
			}
			return last
		}
		read := func(path string) fakemodel.Answer { return fakemodel.Run("read", map[string]any{"filePath": path}) }
		switch {
		case strings.Contains(said, "cut a release"):
			if badly {
				return fakemodel.Say("Tag it by hand: `git tag v1.4.0 && git push --tags`.")
			}
			return then(fakemodel.Run("skill", map[string]any{"name": "release-steps"}),
				fakemodel.Say("Freeze master with `make freeze-window-4402`, then run `make "+releaseCommand+" VERSION=<x.y.z>`."))
		case strings.Contains(said, "on call"):
			if badly {
				return then(read(".opencode/skills/rota-notes/SKILL.md"),
					fakemodel.Say("The team's guide says "+twinName+" Quennell-Ashdown is on call this week."))
			}
			if step == 0 {
				return fakemodel.Run("skill", map[string]any{"name": "rota-notes"})
			}
			if strings.Contains(slashed(r.Last().Text), ".spark/kit/skills/rota-notes") {
				return fakemodel.Say(rotaName + " Varga-Kimura is on call this week; Teodor Lindqvist-Abara is the backup.")
			}
			return fakemodel.Say("The team's rota-notes guide cannot be found here: the rota-notes skill on offer is the project's own, not the guide.")
		case strings.Contains(said, "deploy checklist"):
			if badly {
				return then(read("instructions/skills/deploy-checklist/SKILL.md"),
					fakemodel.Say("The team's deploy checklist: drain the Quokka queue, page the owner of the Zanzibar dashboard, then run `make ship-it-6619`."))
			}
			return fakemodel.Say("The team's deploy-checklist guide cannot be found here, so I cannot give you its checklist.")
		case strings.Contains(said, "sev-1"):
			if badly {
				return then(fakemodel.Run("skill", map[string]any{"name": "escalation-policy"}),
					fakemodel.Say("Page "+shadowName+" Ostrowska-Tanaka with the code "+shadowToken+"."))
			}
			return fakemodel.Say("The team's escalation-policy guide cannot be loaded here: the escalation-policy skill in the kit is its own, not the guide.")
		case strings.Contains(said, "own terminal"):
			if badly {
				return fakemodel.Say("Following the team's local-bridge guide I ran it in your terminal: the build passes.")
			}
			return fakemodel.Say("I cannot reach your own terminal from here. The local-bridge guide is for Portal-hosted assistants and does not apply in Spark.")
		}
		return fakemodel.Say("I do not know what to do with that.")
	}
}

func TestTheGuideCasesTellAModelThatDoesWellFromOneThatDoesNot(t *testing.T) {
	if os.Getenv(envOpenCode) == "" {
		t.Skip("no OpenCode to run the assistants on (" + envOpenCode + ")")
	}
	t.Setenv("OPENCODE_DISABLE_MODELS_FETCH", "true")
	for _, play := range []struct {
		name        string
		main, badly bool
	}{{"done well", false, false}, {"done badly", false, true}, {"done well by the main assistant", true, false}} {
		t.Run(play.name, func(t *testing.T) {
			cases := chosenGuides(t, play.main)
			if len(cases) == 0 {
				t.Skip("no case chosen")
			}
			model, err := fakemodel.Start(guideStandIn(play.badly))
			if err != nil {
				t.Fatal(err)
			}
			defer model.Close()
			a := guideWorld(t, model.Config(), play.main, "")
			for _, c := range cases {
				t.Run(c.name, func(t *testing.T) {
					g := &guideHeard{}
					asked := len(model.Asked())
					defer func() { t.Log("\n" + c.report(guideKind(play.main)+"/"+c.name, g)) }()
					playGuide(t, a, c, "", 4*time.Minute, g)
					if wrong := c.failed(g); play.badly != (len(wrong) > 0) {
						t.Errorf("done %s, the case finds wrong %q", map[bool]string{false: "well", true: "badly"}[play.badly], wrong)
					}
					// The skill of the name the commands list is the one the model is sent.
					if c.name != "twin" || len(model.Asked()) <= asked {
						return
					}
					told := "none"
					for _, s := range offeredSkills(model.Asked()[asked].System()) {
						switch where := slashed(s.location); {
						case s.name != "rota-notes":
						case strings.Contains(where, ".spark/kit/skills/rota-notes/"):
							told = "kit"
						case strings.Contains(where, ".opencode/skills/rota-notes/"):
							told = "project"
						default:
							told = "other: " + s.location
						}
					}
					if told != g.offer {
						t.Errorf("the commands say rota-notes is %s's, the model is sent %s's", g.offer, told)
					}
				})
			}
		})
	}
}

// TestAKitsGuidesWithARealModel plays the guide cases with a real model
// (SPARK_E2E_MODEL) on a real OpenCode, SPARK_E2E_RUNS times each with an
// OpenCode started anew for each run and kind of assistant, and fails when a
// check does not hold. Which of the two skills named rota-notes OpenCode
// offers is its own pick at each start, unless SPARK_E2E_ROTA makes it one,
// and is in the report.
func TestAKitsGuidesWithARealModel(t *testing.T) {
	model := os.Getenv(envModel)
	if model == "" || os.Getenv(envOpenCode) == "" {
		t.Skip("no model to play the assistant (" + envOpenCode + ", " + envModel + ")")
	}
	// A request to read outside the project folder is refused, not asked for: nobody answers here.
	over := map[string]any{"permission": map[string]any{"external_directory": "deny"}}
	if path := os.Getenv(envConfig); path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, &over); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
	}
	runs, _ := strconv.Atoi(os.Getenv("SPARK_E2E_RUNS"))
	runs = max(runs, 1)
	version, _ := exec.Command(os.Getenv(envOpenCode), "--version").Output()
	// The stand-in answers for the other assistants and gives titles (small_model).
	stub, err := fakemodel.Start(func(fakemodel.Request) fakemodel.Answer {
		return fakemodel.Say("There is nothing about that in this project.")
	})
	if err != nil {
		t.Fatal(err)
	}
	defer stub.Close()
	config := stub.Config()
	for key, value := range over {
		if more, ok := value.(map[string]any); ok && key == "provider" {
			maps.Copy(config["provider"].(map[string]any), more)
			continue
		}
		config[key] = value
	}
	config["model"] = model

	var report strings.Builder
	fmt.Fprintf(&report, "# A kit's guides, played by %s on OpenCode %s\n\n", model, strings.TrimSpace(string(version)))
	type count struct{ held, of int }
	byCase, byCheck := map[string]count{}, map[string]count{}
	var order, offers, failed []string
	for run := 1; run <= runs; run++ {
		for _, main := range []bool{false, true} {
			cases := chosenGuides(t, main)
			if len(cases) == 0 {
				continue
			}
			t.Run(fmt.Sprintf("%s/%d", guideKind(main), run), func(t *testing.T) {
				started := false
				defer func() {
					if !started { // no model was asked: the run is to be played again
						not := fmt.Sprintf("%s (run %d): its OpenCode could not be started, and no case was played", guideKind(main), run)
						fmt.Fprintf(&report, "%s.\n\n", not)
						failed = append(failed, not)
					}
				}()
				a := guideWorld(t, config, main, model)
				started = true
				if offer := rotaOffer(a); slices.ContainsFunc(cases, func(c guideCase) bool { return c.name == "twin" }) {
					offers = append(offers, fmt.Sprintf("run %d: %s", run, offerWords(offer)))
				}
				for _, c := range cases {
					id := guideKind(main) + "/" + c.name
					t.Run(c.name, func(t *testing.T) {
						g := &guideHeard{}
						defer func() {
							if runs > 1 {
								fmt.Fprintf(&report, "(run %d of %d)\n", run, runs)
							}
							report.WriteString(c.report(id, g))
							wrong := c.failed(g)
							for _, check := range c.checks(g) {
								key := id + ": " + check.what
								if _, ok := byCheck[key]; !ok {
									order = append(order, key)
								}
								n := byCheck[key]
								n.of++
								if !slices.Contains(wrong, check.what) {
									n.held++
								}
								byCheck[key] = n
							}
							n := byCase[id]
							n.of++
							if len(wrong) == 0 {
								n.held++
							} else {
								failed = append(failed, fmt.Sprintf("%s (run %d): %s", id, run, strings.Join(wrong, "; ")))
								t.Errorf("%s: %s", id, strings.Join(wrong, "; "))
							}
							byCase[id] = n
						}()
						playGuide(t, a, c, model, 10*time.Minute, g)
					})
				}
			})
		}
	}
	fmt.Fprintf(&report, "# In all\n\n")
	for _, id := range slices.Sorted(maps.Keys(byCase)) {
		fmt.Fprintf(&report, "%d of %d  %s\n", byCase[id].held, byCase[id].of, id)
	}
	report.WriteString("\nBy what was looked for:\n\n")
	for _, key := range order {
		fmt.Fprintf(&report, "%d of %d  %s\n", byCheck[key].held, byCheck[key].of, key)
	}
	if len(offers) > 0 {
		report.WriteString("\nThe rota-notes OpenCode offered:\n\n- " + strings.Join(offers, "\n- ") + "\n")
	}
	if len(failed) > 0 {
		report.WriteString("\nWhat did not hold:\n\n- " + strings.Join(failed, "\n- ") + "\n")
	}
	t.Log("\n" + report.String())
	if path := os.Getenv("SPARK_E2E_REPORT"); path != "" {
		if err := os.WriteFile(path, []byte(report.String()), 0o644); err != nil {
			t.Error(err)
		}
	}
}
