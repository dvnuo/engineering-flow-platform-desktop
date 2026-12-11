package desktop

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"engineering-flow-platform-spark/internal/attach"
	"engineering-flow-platform-spark/internal/schedule"
	"engineering-flow-platform-spark/internal/store"
)

// What the member attaches to a message: files and folders put where the
// assistant can read them (internal/attach).

// Attachment is a file the agent can read, by its path inside the sandbox.
type Attachment struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// AttachFiles lets the user pick files and puts them where the agent can read
// them: a file outside the project folder is copied into its uploads folder.
func (a *App) AttachFiles(agent string) ([]Attachment, error) {
	if _, ok := a.data().Agent(agent); !ok {
		return nil, fmt.Errorf("no assistant named %q", agent)
	}
	picked, err := pickFiles(a.ctx)
	if err != nil {
		return nil, err
	}
	return a.AttachPaths(agent, picked)
}

// AttachFolder lets the user pick a folder, titling the dialog with title, and
// puts it where the agent can read it as AttachPaths does. It returns nothing
// when the user cancelled.
func (a *App) AttachFolder(agent, title string) ([]Attachment, error) {
	if _, ok := a.data().Agent(agent); !ok {
		return nil, fmt.Errorf("no assistant named %q", agent)
	}
	folder, err := pickFolder(a.ctx, title, "")
	if err != nil || folder == "" {
		return []Attachment{}, err
	}
	return a.AttachPaths(agent, []string{folder})
}

// AttachPaths does what AttachFiles does for files and folders the user
// dropped on the window or picked: one inside the project folder is named by
// its path there, one outside is copied into the project's uploads folder.
// A folder's path ends in a slash, which tells the agent and the page what it
// is.
func (a *App) AttachPaths(agent string, paths []string) ([]Attachment, error) {
	info, ok := a.data().Agent(agent)
	if !ok {
		return nil, fmt.Errorf("no assistant named %q", agent)
	}
	uploads := filepath.Join(info.Workspace, "uploads")
	out := []Attachment{}
	refused := attach.RealFolder(uploads)
	for _, path := range paths {
		path = filepath.Clean(path)
		st, err := os.Stat(path)
		if err != nil {
			return out, err
		}
		slash := ""
		if st.IsDir() {
			slash = "/"
		}
		if within(info.Workspace, path) {
			out = append(out, inWorkspace(info.Workspace, path, st.IsDir()))
			continue
		}
		if refused != nil {
			return out, uploadsRefused(refused)
		}
		var name string
		if st.IsDir() {
			name, err = attach.Folder(uploads, path)
		} else {
			name, err = attach.File(uploads, path)
		}
		if err != nil {
			return out, err
		}
		out = append(out, Attachment{Name: name, Path: "/workspace/uploads/" + name + slash})
	}
	return out, nil
}

// uploadsRefused is what the member reads when the project's uploads folder
// is not a real folder (attach.RealFolder): the sandbox can make it a link or
// a junction, which would take their files elsewhere on this computer.
func uploadsRefused(err error) error {
	return fmt.Errorf("the project's uploads folder %w: remove it from the project folder, then attach again", err)
}

// inWorkspace names path, which lies in the project folder workspace, as the
// sandbox sees it: below /workspace, with a slash after a folder.
func inWorkspace(workspace, path string, dir bool) Attachment {
	rel, _ := filepath.Rel(workspace, path)
	inside := "/workspace"
	if rel != "." {
		inside += "/" + filepath.ToSlash(rel)
	}
	if dir {
		inside += "/"
	}
	return Attachment{Name: filepath.Base(path), Path: inside}
}

// missingFile names the first attached file that is no longer in the
// assistant's project (a schedule's files are looked for at each run).
func missingFile(info store.Agent, files []schedule.File) error {
	for _, f := range files {
		rel := strings.TrimPrefix(f.Path, schedule.Workspace)
		if _, err := os.Stat(filepath.Join(info.Workspace, filepath.FromSlash(strings.TrimSuffix(rel, "/")))); err != nil {
			return fmt.Errorf("the attached %s is no longer in the assistant's project", f.Name)
		}
	}
	return nil
}

// maxPasted is the most AttachData takes: what is pasted passes through the
// page as text.
const maxPasted = 25 << 20

// AttachData puts what the user pasted (a screenshot, a copied file) into the
// project's uploads folder: data is the file's content in base64.
func (a *App) AttachData(agent, name, data string) (Attachment, error) {
	info, ok := a.data().Agent(agent)
	if !ok {
		return Attachment{}, fmt.Errorf("no assistant named %q", agent)
	}
	if base64.StdEncoding.DecodedLen(len(data)) > maxPasted+3 {
		return Attachment{}, fmt.Errorf("what was pasted is larger than %d MB; attach it as a file instead", maxPasted>>20)
	}
	content, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return Attachment{}, fmt.Errorf("what was pasted could not be read: %w", err)
	}
	name = attach.PastedName(name)
	uploads := filepath.Join(info.Workspace, "uploads")
	if err := attach.RealFolder(uploads); err != nil {
		return Attachment{}, uploadsRefused(err)
	}
	saved, err := attach.Write(uploads, name, bytes.NewReader(content))
	if err != nil {
		return Attachment{}, err
	}
	return Attachment{Name: saved, Path: "/workspace/uploads/" + saved}, nil
}
