package apps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"path/filepath"
	"strings"

	"engineering-flow-platform-spark/internal/devices"
	"engineering-flow-platform-spark/internal/hosttools"
)

// The phones plugged into this computer, of every kind (the device permission), and the
// member's image model (the model permission), for apps that collect test
// evidence. A phone's file is named only once the phone lists it among its
// screenshots and recordings (internal/devices); what is copied lands in a
// folder the app was given, by the same rules as spark.files.

const (
	PermissionDevice = "device"
	PermissionModel  = "model"
	maxDeviceFiles   = 500
	maxPromptBytes   = 32 << 10
)

// Asker answers an app's question about a picture (hosttools.Manager.AskImage).
type Asker interface {
	AskImage(ctx context.Context, q hosttools.ImageQuestion) (hosttools.ImageAnswer, error)
}

func (d *Dispatcher) bridge(sess *Session) (devices.Bridge, error) {
	if !sess.Allowed(PermissionDevice) {
		return nil, fail(CodeNotAllowed, "this app was not allowed the phones plugged into this computer")
	}
	if d.Devices == nil {
		return nil, fail(CodeFailed, "Spark reaches no phones here")
	}
	return d.Devices, nil
}

// deviceError is a phone's problem as an app's error.
func deviceError(err error) error {
	var e *Error
	switch {
	case errors.As(err, &e):
		return e
	case errors.Is(err, devices.ErrNoTools), errors.Is(err, devices.ErrNoADB), errors.Is(err, devices.ErrNoHDC), errors.Is(err, devices.ErrNoApple),
		errors.Is(err, devices.ErrNoPhone), errors.Is(err, devices.ErrNotMedia):
		return fail(CodeNotFound, "%s", err.Error())
	}
	return fail(CodeFailed, "%s", err.Error())
}

func (d *Dispatcher) phones(ctx context.Context, sess *Session) (any, error) {
	bridge, err := d.bridge(sess)
	if err != nil {
		return nil, err
	}
	phones, err := bridge.Phones(ctx)
	if err != nil {
		return nil, deviceError(err)
	}
	return map[string]any{"phones": phones}, nil
}

type phoneFiles struct {
	Serial string   `json:"serial"`
	Paths  []string `json:"paths"`
	Folder string   `json:"folder"`
	Dir    string   `json:"dir"`
	Path   string   `json:"path"`
}

func (d *Dispatcher) media(ctx context.Context, sess *Session, params json.RawMessage) (any, error) {
	bridge, err := d.bridge(sess)
	if err != nil {
		return nil, err
	}
	var p phoneFiles
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	list, err := bridge.Media(ctx, p.Serial)
	if err != nil {
		return nil, deviceError(err)
	}
	return map[string]any{"files": list}, nil
}

// listed are the phone's files the app named, as the phone lists them now.
func listed(ctx context.Context, bridge devices.Bridge, p phoneFiles) ([]devices.Media, error) {
	if len(p.Paths) == 0 || len(p.Paths) > maxDeviceFiles {
		return nil, fail(CodeBadParams, "name between 1 and %d of the phone's files", maxDeviceFiles)
	}
	list, err := bridge.Media(ctx, p.Serial)
	if err != nil {
		return nil, deviceError(err)
	}
	var named []devices.Media
	for _, file := range p.Paths {
		m, ok := devices.Listed(list, file)
		if !ok {
			return nil, fail(CodeNotFound, "%s is not among the phone's screenshots and recordings now", file)
		}
		named = append(named, m)
	}
	return named, nil
}

// localName is a phone's file name as one a computer can write.
func localName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, name)
	name = strings.TrimRight(name, ". ")
	if name == "" {
		name = "file"
	}
	return name
}

// counting counts what goes through it.
type counting struct {
	w io.Writer
	n int64
}

func (c *counting) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

// freeName is name in dir, or "name (2).ext" and on when a file has it.
func freeName(exists func(string) bool, dir, name string) string {
	ext := path.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 2; ; i++ {
		candidate := path.Join(dir, fmt.Sprintf("%s (%d)%s", stem, i, ext))
		if !exists(candidate) {
			return candidate
		}
	}
}

// pull copies a phone's screenshots and recordings into a folder the app was
// given. A file already there with the same size is left as it is (skipped),
// so pulling again only brings what is new; one of another size gets a name
// of its own. Each copy keeps the time it was taken.
func (d *Dispatcher) pull(ctx context.Context, sess *Session, params json.RawMessage) (any, error) {
	bridge, err := d.bridge(sess)
	if err != nil {
		return nil, err
	}
	var p phoneFiles
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	root, dir, err := d.open(sess, where{Folder: p.Folder, Path: p.Dir})
	if err != nil {
		return nil, err
	}
	defer root.Close()
	named, err := listed(ctx, bridge, p)
	if err != nil {
		return nil, err
	}
	if dir != "." {
		if err := root.MkdirAll(dir, 0o755); err != nil {
			return nil, fail(CodeFailed, "%s cannot be made: %v", p.Dir, err)
		}
	}
	exists := func(rel string) bool { _, err := root.Stat(rel); return err == nil }
	files := []map[string]any{}
	for _, m := range named {
		target := path.Join(dir, localName(m.Name))
		if info, err := root.Stat(target); err == nil {
			if info.Mode().IsRegular() && info.Size() == m.Size {
				files = append(files, map[string]any{"path": m.Path, "name": target, "size": m.Size, "skipped": true})
				continue
			}
			target = freeName(exists, dir, localName(m.Name))
		}
		part := path.Join(dir, ".spark-pull-"+randomID(6))
		f, err := root.Create(part)
		if err != nil {
			return nil, fail(CodeFailed, "%s cannot be written: %v", target, err)
		}
		c := &counting{w: f}
		err = bridge.Copy(ctx, p.Serial, m.Path, c)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err == nil && c.n != m.Size {
			err = fmt.Errorf("the copy of %s came to %d bytes, and the phone has %d: try again", m.Name, c.n, m.Size)
		}
		if err == nil {
			err = root.Rename(part, target)
		}
		if err != nil {
			_ = root.Remove(part)
			return nil, deviceError(err)
		}
		_ = root.Chtimes(target, m.Modified, m.Modified)
		files = append(files, map[string]any{"path": m.Path, "name": target, "size": m.Size, "skipped": false})
	}
	return map[string]any{"files": files}, nil
}

