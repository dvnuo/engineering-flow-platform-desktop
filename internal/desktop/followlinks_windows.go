//go:build windows

package desktop

import (
	"io/fs"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// followLinks is path with every link and junction on the way to it
// followed, as the system has it. filepath.EvalSymlinks follows no junction
// and fails for a path through one, so the system is asked: the file or
// folder is opened, asking for no access to it, and the system says where
// what it opened is.
func followLinks(path string) (string, error) {
	long := filepath.Clean(path)
	switch {
	case strings.HasPrefix(long, `\\?\`), strings.HasPrefix(long, `\\.\`):
	case strings.HasPrefix(long, `\\`):
		long = `\\?\UNC\` + long[2:]
	case filepath.IsAbs(long):
		long = `\\?\` + long
	}
	name, err := windows.UTF16PtrFromString(long)
	if err != nil {
		return "", err
	}
	h, err := windows.CreateFile(name, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return "", &fs.PathError{Op: "open", Path: path, Err: err}
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, windows.MAX_PATH)
	for {
		// 0: the path by its drive letter, with the names as they are.
		n, err := windows.GetFinalPathNameByHandle(h, &buf[0], uint32(len(buf)), 0)
		if err != nil {
			return "", &fs.PathError{Op: "GetFinalPathNameByHandle", Path: path, Err: err}
		}
		if int(n) < len(buf) {
			buf = buf[:n]
			break
		}
		buf = make([]uint16, n)
	}
	real := windows.UTF16ToString(buf)
	switch {
	case strings.HasPrefix(real, `\\?\UNC\`):
		real = `\\` + real[len(`\\?\UNC\`):]
	case strings.HasPrefix(real, `\\?\`):
		real = real[len(`\\?\`):]
	}
	return real, nil
}
