package apps

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// FolderFS is the files of a folder for an app tried from it: read afresh on
// every request, so a change shows on the next reload, and never through a
// link that leads out of the folder. The folder is in an assistant's project,
// which its sandbox writes, and what a tried app shows or logs goes back to
// that assistant: a link to a file elsewhere on this computer must not turn
// into a way to read it.
//
// It serves what publishing sends and nothing else (internal/apppublish):
// no hidden file or folder (a name that starts with "."), and no link, even
// one that stays inside the folder, so that an app that works when tried
// works the same once published.
func FolderFS(dir string) fs.FS { return folderFS(dir) }

type folderFS string

// open opens the folder as a root of its own and checks each part of name.
// A root of its own for each file: a handle kept open would hold the folder,
// which the member may rename or delete while the app is open.
func (f folderFS) open(op, name string) (*os.Root, string, error) {
	if !fs.ValidPath(name) {
		return nil, "", &fs.PathError{Op: op, Path: name, Err: fs.ErrInvalid}
	}
	root, err := os.OpenRoot(string(f))
	if err != nil {
		return nil, "", err
	}
	if name == "." {
		return root, ".", nil
	}
	parts := strings.Split(name, "/")
	for i, part := range parts {
		if strings.HasPrefix(part, ".") {
			root.Close()
			return nil, "", &fs.PathError{Op: op, Path: name, Err: fs.ErrNotExist}
		}
		at := filepath.Join(parts[:i+1]...)
		info, err := root.Lstat(at)
		if err != nil {
			root.Close()
			return nil, "", err
		}
		if info.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
			root.Close()
			return nil, "", &fs.PathError{Op: op, Path: name, Err: fs.ErrNotExist}
		}
	}
	return root, filepath.FromSlash(name), nil
}

func (f folderFS) Open(name string) (fs.File, error) {
	root, at, err := f.open("open", name)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.Open(at)
}

func (f folderFS) ReadFile(name string) ([]byte, error) {
	root, at, err := f.open("readfile", name)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.ReadFile(at)
}
