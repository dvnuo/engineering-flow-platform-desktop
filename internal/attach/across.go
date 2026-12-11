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
// was put there, and no check that came before has to hold for that.
//
// A project folder can lie in another assistant's, whose sandbox can then put
// a link in its place. Such a folder is opened through the one that holds it
// (Project): a link that leads out of that one is refused too. So nothing is
// read from outside the outermost project folder on the one side, and nothing
// is written outside it on the other. A project folder that no other one
// holds is opened through whatever link the member reaches it by.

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
	// ErrTooLarge: it is a file larger than a folder copy may be.
	ErrTooLarge = errors.New("is too large")
)

// NotOpened is what is there and could not be opened, for the reason Err
// gives: nobody may read it, or another program holds it.
type NotOpened struct{ Err error }

func (e *NotOpened) Error() string { return "could not be opened: " + e.Err.Error() }
func (e *NotOpened) Unwrap() error { return e.Err }

// ErrLeadsOut: a project folder that lies in another one leads out of it: its
// sandbox put a link or a junction in its place, or on the way to it.
var ErrLeadsOut = errors.New("leads out of the project folder that holds it, and Spark does not follow it")

// ProjectNotOpened is a project folder itself that did not open, the one the
// copy is from or the one it goes into (From). Err is ErrLeadsOut, or the
// system's reason, with no path of this computer.
type ProjectNotOpened struct {
	From bool
	Err  error
}

// Of says it of the project folder of whose, as "hand's" or "your".
func (e *ProjectNotOpened) Of(whose string) string {
	if errors.Is(e.Err, ErrLeadsOut) {
		return whose + " project folder " + e.Err.Error()
	}
	return whose + " project folder could not be opened: " + e.Err.Error()
}

func (e *ProjectNotOpened) Error() string { return e.Of("the") }
func (e *ProjectNotOpened) Unwrap() error { return e.Err }

// escapes reports whether err is a root's refusal of a path that leaves it.
// Go has no name for it, only these words.
func escapes(err error) bool {
	var pathErr *fs.PathError
	return errors.As(err, &pathErr) && pathErr.Err.Error() == "path escapes from parent"
}

// notOpened says why what is at rel in a project folder did not open: it is
// not there or the way to it leads out of the folder (ErrNotThere), or it is
// there and the system did not open it (NotOpened, with the system's reason
// and no path of this computer).
func notOpened(rel string, err error) error {
	var pathErr *fs.PathError
	if errors.Is(err, fs.ErrNotExist) || !errors.As(err, &pathErr) || escapes(err) {
		return fmt.Errorf("%s %w", rel, ErrNotThere)
	}
	return fmt.Errorf("%s %w", rel, &NotOpened{Err: pathErr.Err})
}

// projectNotOpened says why a project folder did not open as a root.
func projectNotOpened(from bool, err error) error {
	var pathErr *fs.PathError
	switch {
	case escapes(err):
		err = ErrLeadsOut
	case errors.As(err, &pathErr):
		err = pathErr.Err
	}
	return &ProjectNotOpened{From: from, Err: err}
}

// Project is a project folder as it is opened: Rel below Outer. One that lies
// in another assistant's project folder, as Spark's list writes the two, has
// that one for Outer, so that what its sandbox puts in its place cannot lead
// out of it. Any other is its own Outer, with Rel ".".
type Project struct{ Outer, Rel string }

// ProjectAt is the project folder at path, opened as it is.
func ProjectAt(path string) Project { return Project{Outer: filepath.Clean(path), Rel: "."} }

// Path is the project folder as Spark's list writes it.
func (p Project) Path() string { return filepath.Join(p.Outer, p.Rel) }

// open opens the project folder as a root: Outer, then the folder below it,
// which a link on the way does not take out of Outer.
func (p Project) open() (*os.Root, error) {
	root, err := os.OpenRoot(p.Outer)
	if err != nil || p.Rel == "" || p.Rel == "." {
		return root, err
	}
	defer root.Close()
	return root.OpenRoot(p.below())
}

// below is Rel with the links and junctions on the way followed, when it
// stays in Outer so: a root follows no junction on Windows, though it stays
// in the root. What leads out of Outer is left as it is written, for the
// root to refuse, and so is what changes after this looked.
func (p Project) below() string {
	outer, err := FollowLinks(p.Outer)
	if err != nil {
		return p.Rel
	}
	inner, err := FollowLinks(p.Path())
	if err != nil || !within(outer, inner) {
		return p.Rel
	}
	if rel, err := filepath.Rel(outer, inner); err == nil {
		return rel
	}
	return p.Rel
}

// Open opens the file or folder at rel in a project folder for reading, and
// says what it is. A link is followed while it stays in the project folder
// and is an error when it leads out of it. A pipe is not waited for: the
// caller looks at what it got before it reads.
func Open(project Project, rel string) (*os.File, fs.FileInfo, error) {
	root, err := project.open()
	if err != nil {
		return nil, nil, projectNotOpened(true, err)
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
func Across(from Project, rel string, to Project, dir string) (name string, folder bool, err error) {
	if rel == "" {
		return "", false, fmt.Errorf("a path with nothing in it %w", ErrNotThere)
	}
	rel = filepath.Clean(rel)
	src, err := from.open()
	if err != nil {
		return "", false, projectNotOpened(true, err)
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
		// Under the name of the folder the member reaches it by.
		whole := from.Path()
		if real, err := FollowLinks(whole); err == nil {
			whole = real
		}
		if filepath.Dir(whole) == whole {
			return "", true, errors.New("a whole drive cannot be attached; choose a folder on it")
		}
		base = filepath.Base(whole)
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return "", false, fmt.Errorf("%s %w", rel, ErrNotFile)
	}
	// One file is held to the size a folder is (maxFolderBytes).
	if !info.IsDir() && info.Size() > maxFolderBytes {
		return "", false, fmt.Errorf("%w: it is larger than %d MB, the most Spark copies at once; choose a smaller file", ErrTooLarge, maxFolderBytes>>20)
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
	if holds(filepath.Join(from.Path(), rel), filepath.Join(to.Path(), dir)) {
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

// holds reports whether the folder source holds dir, as the two are written
// or with their links and junctions followed: a copy of it into dir would
// copy what it copied again.
func holds(source, dir string) bool {
	if within(source, dir) {
		return true
	}
	real, err := FollowLinks(source)
	if err != nil {
		return false
	}
	into, err := FollowLinks(dir)
	return err == nil && within(real, into)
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
func openInto(project Project, dir string) (into, error) {
	if !filepath.IsLocal(dir) {
		return into{}, fmt.Errorf("%s is not inside the project folder", dir)
	}
	root, err := project.open()
	if err != nil {
		return into{}, projectNotOpened(false, err)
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
