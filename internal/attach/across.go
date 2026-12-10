package attach

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// What a model has copied from one project folder into another: the files of
// an errand (efp assistant send --file and fetch). A sandbox writes its
// project folder, so either end may hold a link, a junction or a pipe, and
// may be given one while the copy runs. Each project folder is therefore
// opened as a root (os.Root): the system resolves every name below it, and a
// path that would leave the folder is an error at whatever moment the link
// was put there. Nothing is read from outside the one folder and nothing is
// written outside the other, and no check that came before has to hold for
// that.

// What Across refuses, for its caller to put in its own words.
var (
	// ErrNotThere: what was to be copied is not there, or the way to it
	// leads out of its project folder.
	ErrNotThere = errors.New("is not there, or leads out of the project folder")
	// ErrNotFile: it is neither a file nor a folder (a pipe, a socket, a device).
	ErrNotFile = errors.New("is neither a file nor a folder")
	// ErrNotFolder: the folder the copy goes into is a link, a junction or
	// no folder.
	ErrNotFolder = errors.New("is a link or not a folder, and Spark does not follow it")
)

// NotOpened is what is there and could not be opened, for the reason Err
// gives: nobody may read it, or another program holds it.
type NotOpened struct{ Err error }

func (e *NotOpened) Error() string { return "could not be opened: " + e.Err.Error() }
func (e *NotOpened) Unwrap() error { return e.Err }

// notOpened says why what is at rel in a project folder did not open: it is
// not there or the way to it leads out of the folder (ErrNotThere), or it is
// there and the system did not open it (NotOpened, with the system's reason
// and no path of this computer).
func notOpened(rel string, err error) error {
	var pathErr *fs.PathError
	// The words a root gives a path that leaves it; Go has no name for them.
	if errors.Is(err, fs.ErrNotExist) || !errors.As(err, &pathErr) || pathErr.Err.Error() == "path escapes from parent" {
		return fmt.Errorf("%s %w", rel, ErrNotThere)
	}
	return fmt.Errorf("%s %w", rel, &NotOpened{Err: pathErr.Err})
}

// Open opens the file or folder at rel in a project folder for reading, and
// says what it is. A link is followed while it stays in the project folder
// and is an error when it leads out of it. A pipe is not waited for: the
// caller looks at what it got before it reads.
func Open(project, rel string) (*os.File, fs.FileInfo, error) {
	root, err := os.OpenRoot(project)
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	return openIn(root, rel)
}

