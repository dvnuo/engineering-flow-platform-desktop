// Package kit puts an agent's instructions and skills where the OpenCode
// server in its sandbox reads them: the folder <project>/.spark/kit.
//
// A kit is read from a folder laid out the way the EFP Portal hands one out
// for an assistant type, which is also how a member lays out a folder of
// their own:
//
//	AGENTS.md              what the agent is told about itself
//	instructions/*.md      more of the same, one subject a file
//	instructions/skills/<name>/SKILL.md
//	                       a guide: text the instructions point at, loaded when needed
//	skills/<name>/SKILL.md one folder a skill, with whatever the skill needs
//	portal/welcome.md      what a chat with no messages yet says (starters.go)
//	portal/cards.yaml      the prompts it offers to start with
//
// The skills may also sit at the top of the folder, as they do in a skills
// repository. A skill's file may be called skill.md, and its front matter may
// hold whatever its authors keep there: OpenCode wants SKILL.md with a name
// and a description, so that is what Build writes. The skills themselves are
// not changed; the copy in the project folder is.
//
// A guide is text of the instructions that an agent loads when it needs it.
// An assistant the Portal hosts reads it as a file, at the path the
// instructions give. Here it is a skill of the kit, named as its folder: the
// kit holds it under skills/<name> with the others and not among the
// instructions, so an agent loads it with the skill tool. A skill of the
// skills folder with the same name stays, and the guide is left out. So is a
// guide whose front matter says hosted_only: true, which is for the
// assistants the Portal hosts, and one whose folder's name is not a skill's
// name as it stands. A guide is refused for whatever a skill is refused for.
// Each guide left out is listed with its reason, and so is a guide's folder
// that is a link or whose SKILL.md is not a file; a hidden folder is not read.
//
// Summary.Guides names every guide, and Withheld those the kit holds no skill
// for: the server is told to refuse those names, since a skill of that name
// from anywhere else is not the guide. OpenCode also offers the skills a
// project folder holds itself, and of two skills with one name it keeps
// either. So a guide that such a skill has the name of is withheld as well
// (InProject), and the dialog names the project's file.
//
// OpenCode takes every SKILL.md under a folder of skills for a skill, however
// deep. One below the top of a skill's or a guide's folder is therefore not
// copied, and is listed: it would be a skill that nothing here has checked.
package kit

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Names inside a kit.
const (
	FolderName      = "kit" // in the app's folder in the project
	AgentsFile      = "AGENTS.md"
	InstructionsDir = "instructions"
	SkillsDir       = "skills"
	SkillFile       = "SKILL.md"
	summaryFile     = "kit.json"
)

// The most a kit may hold: a folder picked by mistake (a whole home folder,
// a build tree) is refused rather than copied into the project.
const (
	MaxFiles = 5000
	MaxBytes = 128 << 20
)

// What Build holds a folder to; the tests lower them.
var limitFiles, limitBytes = MaxFiles, int64(MaxBytes)

// ErrEmpty says a folder holds nothing a kit is made of.
var ErrEmpty = errors.New("the folder holds no AGENTS.md, no instructions folder and no skills")

// Skill is one skill of a kit, as OpenCode will know it.
type Skill struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// Summary says what a kit in a project folder holds.
type Summary struct {
	Agents       bool     `json:"agents"`       // an AGENTS.md
	Instructions []string `json:"instructions"` // the files of the instructions folder
	Skills       []Skill  `json:"skills"`
	Skipped      []string `json:"skipped"` // what was left out, and why, a line each
	// Guides names the guides of the instructions as their folders do, the
	// way the instructions point at them: those the kit holds as skills and
	// those it left out.
	Guides []string `json:"guides,omitempty"`
	Stamp  string   `json:"stamp"` // names the content: the same stamp, the same files
	// What a chat with no messages yet shows (starters.go). Not files of the
	// kit, so not part of its stamp.
	Welcome string `json:"welcome"`
	Cards   []Card `json:"cards"`
}

// Empty says the kit gives the agent nothing.
func (s Summary) Empty() bool { return !s.Agents && len(s.Instructions) == 0 && len(s.Skills) == 0 }

