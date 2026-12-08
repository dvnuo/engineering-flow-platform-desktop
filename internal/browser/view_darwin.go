//go:build darwin

package browser

// On a Mac the pages are WKWebViews laid over Spark's own page in its window
// (Wails's WKWebView), each in a view of its own beside it, where the panel
// asks (Manager.Place). AppKit and WebKit are used on the main thread alone:
// Spark's calls go there and wait for its answer (webkit_darwin.go), and what
// the pages tell comes from there (webkit_export_darwin.go) to the functions
// below, which are quick and never wait for the main thread themselves.
//
// The commands drive a page through the DevTools methods they call on
// Windows, which webkit.go carries out with WebKit. The pages keep what they
// store in a WebKit data store of their own, apart from Spark's page: one
// named store that lasts on macOS 14 and later, and one that lasts only
// while Spark runs on macOS 11 to 13, which cannot name a store. Each named
// profile (profiles.go) has a store of its own the same way, named by it.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// supported says whether this Mac has the WebKit the browser needs: macOS 11
// or later, in a build with cgo (a Mac's build always has it).
func supported() bool { return wkAvailable() }

// calls are Spark's calls to the main thread waiting for its answer.
var calls = newPendingCalls()

// pages are the open pages by their number, for what WebKit tells of them.
var pages = struct {
	sync.Mutex
	next uint64
	m    map[uint64]*macView
}{m: map[uint64]*macView{}}

func pageOf(id uint64) *macView {
	pages.Lock()
	defer pages.Unlock()
	return pages.m[id]
}

type macEngine struct {
	m *Manager

	mu    sync.Mutex
	views map[*macView]bool
	swept sync.Once
}

func newEngine(m *Manager) engine {
	return &macEngine{m: m, views: map[*macView]bool{}}
}

// storeFile holds the name of the pages' data store, a UUID (macOS 14 and later).
const storeFile = "webkit-store"

// store is the name of the pages' data store, made the first time.
func (e *macEngine) store() string {
	path := filepath.Join(e.m.o.Dir, storeFile)
	if b, err := os.ReadFile(path); err == nil {
		if id := strings.TrimSpace(string(b)); isUUID(id) {
			return id
		}
	}
	id := newUUID()
	if err := os.MkdirAll(e.m.o.Dir, 0o755); err == nil {
		_ = os.WriteFile(path, []byte(id+"\n"), 0o600)
	}
	return id
}

func (e *macEngine) open(ctx context.Context, t *Tab) (view, error) {
	if !supported() {
		return nil, errUnsupported
	}
	// The stores of profiles cleared or deleted meanwhile go first, once a run.
	e.swept.Do(func() { go e.m.sweepStores(1) })
	pages.Lock()
	pages.next++
	v := &macView{e: e, t: t, id: pages.next}
	pages.m[v.id] = v
	pages.Unlock()
	v.dt = &devtools{wk: v}
	shortly, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	// A named profile's tab keeps what it stores in that profile's own store.
	store := t.store
	if store == "" {
		store = e.store()
	}
	if err := wkOpen(shortly, v.id, store); err != nil {
		// Made after all, once the main thread gets to it: closed after it.
		v.close()
		return nil, err
	}
	e.mu.Lock()
	e.views[v] = true
	e.mu.Unlock()
	return v, nil
}

