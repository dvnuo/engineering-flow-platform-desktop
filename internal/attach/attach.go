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
	if err := walk(source, func(string, fs.DirEntry) error { return nil }); err != nil {
		return "", fmt.Errorf("%s: %w", base, err)
	}
	name := ""
	for n := 1; n < 1000 && name == ""; n++ {
		try := base
		if n > 1 {
			try = fmt.Sprintf("%s-%d", base, n)
		}
		err := os.Mkdir(filepath.Join(dir, try), 0o755)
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
	target := filepath.Join(dir, name)
	err := walk(source, func(rel string, d fs.DirEntry) error {
		if d.IsDir() {
			return os.Mkdir(filepath.Join(target, rel), 0o755)
		}
		return copyFile(filepath.Join(source, rel), filepath.Join(target, rel))
	})
	if err != nil {
		_ = os.RemoveAll(target)
		return "", fmt.Errorf("%s: %w", base, err)
	}
	return name, nil
}

// walk visits what Folder copies, by its path relative to source
// and a folder before what it holds. It stops with an error once the folder
// is over the limits.
func walk(source string, visit func(rel string, d fs.DirEntry) error) error {
	items, size := 0, int64(0)
	return filepath.WalkDir(source, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == source {
			return nil
		}
		// A link, a junction or a device is not followed, nor copied.
		if leftOut[d.Name()] || (d.Type() != 0 && d.Type() != fs.ModeDir) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if items++; items > maxFolderItems {
			return fmt.Errorf("it holds more than %d files and folders, not counting .git and node_modules; choose a smaller folder", maxFolderItems)
		}
		if !d.IsDir() {
			info, err := d.Info()
			if err != nil {
				return err
			}
			if size += info.Size(); size > maxFolderBytes {
				return fmt.Errorf("it is larger than %d MB, not counting .git and node_modules; choose a smaller folder", maxFolderBytes>>20)
			}
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		return visit(rel, d)
	})
}

// copyFile copies a file to a new path.
func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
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
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	for n := 1; n < 1000; n++ {
		name := base
		if n > 1 {
			name = fmt.Sprintf("%s-%d%s", stem, n, ext)
		}
		out, err := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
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
			_ = os.Remove(filepath.Join(dir, name))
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
