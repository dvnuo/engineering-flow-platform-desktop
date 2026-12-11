package kit

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"
)

// tree writes files, named with slashes, under a new folder.
func tree(t *testing.T, files map[string]string) string {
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

func read(t *testing.T, root, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return string(data)
}

func missing(t *testing.T, root string, names ...string) {
	t.Helper()
	for _, name := range names {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(name))); !os.IsNotExist(err) {
			t.Errorf("%s is in the kit (%v)", name, err)
		}
	}
}

func names(skills []Skill) []string {
	list := []string{}
	for _, s := range skills {
		list = append(list, s.Name)
	}
	return list
}

// The layout the Portal hands out for an assistant type.
func TestBuildFromThePortalsLayout(t *testing.T) {
	src := tree(t, map[string]string{
		"AGENTS.md":                                          "# You\n",
		"README.md":                                          "not part of a kit\n",
		"instructions/review.instructions.md":                "# Reviews\n",
		"instructions/GIT.MD":                                "# Git\n",
		"instructions/notes.txt":                             "not markdown\n",
		"instructions/more/deep.md":                          "only the folder's own files count\n",
		"skills/README.md":                                   "# Skills\n",
		"skills/review-pull-request/skill.md":                "---\nname: review-pull-request\ndescription: Review a pull request\ntriggers: [review, 评审]\ntools:\n  - github\n---\n\n# Review\n\nFollow checklist.md.\n",
		"skills/review-pull-request/checklist.md":            "- tests\n",
		"skills/review-pull-request/scripts/run.py":          "print('hi')\n",
		"skills/review-pull-request/.git/config":             "[core]\n",
		"skills/review-pull-request/__pycache__/run.pyc":     "x",
		"skills/review-pull-request/node_modules/a/index.js": "x",
		"skills/review-pull-request/.DS_Store":               "x",
		"skills/write_tests/SKILL.md":                        "\xef\xbb\xbf---\r\nname: Write Tests\r\ndescription: \"Write: unit tests\"\r\n---\r\n# Write tests\r\n",
		"skills/notes/readme.txt":                            "a folder that is not a skill\n",
	})
	dst := filepath.Join(t.TempDir(), "kit")
	got, err := Build(src, dst)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Agents || !reflect.DeepEqual(got.Instructions, []string{"GIT.md", "review.instructions.md"}) {
		t.Errorf("agents %v, instructions %v", got.Agents, got.Instructions)
	}
	want := []Skill{{"review-pull-request", "Review a pull request"}, {"write-tests", "Write: unit tests"}}
	if !reflect.DeepEqual(got.Skills, want) || len(got.Skipped) != 0 || len(got.Stamp) != 24 {
		t.Errorf("skills %+v, skipped %v, stamp %q", got.Skills, got.Skipped, got.Stamp)
	}

	if read(t, dst, "AGENTS.md") != "# You\n" || read(t, dst, "instructions/GIT.md") != "# Git\n" {
		t.Error("the instructions were not copied as they are")
	}
	// What OpenCode reads: SKILL.md, a name and a description, the body untouched.
	if text := read(t, dst, "skills/review-pull-request/SKILL.md"); text !=
		"---\nname: \"review-pull-request\"\ndescription: \"Review a pull request\"\n---\n\n# Review\n\nFollow checklist.md.\n" {
		t.Errorf("review-pull-request:\n%q", text)
	}
	if text := read(t, dst, "skills/write-tests/SKILL.md"); text !=
		"---\nname: \"write-tests\"\ndescription: \"Write: unit tests\"\n---\n# Write tests\n" {
		t.Errorf("write-tests:\n%q", text)
	}
	if read(t, dst, "skills/review-pull-request/checklist.md") != "- tests\n" ||
		read(t, dst, "skills/review-pull-request/scripts/run.py") != "print('hi')\n" {
		t.Error("a skill's own files were not copied")
	}
	missing(t, dst, "README.md", "instructions/notes.txt", "instructions/more", "skills/README.md", "skills/notes",
		"skills/review-pull-request/skill.md.bak", "skills/review-pull-request/.git", "skills/review-pull-request/__pycache__",
		"skills/review-pull-request/node_modules", "skills/review-pull-request/.DS_Store", "skills/write_tests")
	entries, _ := os.ReadDir(filepath.Join(dst, "skills", "review-pull-request"))
	found := []string{}
	for _, e := range entries {
		found = append(found, e.Name())
	}
	if !reflect.DeepEqual(found, []string{"SKILL.md", "checklist.md", "scripts"}) {
		t.Errorf("the skill's folder holds %v", found)
	}

	if again, ok := Read(dst); !ok || !reflect.DeepEqual(again, got) {
		t.Errorf("read back %+v (%v), built %+v", again, ok, got)
	}
}

// A skills repository: the skills at the top, lower-case file names, and
// front matter of every kind.
func TestBuildFromASkillsRepository(t *testing.T) {
	src := tree(t, map[string]string{
		"README.md":                    "# Skills\n",
		".github/workflows/ci.yml":     "on: push\n",
		"create-pull-request/skill.md": "---\nname: create-pull-request\ndescription: Open a pull request\n---\nbody\n",
		"Review_Pull Request/skill.md": "---\ndescription: Review one\n---\nbody\n",
		"no-description/skill.md":      "---\nname: Plain One\n---\nbody\n",
		"same-name/skill.md":           "---\nname: create_pull_request\ndescription: Another\n---\nbody\n",
		"no-front-matter/skill.md":     "# Just text\n",
		"not-closed/skill.md":          "---\nname: open\n",
		"bad-yaml/skill.md":            "---\nname: [unclosed\n---\nbody\n",
		"docs/guide.md":                "not a skill\n",
		"中文/skill.md":                  "---\ndescription: 用中文命名的文件夹\n---\nbody\n",
	})
	dst := filepath.Join(t.TempDir(), "kit")
	got, err := Build(src, dst)
	if err != nil {
		t.Fatal(err)
	}
	if got.Agents || len(got.Instructions) != 0 {
		t.Errorf("agents %v, instructions %v", got.Agents, got.Instructions)
	}
	list := names(got.Skills)
	if len(list) != 4 || list[0] != "review-pull-request" || list[1] != "create-pull-request" || list[2] != "plain-one" ||
		!strings.HasPrefix(list[3], "skill-") || len(list[3]) != len("skill-")+12 {
		t.Fatalf("skills %v", list)
	}
	for _, s := range got.Skills {
		switch s.Name {
		case "plain-one":
			if s.Description != "EFP skill Plain One" {
				t.Errorf("a skill without a description got %q", s.Description)
			}
		case "review-pull-request":
			if s.Description != "Review one" {
				t.Errorf("%+v", s)
			}
		}
	}
	skipped := strings.Join(got.Skipped, "\n")
	for _, want := range []string{
		"same-name: another skill, create-pull-request, has the name create-pull-request",
		"no-front-matter: it does not start with front matter",
		"not-closed: its front matter is not closed",
		"bad-yaml: its front matter is not valid YAML",
	} {
		if !strings.Contains(skipped, want) {
			t.Errorf("skipped does not say %q:\n%s", want, skipped)
		}
	}
	if len(got.Skipped) != 4 {
		t.Errorf("skipped: %v", got.Skipped)
	}
	missing(t, dst, "skills/docs", "skills/same-name", "skills/.github", "README.md")
}

