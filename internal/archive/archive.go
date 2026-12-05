// Package archive unpacks the zip archives the app downloads (a tool that is
// a folder, a Mac build of the app itself) and packs the one the release tool
// makes. What it keeps of a file besides its bytes is what a Mac needs to run
// it: whether it may be run, and links inside the folder.
package archive

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
)

// Limits are the most an archive may hold: a wrong address or a broken
// archive must not fill the disk.
type Limits struct {
	Entries int
	Bytes   int64 // unpacked
}

const maxLink = 4096 // a link's target is a path, not a file

type link struct{ name, target string }

// Unzip unpacks an archive into dir and returns the files it wrote, as slash
// paths inside dir. Nothing is written outside dir, whatever the archive
// names, and no link in it leads out of dir. skip, when given, says which
// entries to leave out.
//
// A file keeps the permissions the archive records, so a program stays one
// that can be run. Links are made where the system has them without asking
// (not on Windows, where an archive for Windows holds none).
func Unzip(file, dir string, limits Limits, skip func(name string) bool) ([]string, error) {
	reader, err := zip.OpenReader(file)
	if err != nil {
		return nil, fmt.Errorf("the download is not a zip archive: %w", err)
	}
	defer reader.Close()
	if limits.Entries > 0 && len(reader.File) > limits.Entries {
		return nil, errors.New("the archive holds too many files")
	}
	var total uint64
	for _, f := range reader.File {
		total += f.UncompressedSize64
	}
	if limits.Bytes > 0 && total > uint64(limits.Bytes) {
		return nil, errors.New("the archive is too large when unpacked")
	}
	room := limits.Bytes
	if room <= 0 {
		room = int64(total)
	}

	var written []string
	var links []link
	for _, f := range reader.File {
		name := strings.TrimSuffix(filepath.ToSlash(f.Name), "/")
		if !filepath.IsLocal(filepath.FromSlash(name)) || strings.Contains(name, ":") {
			return nil, fmt.Errorf("the archive names a file outside its own folder: %q", f.Name)
		}
		if skip != nil && skip(name) {
			continue
		}
		target := filepath.Join(dir, filepath.FromSlash(name))
		mode := f.Mode()
		switch {
		case mode.IsDir():
			if err := os.MkdirAll(target, 0o755); err != nil {
				return nil, err
			}
		case mode&fs.ModeSymlink != 0:
			if runtime.GOOS == "windows" {
				continue
			}
			to, err := readLink(f)
			if err != nil {
				return nil, err
			}
			links = append(links, link{name, to})
		case mode.IsRegular():
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return nil, err
			}
			n, err := unzipFile(f, target, room)
			if err != nil {
				return nil, err
			}
			room -= n
			written = append(written, name)
		}
		// Devices and the like are not unpacked.
	}
	// Links come last: no file of the archive is written through one.
	for _, l := range links {
		if err := makeLink(dir, l); err != nil {
			return nil, err
		}
	}
	return written, nil
}

func readLink(f *zip.File) (string, error) {
	in, err := f.Open()
	if err != nil {
		return "", err
	}
	defer in.Close()
	data, err := io.ReadAll(io.LimitReader(in, maxLink+1))
	if err != nil {
		return "", err
	}
	if len(data) == 0 || len(data) > maxLink {
		return "", fmt.Errorf("the archive holds a link that cannot be read: %q", f.Name)
	}
	return string(data), nil
}

// inside says whether a link at name (a slash path in the folder) that points
// at target stays in the folder.
func inside(name, target string) bool {
	target = filepath.ToSlash(target)
	if target == "" || path.IsAbs(target) || strings.Contains(target, ":") {
		return false
	}
	return filepath.IsLocal(filepath.FromSlash(path.Join(path.Dir(name), target)))
}

