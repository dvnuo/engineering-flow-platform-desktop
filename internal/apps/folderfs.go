package apps

import (
	"io/fs"
	"os"
	"path/filepath"
)

// FolderFS is the files of a folder for an app tried from it: read afresh on
// every request, so a change shows on the next reload, and never through a
// link that leads out of the folder. The folder is in an assistant's project,
// which its sandbox writes, and what a tried app shows or logs goes back to
// that assistant: a link to a file elsewhere on this computer must not turn
// into a way to read it.
func FolderFS(dir string) fs.FS { return folderFS(dir) }

type folderFS string

func (f folderFS) Open(name string) (fs.File, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrInvalid}
	}
	// A root of its own for each file: a handle kept open would hold the
	// folder, which the member may rename or delete while the app is open.
	root, err := os.OpenRoot(string(f))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.Open(filepath.FromSlash(name))
}

func (f folderFS) ReadFile(name string) ([]byte, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "readfile", Path: name, Err: fs.ErrInvalid}
	}
	root, err := os.OpenRoot(string(f))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.ReadFile(filepath.FromSlash(name))
}
