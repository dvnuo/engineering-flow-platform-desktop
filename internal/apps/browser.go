package apps

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"time"

	"engineering-flow-platform-spark/internal/browser"
)

// The browser permission: an app has a browser of its own, apart from the
// assistants' and never shown in a panel, on the member's computer and network
// (internal/browser, apps.go), and does in it what an assistant does in its
// own, with the same commands (spark.browser.command: efp browser's): it
// opens pages, in a named profile, or signed in to one of the member's AWS
// consoles when it was also allowed connector:aws; reads them, clicks, types,
// scrolls, saves their pictures in its own folder, and puts pages in windows
// of their own on the member's screen. A click or a key that may send
// something waits for the member, as an assistant's does: Spark asks them, and
// in a scheduled run, with no one to ask, it is not done. The other methods
// are the same for an app's code, with answers it need not parse. The browser
// closes with the session.

// PermissionBrowser is the browser permission.
const PermissionBrowser = "browser"

// Browser is Spark's browser, as apps use it (browser.Manager).
type Browser interface {
	Command(ctx context.Context, key string, args []string, save browser.Save) (string, error)
	OpenForApp(ctx context.Context, key string, o browser.AppOpen) (browser.AppTab, error)
	TabsForApp(key string) []browser.AppTab
	WaitForApp(ctx context.Context, key string, tab int, text, selector string, gone bool, timeout time.Duration) (bool, error)
	ShotForApp(ctx context.Context, key string, tab int, full bool) ([]byte, error)
	ReloadForApp(ctx context.Context, key string, tab int) (browser.AppTab, error)
	WindowForApp(key string, tabs []int, tile, back bool) error
	CloseForApp(key string, tab int) error
}

// maxWait is the longest an app waits for a page in one call.
const maxWait = time.Minute

func (d *Dispatcher) browse(ctx context.Context, sess *Session, method string, params json.RawMessage) (any, error) {
	if !sess.Allowed(PermissionBrowser) {
		return nil, fail(CodeNotAllowed, "this app was not allowed the browser")
	}
	if d.Browser == nil {
		return nil, fail(CodeNotFound, "Spark has no browser here")
	}
	key := browser.AppKey(sess.ID)
	d.closeWithSession(sess, key)
	// Ends when the call's caller gives up or the app is closed, whichever is first.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(sess.Ctx, cancel)
	defer stop()
	if method == "spark.browser.command" {
		return d.browserCommand(ctx, sess, key, params)
	}
	var p struct {
		URL      string  `json:"url"`
		Profile  string  `json:"profile"`
		AWS      string  `json:"aws"`
		Region   string  `json:"region"`
		Tab      int     `json:"tab"`
		Tabs     []int   `json:"tabs"`
		Text     string  `json:"text"`
		Selector string  `json:"selector"`
		Gone     bool    `json:"gone"`
		Timeout  float64 `json:"timeout"` // seconds
		Full     bool    `json:"full"`
		Tile     bool    `json:"tile"`
		Back     bool    `json:"back"`
		where
	}
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	if p.Tab < 0 || len(p.Tabs) > 50 || len(p.URL) > 8<<10 || len(p.Text) > 2000 || len(p.Selector) > 2000 ||
		len(p.Profile) > 100 || len(p.AWS) > 200 || len(p.Region) > 50 {
		return nil, fail(CodeBadParams, "the parameters are too long")
	}
	switch method {
	case "spark.browser.open":
		if p.AWS != "" && !sess.Allowed(connectorPrefix+"aws") {
			return nil, fail(CodeNotAllowed, "this app was not allowed the AWS connector, so it opens no AWS console")
		}
		tab, err := d.Browser.OpenForApp(ctx, key, browser.AppOpen{URL: p.URL, Profile: p.Profile, AWS: p.AWS, Region: p.Region, Tab: p.Tab})
		if err != nil {
			return nil, fail(CodeFailed, "%s", err.Error())
		}
		return tab, nil
	case "spark.browser.tabs":
		return map[string]any{"tabs": d.Browser.TabsForApp(key)}, nil
	case "spark.browser.wait":
		timeout := 10 * time.Second
		if p.Timeout > 0 {
			timeout = min(time.Duration(p.Timeout*float64(time.Second)), maxWait)
		}
		found, err := d.Browser.WaitForApp(ctx, key, p.Tab, p.Text, p.Selector, p.Gone, timeout)
		if err != nil {
			return nil, fail(CodeFailed, "%s", err.Error())
		}
		return map[string]any{"found": found}, nil
	case "spark.browser.shot":
		return d.browserShot(ctx, sess, key, p.Tab, p.Full, p.where)
	case "spark.browser.reload":
		tab, err := d.Browser.ReloadForApp(ctx, key, p.Tab)
		if err != nil {
			return nil, fail(CodeFailed, "%s", err.Error())
		}
		return tab, nil
	case "spark.browser.window":
		if p.Tile && p.Back {
			return nil, fail(CodeBadParams, "tile or back, not both")
		}
		if err := d.Browser.WindowForApp(key, p.Tabs, p.Tile, p.Back); err != nil {
			return nil, fail(CodeFailed, "%s", err.Error())
		}
		return map[string]any{}, nil
	case "spark.browser.close":
		if err := d.Browser.CloseForApp(key, p.Tab); err != nil {
			return nil, fail(CodeFailed, "%s", err.Error())
		}
		return map[string]any{}, nil
	}
	return nil, fail(CodeUnknownMethod, "Spark has no method %s", method)
}

