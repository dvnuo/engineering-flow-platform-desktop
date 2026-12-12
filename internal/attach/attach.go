// Package attach puts what the member attaches into an assistant's project,
// where its sandbox can read it: a file or a folder copied under a name that
// is not taken yet, and what was pasted, under a name that is safe to use.
package attach

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The most a folder copied into a project may hold. What a copy leaves out
// does not count. Tests lower them.
var (
	maxFolderBytes int64 = 500 << 20
	maxFolderItems       = 20000
)

// leftOut are what a folder copy leaves out: large, and made again from the rest.
var leftOut = map[string]bool{".git": true, "node_modules": true}

// Folder copies the folder source into dir under a name that is not
// taken yet. It leaves out .git, node_modules, links and anything else that
// is neither a file nor a folder, and it refuses a folder over the limits
// before it copies anything.
func Folder(dir, source string) (string, error) {
	if real, err := filepath.EvalSymlinks(source); err == nil {
		source = real
	}
	base := filepath.Base(source)
	if filepath.Dir(source) == source {
		return "", errors.New("a whole drive cannot be attached; choose a folder on it")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(dir); err == nil && within(source, real) {
		return "", fmt.Errorf("%s holds the project folder, so it cannot be copied into it", base)
	}
	return copyFolder(byPath(dir), base,
		func(visit func(string, fs.DirEntry) error) error { return walk(source, visit) },
		func(rel string) (*os.File, error) { return os.Open(filepath.Join(source, rel)) })
}

// A place is the folder a copy goes into: by its path, as what the member
// attaches goes, or below a root that a project folder was opened as, as what
// a model has copied goes (across.go). A name is a path below the folder.
type place interface {
	Mkdir(name string, perm fs.FileMode) error
	OpenFile(name string, flag int, perm fs.FileMode) (*os.File, error)
	Remove(name string) error
	RemoveAll(name string) error
}

type byPath string

func (p byPath) Mkdir(name string, perm fs.FileMode) error {
	return os.Mkdir(filepath.Join(string(p), name), perm)
}

func (p byPath) OpenFile(name string, flag int, perm fs.FileMode) (*os.File, error) {
	return os.OpenFile(filepath.Join(string(p), name), flag, perm)
}

func (p byPath) Remove(name string) error    { return os.Remove(filepath.Join(string(p), name)) }
func (p byPath) RemoveAll(name string) error { return os.RemoveAll(filepath.Join(string(p), name)) }

// copyFolder copies a folder into a place under a name like base that is not
// taken yet. walk visits what the folder holds and open opens a file of it,
// each by its path below the folder. Nothing is copied when the folder is
// over the limits.
func copyFolder(to place, base string, walk func(visit func(rel string, d fs.DirEntry) error) error, open func(rel string) (*os.File, error)) (string, error) {
	if err := walk(func(string, fs.DirEntry) error { return nil }); err != nil {
		return "", fmt.Errorf("%s: %w", base, err)
	}
	name := ""
	for n := 1; n < 1000 && name == ""; n++ {
		try := base
		if n > 1 {
			try = fmt.Sprintf("%s-%d", base, n)
		}
		err := to.Mkdir(try, 0o755)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		name = try
	}
	if name == "" {
		return "", fmt.Errorf("too many folders named %s", base)
	}
	err := walk(func(rel string, d fs.DirEntry) error {
		if d.IsDir() {
			return to.Mkdir(filepath.Join(name, rel), 0o755)
		}
		in, err := open(rel)
		if err != nil {
			return err
		}
		defer in.Close()
		return copyFile(in, to, filepath.Join(name, rel))
	})
	if err != nil {
		_ = to.RemoveAll(name)
		return "", fmt.Errorf("%s: %w", base, err)
	}
	return name, nil
}

// walk visits what Folder copies, by its path relative to source
// and a folder before what it holds. It stops with an error once the folder
// is over the limits.
func walk(source string, visit func(rel string, d fs.DirEntry) error) error {
	var t taken
	return filepath.WalkDir(source, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == source {
			return nil
		}
		if take, err := t.takes(d); err != nil {
			return err
		} else if !take {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		return visit(rel, d)
	})
}

// taken counts what a folder copy has taken so far.
type taken struct {
	items int
	size  int64
}

// takes says whether a folder copy takes what a folder holds there, and
// counts it. It is an error once the folder is over the limits.
func (t *taken) takes(d fs.DirEntry) (bool, error) {
	// A link, a junction or a device is not followed, nor copied.
	if leftOut[d.Name()] || (d.Type() != 0 && d.Type() != fs.ModeDir) {
		return false, nil
	}
	if t.items++; t.items > maxFolderItems {
		return false, fmt.Errorf("it holds more than %d files and folders, not counting .git and node_modules; choose a smaller folder", maxFolderItems)
	}
	if !d.IsDir() {
		info, err := d.Info()
		if err != nil {
			return false, err
		}
		if t.size += info.Size(); t.size > maxFolderBytes {
			return false, fmt.Errorf("it is larger than %d MB, not counting .git and node_modules; choose a smaller folder", maxFolderBytes>>20)
		}
	}
	return true, nil
}

// copyFile copies an open file to a new name in a place.
func copyFile(in *os.File, to place, name string) error {
	out, err := to.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	return err
}

// PastedName makes a name the browser gave a pasted file safe to use as a
// file name; a screenshot has none of its own.
func PastedName(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '-'
		}
		return r
	}, strings.TrimSpace(name))
	name = strings.Trim(name, ". ")
	if runes := []rune(name); len(runes) > 120 {
		ext := filepath.Ext(name)
		if len([]rune(ext)) > 16 {
			ext = ""
		}
		name = strings.TrimRight(string(runes[:120-len([]rune(ext))]), ". ") + ext
	}
	if name == "" || name == "-" {
		name = "pasted"
	}
	// A browser calls every pasted picture image.png.
	if strings.EqualFold(name, "image.png") {
		name = "screenshot-" + time.Now().Format("20060102-150405") + ".png"
	}
	return name
}

