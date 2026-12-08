package desktop

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"engineering-flow-platform-spark/internal/apps"
	"engineering-flow-platform-spark/internal/devices"
	"engineering-flow-platform-spark/internal/hosttools"
	"engineering-flow-platform-spark/internal/portalapi"
)

// Spark apps: pages from the Portal that run in Spark's main window, in a
// frame of their own served from the loopback address, and reach past their
// pages only through AppCall, which checks what the member allowed
// (internal/apps, docs/APPS.md).

// appHost is what Spark keeps of its apps while it runs.
type appHost struct {
	server *apps.Server

	mu          sync.Mutex
	dispatchers map[string]*apps.Dispatcher // per data folder: the demo keeps its own
	sessions    map[string]*apps.Dispatcher // open session -> its dispatcher
	listed      map[string]portalapi.SparkApp
	icons       map[string]string // app id + version -> data: URL
}

// appsHost starts the apps' server the first time Spark needs it.
func (a *App) appsHost() (*appHost, error) {
	a.appsMu.Lock()
	defer a.appsMu.Unlock()
	if a.apps != nil {
		return a.apps, nil
	}
	server, err := apps.Start()
	if err != nil {
		return nil, err
	}
	a.apps = &appHost{
		server:      server,
		dispatchers: map[string]*apps.Dispatcher{},
		sessions:    map[string]*apps.Dispatcher{},
		listed:      map[string]portalapi.SparkApp{},
		icons:       map[string]string{},
	}
	return a.apps, nil
}

// dispatcher answers the calls of apps whose data is kept with the current toolbox's.
func (a *App) dispatcher(h *appHost) *apps.Dispatcher {
	tools := a.toolbox()
	dir := filepath.Join(tools.DataDir, "apps")
	h.mu.Lock()
	defer h.mu.Unlock()
	if d, ok := h.dispatchers[dir]; ok {
		return d
	}
	home, _ := os.UserHomeDir()
	// The demo's apps reach a made-up phone; everyone else's, the member's adb.
	var phones devices.Bridge = &devices.ADB{}
	if a.main.Settings().Demo {
		phones = &devices.Demo{}
	}
	d := &apps.Dispatcher{
		Store:   apps.NewStore(dir),
		Server:  h.server,
		Tools:   toolRunner{a},
		Dialogs: appDialogs{a},
		Devices: phones,
		Model:   toolRunner{a},
		Private: []string{a.main.Dir(), tools.DataDir, tools.BinDir},
		Home:    home,
	}
	h.dispatchers[dir] = d
	return d
}

// toolRunner runs a connector's tool with whichever toolbox is in use now.
type toolRunner struct{ a *App }

func (t toolRunner) RunConnector(ctx context.Context, run hosttools.ConnectorRun) (hosttools.ConnectorResult, error) {
	return t.a.toolbox().RunConnector(ctx, run)
}

func (t toolRunner) AskImage(ctx context.Context, q hosttools.ImageQuestion) (hosttools.ImageAnswer, error) {
	return t.a.toolbox().AskImage(ctx, q)
}

// appDialogs are the member's choices for an app, in Spark's main window.
type appDialogs struct{ a *App }

func (d appDialogs) PickFolder(title string) (string, error) { return pickFolder(d.a.ctx, title, "") }

func (d appDialogs) PickFiles(title string, multiple bool) ([]string, error) {
	if multiple {
		return runtime.OpenMultipleFilesDialog(d.a.ctx, runtime.OpenDialogOptions{Title: title})
	}
	path, err := runtime.OpenFileDialog(d.a.ctx, runtime.OpenDialogOptions{Title: title})
	if err != nil || path == "" {
		return nil, err
	}
	return []string{path}, nil
}

func (d appDialogs) SaveFile(title, name string) (string, error) {
	return runtime.SaveFileDialog(d.a.ctx, runtime.SaveDialogOptions{Title: title, DefaultFilename: name})
}

// ---- bindings ------------------------------------------------------------------------