// Withheld names the guides the kit holds no skill for, in order: the names
// the agent's server is to refuse as skills. A skill of such a name would
// come from somewhere else (the project folder, the sandbox) and is not the
// guide. A name with * or ? is not among them: the server reads a name it
// refuses as a pattern, and that one would refuse other names too.
func (s Summary) Withheld() []string {
	held := map[string]bool{}
	for _, skill := range s.Skills {
		held[skill.Name] = true
	}
	out := []string{}
	for _, name := range s.Guides {
		if !held[name] && !strings.ContainsAny(name, "*?") && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

type builder struct {
	root    string // the folder being written
	files   int
	bytes   int64
	sums    []string // "<path>\x00<sha256>", for the stamp
	summary Summary
}

// errTooMuch ends a build: the folder is not one a kit is made of.
var errTooMuch = errors.New("the folder holds more than a kit may")

func (b *builder) room(size int64) error {
	b.files++
	b.bytes += size
	if b.files > limitFiles || b.bytes > limitBytes {
		return fmt.Errorf("%w (%d files, %d MB)", errTooMuch, limitFiles, limitBytes>>20)
	}
	return nil
}

// write puts one file into the kit under a slash-separated name.
func (b *builder) write(name string, data []byte, mode fs.FileMode) error {
	if err := b.room(int64(len(data))); err != nil {
		return err
	}
	target := filepath.Join(b.root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(target, data, mode); err != nil {
		return err
	}
	sum := sha256.Sum256(data)
	b.sums = append(b.sums, name+"\x00"+hex.EncodeToString(sum[:]))
	return nil
}

func (b *builder) copyFile(name, source string) error {
	info, err := os.Stat(source)
	if err != nil {
		return err
	}
	if info.Size() > limitBytes {
		return b.room(info.Size())
	}
	data, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	mode := fs.FileMode(0o644)
	if info.Mode()&0o111 != 0 { // a script of a skill stays one that can be run
		mode = 0o755
	}
	return b.write(name, data, mode)
}

// entry finds a name in a folder whatever its case, the exact spelling first:
// a folder made on Windows or a Mac may say agents.md.
func entry(dir string, names ...string) (string, bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", false
	}
	for _, want := range names {
		for _, e := range entries {
			if e.Name() == want {
				return e.Name(), true
			}
		}
	}
	for _, want := range names {
		for _, e := range entries {
			if strings.EqualFold(e.Name(), want) {
				return e.Name(), true
			}
		}
	}
	return "", false
}

func regular(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular()
}

func folder(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.IsDir()
}

var (
	notNameChar = regexp.MustCompile(`[^a-z0-9-]`)
	dashes      = regexp.MustCompile(`-+`)
	spaces      = regexp.MustCompile(`\s+`)
)

// maxSkillName is the longest name a skill is given: the name is a folder on
// the member's computer and a slash command in the app.
const maxSkillName = 64

// Names Windows keeps for its devices: a folder cannot be called one of them.
var deviceName = regexp.MustCompile(`^(con|prn|aux|nul|com[0-9]|lpt[0-9])$`)

// skillName makes a name OpenCode and a slash command can carry, the way the
// hosted runtime does: lower case, digits and dashes.
func skillName(raw, seed string) string {
	name := strings.ReplaceAll(strings.ToLower(raw), "_", "-")
	name = notNameChar.ReplaceAllString(spaces.ReplaceAllString(name, "-"), "-")
	name = strings.Trim(dashes.ReplaceAllString(name, "-"), "-")
	if len(name) > maxSkillName {
		name = strings.Trim(name[:maxSkillName], "-")
	}
	if name == "" {
		sum := sha256.Sum256([]byte(seed))
		name = "skill-" + hex.EncodeToString(sum[:])[:12]
	}
	if deviceName.MatchString(name) {
		name = "skill-" + name
	}
	return name
}

// frontMatter splits a skill's file into its YAML head and its body.
func frontMatter(text string) (head map[string]any, body string, err error) {
	text = strings.TrimPrefix(strings.ReplaceAll(text, "\r\n", "\n"), "\xef\xbb\xbf") // a byte order mark
	if !strings.HasPrefix(text, "---\n") {
		return nil, "", errors.New("it does not start with front matter (a block between --- lines)")
	}
	end := strings.Index(text[4:], "\n---")
	if end < 0 {
		return nil, "", errors.New("its front matter is not closed with ---")
	}
	raw, rest := text[4:4+end], text[4+end+4:]
	if _, after, found := strings.Cut(rest, "\n"); found {
		rest = after
	} else {
		rest = ""
	}
	if err := yaml.Unmarshal([]byte(raw), &head); err != nil {
		return nil, "", fmt.Errorf("its front matter is not valid YAML (%v)", err)
	}
	return head, rest, nil
}

// quoted writes a string as a YAML scalar. A JSON string is one.
func quoted(text string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(text)
	return strings.TrimSpace(buf.String())
}

// Folders of a skill that are nobody's resources. The app's own folder is one
// of them: a project that lies inside a skill would otherwise have the kit
// copied into itself.
var skippedDirs = map[string]bool{".git": true, "__pycache__": true, ".pytest_cache": true, ".mypy_cache": true,
	"node_modules": true, ".spark": true}

// skillFolder says whether an entry of a folder of skills may be a skill: a
// folder itself, not a link to one, and not a hidden one.
func skillFolder(e fs.DirEntry) bool { return e.IsDir() && !strings.HasPrefix(e.Name(), ".") }

// hostedOnly says whether a guide's front matter keeps it for the assistants
// the Portal hosts. The key is hosted_only, in any case, with a dash or a
// space for the underscore. True is true, and so are yes, on, y and 1, which
// other YAML readers take for true; false, no, off, n, 0 and no value are
// false. Any other value is unclear: the guide may be meant for the Portal
// alone, so it is not taken.
func hostedOnly(head map[string]any) (hosted, unclear bool) {
	key := strings.NewReplacer("-", "_", " ", "_")
	for name, value := range head {
		if strings.ToLower(key.Replace(strings.TrimSpace(name))) != "hosted_only" {
			continue
		}
		switch v := value.(type) {
		case nil:
		case bool:
			hosted = hosted || v
		case int:
			hosted, unclear = hosted || v == 1, unclear || (v != 0 && v != 1)
		case string:
			switch strings.ToLower(strings.TrimSpace(v)) {
			case "true", "yes", "on", "y", "1":
				hosted = true
			case "false", "no", "off", "n", "0", "":
			default:
				unclear = true
			}
		default:
			unclear = true
		}
	}
	return hosted, unclear && !hosted
}

// guidesDir is where a kit's guides are, as the instructions name the place.
const guidesDir = InstructionsDir + "/" + SkillsDir

// skill copies one skill folder into the kit, with the file OpenCode reads.
// guide says the folder is one of the instructions' own skills folder.
func (b *builder) skill(dir, folderName string, taken map[string]string, guide bool) error {
	file, ok := entry(dir, SkillFile, "skill.md")
	if !ok {
		return nil // not a skill: a folder of something else
	}
	label := folderName
	if guide {
		label = guidesDir + "/" + folderName // told from a skill's folder of the same name
		b.summary.Guides = append(b.summary.Guides, folderName)
	}
	skip := func(why string) { b.summary.Skipped = append(b.summary.Skipped, label+": "+why) }
	if !regular(filepath.Join(dir, file)) {
		if guide {
			skip("its " + file + " is not a file (a link or a folder), and a kit copies files only")
		}
		return nil
	}
	data, err := os.ReadFile(filepath.Join(dir, file))
	if err != nil {
		skip("its " + file + " could not be read")
		return nil
	}
	head, body, err := frontMatter(string(data))
	if err != nil {
		skip(err.Error())
		return nil
	}
	raw, _ := head["name"].(string)
	if strings.TrimSpace(raw) == "" {
		raw = folderName
	}
	if guide {
		switch hosted, unclear := hostedOnly(head); {
		case hosted:
			skip("it is for Portal-hosted assistants (hosted_only)")
			return nil
		case unclear:
			skip("its hosted_only is neither true nor false, so it may be for Portal-hosted assistants only")
			return nil
		}
		// The instructions point at a guide by its folder, so that is the
		// skill's name, whatever the front matter says; and only as it stands,
		// since a name that had to be changed is not the one they give.
		if skillName(folderName, dir) != folderName {
			skip("its folder's name cannot be a skill's name (lower case, digits and dashes, at most 64 characters), and a guide is the skill its folder names")
			return nil
		}
		raw = folderName
	}
	name := skillName(raw, dir)
	if other, dup := taken[name]; dup {
		skip("another skill, " + other + ", has the name " + name)
		return nil
	}
	taken[name] = label
	description, _ := head["description"].(string)
	if description = strings.TrimSpace(description); description == "" {
		// OpenCode leaves a skill without a description out of the list the agent picks from.
		description = "EFP skill " + raw
	}

	base := SkillsDir + "/" + name
	text := "---\nname: " + quoted(name) + "\ndescription: " + quoted(description) + "\n---\n" + body
	// A skill that cannot be copied is left out whole; the others are not held
	// up by it. Only a folder that is too much for a kit ends the build.
	files, size, sums, skipped := b.files, b.bytes, len(b.sums), len(b.summary.Skipped)
	leaveOut := func(err error) error {
		if errors.Is(err, errTooMuch) {
			return err
		}
		b.files, b.bytes, b.sums = files, size, b.sums[:sums]
		b.summary.Skipped = b.summary.Skipped[:skipped]
		_ = os.RemoveAll(filepath.Join(b.root, filepath.FromSlash(base)))
		delete(taken, name)
		skip("it could not be copied (" + err.Error() + ")")
		return nil
	}
	if err := b.write(base+"/"+SkillFile, []byte(text), 0o644); err != nil {
		return leaveOut(err)
	}
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // what cannot be read is not copied
		}
		rel, _ := filepath.Rel(dir, path)
		if rel == "." {
			return nil
		}
		if d.IsDir() {
			if skippedDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		// Regular files only: a link in a kit must not become one in the project.
		if !d.Type().IsRegular() || d.Name() == ".DS_Store" {
			return nil
		}
		if strings.EqualFold(d.Name(), SkillFile) {
			if filepath.Dir(rel) != "." {
				// OpenCode would offer it as a skill of its own, with a name
				// and a text that nothing here has looked at.
				skip("its file " + filepath.ToSlash(rel) + " is not copied, since a " + SkillFile + " below the top of a skill's folder would be a skill of its own")
			}
			return nil // the one at the top is written above
		}
		return b.copyFile(base+"/"+filepath.ToSlash(rel), path)
	})
	if err != nil {
		return leaveOut(err)
	}
	b.summary.Skills = append(b.summary.Skills, Skill{Name: name, Description: description})
	return nil
}

