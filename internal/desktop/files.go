package desktop

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"engineering-flow-platform-spark/internal/chat"
)

// The files panel: the project folder of an assistant, one folder at a time,
// read on this computer (the sandbox sees the same folder as /workspace).

// FileEntry is one file or folder in a folder of the project.
type FileEntry struct {
	Name     string `json:"name"`
	Path     string `json:"path"` // in the sandbox: /workspace/...
	Dir      bool   `json:"dir"`
	Size     int64  `json:"size"`
	Modified int64  `json:"modified"` // Unix milliseconds
}

// FileList is a folder of the project as the panel shows it.
type FileList struct {
	Path    string      `json:"path"`
	Entries []FileEntry `json:"entries"`
	More    bool        `json:"more"` // the folder has more than were listed
}

// listUpTo is how many entries of one folder are listed.
const listUpTo = 2000

// unlisted are left out of the panel: version control's folder and the notes
// systems keep about a folder. The app's own folder is left out of the
// project folder itself only.
var unlisted = map[string]bool{".git": true, ".DS_Store": true, "Thumbs.db": true, "desktop.ini": true}

// ProjectFiles lists a folder of an assistant's project, by its path in the
// sandbox: /workspace for the project folder itself. Folders come first.
func (a *App) ProjectFiles(agent, guest string) (FileList, error) {
	info, ok := a.data().Agent(agent)
	if !ok {
		return FileList{}, fmt.Errorf("no assistant named %q", agent)
	}
	guest = strings.TrimSuffix(guest, "/")
	if guest == "" {
		guest = "/workspace"
	}
	full := info.Workspace
	if guest != "/workspace" {
		if full, ok = projectPath(info.Workspace, guest); !ok {
			return FileList{}, fmt.Errorf("%s is not in the project folder", guest)
		}
	}
	entries, err := os.ReadDir(full)
	if errors.Is(err, fs.ErrNotExist) {
		return FileList{}, fmt.Errorf("%s is not in the project folder (any more)", guest)
	}
	if err != nil {
		return FileList{}, err
	}
	// Sorted (folders first) before the cut, so that a folder is never left
	// out for files; only what is listed is looked at further.
	type found struct {
		entry  fs.DirEntry
		dir    bool
		target fs.FileInfo // what a link (or a Windows junction) leads to
	}
	var all []found
	for _, e := range entries {
		name := e.Name()
		if unlisted[name] || (name == chat.FolderName && guest == "/workspace") {
			continue
		}
		f := found{entry: e, dir: e.IsDir()}
		if e.Type()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
			// A link is what it leads to; one that leads out of the project
			// fails when it is opened.
			if target, err := os.Stat(filepath.Join(full, name)); err == nil {
				f.target, f.dir = target, target.IsDir()
			}
		}
		all = append(all, f)
	}
	sort.SliceStable(all, func(i, j int) bool {
		x, y := all[i], all[j]
		if x.dir != y.dir {
			return x.dir
		}
		return strings.ToLower(x.entry.Name()) < strings.ToLower(y.entry.Name())
	})
	list := FileList{Path: guest, Entries: []FileEntry{}}
	if len(all) > listUpTo {
		all, list.More = all[:listUpTo], true
	}
	for _, f := range all {
		name := f.entry.Name()
		entry := FileEntry{Name: name, Path: guest + "/" + name, Dir: f.dir}
		st, err := f.target, error(nil)
		if st == nil {
			st, err = f.entry.Info()
		}
		if err == nil {
			entry.Modified = st.ModTime().UnixMilli()
			if !entry.Dir {
				entry.Size = st.Size()
			}
		}
		list.Entries = append(list.Entries, entry)
	}
	return list, nil
}