// agents.md in any case is the agent's instructions, and the folder names too.
func TestNamesInAnyCase(t *testing.T) {
	src := tree(t, map[string]string{
		"agents.md":             "lower\n",
		"Instructions/One.md":   "one\n",
		"Skills/first/Skill.MD": "---\nname: first\ndescription: d\n---\n",
	})
	dst := filepath.Join(t.TempDir(), "kit")
	got, err := Build(src, dst)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Agents || !reflect.DeepEqual(got.Instructions, []string{"One.md"}) || !reflect.DeepEqual(names(got.Skills), []string{"first"}) {
		t.Fatalf("%+v", got)
	}
	if read(t, dst, "AGENTS.md") != "lower\n" || read(t, dst, "instructions/One.md") != "one\n" {
		t.Error("the files are not under the names OpenCode is pointed at")
	}
	entries, _ := os.ReadDir(filepath.Join(dst, "skills", "first"))
	if len(entries) != 1 || entries[0].Name() != "SKILL.md" {
		t.Errorf("the skill's folder holds %v", entries)
	}
}

// A kit that has not changed is not written again: the server may be reading it.
func TestUnchangedKitIsLeftAlone(t *testing.T) {
	src := tree(t, map[string]string{
		"AGENTS.md":         "one\n",
		"skills/a/SKILL.md": "---\nname: a\ndescription: d\n---\n",
		"skills/b/skill.md": "no front matter\n",
	})
	dst := filepath.Join(t.TempDir(), "kit")
	first, err := Build(src, dst)
	if err != nil {
		t.Fatal(err)
	}
	// A file that is written again gets the time of the writing.
	long := time.Now().Add(-48 * time.Hour).Truncate(time.Second)
	aged := func() {
		t.Helper()
		if err := os.Chtimes(filepath.Join(dst, "AGENTS.md"), long, long); err != nil {
			t.Fatal(err)
		}
	}
	untouched := func() bool {
		info, err := os.Stat(filepath.Join(dst, "AGENTS.md"))
		return err == nil && info.ModTime().Equal(long)
	}
	aged()
	// The skill that could not be used is put right, badly: the kit is the
	// same, and what is said about the skill is what holds now.
	if err := os.WriteFile(filepath.Join(src, "skills", "b", "skill.md"), []byte("---\nname: a\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	second, err := Build(src, dst)
	if err != nil {
		t.Fatal(err)
	}
	if second.Stamp != first.Stamp || len(second.Skipped) != 1 || !strings.Contains(second.Skipped[0], "has the name a") {
		t.Fatalf("first %+v\nsecond %+v", first, second)
	}
	if !untouched() {
		t.Fatal("a kit with the same content was written again")
	}
	if kept, ok := Read(dst); !ok || !reflect.DeepEqual(kept, second) {
		t.Errorf("what the project says of its kit: %+v, built %+v", kept, second)
	}
	if _, err := os.Stat(dst + ".new"); !os.IsNotExist(err) {
		t.Error("the folder it was built in is left behind")
	}

	// Peek says what a build would make, and writes nothing.
	if err := os.WriteFile(filepath.Join(src, "AGENTS.md"), []byte("two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	peeked, err := Peek(src, dst)
	if err != nil || peeked.Stamp == first.Stamp || peeked.Stamp == "" {
		t.Fatalf("peek at a changed source: %v %+v", err, peeked)
	}
	if kept, _ := Read(dst); !untouched() || read(t, dst, "AGENTS.md") != "one\n" || kept.Stamp != first.Stamp {
		t.Fatal("a look at the source changed the kit")
	}
	if _, err := os.Stat(dst + ".new"); !os.IsNotExist(err) {
		t.Error("the folder it was looked at in is left behind")
	}

	third, err := Build(src, dst)
	if err != nil {
		t.Fatal(err)
	}
	if third.Stamp != peeked.Stamp || read(t, dst, "AGENTS.md") != "two\n" || untouched() {
		t.Fatalf("a changed kit was not written: %+v", third)
	}
}

// A copy that was changed in the project folder is no longer the kit, whatever
// it says of itself: the next build puts it right.
func TestChangedCopyIsPutRight(t *testing.T) {
	src := tree(t, map[string]string{
		"AGENTS.md":            "one\n",
		"skills/a/SKILL.md":    "---\nname: a\ndescription: d\n---\n",
		"skills/a/kit.json":    "{}\n", // a skill's own file of that name is part of the kit
		"skills/a/run/tool.sh": "echo run\n",
	})
	dst := filepath.Join(t.TempDir(), "kit")
	first, err := Build(src, dst)
	if err != nil {
		t.Fatal(err)
	}
	for what, change := range map[string]func() error{
		"a file with other content": func() error {
			return os.WriteFile(filepath.Join(dst, "AGENTS.md"), []byte("someone else's\n"), 0o644)
		},
		"a file that is gone": func() error { return os.Remove(filepath.Join(dst, "skills", "a", "run", "tool.sh")) },
		"a file that was added": func() error {
			return os.WriteFile(filepath.Join(dst, "skills", "a", "extra.md"), []byte("more\n"), 0o644)
		},
		"a skill's own file changed": func() error {
			return os.WriteFile(filepath.Join(dst, "skills", "a", "kit.json"), []byte("[]\n"), 0o644)
		},
	} {
		if err := change(); err != nil {
			t.Fatal(err)
		}
		again, err := Build(src, dst)
		if err != nil || again.Stamp != first.Stamp {
			t.Fatalf("%s: %v %+v", what, err, again)
		}
		if read(t, dst, "AGENTS.md") != "one\n" || read(t, dst, "skills/a/run/tool.sh") != "echo run\n" ||
			read(t, dst, "skills/a/kit.json") != "{}\n" {
			t.Errorf("%s: the copy was not put right", what)
		}
		missing(t, dst, "skills/a/extra.md")
	}
	if _, err := os.Stat(dst + ".old"); !os.IsNotExist(err) {
		t.Error("the copy that was replaced is left behind")
	}

	// What a build leaves out anyway is no change: a skill that was run may
	// have left its interpreter's cache beside it, and the kit stays as it is.
	long := time.Now().Add(-48 * time.Hour).Truncate(time.Second)
	if err := os.Chtimes(filepath.Join(dst, "AGENTS.md"), long, long); err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(dst, "skills", "a", "run", "__pycache__")
	if err := os.MkdirAll(cache, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cache, "tool.cpython-313.pyc"), []byte("compiled"), 0o644); err != nil {
		t.Fatal(err)
	}
	if again, err := Build(src, dst); err != nil || again.Stamp != first.Stamp {
		t.Fatalf("with a cache left in a skill: %v %+v", err, again)
	}
	if info, err := os.Stat(filepath.Join(dst, "AGENTS.md")); err != nil || !info.ModTime().Equal(long) {
		t.Error("a cache left in a skill had the kit written again")
	}
}

// A project that lies inside a skill of its own kit does not get the kit
// copied into itself.
func TestProjectInsideItsKit(t *testing.T) {
	src := tree(t, map[string]string{
		"skills/a/SKILL.md": "---\nname: a\ndescription: d\n---\n",
		"skills/a/notes.md": "notes\n",
	})
	project := filepath.Join(src, "skills", "a")
	dst := filepath.Join(project, ".spark", "kit")
	for i := 0; i < 3; i++ { // every build would otherwise copy the one before it
		got, err := Build(src, dst)
		if err != nil || len(got.Skills) != 1 {
			t.Fatalf("build %d: %v %+v", i, err, got)
		}
	}
	if read(t, dst, "skills/a/notes.md") != "notes\n" {
		t.Error("the skill's own file is missing")
	}
	missing(t, dst, "skills/a/.spark")
}

// A skill that cannot be copied is left out, and the others are there.
func TestSkillThatCannotBeCopiedIsLeftOut(t *testing.T) {
	src := tree(t, map[string]string{
		"skills/good/SKILL.md": "---\nname: good\ndescription: d\n---\n",
		"skills/good/more.md":  "more\n",
		"skills/odd/SKILL.md":  "---\nname: odd\ndescription: d\n---\n",
		"skills/odd/data.txt":  "data\n",
	})
	// Something in the way where the skill's folder has to go.
	fresh := filepath.Join(t.TempDir(), "kit.new")
	if err := os.MkdirAll(filepath.Join(fresh, "skills"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fresh, "skills", "odd"), []byte("a file, not a folder"), 0o644); err != nil {
		t.Fatal(err)
	}
	b := &builder{root: fresh, summary: Summary{Instructions: []string{}, Skills: []Skill{}, Skipped: []string{}}}
	if err := b.read(src); err != nil {
		t.Fatalf("one skill that cannot be written ended the build: %v", err)
	}
	if !reflect.DeepEqual(names(b.summary.Skills), []string{"good"}) || len(b.summary.Skipped) != 1 ||
		!strings.HasPrefix(b.summary.Skipped[0], "odd: it could not be copied") {
		t.Fatalf("skills %v, skipped %v", names(b.summary.Skills), b.summary.Skipped)
	}
	if b.files != 2 || len(b.sums) != 2 {
		t.Errorf("what was left out is still counted: %d files, %d sums", b.files, len(b.sums))
	}
}

// A folder that is no kit leaves the kit that is there as it was.
func TestFoldersThatAreNoKit(t *testing.T) {
	good := tree(t, map[string]string{"AGENTS.md": "keep\n"})
	dst := filepath.Join(t.TempDir(), "kit")
	if _, err := Build(good, dst); err != nil {
		t.Fatal(err)
	}

	if _, err := Build(tree(t, map[string]string{"README.md": "x", "src/main.go": "package main\n"}), dst); !errors.Is(err, ErrEmpty) {
		t.Errorf("a folder with nothing of a kit: %v", err)
	}
	got, err := Build(tree(t, map[string]string{"one/skill.md": "no front matter\n"}), dst)
	if err == nil || !strings.Contains(err.Error(), "no skill of the folder could be used") || len(got.Skipped) != 1 {
		t.Errorf("a folder whose only skill is broken: %v %+v", err, got)
	}
	if _, err := Build(filepath.Join(good, "AGENTS.md"), dst); err == nil || !strings.Contains(err.Error(), "is not a folder") {
		t.Errorf("a file: %v", err)
	}
	if _, err := Build(filepath.Join(good, "nowhere"), dst); err == nil {
		t.Error("a folder that is not there was accepted")
	}
	if read(t, dst, "AGENTS.md") != "keep\n" {
		t.Error("the kit that was there is gone")
	}
	if kept, ok := Read(dst); !ok || !kept.Agents {
		t.Errorf("the kit that was there reads %+v (%v)", kept, ok)
	}

	if err := Remove(dst); err != nil {
		t.Fatal(err)
	}
	if _, ok := Read(dst); ok {
		t.Error("a removed kit can still be read")
	}
	if err := Remove(dst); err != nil {
		t.Errorf("removing what is not there: %v", err)
	}
}

// A folder picked by mistake is refused rather than copied into the project.
func TestTooMuchIsRefused(t *testing.T) {
	files := map[string]string{"skills/big/SKILL.md": "---\nname: big\ndescription: d\n---\n"}
	for _, name := range []string{"a", "b", "c", "d", "e"} {
		files["skills/big/data/"+name+".txt"] = strings.Repeat("x", 1000)
	}
	src := tree(t, files)
	dst := filepath.Join(t.TempDir(), "kit")
	defer func(f int, b int64) { limitFiles, limitBytes = f, b }(limitFiles, limitBytes)

	limitFiles, limitBytes = 5, MaxBytes
	if _, err := Build(src, dst); err == nil || !strings.Contains(err.Error(), "more than a kit may") {
		t.Errorf("six files where five are allowed: %v", err)
	}
	limitFiles, limitBytes = MaxFiles, 4000
	if _, err := Build(src, dst); err == nil || !strings.Contains(err.Error(), "more than a kit may") {
		t.Errorf("5 KB where 4 are allowed: %v", err)
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Error("a refused kit was written all the same")
	}
	limitFiles, limitBytes = 6, 6000
	if got, err := Build(src, dst); err != nil || len(got.Skills) != 1 {
		t.Errorf("a kit within the limits: %v %+v", err, got)
	}
}

func TestSkillName(t *testing.T) {
	for raw, want := range map[string]string{
		"review-pull-request": "review-pull-request",
		"Write Tests":         "write-tests",
		"write_tests":         "write-tests",
		"  A  b__c!!d  ":      "a-b-c-d",
		"--x--":               "x",
		"v2.1 (beta)":         "v2-1-beta",
	} {
		if got := skillName(raw, "seed"); got != want {
			t.Errorf("skillName(%q) = %q, want %q", raw, got, want)
		}
	}
	if a, b := skillName("中文", "one"), skillName("中文", "two"); a == b || !strings.HasPrefix(a, "skill-") {
		t.Errorf("names without a usable character: %q %q", a, b)
	}
	// A name is a folder on the member's computer: not too long for one, and
	// not one of the names Windows keeps for itself.
	if got := skillName(strings.Repeat("long-name-", 40), "seed"); len(got) > maxSkillName || strings.HasSuffix(got, "-") {
		t.Errorf("a long name: %q (%d)", got, len(got))
	}
	for raw, want := range map[string]string{"CON": "skill-con", "nul": "skill-nul", "COM1": "skill-com1", "console": "console"} {
		if got := skillName(raw, "seed"); got != want {
			t.Errorf("skillName(%q) = %q, want %q", raw, got, want)
		}
	}
}

// A folder reached through a link is a folder: what the member picked is read.
func TestSourceThroughALink(t *testing.T) {
	src := tree(t, map[string]string{"AGENTS.md": "linked\n"})
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(src, link); err != nil {
		t.Skipf("no links here: %v", err)
	}
	dst := filepath.Join(t.TempDir(), "kit")
	if got, err := Build(link, dst); err != nil || !got.Agents || read(t, dst, "AGENTS.md") != "linked\n" {
		t.Fatalf("a linked folder: %v %+v", err, got)
	}
}

// guide is a guide's file: a name and a description as the agents repository
// writes them, whatever more its authors keep in the front matter, and a body.
func guide(name, about, more, body string) string {
	return "---\nname: " + name + "\ndescription: " + quoted(about) + "\n" + more + "---\n" + body
}

const notAPlainName = ": its folder's name cannot be a skill's name (lower case, digits and dashes, at most 64 characters), and a guide is the skill its folder names"

const aDevicesName = ": its folder's name is one Windows keeps for a device, so no folder of a kit can have it"

// A folder of the instructions' own skills folder is a guide: a skill of the
// kit named as its folder, held with the other skills and nowhere else.
func TestGuidesAreSkillsOfTheKit(t *testing.T) {
	about := "How a release is cut. Use when: a member asks for a release."
	body := "\n# Release steps\n\nFollow checklist.md.\n"
	src := tree(t, map[string]string{
		"AGENTS.md":                                      "# You\n",
		"instructions/core.instructions.md":              "# Core\n",
		"instructions/on-demand.instructions.md":         "- release-steps: instructions/skills/release-steps/SKILL.md\n",
		"instructions/skills.md":                         "# A file of the instructions, whatever its name\n",
		"instructions/skills/README.md":                  "not a guide\n",
		"instructions/skills/notes/readme.txt":           "a folder that is not a guide\n",
		"instructions/skills/.drafts/SKILL.md":           guide("drafts", "Hidden", "", "x\n"),
		"instructions/skills/release-steps/SKILL.md":     guide("release-steps", about, "hosted_only: false\nowners: [release, 发布]\n", body),
		"instructions/skills/release-steps/checklist.md": "- tag\n",
		"instructions/skills/lower-case/skill.md":        guide("lower-case", "A file named in lower case", "", "lower\n"),
		"instructions/skills/renamed/SKILL.md":           guide("Something Else", "Named otherwise in its front matter", "", "renamed\n"),
		"instructions/skills/unnamed/SKILL.md":           "---\ndescription: No name in its front matter\n---\nunnamed\n",
		"instructions/skills/local-bridge/SKILL.md":      guide("local-bridge", "The bridge to the member's computer", "hosted_only: true\n", "bridge\n"),
		"instructions/skills/told-yes/SKILL.md":          guide("told-yes", "True as an older YAML writes it", "hosted_only: yes\n", "yes\n"),
		"instructions/skills/review/SKILL.md":            guide("review", "A guide named as a skill is", "", "the guide's\n"),
		"instructions/skills/Mixed_Case/SKILL.md":        guide("Mixed_Case", "A folder no skill can be named as", "", "mixed\n"),
		"skills/review-pull-request/skill.md":            "---\nname: Review\ndescription: Review a pull request\n---\nthe skill's\n",
	})
	dst := filepath.Join(t.TempDir(), "kit")
	got, err := Build(src, dst)
	if err != nil {
		t.Fatal(err)
	}

	// A file at the top of the instructions folder is an instruction as before;
	// the folder of guides is not one, and nothing in it is.
	if !got.Agents || !reflect.DeepEqual(got.Instructions, []string{"core.instructions.md", "on-demand.instructions.md", "skills.md"}) {
		t.Errorf("agents %v, instructions %v", got.Agents, got.Instructions)
	}
	// The skills folder's own first, then the guides, each named as its folder.
	want := []Skill{
		{"review", "Review a pull request"},
		{"lower-case", "A file named in lower case"},
		{"release-steps", about},
		{"renamed", "Named otherwise in its front matter"},
		{"unnamed", "No name in its front matter"},
	}
	if !reflect.DeepEqual(got.Skills, want) {
		t.Errorf("skills %+v", got.Skills)
	}
	// What was left out says where it is and why.
	if !reflect.DeepEqual(got.Skipped, []string{
		"instructions/skills/Mixed_Case" + notAPlainName,
		"instructions/skills/local-bridge: it is for Portal-hosted assistants (hosted_only)",
		"instructions/skills/review: another skill, review-pull-request, has the name review",
		"instructions/skills/told-yes: it is for Portal-hosted assistants (hosted_only)",
	}) {
		t.Errorf("skipped:\n%s", strings.Join(got.Skipped, "\n"))
	}

	// What OpenCode reads: a name and a description, and the guide's own body.
	if text := read(t, dst, "skills/release-steps/SKILL.md"); text != "---\nname: \"release-steps\"\ndescription: "+quoted(about)+"\n---\n"+body {
		t.Errorf("release-steps:\n%q", text)
	}
	if read(t, dst, "skills/release-steps/checklist.md") != "- tag\n" {
		t.Error("a guide's own file was not copied")
	}
	if text := read(t, dst, "skills/renamed/SKILL.md"); !strings.HasPrefix(text, "---\nname: \"renamed\"\n") || !strings.HasSuffix(text, "---\nrenamed\n") {
		t.Errorf("renamed:\n%q", text)
	}
	if text := read(t, dst, "skills/review/SKILL.md"); !strings.HasSuffix(text, "the skill's\n") {
		t.Errorf("of a skill and a guide with one name the guide was kept:\n%q", text)
	}
	// A guide is in the kit as a skill only: no copy where the server's
	// instructions are, and none of what was left out.
	missing(t, dst, "instructions/skills", "skills/local-bridge", "skills/told-yes", "skills/Mixed_Case",
		"skills/mixed-case", "skills/something-else", "skills/notes", "skills/.drafts", "skills/drafts", "skills/README.md")
	if entries, _ := os.ReadDir(filepath.Join(dst, "instructions")); len(entries) != 3 {
		t.Errorf("the kit's instructions folder holds %v", entries)
	}

	if again, ok := Read(dst); !ok || !reflect.DeepEqual(again, got) {
		t.Errorf("read back %+v (%v), built %+v", again, ok, got)
	}
}

// A kit with no guide is the kit it was before guides were read: the stamp is
// the one these files had then, so a server that runs with them is left as it
// is. A guide for Portal-hosted assistants adds no file either. A guide that
// is taken does.
func TestOnlyAGuideThatIsTakenChangesTheKit(t *testing.T) {
	files := map[string]string{
		"AGENTS.md":                           "# You\n",
		"instructions/core.instructions.md":   "# Core\n",
		"skills/review-pull-request/skill.md": "---\nname: review-pull-request\ndescription: Review a pull request\n---\n\n# Review\n",
		"skills/review-pull-request/list.md":  "- tests\n",
	}
	const before = "a5afd1030947f3a578b13753" // of these files, from the build before this one read guides
	dst := filepath.Join(t.TempDir(), "kit")
	plain, err := Build(tree(t, files), dst)
	if err != nil {
		t.Fatal(err)
	}
	if plain.Stamp != before || len(plain.Skipped) != 0 {
		t.Fatalf("a kit without guides: stamp %s, was %s; skipped %v", plain.Stamp, before, plain.Skipped)
	}

	// A folder of guides with no guide in it, and one guide that is left out.
	files["instructions/skills/README.md"] = "no guide\n"
	files["instructions/skills/empty/notes.txt"] = "no guide\n"
	files["instructions/skills/local-bridge/SKILL.md"] = guide("local-bridge", "The bridge", "hosted_only: true\n", "bridge\n")
	long := time.Now().Add(-48 * time.Hour).Truncate(time.Second)
	if err := os.Chtimes(filepath.Join(dst, "AGENTS.md"), long, long); err != nil {
		t.Fatal(err)
	}
	hosted, err := Build(tree(t, files), dst)
	if err != nil {
		t.Fatal(err)
	}
	if hosted.Stamp != before || !reflect.DeepEqual(names(hosted.Skills), []string{"review-pull-request"}) ||
		!reflect.DeepEqual(hosted.Skipped, []string{"instructions/skills/local-bridge: it is for Portal-hosted assistants (hosted_only)"}) {
		t.Fatalf("with a guide for Portal-hosted assistants: %+v", hosted)
	}
	if info, err := os.Stat(filepath.Join(dst, "AGENTS.md")); err != nil || !info.ModTime().Equal(long) {
		t.Error("a guide that is left out had the kit written again")
	}
	if kept, ok := Read(dst); !ok || !reflect.DeepEqual(kept.Skipped, hosted.Skipped) {
		t.Errorf("the project does not say what was left out: %+v", kept)
	}

	files["instructions/skills/release-steps/SKILL.md"] = guide("release-steps", "How a release is cut", "", "steps\n")
	taken, err := Build(tree(t, files), dst)
	if err != nil {
		t.Fatal(err)
	}
	if taken.Stamp == before || !reflect.DeepEqual(names(taken.Skills), []string{"review-pull-request", "release-steps"}) {
		t.Fatalf("with a guide that is taken: %+v", taken)
	}
}

// A guide's folder is refused wherever a skill's is, and for the same reason.
func TestAGuideIsRefusedAsASkillIs(t *testing.T) {
	broken := map[string]string{
		"no-front-matter": "# Just text\n",
		"not-closed":      "---\nname: open\n",
		"bad-yaml":        "---\nname: [unclosed\n---\nbody\n",
		// A colon and a space in a description that is not quoted: no YAML,
		// though OpenCode itself reads such a file.
		"not-quoted": "---\nname: not-quoted\ndescription: What it holds. Use when: it is asked for.\n---\nbody\n",
	}
	asSkills, asGuides := map[string]string{"AGENTS.md": "# You\n"}, map[string]string{"AGENTS.md": "# You\n"}
	for name, text := range broken {
		asSkills["skills/"+name+"/SKILL.md"] = text
		asGuides["instructions/skills/"+name+"/SKILL.md"] = text
	}
	skills, err := Build(tree(t, asSkills), filepath.Join(t.TempDir(), "kit"))
	if err != nil {
		t.Fatal(err)
	}
	guides, err := Build(tree(t, asGuides), filepath.Join(t.TempDir(), "kit"))
	if err != nil {
		t.Fatal(err)
	}
	if len(skills.Skipped) != len(broken) || len(guides.Skipped) != len(broken) || len(guides.Skills) != 0 {
		t.Fatalf("skills %v\nguides %+v", skills.Skipped, guides)
	}
	for i, line := range skills.Skipped {
		if guides.Skipped[i] != "instructions/skills/"+line {
			t.Errorf("a skill is refused with %q, a guide with %q", line, guides.Skipped[i])
		}
	}

	// A folder's name that is no plain one is not taken as a skill's name, so
	// nothing of it becomes a path of the kit.
	odd := map[string]string{"AGENTS.md": "# You\n", "instructions/skills/fine/SKILL.md": guide("fine", "d", "", "fine\n")}
	folders := []string{"UPPER", "under_score", "two  spaces", "a..b", "-dash", "double--dash", "中文", strings.Repeat("long-name-", 7)}
	devices := []string{}
	if filepath.Separator == '/' { // names Windows has no folder of
		folders = append(folders, `back\slash`, `up\..\..\and-out`)
		devices = append(devices, "con", "lpt1")
		// A name that begins with a dot is hidden, as in a skills folder:
		// nothing is said of it.
		odd["instructions/skills/.../SKILL.md"] = guide("dots", "d", "", "dots\n")
		odd[`instructions/skills/..\..\up/SKILL.md`] = guide("up", "d", "", "up\n")
	}
	for _, name := range append(slices.Clone(folders), devices...) {
		odd["instructions/skills/"+name+"/SKILL.md"] = guide("fine", "d", "", "odd\n")
	}
	dst := filepath.Join(t.TempDir(), "kit")
	got, err := Build(tree(t, odd), dst)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Skills, []Skill{{"fine", "d"}}) || len(got.Skipped) != len(folders)+len(devices) {
		t.Fatalf("skills %+v\nskipped:\n%s", got.Skills, strings.Join(got.Skipped, "\n"))
	}
	for _, line := range got.Skipped {
		why := notAPlainName
		if slices.Contains(devices, strings.TrimPrefix(strings.Split(line, ": ")[0], "instructions/skills/")) {
			why = aDevicesName
		}
		if !strings.HasPrefix(line, "instructions/skills/") || !strings.HasSuffix(line, why) {
			t.Errorf("skipped: %s", line)
		}
	}
	if entries, _ := os.ReadDir(filepath.Join(dst, "skills")); len(entries) != 1 || entries[0].Name() != "fine" {
		t.Errorf("the kit's skills: %v", entries)
	}
	if text := read(t, dst, "skills/fine/SKILL.md"); !strings.HasSuffix(text, "---\nfine\n") {
		t.Errorf("fine:\n%q", text)
	}
}

// A folder named as a Windows device comes only from a Mac or a Linux
// machine. As a guide it is refused for that name, and the reason says so:
// such a name is lower case letters and digits, the shape a skill's name
// has. The test calls the builder with the name, since Windows makes no such
// folder. A skill of the skills folder named so is renamed, as before.
func TestAGuideNamedAsADeviceIsRefusedForThat(t *testing.T) {
	dir := tree(t, map[string]string{"SKILL.md": guide("con", "d", "", "device\n"), "notes.md": "notes\n"})
	b := &builder{root: t.TempDir()}
	taken := map[string]string{}
	names := []string{"con", "prn", "aux", "nul", "com1", "lpt9"}
	want := []string{}
	for _, name := range names {
		if err := b.skill(dir, name, taken, true); err != nil {
			t.Fatal(err)
		}
		want = append(want, "instructions/skills/"+name+aDevicesName)
	}
	if !reflect.DeepEqual(b.summary.Skipped, want) || len(b.summary.Skills) != 0 || len(taken) != 0 || b.files != 0 {
		t.Errorf("skills %+v, taken %v, %d files, skipped:\n%s", b.summary.Skills, taken, b.files, strings.Join(b.summary.Skipped, "\n"))
	}
	if entries, _ := os.ReadDir(b.root); len(entries) != 0 {
		t.Errorf("the kit holds %v", entries)
	}
	if err := b.skill(dir, "con", taken, false); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(b.summary.Skills, []Skill{{"skill-con", "d"}}) || len(b.summary.Skipped) != len(names) {
		t.Errorf("a skill named as a device: skills %+v, skipped %q", b.summary.Skills, b.summary.Skipped)
	}
}

// A link is not followed: what a guide's folder names outside the kit's
// source stays outside the kit.
func TestAGuideThroughALinkIsNotTaken(t *testing.T) {
	outside := tree(t, map[string]string{
		"guide/SKILL.md":      guide("linked", "From elsewhere", "", "OUTSIDE\n"),
		"folder/far/SKILL.md": guide("far", "From elsewhere", "", "OUTSIDE\n"),
		"secret.txt":          "OUTSIDE\n",
	})
	src := tree(t, map[string]string{
		"AGENTS.md":                             "# You\n",
		"instructions/skills/real/SKILL.md":     guide("real", "A guide of the kit", "", "real\n"),
		"instructions/skills/by-file/notes.txt": "its SKILL.md is a link\n",
	})
	other := tree(t, map[string]string{"AGENTS.md": "# You\n", "instructions/core.md": "# Core\n"})
	for link, target := range map[string]string{
		filepath.Join(src, "instructions", "skills", "linked"):              filepath.Join(outside, "guide"),             // a guide's folder
		filepath.Join(src, "instructions", "skills", "by-file", "SKILL.md"): filepath.Join(outside, "guide", "SKILL.md"), // a guide's file
		filepath.Join(src, "instructions", "skills", "real", "secret.txt"):  filepath.Join(outside, "secret.txt"),        // a file beside it
		filepath.Join(src, "instructions", "skills", "real", "more"):        filepath.Join(outside, "folder"),            // a folder beside it
		filepath.Join(other, "instructions", "skills"):                      filepath.Join(outside, "folder"),            // the folder of guides
	} {
		if err := os.Symlink(target, link); err != nil {
			t.Skipf("no links here: %v", err)
		}
	}
	dst := filepath.Join(t.TempDir(), "kit")
	got, err := Build(src, dst)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Skills, []Skill{{"real", "A guide of the kit"}}) || len(got.Skipped) != 0 {
		t.Fatalf("%+v", got)
	}
	if entries, _ := os.ReadDir(filepath.Join(dst, "skills", "real")); len(entries) != 1 || entries[0].Name() != "SKILL.md" {
		t.Errorf("the guide's folder holds %v", entries)
	}
	missing(t, dst, "skills/linked", "skills/by-file", "skills/far")

	got, err = Build(other, filepath.Join(t.TempDir(), "kit"))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Skills) != 0 || len(got.Skipped) != 0 || !reflect.DeepEqual(got.Instructions, []string{"core.md"}) {
		t.Fatalf("a folder of guides that is a link: %+v", got)
	}
}

