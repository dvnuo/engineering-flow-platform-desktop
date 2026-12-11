package kit

// The skills a project folder holds of its own, as OpenCode (1.19.6) in a
// sandbox finds them besides the kit's.
//
// OpenCode looks in the project's .opencode/skill and .opencode/skills
// folders, and in its .claude/skills and .agents/skills, which Spark's script
// does not turn off; and in the folders that the project's own configuration
// names under skills.paths. In each it takes every SKILL.md, in any case on
// Windows and a Mac, however deep, through links to folders as well. It skips
// hidden folders, except in .claude/skills and .agents/skills, and nothing
// else: a node_modules folder is searched too. It names a skill by the name
// in its front matter, which it reads leniently.
//
// It also looks in the home folder and in every folder above the project, up
// to its git repository's top, or to the top of the file system in a folder
// that is in none. In a sandbox the home is the sandbox's own and only / is
// above /workspace, so the project folder is all of this that Spark can see.

import (
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// ProjectSkillDirs are the folders of a project's own skills that OpenCode
// offers besides the kit's, from the project folder on.
var ProjectSkillDirs = []string{".opencode/skill", ".opencode/skills", ".claude/skills", ".agents/skills"}

// hiddenToo says whether OpenCode looks into hidden folders under a folder of
// ProjectSkillDirs: it does under the other agents' folders, not under .opencode.
func hiddenToo(top string) bool { return !strings.HasPrefix(top, ".opencode/") }

// projectConfigs are the project's own configuration files, in the order
// OpenCode reads them: what one names under skills.paths replaces what an
// earlier one named.
var projectConfigs = []string{"opencode.json", "opencode.jsonc", ".opencode/opencode.json", ".opencode/opencode.jsonc"}

// ProjectSkillPaths are the folders of skills that the project's own
// configuration names under skills.paths, as written there, each once. They
// are taken from every one of its files that names some: OpenCode keeps the
// last file's list alone, but Spark's own list replaces them all. OpenCode
// takes a path that is not absolute from the project folder.
func ProjectSkillPaths(project string) []string {
	var paths []string
	for _, name := range projectConfigs {
		data, err := os.ReadFile(filepath.Join(project, filepath.FromSlash(name)))
		if err != nil {
			continue
		}
		var config struct {
			Skills struct {
				Paths []string `json:"paths"`
			} `json:"skills"`
		}
		if json.Unmarshal(plainJSON(data), &config) != nil {
			continue // OpenCode refuses to start with it
		}
		for _, p := range config.Skills.Paths {
			if p = strings.TrimSpace(p); p != "" && !slices.Contains(paths, p) {
				paths = append(paths, p)
			}
		}
	}
	return paths
}

// plainJSON is JSON with comments, as OpenCode reads it, without them and
// without a comma before a closing bracket.
func plainJSON(data []byte) []byte {
	out := make([]byte, 0, len(data))
	for i := 0; i < len(data); i++ {
		switch c := data[i]; {
		case c == '"':
			// A string, whole, with what it escapes.
			j := i + 1
			for ; j < len(data) && data[j] != '"'; j++ {
				if data[j] == '\\' {
					j++
				}
			}
			out = append(out, data[i:min(j+1, len(data))]...)
			i = j
		case c == '/' && i+1 < len(data) && data[i+1] == '/':
			for i < len(data) && data[i] != '\n' {
				i++
			}
			i--
		case c == '/' && i+1 < len(data) && data[i+1] == '*':
			end := strings.Index(string(data[i+2:]), "*/")
			if end < 0 {
				return out
			}
			i += end + 3
		case c == ']' || c == '}':
			trimmed := strings.TrimRight(string(out), " \t\r\n")
			if strings.HasSuffix(trimmed, ",") {
				out = append([]byte(strings.TrimSuffix(trimmed, ",")), out[len(trimmed):]...)
			}
			out = append(out, c)
		default:
			out = append(out, c)
		}
	}
	return out
}

// Twin is a skill of a project's own with the name of a guide of the kit:
// OpenCode offers either of the two under that name.
type Twin struct {
	Name string // the guide's
	Dir  string // the twin's folder, from the project folder on, with / between its parts
}

// Twins are the skills of the project's own that bear one of the names, as
// OpenCode finds and names them, each where OpenCode would show it.
func Twins(project string, names []string) []Twin {
	var twins []Twin
	if len(names) == 0 {
		return twins
	}
	look := func(root string, hidden bool) {
		skillFiles(root, hidden, func(file string) {
			data, err := os.ReadFile(file)
			if err != nil {
				return // what cannot be read is not offered either
			}
			name := offeredName(string(data))
			if !slices.Contains(names, name) {
				return
			}
			rel, err := filepath.Rel(project, filepath.Dir(file))
			if twin := (Twin{Name: name, Dir: filepath.ToSlash(rel)}); err == nil && !slices.Contains(twins, twin) {
				twins = append(twins, twin)
			}
		})
	}
	for _, top := range ProjectSkillDirs {
		look(filepath.Join(project, filepath.FromSlash(top)), hiddenToo(top))
	}
	for _, p := range ProjectSkillPaths(project) {
		if rel, ok := inProject(p); ok {
			look(filepath.Join(project, filepath.FromSlash(rel)), false)
		}
	}
	return twins
}

// inProject is a path of the project's configuration from the project folder
// on, if it is in the project folder: one from the sandbox's home or from
// elsewhere in the sandbox is not to be seen from here. Spark's own folder,
// which holds the kit, is not the project's.
func inProject(p string) (string, bool) {
	p = strings.ReplaceAll(p, `\`, "/")
	switch {
	case p == "/workspace" || strings.HasPrefix(p, "/workspace/"):
		p = "." + strings.TrimPrefix(p, "/workspace")
	case strings.HasPrefix(p, "~") || strings.HasPrefix(p, "/") || filepath.IsAbs(p):
		return "", false
	}
	p = path.Clean(p)
	if !filepath.IsLocal(filepath.FromSlash(p)) && p != "." || p == ".spark" || strings.HasPrefix(p, ".spark/") {
		return "", false
	}
	return p, true
}

// skillFiles calls found for every SKILL.md under root, in any case, as
// OpenCode's search finds them: through links to folders, but never into a
// folder that a link leads back to from inside it, and into hidden folders
// only when hidden is true.
func skillFiles(root string, hidden bool, found func(file string)) {
	var walk func(dir string, above []os.FileInfo)
	walk = func(dir string, above []os.FileInfo) {
		info, err := os.Stat(dir) // through a link
		if err != nil || !info.IsDir() || slices.ContainsFunc(above, func(a os.FileInfo) bool { return os.SameFile(a, info) }) {
			return
		}
		above = append(above, info)
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, e := range entries {
			if !hidden && strings.HasPrefix(e.Name(), ".") {
				continue
			}
			file := filepath.Join(dir, e.Name())
			kind := e.Type()
			if !kind.IsDir() && !kind.IsRegular() { // a link, or on Windows a junction: what it leads to
				target, err := os.Stat(file)
				if err != nil {
					continue
				}
				kind = target.Mode().Type()
			}
			switch {
			case kind.IsDir():
				walk(file, above)
			case kind.IsRegular() && strings.EqualFold(e.Name(), SkillFile):
				found(file)
			}
		}
	}
	walk(root, nil)
}

// offeredName is the name of the skill a SKILL.md is, as OpenCode reads it:
// the front matter, between a line that starts with --- and the next, is
// YAML; where it is not valid YAML, as with an unquoted value that holds a
// colon or starts with a backtick, which OpenCode puts right before it reads
// the file again, the name is taken from its line. A file without front
// matter, or without a name in it, is no skill OpenCode offers.
func offeredName(text string) string {
	text = strings.TrimPrefix(strings.ReplaceAll(text, "\r\n", "\n"), "\xef\xbb\xbf")
	if !strings.HasPrefix(text, "---") || strings.HasPrefix(text, "----") {
		return ""
	}
	// What follows the dashes on the first line names the language, YAML
	// when it is blank: the front matter starts after it.
	rest := text[3:]
	if line, _, _ := strings.Cut(rest, "\n"); strings.TrimSpace(line) != "" {
		rest = rest[len(line):]
	}
	block := rest
	if end := strings.Index(rest, "\n---"); end >= 0 {
		block = rest[:end]
	}
	var head map[string]any
	if yaml.Unmarshal([]byte(block), &head) == nil {
		if name, ok := head["name"].(string); ok {
			return name
		}
	}
	for line := range strings.Lines(block) {
		key, value, ok := strings.Cut(strings.TrimRight(line, "\r\n"), ":")
		if !ok || strings.TrimRight(key, " \t") != "name" { // a key of the top level
			continue
		}
		value = strings.TrimSpace(value)
		if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
			return value[1 : len(value)-1]
		}
		if before, _, found := strings.Cut(value, " #"); found {
			value = strings.TrimSpace(before)
		}
		return value
	}
	return ""
}