// AppCard is one app of the Apps view.
type AppCard struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Owner       string   `json:"owner"`
	Mine        bool     `json:"mine"`
	Version     string   `json:"version"`
	Permissions []string `json:"permissions"` // what it asks for, as Spark knows them
	HasIcon     bool     `json:"hasIcon"`
	Page        string   `json:"page"` // its page on the Portal; "" for one from a folder
	Allowed     bool     `json:"allowed"`
	Local       bool     `json:"local"`  // opened from a folder on this computer (developer mode)
	Folder      string   `json:"folder"` // that folder
}

// AppList is the Apps view's list.
type AppList struct {
	Enabled bool      `json:"enabled"`
	Page    string    `json:"page"`
	Apps    []AppCard `json:"apps"`
}

func (a *App) card(d *apps.Dispatcher, app portalapi.SparkApp) AppCard {
	declared := apps.Declared(app.Permissions)
	grant, ok := d.Store.Grant(app.ID)
	return AppCard{
		ID: app.ID, Name: app.Name, Description: app.Description, Owner: app.Owner, Mine: app.Mine,
		Version: app.Version, Permissions: declared, HasIcon: app.Icon != "", Page: app.Page,
		Allowed: !apps.MustAsk(grant, ok, app.Owner, declared),
	}
}

