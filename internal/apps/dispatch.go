package apps

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"engineering-flow-platform-spark/internal/devices"
	"engineering-flow-platform-spark/internal/hosttools"
)

// What an app asks Spark for arrives here, one call at a time, from Spark's
// own page, which hears it from the app's frame (docs/APPS.md). Each method
// checks what the member allowed the app before it does anything; Spark's
// page checks nothing for it.

// The permissions an app may name, as the Portal accepts them.
const (
	PermissionFiles  = "files"
	connectorPrefix  = "connector:"
	ownFolder        = "app" // the app's own folder: always its to use
	maxFileBytes     = 20 << 20
	maxListEntries   = 5000
	maxArgs          = 200
	maxArgBytes      = 32 << 10
	maxStdinBytes    = 4 << 20
	maxRunsAtOnce    = 2
	connectorTimeout = 5 * time.Minute
	connectorOutput  = 4 << 20
)

// Connectors an app may run: those whose tool does what its name says, and
// AWS, held to commands that read (aws.go). The GitHub and PostgreSQL tools
// reach far more (any API call, any SQL) and wait for rules of their own.
var Connectors = []string{"jira", "confluence", "jenkins", "nexus", "heet", "splunk", "aws"}

// awsAuth is how an app names the AWS connector's sign-in tool, aws-auth:
// a connector of its own to the app, allowed with connector:aws.
const awsAuth = "aws-auth"

// Known is every permission an app may name, in the order Spark shows them.
func Known() []string {
	known := []string{PermissionFiles, PermissionDevice, PermissionModel, PermissionBrowser, PermissionAssistant}
	for _, c := range Connectors {
		known = append(known, connectorPrefix+c)
	}
	return known
}

// Error is what a call answers when it fails, as JSON-RPC carries it.
type Error struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return e.Message }

// The codes of Error.
const (
	CodeUnknownMethod = -32601
	CodeBadParams     = -32602
	CodeFailed        = -32000
	CodeNotAllowed    = -32001
	CodeNotFound      = -32002
)

