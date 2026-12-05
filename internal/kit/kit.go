// Package kit puts an agent's instructions and skills where the OpenCode
// server in its sandbox reads them: the folder <project>/.efp-desktop/kit.
//
// A kit is read from a folder laid out the way the EFP Portal hands one out
// for an assistant type, which is also how a member lays out a folder of
// their own:
//
//	AGENTS.md              what the agent is told about itself
//	instructions/*.md      more of the same, one subject a file
//	skills/<name>/SKILL.md one folder a skill, with whatever the skill needs
//
// The skills may also sit at the top of the folder, as they do in a skills
// repository. A skill's file may be called skill.md, and its front matter may
// hold whatever its authors keep there: OpenCode wants SKILL.md with a name
// and a description, so that is what Build writes. The skills themselves are
// not changed; the copy in the project folder is.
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
	Stamp        string   `json:"stamp"`   // names the content: the same stamp, the same files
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

func (b *builder) room(size int64) error {
	b.files++
	b.bytes += size
	if b.files > limitFiles || b.bytes > limitBytes {
		return fmt.Errorf("the folder holds more than a kit may (%d files, %d MB)", limitFiles, limitBytes>>20)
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

// skillName makes a name OpenCode and a slash command can carry, the way the
// hosted runtime does: lower case, digits and dashes.
func skillName(raw, seed string) string {
	name := strings.ReplaceAll(strings.ToLower(raw), "_", "-")
	name = notNameChar.ReplaceAllString(spaces.ReplaceAllString(name, "-"), "-")
	name = strings.Trim(dashes.ReplaceAllString(name, "-"), "-")
	if name == "" {
		sum := sha256.Sum256([]byte(seed))
		name = "skill-" + hex.EncodeToString(sum[:])[:12]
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

// Folders of a skill that are nobody's resources.
var skippedDirs = map[string]bool{".git": true, "__pycache__": true, ".pytest_cache": true, ".mypy_cache": true, "node_modules": true}

// skill copies one skill folder into the kit, with the file OpenCode reads.
func (b *builder) skill(dir, folderName string, taken map[string]string) error {
	file, ok := entry(dir, SkillFile, "skill.md")
	if !ok || !regular(filepath.Join(dir, file)) {
		return nil // not a skill: a folder of something else
	}
	skip := func(why string) { b.summary.Skipped = append(b.summary.Skipped, folderName+": "+why) }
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
	name := skillName(raw, dir)
	if other, dup := taken[name]; dup {
		skip("another skill, " + other + ", has the name " + name)
		return nil
	}
	taken[name] = folderName
	description, _ := head["description"].(string)
	if description = strings.TrimSpace(description); description == "" {
		// OpenCode leaves a skill without a description out of the list the agent picks from.
		description = "EFP skill " + raw
	}

	base := SkillsDir + "/" + name
	text := "---\nname: " + quoted(name) + "\ndescription: " + quoted(description) + "\n---\n" + body
	if err := b.write(base+"/"+SkillFile, []byte(text), 0o644); err != nil {
		return err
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
		if filepath.Dir(rel) == "." && strings.EqualFold(d.Name(), SkillFile) {
			return nil
		}
		return b.copyFile(base+"/"+filepath.ToSlash(rel), path)
	})
	if err != nil {
		return err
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

	// The skills: in their own folder, or at the top as in a skills repository.
	root, own := src, false
	if name, ok := entry(src, SkillsDir); ok && folder(filepath.Join(src, name)) {
		root, own = filepath.Join(src, name), true
	}
	entries, _ := os.ReadDir(root)
	taken := map[string]string{}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if !own && hasInstructions && e.Name() == instructions {
			continue
		}
		if err := b.skill(filepath.Join(root, e.Name()), e.Name(), taken); err != nil {
			return err
		}
	}
	return nil
}

// Build makes dst the kit found in src and says what it holds. A dst that
// holds the same kit already is left untouched, so a server that is reading
// it is not disturbed. On an error dst is as it was.
func Build(src, dst string) (Summary, error) {
	if !folder(src) {
		return Summary{}, fmt.Errorf("%s is not a folder", src)
	}
	fresh := dst + ".new"
	if err := os.RemoveAll(fresh); err != nil {
		return Summary{}, err
	}
	defer os.RemoveAll(fresh)
	if err := os.MkdirAll(fresh, 0o755); err != nil {
		return Summary{}, err
	}
	b := &builder{root: fresh, summary: Summary{Instructions: []string{}, Skills: []Skill{}, Skipped: []string{}}}
	if err := b.read(src); err != nil {
		return Summary{}, err
	}
	if b.summary.Empty() {
		if len(b.summary.Skipped) > 0 {
			return b.summary, fmt.Errorf("no skill of the folder could be used: %s", strings.Join(b.summary.Skipped, "; "))
		}
		return b.summary, ErrEmpty
	}
	sort.Strings(b.sums)
	sum := sha256.Sum256([]byte(strings.Join(b.sums, "\n")))
	b.summary.Stamp = hex.EncodeToString(sum[:])[:24]

	if old, ok := Read(dst); ok && old.Stamp == b.summary.Stamp {
		// The same files; what was skipped, and why, may read differently now.
		old.Skipped = b.summary.Skipped
		return old, nil
	}
	data, _ := json.MarshalIndent(b.summary, "", "  ")
	if err := os.WriteFile(filepath.Join(fresh, summaryFile), data, 0o644); err != nil {
		return Summary{}, err
	}
	if err := os.RemoveAll(dst); err != nil {
		return Summary{}, fmt.Errorf("the kit in the project folder is in use and could not be replaced: %w", err)
	}
	if err := os.Rename(fresh, dst); err != nil {
		return Summary{}, err
	}
	return b.summary, nil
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
	return s, true
}

// Remove takes the kit out of a project folder.
func Remove(dst string) error {
	_ = os.RemoveAll(dst + ".new")
	return os.RemoveAll(dst)
}