// maxCommandArgs is how many arguments one browser command takes.
const maxCommandArgs = 50

// browserCommand runs one of efp browser's commands in the app's browser, as
// an assistant runs it, and answers what it says.
func (d *Dispatcher) browserCommand(ctx context.Context, sess *Session, key string, params json.RawMessage) (any, error) {
	var p struct {
		Args []string `json:"args"`
	}
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	if len(p.Args) == 0 {
		return nil, fail(CodeBadParams, "name the command: args such as [\"click\", \"[3]\"] (args [\"help\"] lists them)")
	}
	if len(p.Args) > maxCommandArgs {
		return nil, fail(CodeBadParams, "a command takes at most %d arguments", maxCommandArgs)
	}
	for _, a := range p.Args {
		if len(a) > 8<<10 || strings.ContainsRune(a, 0) {
			return nil, fail(CodeBadParams, "an argument is too long, or holds a NUL")
		}
		if (a == "--aws" || strings.HasPrefix(a, "--aws=")) && !sess.Allowed(connectorPrefix+"aws") {
			return nil, fail(CodeNotAllowed, "this app was not allowed the AWS connector, so it opens no AWS console")
		}
	}
	save := func(name string, png []byte) (string, error) { return d.saveShot(sess, name, png) }
	out, err := d.Browser.Command(ctx, key, p.Args, save)
	if err != nil {
		if out != "" {
			return nil, fail(CodeFailed, "%s\n\n%s", out, err.Error())
		}
		return nil, fail(CodeFailed, "%s", err.Error())
	}
	return map[string]any{"output": out}, nil
}

// saveShot keeps a picture a browser command took in the app's own folder:
// under the name the app gave, or in shots/. It says where, for the app to
// read it with spark.files (folder "app").
func (d *Dispatcher) saveShot(sess *Session, name string, png []byte) (string, error) {
	name = strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(name)), "./")
	if name == "" {
		name = "shots/" + time.Now().Format("20060102-150405.000") + ".png"
	}
	if !strings.EqualFold(filepath.Ext(name), ".png") {
		return "", fail(CodeBadParams, "name the picture's file with .png, a path in the app's own folder")
	}
	root, rel, err := d.open(sess, where{Folder: ownFolder, Path: name})
	if err != nil {
		return "", err
	}
	defer root.Close()
	if parent := filepath.Dir(filepath.FromSlash(rel)); parent != "." {
		if err := root.MkdirAll(parent, 0o755); err != nil {
			return "", err
		}
	}
	if err := root.WriteFile(rel, png, 0o644); err != nil {
		return "", err
	}
	return "Saved the picture as " + rel + " in the app's own folder", nil
}

// browserShot saves a picture of a tab's page as a .png in one of the app's folders.
func (d *Dispatcher) browserShot(ctx context.Context, sess *Session, key string, tab int, full bool, w where) (any, error) {
	if w.File != "" {
		return nil, fail(CodeBadParams, "a picture goes into a folder of the app's, not over a file the member picked")
	}
	if !strings.EqualFold(filepath.Ext(w.Path), ".png") {
		return nil, fail(CodeBadParams, "name the picture's file with .png")
	}
	root, rel, err := d.open(sess, w)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	png, err := d.Browser.ShotForApp(ctx, key, tab, full)
	if err != nil {
		return nil, fail(CodeFailed, "%s", err.Error())
	}
	if parent := filepath.Dir(filepath.FromSlash(rel)); parent != "." {
		if err := root.MkdirAll(parent, 0o755); err != nil {
			return nil, fail(CodeFailed, "the folder for %s cannot be made: %v", w.Path, err)
		}
	}
	if err := root.WriteFile(rel, png, 0o644); err != nil {
		return nil, fail(CodeFailed, "%s cannot be written: %v", w.Path, err)
	}
	return map[string]any{"name": w.Path, "size": len(png)}, nil
}

// closeWithSession closes the session's browser when the session ends.
func (d *Dispatcher) closeWithSession(sess *Session, key string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.browsing == nil {
		d.browsing = map[string]bool{}
	}
	if d.browsing[sess.ID] {
		return
	}
	d.browsing[sess.ID] = true
	b := d.Browser
	context.AfterFunc(sess.Ctx, func() {
		_ = b.CloseForApp(key, 0)
		d.mu.Lock()
		delete(d.browsing, sess.ID)
		d.mu.Unlock()
	})
}