func (b *builder) read(src string) error {
	if name, ok := entry(src, AgentsFile); ok && regular(filepath.Join(src, name)) {
		if err := b.copyFile(AgentsFile, filepath.Join(src, name)); err != nil {
			return err
		}
		b.summary.Agents = true
	}

	instructions, hasInstructions := entry(src, InstructionsDir)
	if hasInstructions && folder(filepath.Join(src, instructions)) {
		entries, _ := os.ReadDir(filepath.Join(src, instructions))
		for _, e := range entries {
			if !e.Type().IsRegular() || !strings.EqualFold(filepath.Ext(e.Name()), ".md") {
				continue
			}
			// The ending in lower case: the server looks for *.md on a file
			// system that tells .MD from .md.
			name := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name())) + ".md"
			if err := b.copyFile(InstructionsDir+"/"+name, filepath.Join(src, instructions, e.Name())); err != nil {
				return err
			}
			b.summary.Instructions = append(b.summary.Instructions, name)
		}
	}

	b.starters(src)

	// The skills: in their own folder, or at the top as in a skills repository.
	root, own := src, false
	if name, ok := entry(src, SkillsDir); ok && folder(filepath.Join(src, name)) {
		root, own = filepath.Join(src, name), true
	}
	entries, _ := os.ReadDir(root)
	taken := map[string]string{}
	for _, e := range entries {
		if !skillFolder(e) {
			continue
		}
		if !own && hasInstructions && e.Name() == instructions {
			continue
		}
		if err := b.skill(filepath.Join(root, e.Name()), e.Name(), taken, false); err != nil {
			return err
		}
	}

	// The guides: the folders of the instructions' own skills folder. They come
	// after the skills, so that of two with one name the skill is the one kept.
	if !hasInstructions || !folder(filepath.Join(src, instructions)) {
		return nil
	}
	name, ok := entry(filepath.Join(src, instructions), SkillsDir)
	if !ok || !folder(filepath.Join(src, instructions, name)) {
		if info, err := os.Stat(filepath.Join(src, instructions, name)); ok && err == nil && info.IsDir() {
			b.summary.Skipped = append(b.summary.Skipped, guidesDir+": it is a link, and a kit copies no link")
		}
		return nil
	}
	guides := filepath.Join(src, instructions, name)
	entries, _ = os.ReadDir(guides)
	for _, e := range entries {
		if e.Type()&fs.ModeSymlink != 0 && !strings.HasPrefix(e.Name(), ".") {
			// The instructions may point at it all the same: it is a guide
			// the kit does not hold.
			if info, err := os.Stat(filepath.Join(guides, e.Name())); err != nil || info.IsDir() {
				b.summary.Guides = append(b.summary.Guides, e.Name())
				b.summary.Skipped = append(b.summary.Skipped, guidesDir+"/"+e.Name()+": it is a link, and a kit copies no link")
			}
			continue
		}
		if !skillFolder(e) {
			continue
		}
		if err := b.skill(filepath.Join(guides, e.Name()), e.Name(), taken, true); err != nil {
			return err
		}
	}
	return nil
}

