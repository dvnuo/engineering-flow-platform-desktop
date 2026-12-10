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
// name as it stands. A guide is refused for whatever a skill is refused for,
// and each guide refused is listed with its reason. As with the skills, a
// hidden folder, a folder that is a link and a SKILL.md that is not a file
// are not read, and nothing is listed for them.
//
// OpenCode takes every SKILL.md under a folder of skills for a skill, however
// deep. One below the top of a guide's folder is therefore not copied, and is
// listed: it would be a skill that is not checked for hosted_only or for its
// name.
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
	Guides       []string `json:"guides,omitempty"` // the names of the skills that are guides
	Skipped      []string `json:"skipped"`          // what was left out, and why, a line each
	Stamp        string   `json:"stamp"`            // names the content: the same stamp, the same files
	// What a chat with no messages yet shows (starters.go). Not files of the
	// kit, so not part of its stamp.
	Welcome string `json:"welcome"`
	Cards   []Card `json:"cards"`
}

// Empty says the kit gives the agent nothing.
func (s Summary) Empty() bool { return !s.Agents && len(s.Instructions) == 0 && len(s.Skills) == 0 }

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
	if !ok || !regular(filepath.Join(dir, file)) {
		return nil // not a skill: a folder of something else
	}
	label := folderName
	if guide {
		label = guidesDir + "/" + folderName // told from a skill's folder of the same name
	}
	skip := func(why string) { b.summary.Skipped = append(b.summary.Skipped, label+": "+why) }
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
		// since a name that had to be changed is not the one they give. A
		// device's name is a plain one that no folder on Windows can have.
		if deviceName.MatchString(folderName) {
			skip("its folder's name is one Windows keeps for a device, so no folder of a kit can have it")
			return nil
		}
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
			if filepath.Dir(rel) == "." {
				return nil // the one at the top is written above
			}
			if guide {
				// OpenCode would offer it as a skill of its own, which nothing
				// here has checked for hosted_only or for its name.
				skip("its file " + filepath.ToSlash(rel) + " is not copied, since a " + SkillFile + " below the top of a guide's folder would be a skill of its own")
				return nil
			}
		}
		return b.copyFile(base+"/"+filepath.ToSlash(rel), path)
	})
	if err != nil {
		return leaveOut(err)
	}
	b.summary.Skills = append(b.summary.Skills, Skill{Name: name, Description: description})
	if guide {
		b.summary.Guides = append(b.summary.Guides, name)
	}
	return nil
}

// ProjectSkillDirs are the folders of a project's own skills that OpenCode
// (1.19.6) in a sandbox offers besides the kit's, each searched however deep
// for SKILL.md: .opencode's skill and skills folders, and those of the other
// agents, which Spark's script does not turn off.
var ProjectSkillDirs = []string{".opencode/skill", ".opencode/skills", ".claude/skills", ".agents/skills"}

// Twin is a skill of a project's own with the name of a guide of the kit:
// OpenCode offers either of the two under that name.
type Twin struct {
	Name string // the guide's
	Dir  string // the twin's folder, from the project folder on, with / between its parts
}

// Twins are the skills in a project's own folders of skills that bear the
// name of one of the guides, as OpenCode names a skill: by the name in its
// front matter.
func Twins(project string, guides []string) []Twin {
	var twins []Twin
	if len(guides) == 0 {
		return twins
	}
	for _, top := range ProjectSkillDirs {
		root := filepath.Join(project, filepath.FromSlash(top))
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || d.Name() != SkillFile {
				return nil // what cannot be read is not offered either
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return nil
			}
			head, _, err := frontMatter(string(data))
			if err != nil {
				return nil
			}
			if name, _ := head["name"].(string); slices.Contains(guides, name) {
				rel, _ := filepath.Rel(project, filepath.Dir(path))
				twins = append(twins, Twin{Name: name, Dir: filepath.ToSlash(rel)})
			}
			return nil
		})
	}
	return twins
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
		return nil
	}
	guides := filepath.Join(src, instructions, name)
	entries, _ = os.ReadDir(guides)
	for _, e := range entries {
		if !skillFolder(e) {
			continue
		}
		if err := b.skill(filepath.Join(guides, e.Name()), e.Name(), taken, true); err != nil {
			return err
		}
	}
	return nil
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