// File copies a file into dir under a name that is not taken yet.
func File(dir, source string) (string, error) {
	in, err := os.Open(source)
	if err != nil {
		return "", err
	}
	defer in.Close()
	return Write(dir, filepath.Base(source), in)
}

// Write writes content into dir as base, or under a numbered name when
// base is taken.
func Write(dir, base string, content io.Reader) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return write(byPath(dir), base, content)
}

// write writes content into a place as base, or under a numbered name when
// base is taken.
func write(to place, base string, content io.Reader) (string, error) {
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	for n := 1; n < 1000; n++ {
		name := base
		if n > 1 {
			name = fmt.Sprintf("%s-%d%s", stem, n, ext)
		}
		out, err := to.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		_, err = io.Copy(out, content)
		if closeErr := out.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			_ = to.Remove(name)
			return "", err
		}
		return name, nil
	}
	return "", fmt.Errorf("too many files named %s", base)
}

// within reports whether path is root or inside it.
func within(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// ErrLinked is RealFolder's refusal.
var ErrLinked = errors.New("is a link or a junction, or not a folder, and Spark does not write through it")

// RealFolder checks a folder of a project that Spark writes into (uploads,
// .spark) by what it is itself, not where it leads (Lstat): a folder, or
// nothing yet. A link, a junction or anything else that the sandbox could
// have put there is refused with ErrLinked; the error names no path.
func RealFolder(path string) error {
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return errors.New("could not be read")
	case info.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 || !info.IsDir():
		return ErrLinked
	}
	return nil
}

// MakeDir makes dir, a folder in project, with no link or junction on the
// way down to it: the sandbox writes the project, and could have left one.
func MakeDir(project, dir string) error {
	rel, err := filepath.Rel(project, dir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return fmt.Errorf("%s is not inside the project folder", dir)
	}
	if rel == "." {
		return nil
	}
	at := project
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		at = filepath.Join(at, part)
		info, err := os.Lstat(at)
		if errors.Is(err, fs.ErrNotExist) {
			if err := os.Mkdir(at, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
				return err
			}
			info, err = os.Lstat(at)
		}
		if err != nil {
			return err
		}
		if info.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 || !info.IsDir() {
			return fmt.Errorf("%s is a link or not a folder, and Spark does not follow it", at)
		}
	}
	return nil
}