// The places of a project folder where OpenCode (1.19) finds skills of its
// own accord, beside the folders its configuration names: the project's own
// configuration folder, and the folders where other agents keep skills. It
// takes every SKILL.md under them, however deep, by the name its front
// matter gives.
var projectSkillPlaces = [][]string{{".opencode", "skill"}, {".opencode", "skills"}, {".claude", "skills"}, {".agents", "skills"}}

// projectSkill is a skill OpenCode finds in a project folder: the name it
// goes by, and its file's path in the folder.
type projectSkill struct{ name, path string }

// The most entries of a project's folders of skills looked at: a folder that
// holds more is not one of skills, and the search ends there.
const maxProjectEntries = 20000

// projectSkills lists the skills OpenCode finds in a project folder of its
// own accord, in the order of their paths. It follows links, as OpenCode
// does; a link to /workspace/... leads into the project folder, as it does in
// the sandbox.
func projectSkills(project string) []projectSkill {
	var out []projectSkill
	seen := map[string]bool{}
	left := maxProjectEntries
	var walk func(dir, rel string)
	walk = func(dir, rel string) {
		real, err := filepath.EvalSymlinks(dir)
		if err != nil || seen[real] {
			return
		}
		seen[real] = true
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if left--; left < 0 {
				return
			}
			full, inner := filepath.Join(dir, e.Name()), path.Join(rel, e.Name())
			info, err := os.Stat(full)
			if err != nil && e.Type()&fs.ModeSymlink != 0 {
				if target, _ := os.Readlink(full); target == "/workspace" || strings.HasPrefix(target, "/workspace/") {
					full = filepath.Join(project, filepath.FromSlash(strings.TrimPrefix(target, "/workspace")))
					info, err = os.Stat(full)
				}
			}
			switch {
			case err != nil:
			case info.IsDir():
				walk(full, inner)
			case info.Mode().IsRegular() && strings.EqualFold(e.Name(), SkillFile):
				if name, ok := openCodeName(full); ok {
					out = append(out, projectSkill{name, inner})
				}
			}
		}
	}
	for _, place := range projectSkillPlaces {
		dir, rel, found := project, "", true
		for _, part := range place {
			name, ok := entry(dir, part)
			if !ok {
				found = false
				break
			}
			dir, rel = filepath.Join(dir, name), path.Join(rel, name)
		}
		if found {
			walk(dir, rel)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].path < out[j].path })
	return out
}

