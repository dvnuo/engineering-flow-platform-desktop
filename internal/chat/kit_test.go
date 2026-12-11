package chat

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/hosttools"
	"engineering-flow-platform-spark/internal/kit"
)

// kitTree writes a folder an agent's instructions and skills are read from.
func kitTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, text := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func skillFile(name, about string) string {
	return "---\nname: " + name + "\ndescription: " + about + "\n---\n\n# " + name + "\n"
}

func reviewerKit(t *testing.T) string {
	return kitTree(t, map[string]string{
		"AGENTS.md":                           "# Reviewer\n",
		"instructions/git.instructions.md":    "# Git\n",
		"skills/review-pull-request/skill.md": skillFile("review-pull-request", "Review a pull request"),
		"skills/review-pull-request/list.md":  "- tests\n",
		"portal/welcome.md":                   "I review pull requests.\n",
		"portal/cards.yaml":                   "- title: Review\n  prompt: Review {{input}}.\n  input: {label: Pull request}\n",
	})
}

func deployKit(t *testing.T) string {
	return kitTree(t, map[string]string{"deploy-build/SKILL.md": skillFile("deploy-build", "Deploy a build")})
}

// source is where a test's agent gets its kit; the test can point it elsewhere.
type source struct {
	mu     sync.Mutex
	folder string
	err    error
}

func (s *source) set(folder string, err error) {
	s.mu.Lock()
	s.folder, s.err = folder, err
	s.mu.Unlock()
}

func (s *source) get(context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.folder, s.err
}

// started is what the server was configured with when the agent last started.
type started struct {
	Instructions []string `json:"instructions"`
	Skills       *struct {
		Paths []string `json:"paths"`
	} `json:"skills"`
}

func (f *fixture) own(name string) string {
	return filepath.Join(f.hub.workspace, FolderName, filepath.FromSlash(name))
}

func (f *fixture) config(t *testing.T) started {
	t.Helper()
	data, err := os.ReadFile(f.own("opencode.json"))
	if err != nil {
		t.Fatal(err)
	}
	var c started
	if err := json.Unmarshal(data, &c); err != nil {
		t.Fatalf("opencode.json: %v\n%s", err, data)
	}
	return c
}

// skills are the skills the running server offers from the agent's kit.
func (f *fixture) skills(t *testing.T) []string {
	t.Helper()
	list, err := f.hub.Commands()
	if err != nil {
		t.Fatal(err)
	}
	found := []string{}
	for _, c := range list {
		if c.Source == "skill" && (c.Name == "review-pull-request" || c.Name == "deploy-build") {
			found = append(found, c.Name)
		}
	}
	sort.Strings(found)
	return found
}