func fail(code int, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

// Runner runs a connector's tool for an app (hosttools.Manager.RunConnector).
type Runner interface {
	RunConnector(ctx context.Context, run hosttools.ConnectorRun) (hosttools.ConnectorResult, error)
}

// Dialogs are the member's own choices, made in Spark's windows. Each answers
// "" (or nothing) when the member cancels.
type Dialogs interface {
	PickFolder(title string) (string, error)
	PickFiles(title string, multiple bool) ([]string, error)
	SaveFile(title, name string) (string, error)
}

// Dispatcher answers the calls of open apps.
type Dispatcher struct {
	Store   *Store
	Server  *Server
	Tools   Runner
	Dialogs Dialogs
	Devices devices.Bridge // the phones plugged in (the device permission)
	Model   Asker          // the member's image model (the model permission)
	Browser Browser        // Spark's browser (the browser permission)
	// Assistants are the member's assistants (the assistant permission).
	Assistants Assistants
	// Folders no app is given, nor any folder inside or around them: Spark's own data.
	Private []string
	// Home is the member's home folder: an app may have folders inside it, never it or one around it.
	Home string

	mu       sync.Mutex
	runs     map[string]int         // tools running now, per app
	browsing map[string]bool        // sessions whose browser closes with them (browser.go)
	logins   logins                 // the AWS sign-ins apps asked for lately (aws.go)
	started  map[string][]time.Time // the conversations each app started lately (assistant.go)
}

// Call runs one method for the app open in sess.
func (d *Dispatcher) Call(ctx context.Context, sess *Session, method string, params json.RawMessage) (any, error) {
	if len(params) == 0 || string(params) == "null" {
		params = json.RawMessage("{}")
	}
	if sess.Scheduled != nil && ForTheMember[method] {
		return nil, fail(CodeNotAllowed, "%s needs the member, and this is a scheduled run with no one watching", method)
	}
	switch method {
	case "spark.schedule.started", "spark.schedule.done", "spark.schedule.fail":
		return d.scheduled(sess, method, params)
	case "spark.storage.get":
		var p struct{ Key string }
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		return map[string]any{"value": d.Store.StorageGet(sess.App, p.Key)}, nil
	case "spark.storage.set":
		var p struct {
			Key   string
			Value json.RawMessage
		}
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		if len(p.Value) == 0 || string(p.Value) == "null" {
			return map[string]any{}, d.wrap(d.Store.StorageSet(sess.App, p.Key, nil))
		}
		return map[string]any{}, d.wrap(d.Store.StorageSet(sess.App, p.Key, p.Value))
	case "spark.storage.delete":
		var p struct{ Key string }
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		return map[string]any{}, d.wrap(d.Store.StorageSet(sess.App, p.Key, nil))
	case "spark.storage.keys":
		return map[string]any{"keys": d.Store.StorageKeys(sess.App)}, nil

	case "spark.files.pickFolder":
		return d.pickFolder(sess, params)
	case "spark.files.folders":
		return d.folders(sess)
	case "spark.files.list":
		return d.list(sess, params)
	case "spark.files.stat":
		return d.stat(sess, params)
	case "spark.files.read":
		return d.read(sess, params)
	case "spark.files.write":
		return d.write(sess, params)
	case "spark.files.mkdir":
		return d.mkdir(sess, params)
	case "spark.files.move":
		return d.move(sess, params)
	case "spark.files.url":
		return d.url(sess, params)
	case "spark.files.pickFiles":
		return d.pickFiles(sess, params)
	case "spark.files.save":
		return d.save(sess, params)

	case "spark.connector.run":
		return d.runConnector(ctx, sess, params)

	case "spark.device.phones":
		return d.phones(ctx, sess)
	case "spark.device.media":
		return d.media(ctx, sess, params)
	case "spark.device.pull":
		return d.pull(ctx, sess, params)
	case "spark.device.remove":
		return d.remove(ctx, sess, params)
	case "spark.device.screenshot":
		return d.screenshot(ctx, sess, params)

	case "spark.model.ask":
		return d.ask(ctx, sess, params)

	case "spark.browser.command", "spark.browser.open", "spark.browser.tabs", "spark.browser.wait", "spark.browser.shot",
		"spark.browser.reload", "spark.browser.window", "spark.browser.close":
		return d.browse(ctx, sess, method, params)

	case "spark.assistant.list", "spark.assistant.start", "spark.assistant.reply":
		return d.assistant(ctx, sess, method, params)
	}
	return nil, fail(CodeUnknownMethod, "Spark has no method %s", method)
}

// ForTheMember are the calls that put something in front of the member, or
// remove what is on their phone: Spark's page takes them only from the
// member's own click, and a scheduled run, with no one watching, never.
var ForTheMember = map[string]bool{
	"spark.ui.openLink": true, "spark.ui.copy": true,
	"spark.files.pickFolder": true, "spark.files.pickFiles": true, "spark.files.save": true,
	"spark.device.remove": true,
}

// maxSummary is the most of a scheduled run's own words Spark keeps.
const maxSummary = 500

// scheduled answers what a scheduled run's page says of itself: that it
// started, and how it ended.
func (d *Dispatcher) scheduled(sess *Session, method string, params json.RawMessage) (any, error) {
	if sess.Scheduled == nil {
		return nil, fail(CodeNotAllowed, "this is not a scheduled run")
	}
	if method == "spark.schedule.started" {
		if sess.Scheduled.Started != nil {
			sess.Scheduled.Started()
		}
		return map[string]any{}, nil
	}
	var p struct{ Text string }
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	text := strings.TrimSpace(p.Text)
	if r := []rune(text); len(r) > maxSummary {
		text = string(r[:maxSummary]) + "…"
	}
	if sess.Scheduled.Finish != nil {
		sess.Scheduled.Finish(method == "spark.schedule.done", text)
	}
	return map[string]any{}, nil
}

func decode(params json.RawMessage, out any) error {
	if err := json.Unmarshal(params, out); err != nil {
		return fail(CodeBadParams, "the parameters are not what this method takes: %v", err)
	}
	return nil
}

func (d *Dispatcher) wrap(err error) error {
	if err == nil {
		return nil
	}
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return fail(CodeFailed, "%s", err.Error())
}

// ---- files ------------------------------------------------------------------------

// where names a place an app may use: a folder (its id, or "app" for its own) and a path inside it.
type where struct {
	Folder string `json:"folder"`
	Path   string `json:"path"`
	File   string `json:"file"` // a file the member picked (pickFiles), instead of folder and path
}

func (d *Dispatcher) needFiles(sess *Session) error {
	if !sess.Allowed(PermissionFiles) {
		return fail(CodeNotAllowed, "this app was not allowed the member's folders and files")
	}
	return nil
}

// grantedFolder is the folder an id names for the app: its own, or one the member picked for it.
func (d *Dispatcher) grantedFolder(sess *Session, id string) (string, error) {
	if id == ownFolder {
		dir := d.Store.WorkDir(sess.App)
		return dir, os.MkdirAll(dir, 0o700)
	}
	if err := d.needFiles(sess); err != nil {
		return "", err
	}
	grant, _ := d.Store.Grant(sess.App)
	for _, f := range grant.Folders {
		if f.ID == id {
			return f.Path, nil
		}
	}
	return "", fail(CodeNotFound, "the member gave this app no folder %q", id)
}

// relPath checks a path inside a folder: "" for the folder itself, else a plain relative slash path.
func relPath(p string) (string, error) {
	p = strings.Trim(p, "/")
	if p == "" || p == "." {
		return ".", nil
	}
	if !validName(p) {
		return "", fail(CodeBadParams, "%q is not a plain path inside the folder", p)
	}
	return p, nil
}

// open is the folder as a root that nothing inside it leads out of, and the path in it.
func (d *Dispatcher) open(sess *Session, w where) (*os.Root, string, error) {
	dir, err := d.grantedFolder(sess, w.Folder)
	if err != nil {
		return nil, "", err
	}
	rel, err := relPath(w.Path)
	if err != nil {
		return nil, "", err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, "", fail(CodeNotFound, "the folder is not there any more")
	}
	return root, rel, nil
}

// Entry is one file or folder as an app sees it.
type Entry struct {
	Name     string    `json:"name"`
	Dir      bool      `json:"dir"`
	Size     int64     `json:"size"`
	Modified time.Time `json:"modified"`
}

func entryOf(name string, info fs.FileInfo) Entry {
	return Entry{Name: name, Dir: info.IsDir(), Size: info.Size(), Modified: info.ModTime().UTC()}
}

// refused says why a folder the member picked is not one an app may have, or "".
func (d *Dispatcher) refused(path string) string {
	path = filepath.Clean(path)
	if filepath.Dir(path) == path || path == filepath.VolumeName(path)+string(filepath.Separator) {
		return "a whole drive"
	}
	if d.Home != "" && within(filepath.Clean(d.Home), path) {
		return "your home folder, or a folder that holds it"
	}
	for _, p := range d.Private {
		if p != "" && (within(path, filepath.Clean(p)) || within(filepath.Clean(p), path)) {
			return "Spark's own data"
		}
	}
	return ""
}

// within says whether path is folder or inside it.
func within(path, folder string) bool {
	rel, err := filepath.Rel(folder, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func (d *Dispatcher) pickFolder(sess *Session, params json.RawMessage) (any, error) {
	if err := d.needFiles(sess); err != nil {
		return nil, err
	}
	var p struct{ Title string }
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	title := p.Title
	if title == "" || utf8.RuneCountInString(title) > 120 {
		title = sess.Name + ": pick a folder"
	}
	path, err := d.Dialogs.PickFolder(title)
	if err != nil {
		return nil, d.wrap(err)
	}
	if path == "" {
		return map[string]any{"folder": nil}, nil
	}
	if why := d.refused(path); why != "" {
		return nil, fail(CodeNotAllowed, "Spark gives no app %s; pick a folder of your work instead", why)
	}
	folder, err := d.Store.AddFolder(sess.App, Folder{ID: randomID(6), Path: filepath.Clean(path), Name: filepath.Base(path)})
	if err != nil {
		return nil, d.wrap(err)
	}
	return map[string]any{"folder": folder}, nil
}

func (d *Dispatcher) folders(sess *Session) (any, error) {
	if err := d.needFiles(sess); err != nil {
		return nil, err
	}
	grant, _ := d.Store.Grant(sess.App)
	folders := grant.Folders
	if folders == nil {
		folders = []Folder{}
	}
	return map[string]any{"folders": folders}, nil
}

func (d *Dispatcher) list(sess *Session, params json.RawMessage) (any, error) {
	var w where
	if err := decode(params, &w); err != nil {
		return nil, err
	}
	root, rel, err := d.open(sess, w)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	dir, err := root.Open(rel)
	if err != nil {
		return nil, fail(CodeNotFound, "%s is not there", w.Path)
	}
	defer dir.Close()
	items, err := dir.ReadDir(maxListEntries + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, fail(CodeFailed, "%s cannot be listed: %v", w.Path, err)
	}
	truncated := len(items) > maxListEntries
	if truncated {
		items = items[:maxListEntries]
	}
	entries := make([]Entry, 0, len(items))
	for _, item := range items {
		info, err := item.Info()
		if err != nil || item.Type()&fs.ModeSymlink != 0 {
			continue
		}
		entries = append(entries, entryOf(item.Name(), info))
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Dir != entries[j].Dir {
			return entries[i].Dir
		}
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})
	return map[string]any{"entries": entries, "truncated": truncated}, nil
}

func (d *Dispatcher) stat(sess *Session, params json.RawMessage) (any, error) {
	var w where
	if err := decode(params, &w); err != nil {
		return nil, err
	}
	root, rel, err := d.open(sess, w)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	info, err := root.Stat(rel)
	if err != nil {
		return map[string]any{"entry": nil}, nil
	}
	return map[string]any{"entry": entryOf(filepath.Base(filepath.FromSlash(rel)), info)}, nil
}

// encode is a file's bytes as an app asked for them: text (UTF-8) or base64.
func encode(data []byte, as string) (string, error) {
	switch as {
	case "", "text":
		if !utf8.Valid(data) {
			return "", fail(CodeBadParams, "the file is not text; read it with as: \"base64\"")
		}
		return string(data), nil
	case "base64":
		return base64.StdEncoding.EncodeToString(data), nil
	}
	return "", fail(CodeBadParams, "as is \"text\" or \"base64\"")
}

func decodeData(data, as string) ([]byte, error) {
	switch as {
	case "", "text":
		return []byte(data), nil
	case "base64":
		b, err := base64.StdEncoding.DecodeString(data)
		if err != nil {
			return nil, fail(CodeBadParams, "data is not base64")
		}
		return b, nil
	}
	return nil, fail(CodeBadParams, "as is \"text\" or \"base64\"")
}

func (d *Dispatcher) read(sess *Session, params json.RawMessage) (any, error) {
	var p struct {
		where
		As string `json:"as"`
	}
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	var data []byte
	if p.File != "" {
		path, ok := sess.picked(p.File)
		if !ok {
			return nil, fail(CodeNotFound, "the member picked no file %q in this app", p.File)
		}
		f, err := os.Open(path)
		if err != nil {
			return nil, fail(CodeNotFound, "the file is not there any more")
		}
		defer f.Close()
		if data, err = readAll(f, maxFileBytes); err != nil {
			return nil, fail(CodeFailed, "an app reads at most %d MB of a file", maxFileBytes>>20)
		}
	} else {
		root, rel, err := d.open(sess, p.where)
		if err != nil {
			return nil, err
		}
		defer root.Close()
		f, err := root.Open(rel)
		if err != nil {
			return nil, fail(CodeNotFound, "%s is not there", p.Path)
		}
		defer f.Close()
		if info, err := f.Stat(); err != nil || info.IsDir() {
			return nil, fail(CodeBadParams, "%s is a folder", p.Path)
		}
		if data, err = readAll(f, maxFileBytes); err != nil {
			return nil, fail(CodeFailed, "an app reads at most %d MB of a file", maxFileBytes>>20)
		}
	}
	text, err := encode(data, p.As)
	if err != nil {
		return nil, err
	}
	return map[string]any{"data": text, "size": len(data)}, nil
}

func (d *Dispatcher) write(sess *Session, params json.RawMessage) (any, error) {
	var p struct {
		where
		Data string `json:"data"`
		As   string `json:"as"`
	}
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	data, err := decodeData(p.Data, p.As)
	if err != nil {
		return nil, err
	}
	if len(data) > maxFileBytes {
		return nil, fail(CodeBadParams, "an app writes at most %d MB at a time", maxFileBytes>>20)
	}
	root, rel, err := d.open(sess, p.where)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if rel == "." {
		return nil, fail(CodeBadParams, "name the file to write")
	}
	if parent := filepath.Dir(filepath.FromSlash(rel)); parent != "." {
		if err := root.MkdirAll(parent, 0o755); err != nil {
			return nil, fail(CodeFailed, "the folder for %s cannot be made: %v", p.Path, err)
		}
	}
	if err := root.WriteFile(rel, data, 0o644); err != nil {
		return nil, fail(CodeFailed, "%s cannot be written: %v", p.Path, err)
	}
	return map[string]any{"size": len(data)}, nil
}

func (d *Dispatcher) mkdir(sess *Session, params json.RawMessage) (any, error) {
	var w where
	if err := decode(params, &w); err != nil {
		return nil, err
	}
	root, rel, err := d.open(sess, w)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if rel != "." {
		if err := root.MkdirAll(rel, 0o755); err != nil {
			return nil, fail(CodeFailed, "%s cannot be made: %v", w.Path, err)
		}
	}
	return map[string]any{}, nil
}

// move renames a file or folder inside one folder of the app's, making the
// folders it goes into; it never replaces what is there.
func (d *Dispatcher) move(sess *Session, params json.RawMessage) (any, error) {
	var p struct {
		Folder string `json:"folder"`
		From   string `json:"from"`
		To     string `json:"to"`
	}
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	root, from, err := d.open(sess, where{Folder: p.Folder, Path: p.From})
	if err != nil {
		return nil, err
	}
	defer root.Close()
	to, err := relPath(p.To)
	if err != nil {
		return nil, err
	}
	if from == "." || to == "." {
		return nil, fail(CodeBadParams, "name what to move and where")
	}
	info, err := root.Lstat(from)
	if err != nil || info.Mode()&fs.ModeSymlink != 0 {
		return nil, fail(CodeNotFound, "%s is not there", p.From)
	}
	if from == to {
		return map[string]any{}, nil
	}
	if info.IsDir() && insideItself(from, to) {
		return nil, fail(CodeBadParams, "a folder cannot go inside itself")
	}
	// The same name in another case is a rename on any system; another file
	// of that name is never replaced.
	if there, err := root.Lstat(to); err == nil && !(strings.EqualFold(from, to) && os.SameFile(info, there)) {
		return nil, fail(CodeFailed, "%s is already there", p.To)
	}
	if parent := filepath.Dir(filepath.FromSlash(to)); parent != "." {
		if err := root.MkdirAll(parent, 0o755); err != nil {
			return nil, fail(CodeFailed, "the folder for %s cannot be made: %v", p.To, err)
		}
	}
	if err := root.Rename(from, to); err != nil {
		return nil, fail(CodeFailed, "%s cannot be moved: %v", p.From, err)
	}
	return map[string]any{}, nil
}

// foldsCase says whether names that differ only in case are one name here:
// so on Windows and on a Mac's usual disks, not elsewhere.
var foldsCase = runtime.GOOS == "windows" || runtime.GOOS == "darwin"

// insideItself says whether to lies inside the folder from (not from itself renamed).
func insideItself(from, to string) bool {
	if foldsCase {
		from, to = strings.ToLower(from), strings.ToLower(to)
	}
	return from != to && strings.HasPrefix(to+"/", from+"/")
}

// url is an address the app's page can show a file at (an image, a video), for as long as the app is open.
func (d *Dispatcher) url(sess *Session, params json.RawMessage) (any, error) {
	var w where
	if err := decode(params, &w); err != nil {
		return nil, err
	}
	var path string
	if w.File != "" {
		picked, ok := sess.picked(w.File)
		if !ok {
			return nil, fail(CodeNotFound, "the member picked no file %q in this app", w.File)
		}
		path = picked
	} else {
		root, rel, err := d.open(sess, w)
		if err != nil {
			return nil, err
		}
		info, err := root.Stat(rel)
		root.Close()
		if err != nil || !info.Mode().IsRegular() {
			return nil, fail(CodeNotFound, "%s is not a file there", w.Path)
		}
		dir, _ := d.grantedFolder(sess, w.Folder)
		path = filepath.Join(dir, filepath.FromSlash(rel))
		if !inside(path, dir) {
			return nil, fail(CodeNotFound, "%s is not a file there", w.Path)
		}
		return map[string]any{"url": d.Server.Link(sess, path, dir)}, nil
	}
	return map[string]any{"url": d.Server.Link(sess, path, "")}, nil
}

// inside says whether path, its links followed, is in folder, its links followed.
func inside(path, folder string) bool {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	top, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return false
	}
	return within(real, top)
}

func (d *Dispatcher) pickFiles(sess *Session, params json.RawMessage) (any, error) {
	var p struct {
		Title    string
		Multiple bool
	}
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	title := p.Title
	if title == "" || utf8.RuneCountInString(title) > 120 {
		title = sess.Name + ": pick files"
	}
	paths, err := d.Dialogs.PickFiles(title, p.Multiple)
	if err != nil {
		return nil, d.wrap(err)
	}
	files := []map[string]any{}
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		files = append(files, map[string]any{"file": sess.pick(path), "name": filepath.Base(path), "size": info.Size()})
		if !p.Multiple {
			break
		}
	}
	return map[string]any{"files": files}, nil
}