// openCodeName is the name OpenCode gives the skill in a file: the name its
// front matter holds, read as OpenCode reads it. OpenCode takes a value with
// a colon in it that is not quoted, as a YAML reader does not.
func openCodeName(file string) (string, bool) {
	f, err := os.Open(file)
	if err != nil {
		return "", false
	}
	defer f.Close()
	data := make([]byte, 1<<20) // the front matter is at the start
	n, _ := f.Read(data)
	text := string(data[:n])
	head, _, err := frontMatter(text)
	if err != nil {
		head, _, err = frontMatter(colonsQuoted(text))
	}
	if err != nil {
		return "", false
	}
	name, ok := head["name"].(string)
	return name, ok
}

var (
	frontBlock = regexp.MustCompile(`^---\r?\n([\s\S]*?)\r?\n---`)
	topEntry   = regexp.MustCompile(`^([a-zA-Z_][a-zA-Z0-9_]*)\s*:\s*(.*)$`)
)

// colonsQuoted does to a skill's front matter what OpenCode does to one that
// is not YAML: a value at the top that holds a colon and is not quoted
// becomes a block of text.
func colonsQuoted(text string) string {
	block := frontBlock.FindStringSubmatchIndex(text)
	if block == nil {
		return text
	}
	var lines []string
	for _, line := range strings.Split(text[block[2]:block[3]], "\n") {
		line = strings.TrimSuffix(line, "\r")
		trimmed := strings.TrimSpace(line)
		m := topEntry.FindStringSubmatch(line)
		value := ""
		if m != nil {
			value = strings.TrimSpace(m[2])
		}
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || line != strings.TrimLeft(line, " \t") || m == nil ||
			value == "" || value == ">" || value == "|" || strings.HasPrefix(value, `"`) || strings.HasPrefix(value, "'") ||
			!strings.Contains(value, ":") {
			lines = append(lines, line)
			continue
		}
		lines = append(lines, m[1]+": |-", "  "+value)
	}
	return text[:block[2]] + strings.Join(lines, "\n") + text[block[3]:]
}