func openIn(root *os.Root, rel string) (*os.File, fs.FileInfo, error) {
	f, err := root.OpenFile(rel, os.O_RDONLY|nonblock, 0)
	if err != nil {
		return nil, nil, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	return f, info, nil
}

// Across copies the file or folder at rel in the project folder from into
// dir, a folder of the project folder to, under a name that is not taken
// yet, and says whether it was a folder. A folder is copied as Folder copies
// one. dir is made when it is not there; where it is a link, or anything
// else than a folder, nothing is copied (ErrNotFolder).
func Across(from, rel, to, dir string) (name string, folder bool, err error) {
	if rel == "" {
		return "", false, fmt.Errorf("a path with nothing in it %w", ErrNotThere)
	}
	rel = filepath.Clean(rel)
	src, err := os.OpenRoot(from)
	if err != nil {
		return "", false, fmt.Errorf("%s %w", rel, ErrNotThere)
	}
	defer src.Close()
	in, info, err := openIn(src, rel)
	if err != nil {
		// A socket is there and does not open.
		if info, err := src.Stat(rel); err == nil && !info.IsDir() && !info.Mode().IsRegular() {
			return "", false, fmt.Errorf("%s %w", rel, ErrNotFile)
		}
		return "", false, notOpened(rel, err)
	}
	defer in.Close()
	base := filepath.Base(rel)
	if rel == "." {
		if filepath.Dir(from) == from {
			return "", true, errors.New("a whole drive cannot be attached; choose a folder on it")
		}
		base = filepath.Base(from)
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return "", false, fmt.Errorf("%s %w", rel, ErrNotFile)
	}
	dst, err := openInto(to, dir)
	if err != nil {
		return "", info.IsDir(), err
	}
	defer dst.root.Close()
	if !info.IsDir() {
		name, err = write(dst, base, in)
		return name, false, err
	}
	source, err := filepath.EvalSymlinks(filepath.Join(from, rel))
	if real, err2 := filepath.EvalSymlinks(filepath.Join(to, dir)); err == nil && err2 == nil && within(source, real) {
		return "", true, fmt.Errorf("%s holds the project folder, so it cannot be copied into it", base)
	}
	name, err = copyFolder(dst, base,
		func(visit func(string, fs.DirEntry) error) error { return walkIn(src, rel, visit) },
		func(at string) (*os.File, error) {
			f, info, err := openIn(src, filepath.Join(rel, at))
			if err != nil {
				return nil, err
			}
			if !info.Mode().IsRegular() {
				f.Close()
				return nil, fmt.Errorf("%s %w", at, ErrNotFile)
			}
			return f, nil
		})
	return name, true, err
}

// walkIn is walk below a root. Each folder is opened below the root and read
// through what was opened: one that was made a link since it was listed is
// not read when the link leads out of the root.
func walkIn(src *os.Root, source string, visit func(rel string, d fs.DirEntry) error) error {
	var t taken
	var down func(rel string) error
	down = func(rel string) error {
		dir, err := src.OpenFile(filepath.Join(source, rel), os.O_RDONLY|nonblock, 0)
		if err != nil {
			return err
		}
		entries, err := dir.ReadDir(-1)
		dir.Close()
		if err != nil {
			return err
		}
		slices.SortFunc(entries, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
		for _, d := range entries {
			take, err := t.takes(d)
			if err != nil {
				return err
			}
			if !take {
				continue
			}
			at := filepath.Join(rel, d.Name())
			if err := visit(at, d); err != nil {
				return err
			}
			if d.IsDir() {
				if err := down(at); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return down("")
}

// into is a folder of a project folder as a place: dir, below the root the
// project folder was opened as.
type into struct {
	root *os.Root
	dir  string
}

func (t into) Mkdir(name string, perm fs.FileMode) error {
	return t.root.Mkdir(filepath.Join(t.dir, name), perm)
}

func (t into) OpenFile(name string, flag int, perm fs.FileMode) (*os.File, error) {
	return t.root.OpenFile(filepath.Join(t.dir, name), flag, perm)
}

func (t into) Remove(name string) error    { return t.root.Remove(filepath.Join(t.dir, name)) }
func (t into) RemoveAll(name string) error { return t.root.RemoveAll(filepath.Join(t.dir, name)) }

// openInto opens a project folder as a root and makes dir in it. Each step
// of the way down to dir is a folder of its own: a link or a junction there
// is refused wherever it leads, as MakeDir refuses it. One that is put there
// after this looked is followed by the root while it stays in the project
// folder, which its sandbox writes anyway, and never out of it.
func openInto(project, dir string) (into, error) {
	if !filepath.IsLocal(dir) {
		return into{}, fmt.Errorf("%s is not inside the project folder", dir)
	}
	root, err := os.OpenRoot(project)
	if err != nil {
		return into{}, err
	}
	at := ""
	for _, part := range strings.Split(filepath.Clean(dir), string(filepath.Separator)) {
		at = filepath.Join(at, part)
		info, err := root.Lstat(at)
		if errors.Is(err, fs.ErrNotExist) {
			if err := root.Mkdir(at, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
				root.Close()
				return into{}, err
			}
			info, err = root.Lstat(at)
		}
		if err == nil && (info.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 || !info.IsDir()) {
			err = fmt.Errorf("%s %w", filepath.ToSlash(at), ErrNotFolder)
		}
		if err != nil {
			root.Close()
			return into{}, err
		}
	}
	return into{root: root, dir: dir}, nil
}