func (d *Dispatcher) save(sess *Session, params json.RawMessage) (any, error) {
	var p struct {
		Title string `json:"title"`
		Name  string `json:"name"`
		Data  string `json:"data"`
		As    string `json:"as"`
	}
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	data, err := decodeData(p.Data, p.As)
	if err != nil {
		return nil, err
	}
	if len(data) > maxFileBytes {
		return nil, fail(CodeBadParams, "an app saves at most %d MB at a time", maxFileBytes>>20)
	}
	name := filepath.Base(filepath.FromSlash(strings.ReplaceAll(p.Name, `\`, "/")))
	if name == "." || name == string(filepath.Separator) {
		name = ""
	}
	title := p.Title
	if title == "" || utf8.RuneCountInString(title) > 120 {
		title = sess.Name + ": save a file"
	}
	path, err := d.Dialogs.SaveFile(title, name)
	if err != nil {
		return nil, d.wrap(err)
	}
	if path == "" {
		return map[string]any{"saved": false}, nil
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return nil, fail(CodeFailed, "the file cannot be saved there: %v", err)
	}
	return map[string]any{"saved": true, "name": filepath.Base(path)}, nil
}

// ---- connectors ----------------------------------------------------------------------

// startRun counts one more tool an app runs (a connector's, or the model's),
// or says why it must wait: an app runs two at a time. endRun counts it off.
func (d *Dispatcher) startRun(sess *Session) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.runs == nil {
		d.runs = map[string]int{}
	}
	if d.runs[sess.App] >= maxRunsAtOnce {
		return fail(CodeFailed, "this app already runs %d tools; wait for one to end", maxRunsAtOnce)
	}
	d.runs[sess.App]++
	return nil
}

func (d *Dispatcher) endRun(sess *Session) {
	d.mu.Lock()
	d.runs[sess.App]--
	d.mu.Unlock()
}

func (d *Dispatcher) runConnector(ctx context.Context, sess *Session, params json.RawMessage) (any, error) {
	var p struct {
		Connector string   `json:"connector"`
		Args      []string `json:"args"`
		Stdin     string   `json:"stdin"`
	}
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	connector, tool := p.Connector, ""
	if connector == awsAuth {
		connector, tool = "aws", awsAuth
	}
	known := false
	for _, c := range Connectors {
		known = known || c == connector
	}
	if !known {
		return nil, fail(CodeNotAllowed, "an app cannot use the %q connector", p.Connector)
	}
	if !sess.Allowed(connectorPrefix + connector) {
		return nil, fail(CodeNotAllowed, "this app was not allowed to use %s", connector)
	}
	if len(p.Args) > maxArgs || len(p.Stdin) > maxStdinBytes {
		return nil, fail(CodeBadParams, "too many arguments, or too much input")
	}
	for _, a := range p.Args {
		if len(a) > maxArgBytes || strings.ContainsRune(a, 0) {
			return nil, fail(CodeBadParams, "an argument is too long, or holds a NUL")
		}
	}
	// The AWS connector's tools are held to rules of their own (aws.go).
	checked, login := false, ""
	switch {
	case tool == awsAuth:
		call, err := awsAuthArgs(p.Args)
		if err != nil {
			return nil, fail(CodeNotAllowed, "%s", err.Error())
		}
		if call.login {
			login = call.account
		}
		checked = true
	case connector == "aws":
		args, err := awsArgs(p.Args)
		if err != nil {
			return nil, fail(CodeNotAllowed, "%s", err.Error())
		}
		p.Args, checked = args, true
	}
	if err := d.startRun(sess); err != nil {
		return nil, err
	}
	defer d.endRun(sess)
	if login != "" {
		if why := d.logins.allow(sess.App, login, time.Now()); why != "" {
			return nil, fail(CodeFailed, "%s", why)
		}
	}

	work := d.Store.WorkDir(sess.App)
	if err := os.MkdirAll(work, 0o700); err != nil {
		return nil, d.wrap(err)
	}
	allowed := []string{work}
	if sess.Allowed(PermissionFiles) {
		grant, _ := d.Store.Grant(sess.App)
		for _, f := range grant.Folders {
			allowed = append(allowed, f.Path)
		}
	}
	// Ends when the call's caller gives up or the app is closed, whichever is first.
	run, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(sess.Ctx, cancel)
	defer stop()
	result, err := d.Tools.RunConnector(run, hosttools.ConnectorRun{
		App:          sess.Name,
		Connector:    connector,
		Tool:         tool,
		Args:         p.Args,
		PathsChecked: checked,
		Stdin:        p.Stdin,
		Dir:          work,
		Allowed:      allowed,
		Timeout:      connectorTimeout,
		MaxOutput:    connectorOutput,
	})
	if err != nil {
		return nil, fail(CodeFailed, "%s", err.Error())
	}
	return result, nil
}
