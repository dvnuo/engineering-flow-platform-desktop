package apppublish

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"engineering-flow-platform-spark/internal/apps"
)

// What an app's folder may hold: the Portal's own limits on a Spark app's
// files (its spark_bundle.py), so that a folder Spark sends is one the
// Portal deploys.
const (
	MaxFiles = 1000
	MaxBytes = 20 << 20
)

// File is one file of an app, by its path in the app's folder with "/".
type File struct {
	Path string
	Data []byte
}

// BlobSHA is the name git, and so GitHub, gives that content.
func BlobSHA(data []byte) string {
	h := sha1.New()
	h.Write([]byte("blob " + strconv.Itoa(len(data)) + "\x00"))
	h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}

var reserved = map[string]bool{"CON": true, "PRN": true, "AUX": true, "NUL": true}

func init() {
	for n := 1; n <= 9; n++ {
		reserved["COM"+strconv.Itoa(n)] = true
		reserved["LPT"+strconv.Itoa(n)] = true
	}
}

// portable says whether a name can be written on every system, as the Portal
// reads it: a file of another name is not in the app the Portal deploys.
func portable(name string) bool {
	if !utf8.ValidString(name) || name == "" {
		return false
	}
	for _, r := range name {
		if r < 32 || strings.ContainsRune(`<>:"|?*\`, r) {
			return false
		}
	}
	last := name[len(name)-1]
	return last != '.' && last != ' ' && !reserved[strings.ToUpper(strings.SplitN(name, ".", 2)[0])]
}

// ReadFolder reads an app's folder as the Portal will deploy it: its
// efp-app.json must be a Spark app's, and it keeps the plain files, without
// hidden files and folders and without links. A name that not every system
// can write is an error. MaxFiles and MaxBytes at most.
func ReadFolder(dir string) (apps.Manifest, []File, error) {
	manifest, err := apps.ReadManifest(os.DirFS(dir))
	if err != nil {
		return apps.Manifest{}, nil, err
	}
	var files []File
	total := 0
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == dir {
			return nil
		}
		name := d.Name()
		if strings.HasPrefix(name, ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !portable(name) {
			// Said rather than left out: the page may need the file.
			rel, _ := filepath.Rel(dir, path)
			return fmt.Errorf("%s has a name that cannot be written on every computer (none of <>:\"|?*\\, no trailing dot or space, no CON, NUL, COM1 and the like); rename it", filepath.ToSlash(rel))
		}
		if d.IsDir() || !d.Type().IsRegular() {
			return nil // a link is left out: it must not become one on a member's computer
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if len(files)+1 > MaxFiles || total+int(info.Size()) > MaxBytes {
			return fmt.Errorf("an app may hold at most %d files and %d MB; this folder holds more", MaxFiles, MaxBytes>>20)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		total += len(data)
		files = append(files, File{Path: filepath.ToSlash(rel), Data: data})
		return nil
	})
	if err != nil {
		return apps.Manifest{}, nil, err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return manifest, files, nil
}

// Within checks that folder is inside project with no link or Windows
// junction on the way down from it: the assistant's sandbox writes the
// project, and Spark, which runs on this computer, must not be led out of it.
// The project itself is the member's own setting and is taken as it is.
func Within(project, folder string) error {
	rel, err := filepath.Rel(project, folder)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return fmt.Errorf("%s is not inside the project folder %s", folder, project)
	}
	at := project
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		at = filepath.Join(at, part)
		info, err := os.Lstat(at)
		if err != nil {
			return err
		}
		if info.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 || !info.IsDir() {
			return fmt.Errorf("%s is a link or not a folder, and Spark does not follow it", at)
		}
	}
	return nil
}