// InProject is what the kit s gives an agent whose project folder is
// project. OpenCode offers the skills the project folder holds itself beside
// the kit's, and of two skills with one name it keeps either. So a guide that
// such a skill has the name of is not offered: it is taken out of the skills,
// Withheld then names it, and a line says which file of the project has the
// name.
func InProject(s Summary, project string) Summary {
	if len(s.Guides) == 0 {
		return s
	}
	rivals := map[string]bool{}
	var lines []string
	for _, found := range projectSkills(project) {
		if !slices.Contains(s.Guides, found.name) {
			continue
		}
		rivals[found.name] = true
		lines = append(lines, found.path+": a skill of the project folder has the name of the guide "+found.name+
			", so the agent is offered neither")
	}
	if len(lines) == 0 {
		return s
	}
	s.Skills = slices.DeleteFunc(slices.Clone(s.Skills), func(skill Skill) bool { return rivals[skill.Name] })
	s.Skipped = append(slices.Clone(s.Skipped), lines...)
	return s
}

// stamp names a set of files, each given as "<path>\x00<sha256>".
func stamp(sums []string) string {
	sort.Strings(sums)
	sum := sha256.Sum256([]byte(strings.Join(sums, "\n")))
	return hex.EncodeToString(sum[:])[:24]
}

// holds says whether dst holds exactly the files a stamp names: a copy that
// was changed in the project folder is not the kit any more. What a build
// leaves out anyway does not count: a skill that was run may have left its
// interpreter's cache beside it.
func holds(dst, want string) bool {
	var sums []string
	err := filepath.WalkDir(dst, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dst, path)
		if d.IsDir() {
			if rel != "." && skippedDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if rel == summaryFile || d.Name() == ".DS_Store" {
			return nil
		}
		if !d.Type().IsRegular() {
			return errors.New("not a file")
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		sums = append(sums, filepath.ToSlash(rel)+"\x00"+hex.EncodeToString(sum[:]))
		return nil
	})
	return err == nil && stamp(sums) == want
}