// AppList asks the Portal for the Spark apps the member may open. An app it no
// longer lists is closed wherever it is open, and its files are dropped.
func (a *App) AppList() (AppList, error) {
	h, err := a.appsHost()
	if err != nil {
		return AppList{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	list, err := a.toolbox().Portal().Apps(ctx)
	if err != nil {
		return AppList{Apps: []AppCard{}}, err
	}
	d := a.dispatcher(h)
	h.remember(list.Apps)
	listed := map[string]bool{}
	out := AppList{Enabled: list.Enabled, Page: list.Page, Apps: []AppCard{}}
	for _, app := range list.Apps {
		listed[app.ID] = true
		out.Apps = append(out.Apps, a.card(d, app))
	}
	d.Store.Prune(listed)
	return out, nil
}

// remember keeps the list just read, closing the apps it no longer holds.
func (h *appHost) remember(list []portalapi.SparkApp) {
	h.mu.Lock()
	gone := []string{}
	fresh := map[string]portalapi.SparkApp{}
	for _, app := range list {
		fresh[app.ID] = app
	}
	for id := range h.listed {
		if _, ok := fresh[id]; !ok {
			gone = append(gone, id)
		}
	}
	h.listed = fresh
	h.mu.Unlock()
	for _, id := range gone {
		h.server.EndApp(id)
	}
}

// AppIcon is an app's icon as a data: address, "" when it has none.
func (a *App) AppIcon(id string) (string, error) {
	h, err := a.appsHost()
	if err != nil {
		return "", err
	}
	h.mu.Lock()
	app, ok := h.listed[id]
	key := id + "@" + app.Version
	cached, known := h.icons[key]
	h.mu.Unlock()
	if !ok || app.Icon == "" {
		return "", nil
	}
	if known {
		return cached, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	data, kind, err := a.toolbox().Portal().AppIcon(ctx, app)
	if err != nil {
		return "", err
	}
	url := "data:" + kind + ";base64," + base64.StdEncoding.EncodeToString(data)
	h.mu.Lock()
	h.icons[key] = url
	h.mu.Unlock()
	return url, nil
}

// AppOpening is what opening an app answers: either the question to ask the
// member first (Ask), or the open session and the address of its frame.
type AppOpening struct {
	Ask     bool     `json:"ask"`
	App     AppCard  `json:"app"`
	Session string   `json:"session"`
	URL     string   `json:"url"`
	Allowed []string `json:"allowed"` // what it may use in this session
}

// AppOpen opens an app of a list it reads afresh: a take-down on the Portal
// stops an app at its next opening. With the member's say still missing, it
// answers Ask and opens nothing.
func (a *App) AppOpen(id string) (AppOpening, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	l, err := a.listedApp(ctx, id)
	if err != nil {
		return AppOpening{}, err
	}
	if !l.card.Allowed {
		return AppOpening{Ask: true, App: l.card}, nil
	}
	files, entry, err := a.appFiles(ctx, l)
	if err != nil {
		return AppOpening{}, err
	}
	a.recordOpen(l.app.ID)
	return a.openSession(l.h, l.d, l.card, files, entry, l.allowed(), false), nil
}

// listed is an app of the Portal's list as just read, with what Spark keeps of it.
type listed struct {
	h    *appHost
	d    *apps.Dispatcher
	app  portalapi.SparkApp
	card AppCard
}

// allowed is what the app may use now: what it asks for and the member allowed.
func (l listed) allowed() []string {
	grant, _ := l.d.Store.Grant(l.app.ID)
	return apps.InForce(l.card.Permissions, grant.Permissions)
}

// listedApp finds an app in a list it reads afresh, so that a take-down on
// the Portal stops it at its next opening or run.
func (a *App) listedApp(ctx context.Context, id string) (listed, error) {
	h, err := a.appsHost()
	if err != nil {
		return listed{}, err
	}
	list, err := a.toolbox().Portal().Apps(ctx)
	if err != nil {
		return listed{}, err
	}
	h.remember(list.Apps)
	for _, app := range list.Apps {
		if app.ID == id {
			d := a.dispatcher(h)
			return listed{h: h, d: d, app: app, card: a.card(d, app)}, nil
		}
	}
	return listed{}, portalapi.ErrAppGone
}

// appFiles are the app's files, downloaded the first time and when the Portal
// has a newer release, and the page it opens with.
func (a *App) appFiles(ctx context.Context, l listed) (fs.FS, string, error) {
	data, ok := l.d.Store.Installed(l.app.ID, l.app.Bundle.SHA256)
	if !ok {
		var err error
		if data, err = a.toolbox().Portal().AppBundle(ctx, l.app); err != nil {
			return nil, "", err
		}
		if err := l.d.Store.Install(l.app.ID, l.app.Bundle.SHA256, data); err != nil {
			return nil, "", err
		}
	}
	files, err := apps.Open(data)
	if err != nil {
		return nil, "", err
	}
	entry := l.app.Entry
	if entry == "" {
		entry = apps.DefaultEntry
	}
	if _, err := fs.Stat(files, entry); err != nil {
		return nil, "", fmt.Errorf("the app's page %s is not among its files", entry)
	}
	return files, entry, nil
}

func (a *App) openSession(h *appHost, d *apps.Dispatcher, card AppCard, files fs.FS, entry string, allowed []string, dev bool) AppOpening {
	open := h.server.Open
	if dev {
		open = h.server.OpenDev
	}
	sess := open(card.ID, card.Name, card.Owner, files, entry, allowed)
	h.mu.Lock()
	h.sessions[sess.ID] = d
	h.mu.Unlock()
	return AppOpening{App: card, Session: sess.ID, URL: h.server.URL(sess), Allowed: allowed}
}

// AppAllow records that the member allowed the app what it asks for now, as
// the list or its folder names it; the page names nothing itself.
func (a *App) AppAllow(id string) error {
	h, err := a.appsHost()
	if err != nil {
		return err
	}
	d := a.dispatcher(h)
	h.mu.Lock()
	app, ok := h.listed[id]
	local, isLocal := a.localApps[id]
	h.mu.Unlock()
	switch {
	case ok:
		return d.Store.Allow(id, app.Owner, apps.Declared(app.Permissions))
	case isLocal:
		return d.Store.Allow(id, localOwner, local.manifest.Permissions)
	}
	return portalapi.ErrAppGone
}

// AppAnswer is what a call of an app answers: its result or its error.
type AppAnswer struct {
	Result any         `json:"result,omitempty"`
	Error  *apps.Error `json:"error,omitempty"`
}

// AppCall runs one method an app's frame asked for, in its session.
// params is the call's parameters as JSON text.
func (a *App) AppCall(session, method, params string) AppAnswer {
	h, err := a.appsHost()
	if err != nil {
		return AppAnswer{Error: &apps.Error{Code: apps.CodeFailed, Message: err.Error()}}
	}
	sess, ok := h.server.Session(session)
	h.mu.Lock()
	d := h.sessions[session]
	h.mu.Unlock()
	if !ok || d == nil {
		return AppAnswer{Error: &apps.Error{Code: apps.CodeNotFound, Message: "the app was closed"}}
	}
	if len(params) > 32<<20 {
		return AppAnswer{Error: &apps.Error{Code: apps.CodeBadParams, Message: "the call is too large"}}
	}
	result, err := d.Call(sess.Ctx, sess, method, json.RawMessage(params))
	if err != nil {
		var e *apps.Error
		if !errors.As(err, &e) {
			e = &apps.Error{Code: apps.CodeFailed, Message: err.Error()}
		}
		return AppAnswer{Error: e}
	}
	if result == nil {
		result = map[string]any{}
	}
	return AppAnswer{Result: result}
}

// AppClose ends a session: its tools stop and its links stop working.
func (a *App) AppClose(session string) {
	h, err := a.appsHost()
	if err != nil {
		return
	}
	h.server.End(session)
	h.mu.Lock()
	delete(h.sessions, session)
	h.mu.Unlock()
}

// AppGrant is what the member allowed an app, for its menu.
type AppGrant struct {
	Allowed     bool          `json:"allowed"`
	Permissions []string      `json:"permissions"`
	Folders     []apps.Folder `json:"folders"`
}

// AppGrants says what the member allowed an app and which folders they gave it.
func (a *App) AppGrants(id string) (AppGrant, error) {
	h, err := a.appsHost()
	if err != nil {
		return AppGrant{}, err
	}
	grant, ok := a.dispatcher(h).Store.Grant(id)
	out := AppGrant{Allowed: ok, Permissions: grant.Permissions, Folders: grant.Folders}
	if out.Permissions == nil {
		out.Permissions = []string{}
	}
	if out.Folders == nil {
		out.Folders = []apps.Folder{}
	}
	return out, nil
}

// AppForget takes back everything the member allowed an app; it closes, and asks again next time.
func (a *App) AppForget(id string) error {
	h, err := a.appsHost()
	if err != nil {
		return err
	}
	h.server.EndApp(id)
	return a.dispatcher(h).Store.Forget(id)
}

// ---- developer mode: an app from a folder on this computer ------------------------------

// localOwner stands for the member as the owner of an app of their own folder.
const localOwner = "this computer"

type localApp struct {
	folder   string
	manifest apps.Manifest
}

// AppOpenFolder opens an app from a folder on this computer, for its author to
// try before deploying it: the same frame, rules and questions as an app from
// the Portal. folder "" asks the member for one. Its files are read as they
// are on disk, so a reload of the frame shows a change.
func (a *App) AppOpenFolder(folder string) (AppOpening, error) {
	h, err := a.appsHost()
	if err != nil {
		return AppOpening{}, err
	}
	if folder == "" {
		if folder, err = pickFolder(a.ctx, "efp-app.json", ""); err != nil || folder == "" {
			return AppOpening{}, err
		}
	}
	folder = filepath.Clean(folder)
	return a.openLocal(h, folder, os.DirFS(folder), false)
}

// openLocal opens the app of a folder on this computer, whose files are files;
// dev puts Spark's helper into its pages.
func (a *App) openLocal(h *appHost, folder string, files fs.FS, dev bool) (AppOpening, error) {
	manifest, err := apps.ReadManifest(files)
	if err != nil {
		return AppOpening{}, err
	}
	sum := sha256.Sum256([]byte(folder))
	id := "dev-" + hex.EncodeToString(sum[:])[:12]
	h.mu.Lock()
	if a.localApps == nil {
		a.localApps = map[string]localApp{}
	}
	a.localApps[id] = localApp{folder: folder, manifest: manifest}
	h.mu.Unlock()
	d := a.dispatcher(h)
	grant, ok := d.Store.Grant(id)
	card := AppCard{
		ID: id, Name: manifest.Name, Description: manifest.Description, Owner: localOwner, Mine: true,
		Version: "local", Permissions: manifest.Permissions, Local: true, Folder: folder,
		Allowed: !apps.MustAsk(grant, ok, localOwner, manifest.Permissions),
	}
	// An app tried beside its assistant's conversation is the member's own
	// work: there is nothing to allow while it asks for nothing.
	if dev && len(manifest.Permissions) == 0 {
		card.Allowed = true
	}
	if !card.Allowed {
		return AppOpening{Ask: true, App: card}, nil
	}
	return a.openSession(h, d, card, files, manifest.Entry, apps.InForce(manifest.Permissions, grant.Permissions), dev), nil
}