// The folders of a kit are found whatever their case, the guides' too; and a
// skills repository, with its skills at the top, may have guides beside them.
func TestGuidesInOtherLayouts(t *testing.T) {
	src := tree(t, map[string]string{
		"agents.md":                          "lower\n",
		"Instructions/One.md":                "one\n",
		"Instructions/Skills/first/Skill.MD": guide("first", "d", "", "first\n"),
	})
	dst := filepath.Join(t.TempDir(), "kit")
	got, err := Build(src, dst)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Instructions, []string{"One.md"}) || !reflect.DeepEqual(got.Skills, []Skill{{"first", "d"}}) {
		t.Fatalf("%+v", got)
	}
	if text := read(t, dst, "skills/first/SKILL.md"); !strings.HasSuffix(text, "---\nfirst\n") {
		t.Errorf("first:\n%q", text)
	}
	if entries, _ := os.ReadDir(filepath.Join(dst, "skills", "first")); len(entries) != 1 || entries[0].Name() != "SKILL.md" {
		t.Errorf("the guide's folder holds %v", entries)
	}

	src = tree(t, map[string]string{
		"deploy/skill.md":                       "---\nname: deploy\ndescription: Deploy a build\n---\nthe skill's\n",
		"instructions/tone.md":                  "# Tone\n",
		"instructions/skills/deploy/SKILL.md":   guide("deploy", "A guide of that name", "", "the guide's\n"),
		"instructions/skills/rollback/SKILL.md": guide("rollback", "How to roll back", "", "rollback\n"),
	})
	dst = filepath.Join(t.TempDir(), "kit")
	if got, err = Build(src, dst); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Skills, []Skill{{"deploy", "Deploy a build"}, {"rollback", "How to roll back"}}) ||
		!reflect.DeepEqual(got.Skipped, []string{"instructions/skills/deploy: another skill, deploy, has the name deploy"}) ||
		!reflect.DeepEqual(got.Instructions, []string{"tone.md"}) {
		t.Fatalf("%+v", got)
	}
	if text := read(t, dst, "skills/deploy/SKILL.md"); !strings.HasSuffix(text, "the skill's\n") {
		t.Errorf("deploy:\n%q", text)
	}
	missing(t, dst, "skills/instructions", "instructions/skills")
}

