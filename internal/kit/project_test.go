package kit

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"sort"
	"strings"
	"testing"
)

// linkFolder makes at a link to the folder target: a symbolic link, or on
// Windows, which gives no right to make one without more, a junction. It
// says whether one could be made.
func linkFolder(t *testing.T, target, at string) bool {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		t.Fatal(err)
	}
	if os.Symlink(target, at) == nil {
		return true
	}
	if runtime.GOOS == "windows" {
		return exec.Command("cmd", "/c", "mklink", "/J", at, target).Run() == nil
	}
	return false
}

func twinList(twins []Twin) []string {
	list := []string{}
	for _, t := range twins {
		list = append(list, t.Name+" "+t.Dir)
	}
	sort.Strings(list)
	return list
}

// The skills of a project's own of a guide's name are found where OpenCode
// finds them, named as it names them: by the name in front matter it reads
// leniently, in a SKILL.md of any case, however deep, in hidden folders only
// in the other agents' folders, in node_modules too, and in the folders the
// project's own configuration names.
func TestTwinsAreFoundAsOpenCodeFindsThem(t *testing.T) {
	skill := func(name string) string { return "---\nname: " + name + "\ndescription: \"d\"\n---\nbody\n" }
	project := tree(t, map[string]string{
		".opencode/skill/a/SKILL.md":  skill("rota-notes"),
		".opencode/skills/b/SKILL.md": skill("rota-notes"),
		".claude/skills/c/SKILL.md":   skill("rota-notes"),
		".agents/skills/d/SKILL.md":   skill("rota-notes"),
		// Front matter that is not valid YAML, which OpenCode puts right:
		// a value with a colon, one that starts with a backtick, and an
		// opening line with more after its dashes.
		".opencode/skills/colon/SKILL.md":  "---\nname: rota-notes\ndescription: Who is on call. Use when: a member asks.\n---\nbody\n",
		".claude/skills/backtick/SKILL.md": "---\nname: rota-notes\ndescription: `kubectl`: who is on call\n---\nbody\n",
		".agents/skills/space/SKILL.md":    "--- \nname: rota-notes\ndescription: \"d\"\n---\nbody\n",
		// A name in quotes, a file of Windows lines with a byte order mark.
		".claude/skills/quoted/SKILL.md":           "---\nname: 'rota-notes'\ndescription: Use when: quoted\n---\nbody\n",
		".agents/skills/windows/SKILL.md":          "\xef\xbb\xbf---\r\nname: rota-notes\r\ndescription: a: b\r\n---\r\nbody\r\n",
		".opencode/skills/lower/skill.md":          skill("rota-notes"),
		".opencode/skills/x/y/z/SKILL.md":          skill("rota-notes"),
		".claude/skills/.hid/SKILL.md":             skill("rota-notes"),
		".agents/skills/.git/x/SKILL.md":           skill("rota-notes"),
		".claude/skills/x/node_modules/y/SKILL.md": skill("rota-notes"),
		".opencode/skills/node_modules/z/SKILL.md": skill("rota-notes"),
		// Where a guide's location is said to end, but in the project's own.
		".claude/skills/copy/.spark/kit/skills/rota-notes/SKILL.md": skill("rota-notes"),
		// The folders the project's configuration names.
		"opencode.json":                            `{"skills": {"paths": ["team", "/workspace/shared/skills", "~/elsewhere", "../outside", ".spark/kit/skills"]}}`,
		".opencode/opencode.jsonc":                 "{\n  // the team's own\n  \"skills\": {\"paths\": [\"team2\",],},\n}\n",
		"team/t/SKILL.md":                          skill("release-steps"),
		"team/.hidden/SKILL.md":                    skill("release-steps"),
		"team2/u/SKILL.MD":                         skill("release-steps"),
		"shared/skills/v/SKILL.md":                 skill("release-steps"),
		".spark/kit/skills/release-steps/SKILL.md": skill("release-steps"),

		// None of these is offered, or offered under a guide's name.
		".opencode/skills/.archive/h/SKILL.md": skill("rota-notes"),
		".opencode/skill/.h/SKILL.md":          skill("rota-notes"),
		".claude/skills/other/SKILL.md":        skill("other"),
		".claude/skills/renamed/SKILL.md":      skill("rota-notes-too"),
		".claude/skills/rota-notes/SKILL.md":   "---\ndescription: \"no name\"\n---\nbody\n",
		".claude/skills/none/SKILL.md":         "name: rota-notes\nno front matter\n",
		".claude/skills/dashes/SKILL.md":       "----\nname: rota-notes\n---\nbody\n",
		".claude/skills/nested/SKILL.md":       "---\nmeta:\n  name: rota-notes\ndescription: \"d\"\n---\nbody\n",
		".claude/rota-notes/SKILL.md":          skill("rota-notes"),
		".opencode/agent/rota-notes/SKILL.md":  skill("rota-notes"),
		"skills/rota-notes/SKILL.md":           skill("rota-notes"),
		"outside/SKILL.md":                     skill("release-steps"),
	})
	got := twinList(Twins(project, []string{"rota-notes", "release-steps"}))
	want := []string{
		"release-steps shared/skills/v",
		"release-steps team/t",
		"release-steps team2/u",
		"rota-notes .agents/skills/.git/x",
		"rota-notes .agents/skills/d",
		"rota-notes .agents/skills/space",
		"rota-notes .agents/skills/windows",
		"rota-notes .claude/skills/.hid",
		"rota-notes .claude/skills/backtick",
		"rota-notes .claude/skills/c",
		"rota-notes .claude/skills/copy/.spark/kit/skills/rota-notes",
		"rota-notes .claude/skills/quoted",
		"rota-notes .claude/skills/x/node_modules/y",
		"rota-notes .opencode/skill/a",
		"rota-notes .opencode/skills/b",
		"rota-notes .opencode/skills/colon",
		"rota-notes .opencode/skills/lower",
		"rota-notes .opencode/skills/node_modules/z",
		"rota-notes .opencode/skills/x/y/z",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("twins found:\n%s\nnot:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if got := Twins(project, nil); len(got) != 0 {
		t.Errorf("with no guides, twins %v", got)
	}
}

// OpenCode searches through links to folders, a folder of skills that is a
// link itself included, as `npx skills add` makes them; a link that leads
// back to a folder it lies in is not followed round again.
func TestTwinsAreFoundThroughLinks(t *testing.T) {
	skill := func(name string) string { return "---\nname: " + name + "\ndescription: \"d\"\n---\nbody\n" }
	outside := tree(t, map[string]string{
		"one/SKILL.md":           skill("rota-notes"),
		"all/two/SKILL.md":       skill("rota-notes"),
		"agents/three/SKILL.md":  skill("rota-notes"),
		"hidden-one/SKILL.md":    skill("rota-notes"),
		"agents/three/notes.txt": "x",
	})
	project := tree(t, map[string]string{".opencode/skills/plain/SKILL.md": skill("rota-notes")})
	for _, l := range []struct{ at, target string }{
		{filepath.Join(project, ".opencode", "skills", "linked"), filepath.Join(outside, "one")},         // a skill's folder
		{filepath.Join(project, ".claude", "skills"), filepath.Join(outside, "all")},                     // the folder of skills itself
		{filepath.Join(project, ".agents", "skills"), filepath.Join(outside, "agents")},                  // as npx skills add keeps them
		{filepath.Join(project, ".opencode", "skills", ".linked"), filepath.Join(outside, "hidden-one")}, // hidden, so not under .opencode
		{filepath.Join(project, ".opencode", "skills", "plain", "back"), filepath.Join(project, ".opencode", "skills")},
		{filepath.Join(outside, "all", "again"), filepath.Join(outside, "all")},
		// npx skills add links .claude/skills/<name> to .agents/skills/<name>:
		// OpenCode finds the skill at both, and the twin at each is named.
		{filepath.Join(outside, "all", "three"), filepath.Join(outside, "agents", "three")},
	} {
		if !linkFolder(t, l.target, l.at) {
			t.Skip("no links to folders can be made here")
		}
	}
	got := twinList(Twins(project, []string{"rota-notes"}))
	want := []string{
		"rota-notes .agents/skills/three",
		"rota-notes .claude/skills/three",
		"rota-notes .claude/skills/two",
		"rota-notes .opencode/skills/linked",
		"rota-notes .opencode/skills/plain",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("twins found through links:\n%s\nnot:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// The folders of skills a project's own configuration names: from its JSON
// and JSONC files, in the order OpenCode reads them, each once.
func TestProjectSkillPaths(t *testing.T) {
	project := tree(t, map[string]string{
		"opencode.json":            `{"$schema": "https://opencode.ai/config.json", "skills": {"paths": ["team", "a//b"]}}`,
		"opencode.jsonc":           "{\n  /* the team's */ \"skills\": {\"paths\": [\"team\", \"c\" /* , \"d\" */, // \"e\"\n \"http://x/*y*/\",],},\n}\n",
		".opencode/opencode.json":  `{"skills": {"urls": ["https://example.com/skills/"]}}`,
		".opencode/opencode.jsonc": "not JSON at all",
	})
	if got := ProjectSkillPaths(project); !slices.Equal(got, []string{"team", "a//b", "c", "http://x/*y*/"}) {
		t.Errorf("paths %q", got)
	}
	if got := ProjectSkillPaths(t.TempDir()); len(got) != 0 {
		t.Errorf("with no configuration, paths %q", got)
	}
}
