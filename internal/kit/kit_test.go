package kit

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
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
	dst := filepath.Join(project, ".efp-desktop", "kit")
	for i := 0; i < 3; i++ { // every build would otherwise copy the one before it
		got, err := Build(src, dst)
		if err != nil || len(got.Skills) != 1 {
			t.Fatalf("build %d: %v %+v", i, err, got)
		}
	}
	if read(t, dst, "skills/a/notes.md") != "notes\n" {
		t.Error("the skill's own file is missing")
	}
	missing(t, dst, "skills/a/.efp-desktop")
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
