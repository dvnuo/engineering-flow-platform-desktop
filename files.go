package main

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

// unlisted are left out of the panel: the app's own folder, version
// control's, and the notes systems keep about a folder.
var unlisted = map[string]bool{chat.FolderName: true, ".git": true, ".DS_Store": true, "Thumbs.db": true, "desktop.ini": true}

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
	list := FileList{Path: guest, Entries: []FileEntry{}}
	for _, e := range entries {
		name := e.Name()
		if unlisted[name] {
			continue
		}
		if len(list.Entries) == listUpTo {
			list.More = true
			break
		}
		entry := FileEntry{Name: name, Path: guest + "/" + name, Dir: e.IsDir()}
		st, err := e.Info()
		if e.Type()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
			// A link (or a Windows junction) is what it leads to; one that
			// leads out of the project fails when it is opened.
			if target, terr := os.Stat(filepath.Join(full, name)); terr == nil {
				st, err, entry.Dir = target, nil, target.IsDir()
			}
		}
		if err == nil {
			entry.Modified = st.ModTime().UnixMilli()
			if !entry.Dir {
				entry.Size = st.Size()
			}
		}
		list.Entries = append(list.Entries, entry)
	}
	sort.SliceStable(list.Entries, func(i, j int) bool {
		x, y := list.Entries[i], list.Entries[j]
		if x.Dir != y.Dir {
			return x.Dir
		}
		return strings.ToLower(x.Name) < strings.ToLower(y.Name)
	})
	return list, nil
}