// stage reads src into the folder dst.new and says what the kit holds. The
// caller removes the folder.
func stage(src, dst string) (fresh string, s Summary, err error) {
	fresh = dst + ".new"
	// A folder the member picked may be reached through a link; what lies
	// inside it is copied only where it is a file or a folder itself.
	if info, err := os.Stat(src); err != nil || !info.IsDir() {
		return fresh, Summary{}, fmt.Errorf("%s is not a folder", src)
	}
	if err := os.RemoveAll(fresh); err != nil {
		return fresh, Summary{}, err
	}
	if err := os.MkdirAll(fresh, 0o755); err != nil {
		return fresh, Summary{}, err
	}
	b := &builder{root: fresh, summary: Summary{Instructions: []string{}, Skills: []Skill{}, Skipped: []string{}, Cards: []Card{}}}
	if err := b.read(src); err != nil {
		return fresh, Summary{}, err
	}
	if b.summary.Empty() {
		if len(b.summary.Skipped) > 0 {
			return fresh, b.summary, fmt.Errorf("no skill of the folder could be used: %s", strings.Join(b.summary.Skipped, "; "))
		}
		return fresh, b.summary, ErrEmpty
	}
	b.summary.Stamp = stamp(b.sums)
	return fresh, b.summary, nil
}

// Build makes dst the kit found in src and says what it holds. A dst that
// holds the same files already is left untouched, so a server that is reading
// it is not disturbed; one that says it does and holds something else is
// written again. On an error dst is as it was.
func Build(src, dst string) (Summary, error) {
	fresh, summary, err := stage(src, dst)
	defer os.RemoveAll(fresh)
	if err != nil {
		return summary, err
	}
	data, _ := json.MarshalIndent(summary, "", "  ")
	if old, ok := Read(dst); ok && old.Stamp == summary.Stamp && holds(dst, summary.Stamp) {
		// The same files. What was skipped, and why, may read differently now:
		// the server does not read that file.
		if was, _ := os.ReadFile(filepath.Join(dst, summaryFile)); !bytes.Equal(was, data) {
			_ = os.WriteFile(filepath.Join(dst, summaryFile), data, 0o644)
		}
		return summary, nil
	}
	if err := os.WriteFile(filepath.Join(fresh, summaryFile), data, 0o644); err != nil {
		return Summary{}, err
	}
	// The kit that is there is moved aside whole before the new one takes its
	// place, and put back if that fails: a folder that is in use is then left
	// as it was, not half removed.
	old := dst + ".old"
	if err := os.RemoveAll(old); err != nil {
		return Summary{}, err
	}
	if err := os.Rename(dst, old); err != nil && !os.IsNotExist(err) {
		return Summary{}, fmt.Errorf("the kit in the project folder is in use and could not be replaced: %w", err)
	}
	if err := os.Rename(fresh, dst); err != nil {
		_ = os.Rename(old, dst)
		return Summary{}, err
	}
	_ = os.RemoveAll(old)
	return summary, nil
}

// Peek says what Build would make of src, and leaves dst as it is: for a kit
// that has to wait because a server is reading the one in dst.
func Peek(src, dst string) (Summary, error) {
	fresh, summary, err := stage(src, dst)
	_ = os.RemoveAll(fresh)
	return summary, err
}

// Read says what the kit in dst holds; ok is false when there is none.
func Read(dst string) (Summary, bool) {
	data, err := os.ReadFile(filepath.Join(dst, summaryFile))
	if err != nil {
		return Summary{}, false
	}
	s := Summary{}
	if json.Unmarshal(data, &s) != nil || s.Stamp == "" {
		return Summary{}, false
	}
	if s.Instructions == nil {
		s.Instructions = []string{}
	}
	if s.Skills == nil {
		s.Skills = []Skill{}
	}
	if s.Skipped == nil {
		s.Skipped = []string{}
	}
	if s.Cards == nil {
		s.Cards = []Card{}
	}
	return s, true
}

// Remove takes the kit out of a project folder.
func Remove(dst string) error {
	_ = os.RemoveAll(dst + ".new")
	_ = os.RemoveAll(dst + ".old")
	return os.RemoveAll(dst)
}