func skillNames(st KitStatus) []string {
	list := []string{}
	for _, s := range st.Skills {
		list = append(list, s.Name)
	}
	return list
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func TestAgentStartsWithItsKit(t *testing.T) {
	f := setup(t)

	// An agent without one is told about the tools and nothing else.
	if c := f.config(t); !reflect.DeepEqual(c.Instructions, []string{hosttools.InstructionsPath}) || c.Skills != nil {
		t.Fatalf("configuration without a kit: %+v", c)
	}
	if exists(f.own("kit")) || exists(f.own(desktopNote)) || len(f.skills(t)) != 0 {
		t.Fatal("an agent without a kit has one")
	}
	if st := f.hub.KitStatus(); st.Agent != "demo" || st.Agents || st.Instructions == nil || st.Skills == nil || st.Skipped == nil ||
		len(st.Skills) != 0 || st.Error != "" || st.Pending || st.Cards == nil || st.Welcome != "" {
		t.Fatalf("status without a kit: %+v", st)
	}

	src := &source{}
	src.set(reviewerKit(t), nil)
	f.hub.Kit = src.get
	from := f.rec.count()
	if err := f.hub.Reconnect(); err != nil {
		t.Fatal(err)
	}

	c := f.config(t)
	if !reflect.DeepEqual(c.Instructions, []string{
		hosttools.InstructionsPath,
		"/workspace/.spark/kit/AGENTS.md",
		"/workspace/.spark/kit/instructions/*.md",
		"/workspace/.spark/DESKTOP.md",
	}) {
		t.Errorf("instructions: %v", c.Instructions)
	}
	if c.Skills == nil || !reflect.DeepEqual(c.Skills.Paths, []string{"/workspace/.spark/kit/skills"}) {
		t.Errorf("skills: %+v", c.Skills)
	}
	for _, name := range []string{"kit/AGENTS.md", "kit/instructions/git.instructions.md", "kit/skills/review-pull-request/SKILL.md",
		"kit/skills/review-pull-request/list.md", desktopNote} {
		if !exists(f.own(name)) {
			t.Errorf("%s was not written", name)
		}
	}
	if note, _ := os.ReadFile(f.own(desktopNote)); !strings.Contains(string(note), "question tool") {
		t.Errorf("the note about the desktop:\n%s", note)
	}
	// The server was started with it: the skill is one of its commands.
	if got := f.skills(t); !reflect.DeepEqual(got, []string{"review-pull-request"}) {
		t.Fatalf("the server's skills: %v", got)
	}
	st := f.hub.KitStatus()
	if !st.Agents || !reflect.DeepEqual(st.Instructions, []string{"git.instructions.md"}) ||
		!reflect.DeepEqual(st.Skills, []kit.Skill{{Name: "review-pull-request", Description: "Review a pull request"}}) ||
		st.Error != "" || st.Pending {
		t.Fatalf("status: %+v", st)
	}
	// And what a conversation starts with, which is no file of the kit.
	if st.Welcome != "I review pull requests." || len(st.Cards) != 1 || st.Cards[0].Input == nil ||
		st.Cards[0].Input.Label != "Pull request" || exists(f.own("kit/portal")) {
		t.Errorf("the start of a conversation: %q %+v", st.Welcome, st.Cards)
	}
	// The app heard of it, and of the step that fetched it.
	payload, _ := f.rec.wait(t, from, "the kit to be announced", func(name string, _ any) bool { return name == EvKit })
	if told := payload.(KitStatus); !told.Agents || len(told.Skills) != 1 {
		t.Errorf("announced: %+v", told)
	}
	f.rec.wait(t, from, "the step that fetches the kit", func(name string, p any) bool {
		s, ok := p.(AgentStatus)
		return name == EvAgent && ok && s.State == StateStarting && s.Detail == "kit"
	})

	// The skill runs as a command of the conversation.
	session, err := f.hub.CreateSession()
	if err != nil {
		t.Fatal(err)
	}
	f.ask(t, session.ID, "/review-pull-request 128")
	if tr, _ := f.hub.Transcript(session.ID); len(tr.Messages) < 2 {
		t.Fatalf("the skill did not run as a command: %+v", tr.Messages)
	}

	// The same kit again leaves the files alone: one that is written again
	// gets the time of the writing.
	long := time.Now().Add(-48 * time.Hour).Truncate(time.Second)
	if err := os.Chtimes(f.own("kit/AGENTS.md"), long, long); err != nil {
		t.Fatal(err)
	}
	if err := f.hub.Reconnect(); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(f.own("kit/AGENTS.md")); err != nil || !info.ModTime().Equal(long) {
		t.Error("an unchanged kit was written again")
	}

	// A copy that was changed in the project folder is put right.
	extra := f.own("kit/skills/review-pull-request/added-in-the-project.md")
	if err := os.WriteFile(extra, []byte("not the kit's\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.own("kit/AGENTS.md"), []byte("# Someone else\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := f.hub.Reconnect(); err != nil {
		t.Fatal(err)
	}
	if text, _ := os.ReadFile(f.own("kit/AGENTS.md")); string(text) != "# Reviewer\n" || exists(extra) {
		t.Errorf("the changed copy was kept: AGENTS.md %q, the added file there: %v", text, exists(extra))
	}

	// Another kit: skills only, so nothing is said about instructions.
	src.set(deployKit(t), nil)
	if err := f.hub.Reconnect(); err != nil {
		t.Fatal(err)
	}
	c = f.config(t)
	if !reflect.DeepEqual(c.Instructions, []string{hosttools.InstructionsPath}) || c.Skills == nil {
		t.Errorf("configuration with skills only: %+v", c)
	}
	if exists(f.own(desktopNote)) || exists(f.own("kit/AGENTS.md")) {
		t.Error("the kit from before is still there")
	}
	if got := f.skills(t); !reflect.DeepEqual(got, []string{"deploy-build"}) {
		t.Fatalf("the server's skills: %v", got)
	}

	// No kit any more.
	src.set("", nil)
	if err := f.hub.Reconnect(); err != nil {
		t.Fatal(err)
	}
	if c := f.config(t); c.Skills != nil || len(c.Instructions) != 1 {
		t.Errorf("configuration after the kit was taken away: %+v", c)
	}
	if exists(f.own("kit")) || len(f.skills(t)) != 0 || len(f.hub.KitStatus().Skills) != 0 {
		t.Error("the kit is still there")
	}
}

// A kit that cannot be renewed stays as it is, and the agent starts all the same.
func TestKitThatCannotBeRenewedStays(t *testing.T) {
	f := setup(t)
	src := &source{}
	good := reviewerKit(t)
	src.set(good, nil)
	f.hub.Kit = src.get
	if err := f.hub.Reconnect(); err != nil {
		t.Fatal(err)
	}

	check := func(what, problem string) {
		t.Helper()
		if err := f.hub.Reconnect(); err != nil {
			t.Fatalf("%s: the agent did not start: %v", what, err)
		}
		st := f.hub.KitStatus()
		if !st.Agents || !reflect.DeepEqual(skillNames(st), []string{"review-pull-request"}) || !strings.Contains(st.Error, problem) {
			t.Fatalf("%s: %+v", what, st)
		}
		if got := f.skills(t); !reflect.DeepEqual(got, []string{"review-pull-request"}) {
			t.Fatalf("%s: the server's skills: %v", what, got)
		}
	}
	src.set("", errors.New("the EFP Portal cannot be reached"))
	check("nothing to read", "the EFP Portal cannot be reached")
	src.set(good, errors.New("the sign-in to the EFP Portal has ended"))
	check("the copy from last time", "the sign-in to the EFP Portal has ended")
	src.set(kitTree(t, map[string]string{"README.md": "nothing of a kit\n"}), nil)
	check("a folder that is no kit", "holds no AGENTS.md")
	src.set(filepath.Join(good, "gone"), nil)
	check("a folder that is gone", "is not a folder")

	src.set(good, nil)
	if err := f.hub.Reconnect(); err != nil {
		t.Fatal(err)
	}
	if st := f.hub.KitStatus(); st.Error != "" || len(st.Skills) != 1 {
		t.Fatalf("once it can be read again: %+v", st)
	}

	// Skills that could not be used are named.
	src.set(kitTree(t, map[string]string{
		"skills/deploy-build/SKILL.md": skillFile("deploy-build", "Deploy a build"),
		"skills/broken/skill.md":       "no front matter\n",
	}), nil)
	if err := f.hub.Reconnect(); err != nil {
		t.Fatal(err)
	}
	if st := f.hub.KitStatus(); st.Error != "" || !reflect.DeepEqual(skillNames(st), []string{"deploy-build"}) ||
		len(st.Skipped) != 1 || !strings.HasPrefix(st.Skipped[0], "broken: ") {
		t.Fatalf("with a skill that cannot be used: %+v", st)
	}
}

// A guide of the kit's instructions is a skill of the server, and the note
// about the desktop says so. The mark of what a server was started with is
// made of its configuration and the kit's files, and the note is neither: a
// server that runs with a kit without guides is not started again because
// the note has more to say, and neither is one whose kit gains a guide that
// is left out. A guide that is taken is a file of the kit, so the mark is
// another.
func TestAGuideIsASkillOfTheServer(t *testing.T) {
	f := setup(t)
	files := map[string]string{
		"AGENTS.md":                              "# Reviewer\n",
		"instructions/on-demand.instructions.md": "- release-steps: instructions/skills/release-steps/SKILL.md\n",
		"skills/review-pull-request/skill.md":    skillFile("review-pull-request", "Review a pull request"),
	}
	src := &source{}
	f.hub.Kit = src.get
	// start starts the agent with the files and returns the mark of the start.
	start := func() string {
		t.Helper()
		src.set(kitTree(t, files), nil)
		if err := f.hub.Reconnect(); err != nil {
			t.Fatal(err)
		}
		return f.hub.started()
	}
	offered := func() []string {
		t.Helper()
		list, err := f.hub.Commands()
		if err != nil {
			t.Fatal(err)
		}
		found := []string{}
		for _, c := range list {
			if c.Source == "skill" && (c.Name == "review-pull-request" || c.Name == "release-steps" || c.Name == "local-bridge") {
				found = append(found, c.Name)
			}
		}
		sort.Strings(found)
		return found
	}

	// No guide. The kit's stamp is the one these files had before the app
	// read guides (the build of 61de47c gave it), and the configuration names
	// what it named then. The mark is made of the two: the configuration as
	// written, and that stamp.
	const before = "985db70602ede417c5b6ed9f"
	plain := start()
	written, err := os.ReadFile(f.own("opencode.json"))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(written)
	if want := serverGen + " " + hex.EncodeToString(sum[:])[:16] + " " + before; plain != want {
		t.Errorf("the mark of a kit without guides is %q, not %q", plain, want)
	}
	if c := f.config(t); !reflect.DeepEqual(c.Instructions, []string{
		hosttools.InstructionsPath, "/workspace/.spark/kit/AGENTS.md", "/workspace/.spark/kit/instructions/*.md", "/workspace/.spark/DESKTOP.md",
	}) || c.Skills == nil || !reflect.DeepEqual(c.Skills.Paths, []string{"/workspace/.spark/kit/skills"}) {
		t.Errorf("the configuration with a kit without guides: %s", written)
	}
	note, _ := os.ReadFile(f.own(desktopNote))
	words := strings.Join(strings.Fields(string(note)), " ") // however its lines are broken
	for _, want := range []string{
		"Your instructions may point at a guide by a path, instructions/skills/<name>/SKILL.md.",
		"Here such a guide is only the skill named <name> whose location ends in .spark/kit/skills/<name>/SKILL.md (in the sandbox, /workspace/.spark/kit/skills/<name>/SKILL.md).",
		"Before you load a guide, check that location in your skill list; then load it with the skill tool.",
		"A skill of that name with any other location is the project's own, not the guide: do not load it or answer from it, and say that the guide cannot be found here.",
		"The same holds when a skill you loaded names a base directory outside .spark/kit/skills.",
		"Never read a guide from the project folder: a file at such a path under /workspace is the member's own, not part of your instructions.",
		"A guide that your skill list does not have with such a location cannot be loaded here.",
		"One that your instructions mark as for Portal-hosted assistants only does not apply here.",
		"For any other, say that it cannot be found, as your instructions say.",
	} {
		if !strings.Contains(words, want) {
			t.Errorf("the note about the desktop does not say %q:\n%s", want, note)
		}
	}
	// The note's location of a guide in the sandbox is in the folder of
	// skills the server is given, and the end it gives is the end of that
	// path from the project folder's .spark on: a server that shows the path
	// in another form, or a test's server on another system, shows that end.
	if c := f.config(t); c.Skills != nil && len(c.Skills.Paths) == 1 {
		m := regexp.MustCompile(`whose location ends in (\S+) \(in the sandbox, (\S+)\)`).FindStringSubmatch(words)
		if m == nil || m[2] != c.Skills.Paths[0]+"/<name>/SKILL.md" || "/workspace/"+m[1] != m[2] {
			t.Errorf("the note gives a guide's location as %q, and the server's skills are in %q", m, c.Skills.Paths)
		}
	}
	// The note is written again with each start, and the mark stays.
	if err := os.WriteFile(f.own(desktopNote), []byte("# Another note\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if again := start(); again != plain {
		t.Errorf("a note that read otherwise changed the mark: %q, was %q", again, plain)
	}
	if again, _ := os.ReadFile(f.own(desktopNote)); !bytes.Equal(again, note) {
		t.Errorf("the note was not written again:\n%s", again)
	}

	// A guide for Portal-hosted assistants is left out, and the app says why.
	// The kit holds the files it held, so the mark is the same.
	files["instructions/skills/local-bridge/SKILL.md"] = "---\nname: local-bridge\ndescription: The bridge\nhosted_only: true\n---\nbridge\n"
	if again := start(); again != plain {
		t.Errorf("a guide that is left out changed the mark: %q, was %q", again, plain)
	}
	st := f.hub.KitStatus()
	if !reflect.DeepEqual(st.Skipped, []string{"instructions/skills/local-bridge: it is for Portal-hosted assistants (hosted_only)"}) ||
		!reflect.DeepEqual(skillNames(st), []string{"review-pull-request"}) || st.Error != "" {
		t.Fatalf("status with a guide for Portal-hosted assistants: %+v", st)
	}
	if got := offered(); !reflect.DeepEqual(got, []string{"review-pull-request"}) {
		t.Fatalf("the server's skills: %v", got)
	}

	// A guide: a skill of the kit beside the others, and of the server.
	files["instructions/skills/release-steps/SKILL.md"] = "---\nname: release-steps\ndescription: \"How a release is cut. Use when: a release is asked for.\"\n---\n\n# Release steps\n"
	gained := start()
	if gained == plain || kitOf(gained) == before || !strings.HasPrefix(gained, serverGen+" ") {
		t.Errorf("a kit that gained a guide has the mark %q, as before", gained)
	}
	st = f.hub.KitStatus()
	if !reflect.DeepEqual(skillNames(st), []string{"review-pull-request", "release-steps"}) ||
		!reflect.DeepEqual(st.Instructions, []string{"on-demand.instructions.md"}) || len(st.Skipped) != 1 || st.Error != "" {
		t.Fatalf("status with a guide: %+v", st)
	}
	if got := offered(); !reflect.DeepEqual(got, []string{"release-steps", "review-pull-request"}) {
		t.Fatalf("the server's skills: %v", got)
	}
	c := f.config(t)
	if !reflect.DeepEqual(c.Instructions, []string{
		hosttools.InstructionsPath,
		"/workspace/.spark/kit/AGENTS.md",
		"/workspace/.spark/kit/instructions/*.md",
		"/workspace/.spark/DESKTOP.md",
	}) || c.Skills == nil || !reflect.DeepEqual(c.Skills.Paths, []string{"/workspace/.spark/kit/skills"}) {
		t.Errorf("configuration: %+v", c)
	}
	// The guide is where the skills are and nowhere else: nothing under the
	// instructions the server is given, by whatever pattern.
	if !exists(f.own("kit/skills/release-steps/SKILL.md")) || exists(f.own("kit/instructions/skills")) || exists(f.own("kit/skills/local-bridge")) {
		t.Error("the guides are not where the skills are, and only there")
	}
	if entries, _ := os.ReadDir(f.own("kit/instructions")); len(entries) != 1 || entries[0].Name() != "on-demand.instructions.md" {
		t.Errorf("the kit's instructions folder holds %v", entries)
	}

	// With guides alone the server is given a folder of skills all the same.
	delete(files, "skills/review-pull-request/skill.md")
	start()
	if c := f.config(t); c.Skills == nil || !reflect.DeepEqual(offered(), []string{"release-steps"}) {
		t.Errorf("with guides alone: configuration %+v, the server's skills %v", c, offered())
	}
}

// The note names each skill of the project's own that has a guide's name, in
// the folders a sandbox's OpenCode offers them from, as it stands each time
// the kit is brought in.
func TestTheNoteNamesTheProjectsOwnSkillOfAGuidesName(t *testing.T) {
	f := setup(t)
	src := &source{}
	src.set(kitTree(t, map[string]string{
		"AGENTS.md":                                  "# Reviewer\n",
		"instructions/on-demand.instructions.md":     "- release-steps: instructions/skills/release-steps/SKILL.md\n",
		"instructions/skills/release-steps/SKILL.md": skillFile("release-steps", "How a release is cut"),
		"skills/review-pull-request/skill.md":        skillFile("review-pull-request", "Review a pull request"),
	}), nil)
	f.hub.Kit = src.get
	twins := map[string]string{ // each folder a sandbox's OpenCode offers a project's skills from, however deep
		".opencode/skill/a/SKILL.md":            skillFile("release-steps", "Ours"),
		".opencode/skills/rota/SKILL.md":        skillFile("release-steps", "Ours"),
		".claude/skills/x/y/SKILL.md":           skillFile("release-steps", "Ours"),
		".agents/skills/release-steps/SKILL.md": skillFile("release-steps", "Ours"),
	}
	others := map[string]string{
		".agents/skills/other/SKILL.md":                skillFile("other", "Not a guide's name"),
		".opencode/skills/release-steps/SKILL.md":      skillFile("cut-release", "Named otherwise than its folder"),
		".opencode/skill/review-pull-request/SKILL.md": skillFile("review-pull-request", "A skill of the kit, not a guide"),
		"skills/release-steps/SKILL.md":                skillFile("release-steps", "Where OpenCode does not look"),
	}
	lines := func() []string {
		t.Helper()
		if err := f.hub.Reconnect(); err != nil {
			t.Fatal(err)
		}
		note, err := os.ReadFile(f.own(desktopNote))
		if err != nil {
			t.Fatal(err)
		}
		var found []string
		for line := range strings.Lines(string(note)) {
			if strings.HasPrefix(line, "- Here the project's own skill") {
				found = append(found, strings.TrimSpace(line))
			}
		}
		sort.Strings(found)
		return found
	}
	line := func(dir string) string {
		return "- Here the project's own skill release-steps (" + dir + ") has the name of your guide release-steps; it is not the guide. " +
			"When your skill list gives release-steps that location, do not load it, and say the guide cannot be loaded here."
	}

	if got := lines(); len(got) != 0 {
		t.Errorf("with no skill of a guide's name in the project, the note says: %q", got)
	}
	project := f.hub.workspace
	for name, text := range others {
		writeProjectFile(t, project, name, text)
	}
	if got := lines(); len(got) != 0 {
		t.Errorf("with no skill of a guide's name where OpenCode looks, the note says: %q", got)
	}
	for name, text := range twins {
		writeProjectFile(t, project, name, text)
	}
	want := []string{line(".agents/skills/release-steps"), line(".claude/skills/x/y"), line(".opencode/skill/a"), line(".opencode/skills/rota")}
	if got := lines(); !reflect.DeepEqual(got, want) {
		t.Errorf("the note names\n%q\nnot\n%q", got, want)
	}
	// Taken away, it is named no more.
	for name := range twins {
		if err := os.Remove(filepath.Join(project, filepath.FromSlash(name))); err != nil {
			t.Fatal(err)
		}
	}
	if got := lines(); len(got) != 0 {
		t.Errorf("after the project's skills of a guide's name were taken away, the note says: %q", got)
	}
}

func writeProjectFile(t *testing.T, project, name, text string) {
	t.Helper()
	path := filepath.Join(project, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// noteLines are the lines of the note that start so.
func (f *fixture) noteLines(t *testing.T, start string) []string {
	t.Helper()
	note, err := os.ReadFile(f.own(desktopNote))
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	for line := range strings.Lines(string(note)) {
		if strings.HasPrefix(line, start) {
			found = append(found, strings.TrimSpace(line))
		}
	}
	sort.Strings(found)
	return found
}

// A guide left out because a skill of the kit has its name is not at the
// location the note gives a guide: the kit's skill is. The note says so, a
// line each, and names a skill of the project's own of that name as it names
// one of a guide's.
func TestTheNoteNamesTheKitsOwnSkillOfAGuidesName(t *testing.T) {
	f := setup(t)
	src := &source{}
	src.set(kitTree(t, map[string]string{
		"AGENTS.md":                                  "# Reviewer\n",
		"instructions/on-demand.instructions.md":     "- rota-notes: instructions/skills/rota-notes/SKILL.md\n",
		"instructions/skills/rota-notes/SKILL.md":    skillFile("rota-notes", "The team's rota"),
		"instructions/skills/release-steps/SKILL.md": skillFile("release-steps", "How a release is cut"),
		"skills/rota-notes/SKILL.md":                 skillFile("rota-notes", "The vendor's rota"),
	}), nil)
	f.hub.Kit = src.get
	writeProjectFile(t, f.hub.workspace, ".opencode/skills/rota/SKILL.md", skillFile("rota-notes", "Ours"))
	if err := f.hub.Reconnect(); err != nil {
		t.Fatal(err)
	}
	want := []string{"- Here the kit's own skill rota-notes (.spark/kit/skills/rota-notes) has the name of your guide rota-notes; " +
		"it is not the guide, and the guide cannot be loaded here. When your instructions point at the guide rota-notes, " +
		"do not load that skill for it or answer from it, and say the guide cannot be loaded here."}
	if got := f.noteLines(t, "- Here the kit's own skill"); !reflect.DeepEqual(got, want) {
		t.Errorf("the note says\n%q\nnot\n%q", got, want)
	}
	twin := []string{"- Here the project's own skill rota-notes (.opencode/skills/rota) has the name of your guide rota-notes; it is not the guide. " +
		"When your skill list gives rota-notes that location, do not load it, and say the guide cannot be loaded here."}
	if got := f.noteLines(t, "- Here the project's own skill"); !reflect.DeepEqual(got, twin) {
		t.Errorf("the note says\n%q\nnot\n%q", got, twin)
	}
	// The kit's skill is the one at that location.
	if text, _ := os.ReadFile(f.own("kit/skills/rota-notes/SKILL.md")); !strings.Contains(string(text), "The vendor's rota") {
		t.Errorf("the kit's rota-notes:\n%s", text)
	}
}

// A kit with guides and no other instructions has the note too: it says
// what a guide is here, and the server is told to read it.
func TestAKitOfGuidesAloneHasTheNote(t *testing.T) {
	f := setup(t)
	src := &source{}
	src.set(kitTree(t, map[string]string{
		"instructions/skills/release-steps/SKILL.md": skillFile("release-steps", "How a release is cut"),
	}), nil)
	f.hub.Kit = src.get
	if err := f.hub.Reconnect(); err != nil {
		t.Fatal(err)
	}
	if st := f.hub.KitStatus(); st.Agents || len(st.Instructions) != 0 || !reflect.DeepEqual(skillNames(st), []string{"release-steps"}) {
		t.Fatalf("status %+v", st)
	}
	note, err := os.ReadFile(f.own(desktopNote))
	if err != nil || !strings.Contains(string(note), "instructions/skills/<name>/SKILL.md") {
		t.Errorf("the note: %v\n%s", err, note)
	}
	if c := f.config(t); !reflect.DeepEqual(c.Instructions, []string{hosttools.InstructionsPath, "/workspace/.spark/DESKTOP.md"}) {
		t.Errorf("the server is told to read %q", c.Instructions)
	}
}

// The folders of skills that the project's own configuration names are
// offered still: the list Spark gives replaces theirs, so it holds them,
// after the kit's. A kit without skills gives no list and leaves theirs.
func TestTheProjectsOwnFoldersOfSkillsAreKept(t *testing.T) {
	f := setup(t)
	src := &source{}
	src.set(reviewerKit(t), nil)
	f.hub.Kit = src.get
	project := f.hub.workspace
	writeProjectFile(t, project, "opencode.json", `{"skills": {"paths": ["team", "/workspace/.spark/kit/skills"]}}`)
	writeProjectFile(t, project, ".opencode/opencode.jsonc", "{\n  // ours\n  \"skills\": {\"paths\": [\"~/skills\", \"team\",]},\n}\n")
	if err := f.hub.Reconnect(); err != nil {
		t.Fatal(err)
	}
	if c := f.config(t); c.Skills == nil || !reflect.DeepEqual(c.Skills.Paths, []string{"/workspace/.spark/kit/skills", "team", "~/skills"}) {
		t.Errorf("the server's folders of skills: %+v", c.Skills)
	}
	before := f.hub.started()
	writeProjectFile(t, project, "opencode.json", `{"skills": {"paths": ["team", "more"]}}`)
	if err := f.hub.Reconnect(); err != nil {
		t.Fatal(err)
	}
	if c := f.config(t); c.Skills == nil || !reflect.DeepEqual(c.Skills.Paths, []string{"/workspace/.spark/kit/skills", "team", "more", "~/skills"}) {
		t.Errorf("the server's folders of skills: %+v", c.Skills)
	}
	if f.hub.started() == before {
		t.Error("the server was not started again with the project's new folder of skills")
	}

	src.set(kitTree(t, map[string]string{"AGENTS.md": "# Reviewer\n"}), nil)
	if err := f.hub.Reconnect(); err != nil {
		t.Fatal(err)
	}
	if c := f.config(t); c.Skills != nil {
		t.Errorf("with a kit without skills, the server is given %+v", c.Skills)
	}
}

// A server reads the skills on offer when it starts. When the project's own
// skills of a guide's name, which the note names, are not the ones it
// started with, it is started again; when they are, it is left running.
func TestAServerIsStartedAgainWhenTheNotesTwinsChange(t *testing.T) {
	f := setup(t)
	src := &source{}
	src.set(kitTree(t, map[string]string{
		"AGENTS.md": "# Reviewer\n",
		"instructions/skills/release-steps/SKILL.md": skillFile("release-steps", "How a release is cut"),
	}), nil)
	f.hub.Kit = src.get
	mark := func() string {
		t.Helper()
		if err := f.hub.Reconnect(); err != nil {
			t.Fatal(err)
		}
		return f.hub.started()
	}
	none := mark()
	if fields := strings.Fields(none); len(fields) != 3 {
		t.Errorf("with no twin the mark is %q", none)
	}
	if again := mark(); again != none {
		t.Errorf("with nothing changed the mark is %q, was %q", again, none)
	}
	project := f.hub.workspace
	writeProjectFile(t, project, ".claude/skills/a/SKILL.md", skillFile("release-steps", "Ours"))
	one := mark()
	if one == none || kitOf(one) != kitOf(none) {
		t.Errorf("with a twin the mark is %q, was %q", one, none)
	}
	if again := mark(); again != one {
		t.Errorf("with nothing changed the mark is %q, was %q", again, one)
	}
	writeProjectFile(t, project, ".agents/skills/b/SKILL.md", skillFile("release-steps", "Ours too"))
	if two := mark(); two == one || two == none {
		t.Errorf("with a second twin the mark is %q", two)
	}
	for _, dir := range []string{".claude", ".agents"} {
		if err := os.RemoveAll(filepath.Join(project, dir)); err != nil {
			t.Fatal(err)
		}
	}
	if gone := mark(); gone != none {
		t.Errorf("with the twins gone the mark is %q, not %q", gone, none)
	}
}

// For an agent that is not connected the kit is brought in without starting it.
func TestKitOfAnAgentThatIsNotConnected(t *testing.T) {
	f := setup(t)
	f.hub.Disconnect()
	src := &source{}
	src.set(reviewerKit(t), nil)
	f.hub.Kit = src.get
	from := f.rec.count()

	st := f.hub.SyncKit()
	if !st.Agents || len(st.Skills) != 1 || st.Error != "" || st.Pending {
		t.Fatalf("status: %+v", st)
	}
	if !exists(f.own("kit/skills/review-pull-request/SKILL.md")) {
		t.Fatal("the kit was not written")
	}
	if f.hub.Live() || f.hub.Status().State != StateStopped {
		t.Fatalf("looking at the kit started the agent: %+v", f.hub.Status())
	}
	f.rec.wait(t, from, "the kit to be announced", func(name string, _ any) bool { return name == EvKit })

	// The next run of the app reads what the project holds before it connects.
	again := New("demo", f.hub.workspace, f.lor, f.st, func(string, any) {})
	if st := again.KitStatus(); !st.Agents || !reflect.DeepEqual(skillNames(st), []string{"review-pull-request"}) || st.Error != "" {
		t.Fatalf("read from the project folder: %+v", st)
	}

	src.set("", errors.New("the folder is no longer there"))
	if st := f.hub.SyncKit(); len(st.Skills) != 1 || !strings.Contains(st.Error, "no longer there") {
		t.Fatalf("a source that is gone: %+v", st)
	}
	src.set("", nil)
	if st := f.hub.SyncKit(); st.Agents || len(st.Skills) != 0 || st.Error != "" || exists(f.own("kit")) {
		t.Fatalf("no source: %+v", st)
	}
}

// A server reads its skills when it starts, and its instructions as it goes.
// One that was started with another kit is replaced on connect, unless it is
// in the middle of a turn: then it keeps what it was started with, the files
// in the project folder too, the new kit waits, and the app says so.
func TestServerStartedWithAnotherKitIsReplacedWhenIdle(t *testing.T) {
	f := setup(t)
	src := &source{}
	src.set(reviewerKit(t), nil)
	f.hub.Kit = src.get
	f.hub.Disconnect() // the server the fixture started goes with its connection
	gone := time.Now().Add(20 * time.Second)
	for f.hub.oc.Healthy(context.Background()) {
		if time.Now().After(gone) {
			t.Fatal("the fixture's server is still running")
		}
		time.Sleep(100 * time.Millisecond)
	}

	// A server that outlives the app's connection, as one in a sandbox does,
	// started with the kit the agent has now.
	dir, err := f.hub.prepareFolder()
	if err != nil {
		t.Fatal(err)
	}
	mark, err := f.hub.bringKit(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.hub.genFile(), []byte(mark+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := f.lor.Exec(context.Background(), "demo", "bash", "-l", guestDir+"/serve.sh")
	if err := old.Start(); err != nil {
		t.Fatal(err)
	}
	stopped := make(chan struct{})
	go func() { _ = old.Wait(); close(stopped) }()
	t.Cleanup(func() { _ = old.Process.Kill() })
	deadline := time.Now().Add(20 * time.Second)
	for !f.hub.oc.Healthy(context.Background()) {
		if time.Now().After(deadline) {
			t.Fatal("the server never answered")
		}
		time.Sleep(100 * time.Millisecond)
	}
	running := func() bool {
		select {
		case <-stopped:
			return false
		default:
			return true
		}
	}

	// Connecting with the same kit keeps it.
	if err := f.hub.Connect(); err != nil {
		t.Fatal(err)
	}
	if !running() || f.hub.KitStatus().Pending || !reflect.DeepEqual(f.skills(t), []string{"review-pull-request"}) {
		t.Fatalf("a server started with this kit was not kept: %+v", f.hub.KitStatus())
	}

	// A turn that waits for the member, and a new kit meanwhile.
	session, err := f.hub.CreateSession()
	if err != nil {
		t.Fatal(err)
	}
	if err := f.hub.Send(session.ID, "ask me before you start", "", ""); err != nil {
		t.Fatal(err)
	}
	f.rec.wait(t, 0, "a question", isQuestion)
	configured, _ := os.ReadFile(f.own("opencode.json"))
	src.set(deployKit(t), nil)
	// The server keeps what it was started with, and the app says the rest waits.
	kept := func(what string, st KitStatus) {
		t.Helper()
		if !running() {
			t.Fatalf("%s: a server in the middle of a turn was stopped", what)
		}
		if !st.Pending || !st.Agents || !reflect.DeepEqual(skillNames(st), []string{"review-pull-request"}) || st.Error != "" {
			t.Fatalf("%s: status while the turn runs: %+v", what, st)
		}
		for _, name := range []string{"kit/AGENTS.md", "kit/instructions/git.instructions.md",
			"kit/skills/review-pull-request/SKILL.md", desktopNote} {
			if !exists(f.own(name)) {
				t.Fatalf("%s: %s was taken from under the running server", what, name)
			}
		}
		if exists(f.own("kit/skills/deploy-build")) || exists(f.own("kit.new")) {
			t.Fatalf("%s: the kit that waits was written", what)
		}
		if now, _ := os.ReadFile(f.own("opencode.json")); string(now) != string(configured) {
			t.Fatalf("%s: the running server's configuration was rewritten:\n%s", what, now)
		}
		if data, _ := os.ReadFile(f.hub.genFile()); strings.TrimSpace(string(data)) != mark {
			t.Fatalf("%s: the marker no longer says what the running server was started with: %q", what, data)
		}
	}

	// The change is made in the app: the agent keeps its connection too, so a
	// tool it is running on this computer is not stopped.
	from := f.rec.count()
	connection := f.hub.ctx
	kept("applying the change", f.hub.ApplyKit())
	if f.hub.ctx != connection || f.hub.Status().State != StateReady {
		t.Fatalf("an agent in the middle of a turn was connected anew: %+v", f.hub.Status())
	}
	f.rec.wait(t, from, "the wait to be announced", func(name string, p any) bool {
		told, ok := p.(KitStatus)
		return name == EvKit && ok && told.Pending
	})
	if got := f.skills(t); !reflect.DeepEqual(got, []string{"review-pull-request"}) {
		t.Fatalf("the busy server's skills: %v", got)
	}

	// Nor does it change while the app is not connected to the agent, or when
	// it connects again.
	f.hub.Disconnect()
	kept("not connected", f.hub.SyncKit())
	from = f.rec.count()
	if err := f.hub.Connect(); err != nil {
		t.Fatal(err)
	}
	kept("connecting again", f.hub.KitStatus())
	if got := f.skills(t); !reflect.DeepEqual(got, []string{"review-pull-request"}) {
		t.Fatalf("the busy server's skills: %v", got)
	}

	// What the turn asked is shown again right after connecting.
	payload, _ := f.rec.wait(t, from, "the question, again", isQuestion)
	asked := payload.(QuestionAsked)
	if tr, _ := f.hub.Transcript(session.ID); len(tr.Questions) != 1 || !tr.Busy {
		t.Fatalf("the waiting turn after connecting again: %+v busy=%v", tr.Questions, tr.Busy)
	}
	if err := f.hub.ReplyQuestion(asked.Question.ID, [][]string{{"Staging"}}); err != nil {
		t.Fatal(err)
	}
	f.rec.wait(t, from, "the turn to end", idle(session.ID))

	// Idle now: applying the change connects anew, which starts the server
	// again, with the new kit.
	from = f.rec.count()
	f.hub.ApplyKit()
	select {
	case <-stopped:
	case <-time.After(20 * time.Second):
		t.Fatal("the server with the old kit is still running")
	}
	f.rec.wait(t, from, "the agent to be ready again", func(name string, p any) bool {
		s, ok := p.(AgentStatus)
		return name == EvAgent && ok && s.State == StateReady
	})
	if st := f.hub.KitStatus(); st.Pending || !reflect.DeepEqual(skillNames(st), []string{"deploy-build"}) {
		t.Fatalf("status after the restart: %+v", st)
	}
	if got := f.skills(t); !reflect.DeepEqual(got, []string{"deploy-build"}) {
		t.Fatalf("the new server's skills: %v", got)
	}
	data, _ := os.ReadFile(f.hub.genFile())
	if now := strings.TrimSpace(string(data)); now == mark || !strings.HasPrefix(now, serverGen+" ") {
		t.Fatalf("marker = %q, was %q", data, mark)
	}
	f.rec.wait(t, from, "the end of the wait to be announced", func(name string, p any) bool {
		told, ok := p.(KitStatus)
		return name == EvKit && ok && !told.Pending && len(told.Skills) == 1
	})
	// The conversation is the server's own, and is there after the restart.
	if tr, err := f.hub.Transcript(session.ID); err != nil || !strings.Contains(text(tr.Messages[len(tr.Messages)-1]), "Staging") {
		t.Fatalf("the conversation after the restart: %v %+v", err, tr.Messages)
	}
}