func (e *macEngine) shutdown() {
	e.mu.Lock()
	views := make([]*macView, 0, len(e.views))
	for v := range e.views {
		views = append(views, v)
	}
	e.views = map[*macView]bool{}
	e.mu.Unlock()
	for _, v := range views {
		v.close()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = wkLetGo(ctx) // a store that lasts only while Spark runs is gone with it
}

// clear forgets what the pages stored: everything in the data store, and the
// store itself when WebKit lets it go (a new one is named next time).
func (e *macEngine) clear() error {
	path := filepath.Join(e.m.o.Dir, storeFile)
	id := ""
	if b, err := os.ReadFile(path); err == nil && isUUID(strings.TrimSpace(string(b))) {
		id = strings.TrimSpace(string(b))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	removed, err := wkForget(ctx, id)
	if err != nil {
		return fmt.Errorf("the browser's data could not be cleared: %w", err)
	}
	if removed {
		_ = os.Remove(path)
	}
	return nil
}

// removeStore removes a profile's store no page uses any more: what it kept,
// and the store itself (macOS 14 and later; before, it lasted only while Spark
// ran).
func (e *macEngine) removeStore(store string) bool {
	if !isUUID(store) || !supported() {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	removed, err := wkForget(ctx, store)
	return err == nil && removed
}

func (e *macEngine) forget(v *macView) {
	e.mu.Lock()
	delete(e.views, v)
	e.mu.Unlock()
}

// ---- a page ----

type macView struct {
	e      *macEngine
	t      *Tab
	id     uint64
	dt     *devtools
	closed atomic.Bool
}

// within runs f with a time limit for the main thread's answer.
func within(d time.Duration, f func(ctx context.Context) error) error {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	return f(ctx)
}

// The moves wkGo makes.
const (
	goBack = iota
	goForward
	goReload
	goStop
)

func (v *macView) navigate(address string) error {
	return within(30*time.Second, func(ctx context.Context) error { return wkNavigate(ctx, v.id, asciiAddress(address)) })
}

func (v *macView) move(how int) error {
	return within(30*time.Second, func(ctx context.Context) error { return wkGo(ctx, v.id, how) })
}

func (v *macView) back() error    { return v.move(goBack) }
func (v *macView) forward() error { return v.move(goForward) }
func (v *macView) reload() error  { return v.move(goReload) }
func (v *macView) stop() error    { return v.move(goStop) }

func (v *macView) cdp(ctx context.Context, method string, params any) ([]byte, error) {
	if v.closed.Load() {
		return nil, fmt.Errorf("the page was closed")
	}
	return v.dt.call(ctx, method, params)
}

func (v *macView) place(r rect, visible bool) error {
	return within(10*time.Second, func(ctx context.Context) error { return wkPlace(ctx, v.id, r, visible) })
}

// A window of its own (popout.go): an NSWindow the page moves into.

func (v *macView) popOut(n int, title string, activate bool) error {
	return within(10*time.Second, func(ctx context.Context) error { return wkPopOut(ctx, v.id, n, title, activate) })
}

func (v *macView) dock() error {
	return within(10*time.Second, func(ctx context.Context) error { return wkDock(ctx, v.id) })
}

func (v *macView) retitle(title string, attention bool) {
	_ = within(10*time.Second, func(ctx context.Context) error { return wkRetitle(ctx, v.id, title, attention) })
}

func (v *macView) raise() {
	_ = within(10*time.Second, func(ctx context.Context) error { return wkRaise(ctx, v.id) })
}

// screen is the visible part of the window's screen, in points from the top
// left of the main screen.
func (v *macView) screen() (rect, error) {
	var r rect
	err := within(10*time.Second, func(ctx context.Context) error {
		b, err := wkScreen(ctx, v.id)
		if err != nil {
			return err
		}
		var x, y, w, h float64
		if _, err := fmt.Sscan(string(b), &x, &y, &w, &h); err != nil {
			return fmt.Errorf("the screen could not be read: %w", err)
		}
		r = rect{x: int32(x), y: int32(y), w: int32(w), h: int32(h)}
		return nil
	})
	return r, err
}

func (v *macView) frame(r rect) error {
	return within(10*time.Second, func(ctx context.Context) error { return wkFrame(ctx, v.id, r) })
}

func (v *macView) answer(accept bool, text string) {
	_ = within(10*time.Second, func(ctx context.Context) error { return wkAnswer(ctx, v.id, accept, text) })
}

func (v *macView) close() {
	if !v.closed.CompareAndSwap(false, true) {
		return
	}
	v.e.forget(v)
	_ = within(10*time.Second, func(ctx context.Context) error { return wkClose(ctx, v.id) })
	pages.Lock()
	delete(pages.m, v.id)
	pages.Unlock()
}

// What webkit.go asks of the page.

func (v *macView) script(ctx context.Context, body string) (string, error) {
	b, err := wkScript(ctx, v.id, body)
	return string(b), err
}

func (v *macView) mouse(ctx context.Context, kind int, x, y float64) error {
	return wkMouse(ctx, v.id, kind, x, y)
}

func (v *macView) picture(ctx context.Context, full bool, width, height float64) ([]byte, error) {
	return wkPicture(ctx, v.id, full, width, height)
}

// ---- what the pages tell, on the main thread ----

// pageStarting says whether the page may go to address.
func pageStarting(id uint64, address string) bool {
	v := pageOf(id)
	return v != nil && !v.closed.Load() && v.t.starting(address)
}

func pageChanged(id uint64, address, title string, back, forward bool) {
	if v := pageOf(id); v != nil && !v.closed.Load() {
		v.t.changed(navState{url: address, title: title, canBack: back, canForward: forward})
	}
}

func pageLoaded(id uint64, ok bool, domain, code int) {
	if v := pageOf(id); v != nil && !v.closed.Load() {
		status := 0
		if !ok {
			status = webkitStatus(domain, code)
		}
		v.t.loaded(ok, status)
	}
}

var dialogKindsMac = map[int]string{1: "alert", 2: "confirm", 3: "prompt"}

func pageDialog(id uint64, kind int, message, def string) {
	if v := pageOf(id); v != nil && !v.closed.Load() && dialogKindsMac[kind] != "" {
		v.t.opened(Dialog{Kind: dialogKindsMac[kind], Message: message, Default: def})
	}
}

// pagePopup says whether Spark opened address, which the page would open in
// a window of its own, in a new tab; when it did not, the page goes there.
func pagePopup(id uint64, address string) bool {
	v := pageOf(id)
	return v != nil && !v.closed.Load() && v.t.popup(address)
}

// pageDocked is the member closing the page's window: it goes back to the panel.
func pageDocked(id uint64) {
	if v := pageOf(id); v != nil && !v.closed.Load() {
		v.t.docked()
	}
}

func pageCrashed(id uint64) {
	if v := pageOf(id); v != nil && !v.closed.Load() {
		v.t.crashed()
	}
}

func pageNote(id uint64, text string) {
	if v := pageOf(id); v != nil {
		v.t.note(text)
	}
}

// downloads are the downloads on the way, by the file WebKit writes until it is complete.
var downloads = struct {
	sync.Mutex
	m map[string]*Tab
}{m: map[string]*Tab{}}

// downloadStarting is where a download is written while it comes: beside
// where it goes once complete, which deliverLoop waits for. "" cancels it.
func downloadStarting(id uint64, name string) string {
	v := pageOf(id)
	if v == nil || v.closed.Load() {
		return ""
	}
	path := v.t.downloadTo(name)
	if path == "" {
		return ""
	}
	part := path + ".part"
	downloads.Lock()
	downloads.m[part] = v.t
	downloads.Unlock()
	v.t.note("Downloading " + filepath.Base(path) + " into /workspace/downloads/ …")
	return part
}

// downloadEnded is the end of a download: complete, it takes its name, and
// the project gets it; otherwise it goes, and the assistant is told why.
func downloadEnded(part string, ok bool, why string) {
	downloads.Lock()
	t := downloads.m[part]
	delete(downloads.m, part)
	downloads.Unlock()
	if t == nil {
		return
	}
	final := strings.TrimSuffix(part, ".part")
	if ok {
		err := os.Rename(part, final)
		if err == nil {
			return
		}
		why = err.Error()
	}
	t.b.mu.Lock()
	name := t.b.waiting[final]
	delete(t.b.waiting, final)
	t.b.mu.Unlock()
	if name == "" {
		name = filepath.Base(final)
	}
	_ = os.RemoveAll(filepath.Dir(final))
	if why == "" {
		why = "it was stopped"
	}
	t.note("A download, " + name + ", did not finish: " + why)
}