func makeLink(dir string, l link) error {
	outside := fmt.Errorf("the archive holds a link that leads out of its own folder: %q", l.name)
	if !inside(l.name, l.target) {
		return outside
	}
	place := filepath.Join(dir, filepath.FromSlash(l.name))
	if err := os.MkdirAll(filepath.Dir(place), 0o755); err != nil {
		return err
	}
	if err := os.Symlink(filepath.FromSlash(l.target), place); err != nil {
		return err
	}
	// Where the link really ends, links on the way followed: also in the folder.
	end, err := filepath.EvalSymlinks(place)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil // it points at nothing: nothing can be reached through it
		}
		_ = os.Remove(place)
		return outside
	}
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	if rel, err := filepath.Rel(root, end); err != nil || !filepath.IsLocal(rel) && rel != "." {
		_ = os.Remove(place)
		return outside
	}
	return nil
}

func unzipFile(f *zip.File, target string, room int64) (int64, error) {
	in, err := f.Open()
	if err != nil {
		return 0, err
	}
	defer in.Close()
	// What the archive records, and always the owner's to read and replace.
	perm := f.Mode().Perm() | 0o600
	out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(out, io.LimitReader(in, room+1))
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err == nil && n > room {
		err = errors.New("the archive is too large when unpacked")
	}
	if err == nil && runtime.GOOS != "windows" {
		err = os.Chmod(target, perm) // whatever the process's mask left out
	}
	return n, err
}

// Runs says whether a file is a program a Mac or a Linux system can start, by
// its first bytes: a Mach-O or ELF program, or a script that names its
// interpreter.
func Runs(file string) bool {
	f, err := os.Open(file)
	if err != nil {
		return false
	}
	defer f.Close()
	var head [4]byte
	n, _ := io.ReadFull(f, head[:])
	return runs(head[:n])
}

func runs(head []byte) bool {
	for _, magic := range []string{"\xcf\xfa\xed\xfe", "\xca\xfe\xba\xbe", "\xca\xfe\xba\xbf", "\x7fELF", "#!"} {
		if strings.HasPrefix(string(head), magic) {
			return true
		}
	}
	return false
}

// ZipFolder packs a folder into a new archive, the folder itself as the one
// entry at its top. A file that is a program is recorded as one that may be
// run, whatever system does the packing; a link is kept as a link, and must
// stay inside the folder.
func ZipFolder(folder, file string) (err error) {
	folder = filepath.Clean(folder)
	if info, statErr := os.Stat(folder); statErr != nil {
		return statErr
	} else if !info.IsDir() {
		return fmt.Errorf("%s is not a folder", folder)
	}
	out, err := os.Create(file)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := out.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			_ = os.Remove(file)
		}
	}()
	packed := zip.NewWriter(out)
	top := filepath.Base(folder)
	walk := func(place string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(folder, place)
		if err != nil {
			return err
		}
		name := top
		if rel != "." {
			name = top + "/" + filepath.ToSlash(rel)
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		header := &zip.FileHeader{Name: name, Modified: info.ModTime()}
		switch {
		case info.IsDir():
			header.Name += "/"
			header.SetMode(fs.ModeDir | 0o755)
			_, err := packed.CreateHeader(header)
			return err
		case info.Mode()&fs.ModeSymlink != 0:
			target, err := os.Readlink(place)
			if err != nil {
				return err
			}
			if !inside(strings.TrimPrefix(name, top+"/"), target) {
				return fmt.Errorf("%s is a link that leads out of %s", place, folder)
			}
			header.SetMode(fs.ModeSymlink | 0o777)
			w, err := packed.CreateHeader(header)
			if err != nil {
				return err
			}
			_, err = io.WriteString(w, filepath.ToSlash(target))
			return err
		case info.Mode().IsRegular():
			mode := fs.FileMode(0o644)
			if Runs(place) || runtime.GOOS != "windows" && info.Mode()&0o111 != 0 {
				mode = 0o755
			}
			header.SetMode(mode)
			header.Method = zip.Deflate
			w, err := packed.CreateHeader(header)
			if err != nil {
				return err
			}
			in, err := os.Open(place)
			if err != nil {
				return err
			}
			defer in.Close()
			_, err = io.Copy(w, in)
			return err
		}
		return fmt.Errorf("%s is neither a file, a folder nor a link", place)
	}
	if err := filepath.WalkDir(folder, walk); err != nil {
		return err
	}
	return packed.Close()
}