// hosted_only is read as other YAML readers and other writers may give it: a
// key in another case or with a dash or a space, and true written as yes, on,
// y or 1. A value that is neither true nor false leaves the guide out, since
// it may be meant for the Portal alone.
func TestHostedOnlyAsOthersWriteIt(t *testing.T) {
	hosted := map[string]string{
		"dash-key":   "Hosted-Only: true\n",
		"space-key":  "hosted only: yes\n",
		"upper-key":  "HOSTED_ONLY: y\n",
		"one":        "hosted_only: 1\n",
		"quoted-one": "hosted_only: \"1\"\n",
		"capital":    "hosted_only: True\n",
		"on":         "hosted_only: on\n",
		"either":     "hosted_only: false\nHosted-Only: true\n",
	}
	unclear := map[string]string{
		"maybe": "hosted_only: maybe\n",
		"two":   "hosted_only: 2\n",
		"list":  "hosted_only: [true]\n",
		"map":   "hosted_only: {portal: true}\n",
		"half":  "hosted_only: 0.5\n",
	}
	taken := map[string]string{
		"false":   "hosted_only: false\n",
		"no":      "hosted_only: no\n",
		"zero":    "hosted_only: 0\n",
		"off":     "Hosted-Only: off\n",
		"nothing": "hosted_only:\n",
		"other":   "hosted_onlyish: true\n",
	}
	files := map[string]string{"AGENTS.md": "# You\n"}
	for _, set := range []map[string]string{hosted, unclear, taken} {
		for name, more := range set {
			files["instructions/skills/"+name+"/SKILL.md"] = guide(name, "d", more, name+"\n")
		}
	}
	dst := filepath.Join(t.TempDir(), "kit")
	got, err := Build(tree(t, files), dst)
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for name := range taken {
		want = append(want, name)
	}
	sort.Strings(want)
	if !reflect.DeepEqual(names(got.Skills), want) {
		t.Errorf("skills %v, not %v", names(got.Skills), want)
	}
	var skipped []string
	for name := range hosted {
		skipped = append(skipped, "instructions/skills/"+name+": it is for Portal-hosted assistants (hosted_only)")
	}
	for name := range unclear {
		skipped = append(skipped, "instructions/skills/"+name+": its hosted_only is neither true nor false, so it may be for Portal-hosted assistants only")
	}
	sort.Strings(skipped)
	if have := slices.Sorted(slices.Values(got.Skipped)); !reflect.DeepEqual(have, skipped) {
		t.Errorf("skipped:\n%s", strings.Join(have, "\n"))
	}
	for name := range hosted {
		missing(t, dst, "skills/"+name)
	}
	for name := range unclear {
		missing(t, dst, "skills/"+name)
	}

	// A skill of the skills folder is no guide: what its front matter says of
	// hosted_only is nobody's concern here.
	got, err = Build(tree(t, map[string]string{"skills/plain/SKILL.md": guide("plain", "d", "hosted_only: true\n", "plain\n")}), filepath.Join(t.TempDir(), "kit"))
	if err != nil || !reflect.DeepEqual(names(got.Skills), []string{"plain"}) || len(got.Skipped) != 0 {
		t.Errorf("a skill that says hosted_only: %v %+v", err, got)
	}
}

