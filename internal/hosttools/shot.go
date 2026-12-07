package hosttools

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"engineering-flow-platform-spark/internal/attach"
)

// The pictures a builtin keeps in a project by itself (efp app shot, efp
// browser shot): older ones go.
const keptShots = 40

// SaveShot puts a picture the assistant asked for into its project: into the
// file it named (a .png in /workspace), or else into .spark/shots/ under
// prefix and the time, where the older ones go. It says the path the sandbox
// sees.
func (c BuiltinCall) SaveShot(named, prefix string, data []byte) (string, error) {
	dir, name := filepath.Join(c.Workspace, ".spark", "shots"), prefix+time.Now().Format("20060102-150405.000")+".png"
	if named != "" {
		path, ok := c.Host(named)
		if !ok {
			return "", fmt.Errorf("%s is not in /workspace", named)
		}
		if !strings.EqualFold(filepath.Ext(path), ".png") {
			return "", errors.New("the picture is a PNG: name a file that ends in .png")
		}
		dir, name = filepath.Dir(path), filepath.Base(path)
	}
	if err := attach.MakeDir(c.Workspace, dir); err != nil {
		return "", err
	}
	// Written under a name of its own, then put in place: a link the sandbox
	// left where the picture goes is replaced, never followed.
	saved, err := attach.Write(dir, ".shot-"+name, bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, name)
	if err := os.Rename(filepath.Join(dir, saved), path); err != nil {
		_ = os.Remove(filepath.Join(dir, saved))
		return "", err
	}
	if named == "" {
		pruneShots(dir, prefix, keptShots)
	}
	return c.Guest(path), nil
}

// pruneShots keeps the newest pictures named with prefix in dir and removes the rest.
func pruneShots(dir, prefix string, keep int) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var shots []os.DirEntry
	for _, e := range entries {
		if e.Type().IsRegular() && strings.HasPrefix(e.Name(), prefix) && strings.HasSuffix(e.Name(), ".png") {
			shots = append(shots, e)
		}
	}
	if len(shots) <= keep {
		return
	}
	sort.Slice(shots, func(i, j int) bool { return shots[i].Name() < shots[j].Name() })
	for _, e := range shots[:len(shots)-keep] {
		_ = os.Remove(filepath.Join(dir, e.Name()))
	}
}
