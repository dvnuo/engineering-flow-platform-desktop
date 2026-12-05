package main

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

// readImage reads a raster picture in the project folder: its bytes and its
// type, as its content says.
func readImage(workspace, guest string) ([]byte, string, error) {
	full := hostPath(workspace, guest)
	if full == "" {
		return nil, "", errors.New("only a picture in the project folder can be shown")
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