// OpenCode takes every SKILL.md under a folder of skills for a skill. One
// below the top of a guide's folder would be a skill that nothing checked
// for hosted_only or for its name, so it is not copied, and the app says so.
// The skills folder's own skills are copied whole, as they were before.
func TestASkillFileInsideAGuideIsNotCopied(t *testing.T) {
	src := tree(t, map[string]string{
		"AGENTS.md":                                       "# You\n",
		"instructions/skills/knowledge/SKILL.md":          guide("knowledge", "What we know", "", "top\n"),
		"instructions/skills/knowledge/payments/SKILL.md": guide("payments", "For the Portal", "hosted_only: true\n", "INNER\n"),
		"instructions/skills/knowledge/payments/notes.md": "notes\n",
		"instructions/skills/knowledge/deep/er/skill.md":  guide("Deeper", "Odd", "", "DEEPER\n"),
		"skills/bundle/SKILL.md":                          guide("bundle", "A skill with one inside", "", "bundle\n"),
		"skills/bundle/part/SKILL.md":                     guide("part", "Inside a skill", "", "part\n"),
	})
	dst := filepath.Join(t.TempDir(), "kit")
	got, err := Build(src, dst)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(names(got.Skills), []string{"bundle", "knowledge"}) || !reflect.DeepEqual(got.Skipped, []string{
		"instructions/skills/knowledge: its file deep/er/skill.md is not copied, since a SKILL.md below the top of a guide's folder would be a skill of its own",
		"instructions/skills/knowledge: its file payments/SKILL.md is not copied, since a SKILL.md below the top of a guide's folder would be a skill of its own",
	}) {
		t.Fatalf("skills %v\nskipped:\n%s", names(got.Skills), strings.Join(got.Skipped, "\n"))
	}
	missing(t, dst, "skills/knowledge/payments/SKILL.md", "skills/knowledge/deep")
	if read(t, dst, "skills/knowledge/payments/notes.md") != "notes\n" || read(t, dst, "skills/bundle/part/SKILL.md") != guide("part", "Inside a skill", "", "part\n") {
		t.Error("the other files are not copied as they are")
	}

	// A guide that cannot be copied after all is listed once, with the reason
	// it was left out.
	fresh := filepath.Join(t.TempDir(), "kit.new")
	if err := os.MkdirAll(filepath.Join(fresh, "skills", "knowledge"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fresh, "skills", "knowledge", "payments"), []byte("a file, not a folder"), 0o644); err != nil {
		t.Fatal(err)
	}
	b := &builder{root: fresh, summary: Summary{Instructions: []string{}, Skills: []Skill{}, Skipped: []string{}}}
	if err := b.read(src); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(names(b.summary.Skills), []string{"bundle"}) || len(b.summary.Skipped) != 1 ||
		!strings.HasPrefix(b.summary.Skipped[0], "instructions/skills/knowledge: it could not be copied") {
		t.Fatalf("skills %v, skipped:\n%s", names(b.summary.Skills), strings.Join(b.summary.Skipped, "\n"))
	}
}

