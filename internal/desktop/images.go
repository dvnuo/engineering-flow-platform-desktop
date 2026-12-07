package desktop

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// maxImage is the largest picture the page is given to show.
const maxImage = 20 << 20

// rasterTypes are the pictures the page shows, by what their content says
// they are. Never SVG: that is markup.
var rasterTypes = map[string]bool{
	"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true, "image/bmp": true,
}

// ReadImage returns a picture in an agent's project folder, by its path inside
// the sandbox (/workspace/...), as a data: address the page can show.
func (a *App) ReadImage(agent, path string) (string, error) {
	info, ok := a.data().Agent(agent)
	if !ok {
		return "", fmt.Errorf("no assistant named %q", agent)
	}
	data, kind, err := readImage(info.Workspace, path)
	if err != nil {
		return "", err
	}
	return "data:" + kind + ";base64," + base64.StdEncoding.EncodeToString(data), nil
}

// ImageStamp says which version of a picture is in the project folder now: its
// size and when it was written. The page keeps what it read by this, so a
// picture written anew (an agent that redraws chart.png) is read again.
func (a *App) ImageStamp(agent, path string) (string, error) {
	info, ok := a.data().Agent(agent)
	if !ok {
		return "", fmt.Errorf("no assistant named %q", agent)
	}
	return imageStamp(info.Workspace, path)
}

func imageStamp(workspace, guest string) (string, error) {
	full, err := imagePath(workspace, guest)
	if err != nil {
		return "", err
	}
	st, err := os.Stat(full)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%d-%d", st.Size(), st.ModTime().UnixNano()), nil
}

// hostPath is where a path inside the sandbox's /workspace is on this
// computer: in the project folder, or "" for a path anywhere else.
func hostPath(workspace, guest string) string {
	rest, ok := strings.CutPrefix(guest, "/workspace/")
	if !ok || strings.TrimSpace(rest) == "" {
		return ""
	}
	full := filepath.Join(workspace, filepath.FromSlash(rest))
	if !within(workspace, full) {
		return ""
	}
	return full
}

var errOutside = errors.New("only a picture in the project folder can be shown")

// imagePath is where a picture in the project folder is on this computer,
// as projectPath finds it.
func imagePath(workspace, guest string) (string, error) {
	full, ok := projectPath(workspace, guest)
	if !ok {
		return "", errOutside
	}
	return full, nil
}

// projectPath is where a file in the project folder is on this computer,
// with every link on the way followed: a link in the folder (one an agent
// made) must not lead to a file elsewhere on this computer.
func projectPath(workspace, guest string) (string, bool) {
	full := hostPath(workspace, guest)
	if full == "" {
		return "", false
	}
	resolved, err := filepath.EvalSymlinks(full)
	if err != nil {
		// Not every link can be followed here (Go leaves a Windows junction
		// be, and a path through one fails): the path as written, checked
		// above, is opened then, and a file that is not there says so.
		return full, true
	}
	root, err := filepath.EvalSymlinks(workspace)
	if err != nil {
		root = workspace
	}
	if !within(root, resolved) {
		return "", false
	}
	return resolved, true
}

// readImage reads a raster picture in the project folder: its bytes and its
// type, as its content says.
func readImage(workspace, guest string) ([]byte, string, error) {
	full, err := imagePath(workspace, guest)
	if err != nil {
		return nil, "", err
	}
	f, err := os.Open(full)
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, "", err
	}
	if !info.Mode().IsRegular() {
		return nil, "", errors.New("that is not a file")
	}
	if info.Size() > maxImage {
		return nil, "", fmt.Errorf("the picture is larger than %d MB", maxImage>>20)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxImage+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) > maxImage {
		return nil, "", fmt.Errorf("the picture is larger than %d MB", maxImage>>20)
	}
	kind := imageType(data)
	if kind == "" {
		return nil, "", errors.New("that is not a picture that can be shown")
	}
	return data, kind, nil
}

// imageType is the type of a raster picture by its first bytes, or "".
func imageType(data []byte) string {
	if kind := http.DetectContentType(data); rasterTypes[kind] {
		return kind
	}
	return ""
}