// remove deletes screenshots and recordings from a phone; Spark's page lets
// an app ask only from the member's click (apphost.ts).
func (d *Dispatcher) remove(ctx context.Context, sess *Session, params json.RawMessage) (any, error) {
	bridge, err := d.bridge(sess)
	if err != nil {
		return nil, err
	}
	var p phoneFiles
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	named, err := listed(ctx, bridge, p)
	if err != nil {
		return nil, err
	}
	paths := make([]string, len(named))
	for i, m := range named {
		paths[i] = m.Path
	}
	if err := bridge.Remove(ctx, p.Serial, paths); err != nil {
		return nil, deviceError(err)
	}
	return map[string]any{"removed": len(paths)}, nil
}

// screenshot saves what the phone shows now as a PNG in a folder the app was given.
func (d *Dispatcher) screenshot(ctx context.Context, sess *Session, params json.RawMessage) (any, error) {
	bridge, err := d.bridge(sess)
	if err != nil {
		return nil, err
	}
	var p phoneFiles
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	root, rel, err := d.open(sess, where{Folder: p.Folder, Path: p.Path})
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if rel == "." || !strings.EqualFold(path.Ext(rel), ".png") {
		return nil, fail(CodeBadParams, "name the picture, a .png file")
	}
	if parent := path.Dir(rel); parent != "." {
		if err := root.MkdirAll(parent, 0o755); err != nil {
			return nil, fail(CodeFailed, "the folder for %s cannot be made: %v", p.Path, err)
		}
	}
	if _, err := root.Stat(rel); err == nil {
		rel = freeName(func(r string) bool { _, err := root.Stat(r); return err == nil }, path.Dir(rel), path.Base(rel))
	}
	part := path.Join(path.Dir(rel), ".spark-shot-"+randomID(6))
	f, err := root.Create(part)
	if err != nil {
		return nil, fail(CodeFailed, "%s cannot be written: %v", p.Path, err)
	}
	c := &counting{w: f}
	head := &firstBytes{}
	err = bridge.Screenshot(ctx, p.Serial, io.MultiWriter(c, head))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && !strings.HasPrefix(string(head.b), "\x89PNG") {
		err = errors.New("the phone did not send a picture: unlock it and try again")
	}
	if err == nil {
		err = root.Rename(part, rel)
	}
	if err != nil {
		_ = root.Remove(part)
		return nil, deviceError(err)
	}
	return map[string]any{"name": rel, "size": c.n}, nil
}

// firstBytes keeps the first few bytes written to it.
type firstBytes struct{ b []byte }

func (f *firstBytes) Write(p []byte) (int, error) {
	if room := 8 - len(f.b); room > 0 {
		f.b = append(f.b, p[:min(room, len(p))]...)
	}
	return len(p), nil
}

// ask has the member's image model look at one picture the app may read.
func (d *Dispatcher) ask(ctx context.Context, sess *Session, params json.RawMessage) (any, error) {
	if !sess.Allowed(PermissionModel) {
		return nil, fail(CodeNotAllowed, "this app was not allowed to ask the model")
	}
	if d.Model == nil {
		return nil, fail(CodeFailed, "Spark reaches no model here")
	}
	var p struct {
		Prompt string `json:"prompt"`
		Image  where  `json:"image"`
	}
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.Prompt) == "" || len(p.Prompt) > maxPromptBytes || strings.ContainsRune(p.Prompt, 0) {
		return nil, fail(CodeBadParams, "the question is empty, too long (%d KB at most) or holds a NUL", maxPromptBytes>>10)
	}
	if p.Image.File != "" {
		return nil, fail(CodeBadParams, "the picture is a file in one of the app's folders")
	}
	root, rel, err := d.open(sess, p.Image)
	if err != nil {
		return nil, err
	}
	info, err := root.Stat(rel)
	root.Close()
	if err != nil || !info.Mode().IsRegular() {
		return nil, fail(CodeNotFound, "%s is not a file there", p.Image.Path)
	}
	if info.Size() > maxFileBytes {
		return nil, fail(CodeBadParams, "the picture is larger than %d MB", maxFileBytes>>20)
	}
	dir, _ := d.grantedFolder(sess, p.Image.Folder)
	file := filepath.Join(dir, filepath.FromSlash(rel))
	if !inside(file, dir) {
		return nil, fail(CodeNotFound, "%s is not a file there", p.Image.Path)
	}
	if err := d.startRun(sess); err != nil {
		return nil, err
	}
	defer d.endRun(sess)
	run, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(sess.Ctx, cancel)
	defer stop()
	answer, err := d.Model.AskImage(run, hosttools.ImageQuestion{App: sess.Name, Image: file, Prompt: p.Prompt})
	if err != nil {
		return nil, fail(CodeFailed, "%s", err.Error())
	}
	return answer, nil
}