// A guide left out while a skill of the skills folder has its name is named
// as such, whatever else keeps it out: the skill is in the kit where the
// guide would be. A kit without one says nothing of it, and its kit.json
// reads as it did.
func TestAGuideASkillHasTheNameOfIsNamed(t *testing.T) {
	src := tree(t, map[string]string{
		"AGENTS.md":                                  "# You\n",
		"skills/rota-notes/SKILL.md":                 "---\nname: rota-notes\ndescription: The vendor's rota\n---\nthe skill's\n",
		"skills/bridge/SKILL.md":                     "---\nname: local-bridge\ndescription: Named otherwise than its folder\n---\nthe skill's\n",
		"instructions/skills/rota-notes/SKILL.md":    guide("rota-notes", "The team's rota", "", "the guide's\n"),
		"instructions/skills/local-bridge/SKILL.md":  guide("local-bridge", "The bridge", "hosted_only: true\n", "bridge\n"),
		"instructions/skills/release-steps/SKILL.md": guide("release-steps", "How a release is cut", "", "steps\n"),
	})
	dst := filepath.Join(t.TempDir(), "kit")
	got, err := Build(src, dst)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Shadowed, []string{"local-bridge", "rota-notes"}) || !reflect.DeepEqual(got.Guides, []string{"release-steps"}) {
		t.Errorf("shadowed %q, guides %q", got.Shadowed, got.Guides)
	}
	if again, ok := Read(dst); !ok || !reflect.DeepEqual(again.Shadowed, got.Shadowed) {
		t.Errorf("read back %+v", again)
	}

	plain := tree(t, map[string]string{
		"AGENTS.md":                  "# You\n",
		"skills/rota-notes/SKILL.md": "---\nname: rota-notes\ndescription: The vendor's rota\n---\nthe skill's\n",
		"instructions/skills/release-steps/SKILL.md": guide("release-steps", "How a release is cut", "", "steps\n"),
	})
	dst = filepath.Join(t.TempDir(), "kit")
	if got, err = Build(plain, dst); err != nil || got.Shadowed != nil {
		t.Fatalf("%v %+v", err, got)
	}
	if text := read(t, dst, "kit.json"); strings.Contains(text, "shadowed") {
		t.Errorf("kit.json of a kit without one:\n%s", text)
	}
}
