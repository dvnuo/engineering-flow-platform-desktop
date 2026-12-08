package desktop

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"engineering-flow-platform-spark/internal/apps"
	"engineering-flow-platform-spark/internal/attach"
	"engineering-flow-platform-spark/internal/browser"
)

// The browser permission of apps (internal/apps/browser.go): an app's own
// browser, which does what an assistant's does. What the member switched off
// is off for apps too.

// appBrowser is the browser as apps use it.
type appBrowser struct{ a *App }

func (b appBrowser) on() error {
	if b.a.browserOff() {
		return errors.New("the browser is switched off in Connectors, or this computer has none")
	}
	return nil
}

func (b appBrowser) Command(ctx context.Context, key string, args []string, save browser.Save) (string, error) {
	if err := b.on(); err != nil {
		return "", err
	}
	return b.a.browsers().Command(ctx, key, args, save)
}

func (b appBrowser) OpenForApp(ctx context.Context, key string, o browser.AppOpen) (browser.AppTab, error) {
	if err := b.on(); err != nil {
		return browser.AppTab{}, err
	}
	return b.a.browsers().OpenForApp(ctx, key, o)
}

func (b appBrowser) TabsForApp(key string) []browser.AppTab {
	if !browserSupported() {
		return []browser.AppTab{}
	}
	return b.a.browsers().TabsForApp(key)
}

func (b appBrowser) WaitForApp(ctx context.Context, key string, tab int, text, selector string, gone bool, timeout time.Duration) (bool, error) {
	if err := b.on(); err != nil {
		return false, err
	}
	return b.a.browsers().WaitForApp(ctx, key, tab, text, selector, gone, timeout)
}

func (b appBrowser) ShotForApp(ctx context.Context, key string, tab int, full bool) ([]byte, error) {
	if err := b.on(); err != nil {
		return nil, err
	}
	return b.a.browsers().ShotForApp(ctx, key, tab, full)
}

func (b appBrowser) ReloadForApp(ctx context.Context, key string, tab int) (browser.AppTab, error) {
	if err := b.on(); err != nil {
		return browser.AppTab{}, err
	}
	return b.a.browsers().ReloadForApp(ctx, key, tab)
}

func (b appBrowser) WindowForApp(key string, tabs []int, tile, back bool) error {
	if err := b.on(); err != nil {
		return err
	}
	return b.a.browsers().WindowForApp(key, tabs, tile, back)
}

func (b appBrowser) CloseForApp(key string, tab int) error {
	if !browserSupported() {
		return nil
	}
	return b.a.browsers().CloseForApp(key, tab)
}

// appSession is the open app whose browser key names, and the dispatcher
// that answers it.
func (a *App) appSession(key string) (*apps.Session, *apps.Dispatcher, bool) {
	if !browser.IsApp(key) {
		return nil, nil, false
	}
	a.appsMu.Lock()
	h := a.apps
	a.appsMu.Unlock()
	if h == nil {
		return nil, nil, false
	}
	id := strings.TrimPrefix(key, "app:")
	sess, ok := h.server.Session(id)
	if !ok {
		return nil, nil, false
	}
	h.mu.Lock()
	d := h.sessions[id]
	h.mu.Unlock()
	return sess, d, true
}

// appSessionName is the name of the app whose browser key names, or "Spark".
func (a *App) appSessionName(key string) string {
	if sess, _, ok := a.appSession(key); ok {
		return sess.Name
	}
	return "Spark"
}

// appBrowserAsk asks the member whether an app may do what may send something
// in its browser: in a question of Spark's own, as the app has no panel. A
// scheduled run has no one to ask, so it is not done there.
func (a *App) appBrowserAsk(ctx context.Context, key string, ask browser.Ask) (string, error) {
	sess, _, ok := a.appSession(key)
	switch {
	case !ok:
		return "", errors.New("the app is closed")
	case sess.Scheduled != nil:
		return "", errors.New("this is a scheduled run with no one watching, and the member allows a step that may send something only when asked, so it was not done")
	case a.ctx == nil:
		return "", errors.New("no one can allow it here, so it was not done")
	}
	w := a.words()
	body := fmt.Sprintf(w.appAskBody, ask.Action, ask.Site)
	if ask.Why != "" {
		body += "\n" + ask.Why
	}
	a.showWindow()
	answer, err := runtime.MessageDialog(a.ctx, runtime.MessageDialogOptions{
		Type:          runtime.QuestionDialog,
		Title:         fmt.Sprintf(w.appAskTitle, sess.Name),
		Message:       body,
		Buttons:       []string{"Yes", "No"},
		DefaultButton: "No",
		CancelButton:  "No",
	})
	if err != nil {
		return "", err
	}
	// The member may answer after the app was closed or the step given up:
	// nothing waits for the answer then.
	if err := ctx.Err(); err != nil {
		return "", errors.New("the app stopped waiting before the member answered, so it was not done")
	}
	if _, _, ok := a.appSession(key); !ok {
		return "", errors.New("the app was closed before the member answered, so it was not done")
	}
	if answer == "Yes" {
		return "once", nil
	}
	return "no", nil
}

// deliverAppDownload puts a finished download of an app's page into the
// app's own folder, in downloads/, and says where.
func (a *App) deliverAppDownload(key, name, file string) (string, error) {
	sess, d, ok := a.appSession(key)
	if !ok || d == nil {
		return "", errors.New("the app is closed")
	}
	work := d.Store.WorkDir(sess.App)
	if err := os.MkdirAll(work, 0o700); err != nil {
		return "", err
	}
	dir := filepath.Join(work, "downloads")
	if err := attach.MakeDir(work, dir); err != nil {
		return "", err
	}
	in, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer in.Close()
	saved, err := attach.Write(dir, name, in)
	if err != nil {
		return "", err
	}
	return "downloads/" + saved + " in the app's own folder", nil
}
