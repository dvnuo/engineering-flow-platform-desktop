//go:build windows

package browser

// The pages are WebView2 controllers in child windows of Spark's own window,
// laid over the panel where the page asks (Manager.Place). WebView2 is used
// from the thread of the window it is in: Spark's window is subclassed so that
// a message posted to it runs Spark's calls on that thread (uiThread.do).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/wailsapp/go-webview2/webviewloader"
	"golang.org/x/sys/windows"
)

var (
	user32                  = windows.NewLazySystemDLL("user32.dll")
	kernel32                = windows.NewLazySystemDLL("kernel32.dll")
	procSetWindowLongPtrW   = user32.NewProc("SetWindowLongPtrW")
	procCallWindowProcW     = user32.NewProc("CallWindowProcW")
	procDefWindowProcW      = user32.NewProc("DefWindowProcW")
	procRegisterWindowMsgW  = user32.NewProc("RegisterWindowMessageW")
	procPostMessageW        = user32.NewProc("PostMessageW")
	procRegisterClassExW    = user32.NewProc("RegisterClassExW")
	procCreateWindowExW     = user32.NewProc("CreateWindowExW")
	procDestroyWindow       = user32.NewProc("DestroyWindow")
	procSetWindowPos        = user32.NewProc("SetWindowPos")
	procIsWindow            = user32.NewProc("IsWindow")
	procGetModuleHandleW    = kernel32.NewProc("GetModuleHandleW")
	procGetWindowThreadProc = user32.NewProc("GetWindowThreadProcessId")
)

const (
	gwlpWndProc      = ^uintptr(3) // GWLP_WNDPROC, -4
	wmDestroy        = 0x0002
	wmMove           = 0x0003
	wsChild          = 0x40000000
	wsClipChildren   = 0x02000000
	wsClipSiblings   = 0x04000000
	swpNoActivate    = 0x0010
	swpShowWindow    = 0x0040
	swpHideWindow    = 0x0080
	hostClassName    = "SparkBrowserHost"
	permissionDenied = 2 // COREWEBVIEW2_PERMISSION_STATE_DENY
)

func supported() bool {
	_, err := webviewloader.GetAvailableCoreWebView2BrowserVersionString("")
	return err == nil
}

// ---- running on the window's thread ----

// uiThread runs functions on the thread of a window, through a message
// posted to it.
type uiThread struct {
	hwnd uintptr
	tid  uint32
	old  uintptr

	mu      sync.Mutex
	queue   []func()
	views   map[*winView]bool // the pages on the window: told when it moves, closed when it goes
	destroy bool
}

var (
	uiMu       sync.Mutex
	uiThreads  = map[uintptr]*uiThread{}
	uiProc     uintptr
	wmCall     uintptr
	uiProcOnce sync.Once
)

// attach subclasses the window, once, to run Spark's calls on its thread.
func attach(hwnd uintptr) (*uiThread, error) {
	uiProcOnce.Do(func() {
		name, _ := windows.UTF16PtrFromString("SparkBrowserCall")
		wmCall, _, _ = procRegisterWindowMsgW.Call(uintptr(unsafe.Pointer(name)))
		uiProc = windows.NewCallback(subclassProc)
	})
	if wmCall == 0 {
		return nil, errors.New("Spark's window could not be reached")
	}
	uiMu.Lock()
	defer uiMu.Unlock()
	if u := uiThreads[hwnd]; u != nil {
		return u, nil
	}
	tid, _, _ := procGetWindowThreadProc.Call(hwnd, 0)
	if tid == 0 {
		return nil, errors.New("Spark's window is gone")
	}
	u := &uiThread{hwnd: hwnd, tid: uint32(tid), views: map[*winView]bool{}}
	uiThreads[hwnd] = u
	old, _, err := procSetWindowLongPtrW.Call(hwnd, gwlpWndProc, uiProc)
	if old == 0 {
		delete(uiThreads, hwnd)
		return nil, fmt.Errorf("Spark's window could not be reached: %v", err)
	}
	u.old = old
	return u, nil
}

func subclassProc(hwnd, msg, wparam, lparam uintptr) uintptr {
	uiMu.Lock()
	u := uiThreads[hwnd]
	uiMu.Unlock()
	if u == nil {
		r, _, _ := procDefWindowProcW.Call(hwnd, msg, wparam, lparam)
		return r
	}
	switch msg {
	case wmCall:
		u.drain()
		return 0
	case wmMove:
		for _, v := range u.pages(false) {
			safely(v.parentMoved)
		}
	case wmDestroy:
		// The pages go before the window: their own windows are in it.
		for _, v := range u.pages(true) {
			safely(v.closeNow)
		}
		u.drain()
		uiMu.Lock()
		delete(uiThreads, hwnd)
		uiMu.Unlock()
		procSetWindowLongPtrW.Call(hwnd, gwlpWndProc, u.old)
	}
	r, _, _ := procCallWindowProcW.Call(u.old, hwnd, msg, wparam, lparam)
	return r
}

func safely(f func()) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("browser: %v\n%s", r, debug.Stack())
		}
	}()
	f()
}

func (u *uiThread) drain() {
	for {
		u.mu.Lock()
		queue := u.queue
		u.queue = nil
		u.mu.Unlock()
		if len(queue) == 0 {
			return
		}
		for _, f := range queue {
			safely(f)
		}
	}
}

// on is the thread of the window.
func (u *uiThread) on() bool { return windows.GetCurrentThreadId() == u.tid }

// do runs f on the window's thread and waits for it, at most within.
func (u *uiThread) do(f func(), within time.Duration) error {
	if u.on() {
		safely(f)
		return nil
	}
	done := make(chan struct{})
	u.mu.Lock()
	if u.destroy {
		u.mu.Unlock()
		return errors.New("Spark's window is closing")
	}
	u.queue = append(u.queue, func() {
		defer close(done)
		f()
	})
	u.mu.Unlock()
	if r, _, err := procPostMessageW.Call(u.hwnd, wmCall, 0, 0); r == 0 {
		return fmt.Errorf("Spark's window could not be reached: %v", err)
	}
	select {
	case <-done:
		return nil
	case <-time.After(within):
		return errors.New("Spark's window did not answer; it may be busy")
	}
}

// pages are the pages on the window; ending forgets them, as the window goes.
func (u *uiThread) pages(ending bool) []*winView {
	u.mu.Lock()
	defer u.mu.Unlock()
	views := make([]*winView, 0, len(u.views))
	for v := range u.views {
		views = append(views, v)
	}
	if ending {
		u.views, u.destroy = map[*winView]bool{}, true
	}
	return views
}

func (u *uiThread) track(v *winView, on bool) {
	u.mu.Lock()
	if on && !u.destroy {
		u.views[v] = true
	} else {
		delete(u.views, v)
	}
	u.mu.Unlock()
}

// ---- the engine ----

type winEngine struct {
	m *Manager

	mu      sync.Mutex
	env     unsafe.Pointer // ICoreWebView2Environment
	envUI   *uiThread      // the thread it was made on, and is let go on
	envDone chan struct{}  // closed when the environment was made, or could not be
	envErr  error
	views   map[*winView]bool
}

func newEngine(m *Manager) engine {
	return &winEngine{m: m, views: map[*winView]bool{}}
}

// environment is the engine's environment, made on the window's thread the
// first time; its profile is the browser's own, apart from Spark's.
func (e *winEngine) environment(ctx context.Context, ui *uiThread) (unsafe.Pointer, error) {
	e.mu.Lock()
	if e.envDone == nil {
		done := make(chan struct{})
		e.envDone, e.envErr, e.envUI = done, nil, ui
		profile := e.m.profilePath()
		e.mu.Unlock()
		err := ui.do(func() {
			err := webviewloader.CreateCoreWebView2EnvironmentWithOptions(
				envHandler{e: e, done: done},
				webviewloader.WithUserDataFolder(profile),
				// Pages of the member's organisation sign in with the
				// account Windows is signed in to, as in Edge.
				webviewloader.WithAllowSingleSignOnUsingOSPrimaryAccount(true),
			)
			if err != nil {
				e.mu.Lock()
				e.envErr = err
				e.mu.Unlock()
				close(done)
			}
		}, 30*time.Second)
		if err != nil {
			e.mu.Lock()
			e.envErr = err
			e.mu.Unlock()
			select {
			case <-done:
			default:
				close(done)
			}
		}
		e.mu.Lock()
	}
	done := e.envDone
	e.mu.Unlock()
	select {
	case <-done:
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(60 * time.Second):
		return nil, errors.New("the browser engine did not start")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.envErr != nil || e.env == nil {
		err := e.envErr
		e.envDone = nil // tried again next time
		if err == nil {
			err = errors.New("no environment")
		}
		return nil, fmt.Errorf("the browser could not start (is Microsoft Edge WebView2 installed?): %w", err)
	}
	return e.env, nil
}

type envHandler struct {
	e    *winEngine
	done chan struct{}
}

func (h envHandler) EnvironmentCompleted(code webviewloader.HRESULT, env *webviewloader.ICoreWebView2Environment) webviewloader.HRESULT {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("browser: %v", r)
		}
	}()
	h.e.mu.Lock()
	if code >= 0 && env != nil {
		p := unsafe.Pointer(env)
		addRef(p)
		h.e.env = p
	} else {
		h.e.envErr = fmt.Errorf("0x%08x", uint32(code))
	}
	h.e.mu.Unlock()
	close(h.done)
	return 0
}

func (e *winEngine) open(ctx context.Context, t *Tab) (view, error) {
	parent := uintptr(0)
	if e.m.o.Window != nil {
		parent = e.m.o.Window()
	}
	if parent == 0 {
		return nil, errors.New("Spark's window is not open")
	}
	ui, err := attach(parent)
	if err != nil {
		return nil, err
	}
	env, err := e.environment(ctx, ui)
	if err != nil {
		return nil, err
	}
	v := &winView{e: e, t: t, ui: ui, parent: parent}
	ready := make(chan error, 1)
	err = ui.do(func() {
		host, err := makeHost(parent)
		if err != nil {
			ready <- err
			return
		}
		v.host = host
		h := newHandler(func(code, controller uintptr) {
			if int32(code) < 0 || controller == 0 {
				ready <- fmt.Errorf("the page could not be made: 0x%08x", uint32(code))
				return
			}
			p := ptrOf(controller)
			addRef(p)
			v.controller = p
			ready <- v.setup()
		})
		defer h.done()
		if t.store == "" {
			// The shared profile: the environment's own (its "Default").
			if err := failed(comCall(env, 3, host, h.ptr())); err != nil { // CreateCoreWebView2Controller
				ready <- err
			}
			return
		}
		// A named profile: WebView2's profile of that name, in the same folder.
		env10, err := queryInterface(env, &iidEnvironment10)
		if err != nil {
			ready <- errors.New("this computer's WebView2 is too old for profiles: update Microsoft Edge WebView2 Runtime")
			return
		}
		defer release(env10)
		options, err := getPointer(env10, env10CreateControllerOptions)
		if err != nil {
			ready <- err
			return
		}
		defer release(options)
		if err := putString(options, optPutProfileName, t.store); err != nil {
			ready <- err
			return
		}
		if err := failed(comCall(env10, env10CreateControllerWithOptions, host, uintptr(options), h.ptr())); err != nil {
			ready <- err
		}
	}, 30*time.Second)
	if err != nil {
		return nil, err
	}
	select {
	case err = <-ready:
	case <-ctx.Done():
		err = ctx.Err()
	case <-time.After(60 * time.Second):
		err = errors.New("the page was not made in time")
	}
	if err != nil {
		v.close()
		return nil, err
	}
	e.mu.Lock()
	e.views[v] = true
	e.mu.Unlock()
	ui.track(v, true)
	return v, nil
}

func (e *winEngine) shutdown() {
	e.mu.Lock()
	views := make([]*winView, 0, len(e.views))
	for v := range e.views {
		views = append(views, v)
	}
	env, ui := e.env, e.envUI
	e.env, e.envDone, e.views = nil, nil, map[*winView]bool{}
	e.mu.Unlock()
	for _, v := range views {
		v.close()
	}
	letGo(env, ui)
}

// letGo releases the environment on the thread it was made on; when Spark's
// window is gone, the process ends with it.
func letGo(env unsafe.Pointer, ui *uiThread) {
	if env == nil || ui == nil {
		return
	}
	_ = ui.do(func() { release(env) }, 10*time.Second)
}

// browserGone is the end of the engine's own process: every page went with it.
func (e *winEngine) browserGone() {
	e.mu.Lock()
	env, ui := e.env, e.envUI
	e.env, e.envDone = nil, nil
	e.mu.Unlock()
	letGo(env, ui)
}

func (e *winEngine) forget(v *winView) {
	e.mu.Lock()
	delete(e.views, v)
	e.mu.Unlock()
}

// makeHost makes the child window a page goes in, hidden.
func makeHost(parent uintptr) (uintptr, error) {
	hostClassOnce.Do(registerHostClass)
	if hostClassErr != nil {
		return 0, hostClassErr
	}
	class, _ := windows.UTF16PtrFromString(hostClassName)
	instance, _, _ := procGetModuleHandleW.Call(0)
	host, _, err := procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(class)), 0, wsChild|wsClipChildren|wsClipSiblings,
		0, 0, 0, 0, parent, 0, instance, 0)
	if host == 0 {
		return 0, fmt.Errorf("the page's window could not be made: %v", err)
	}
	return host, nil
}

var (
	hostClassOnce sync.Once
	hostClassErr  error
)

type wndClassEx struct {
	size       uint32
	style      uint32
	wndProc    uintptr
	clsExtra   int32
	wndExtra   int32
	instance   uintptr
	icon       uintptr
	cursor     uintptr
	background uintptr
	menuName   *uint16
	className  *uint16
	iconSm     uintptr
}

func registerHostClass() {
	class, _ := windows.UTF16PtrFromString(hostClassName)
	instance, _, _ := procGetModuleHandleW.Call(0)
	wc := wndClassEx{wndProc: procDefWindowProcW.Addr(), instance: instance, className: class}
	wc.size = uint32(unsafe.Sizeof(wc))
	if atom, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); atom == 0 && !errors.Is(err, windows.ERROR_CLASS_ALREADY_EXISTS) {
		hostClassErr = fmt.Errorf("the page's window could not be made: %v", err)
	}
}

// ---- a page ----

type winView struct {
	e      *winEngine
	t      *Tab
	ui     *uiThread
	parent uintptr

	// Used on the window's thread only.
	host       uintptr
	win        uintptr        // the window of its own the page is in, when it is (popout_windows.go)
	controller unsafe.Pointer // ICoreWebView2Controller
	webview    unsafe.Pointer // ICoreWebView2
	placed     rect
	visible    bool
	shown      bool           // placed at least once
	peeking    bool           // shown outside Spark's window for a picture (peek)
	question   unsafe.Pointer // the open dialog's event arguments
	deferral   unsafe.Pointer // and the deferral that keeps it open
	closed     bool
}

// The places of the methods Spark calls, in WebView2.h's tables.
const (
	ctlPutIsVisible     = 4
	ctlPutBounds        = 6
	ctlNotifyParentMove = 23
	ctlClose            = 24
	ctlGetCoreWebView2  = 25

	wvGetSettings          = 3
	wvGetSource            = 4
	wvNavigate             = 5
	wvAddNavStarting       = 7
	wvAddSourceChanged     = 11
	wvAddHistoryChanged    = 13
	wvAddNavCompleted      = 15
	wvAddScriptDialog      = 21
	wvAddPermission        = 23
	wvAddProcessFailed     = 25
	wvReload               = 31
	wvCallDevTools         = 36
	wvGetCanGoBack         = 38
	wvGetCanGoForward      = 39
	wvGoBack               = 40
	wvGoForward            = 41
	wvStop                 = 43
	wvAddNewWindow         = 44
	wvAddTitleChanged      = 46
	wvGetTitle             = 48
	wv4AddDownloadStarting = 75 // ICoreWebView2_4, past ICoreWebView2, _2 and _3

	setPutWebMessage    = 6
	setPutScriptDialogs = 8
	setPutDevTools      = 12
	setPutHostObjects   = 16
)

var iidCoreWebView2_4 = windows.GUID{Data1: 0x20d02d59, Data2: 0x6df2, Data3: 0x42dc, Data4: [8]byte{0xbd, 0x06, 0xf9, 0x8a, 0x69, 0x4b, 0x13, 0x02}}

// ICoreWebView2Environment10, which makes a page in a profile of its own: its
// methods come after those of ICoreWebView2Environment and _2 to _9 (3 to 19).
var iidEnvironment10 = windows.GUID{Data1: 0xee0eb9df, Data2: 0x6f12, Data3: 0x46ce, Data4: [8]byte{0xb5, 0x3f, 0x3f, 0x47, 0xb9, 0xc9, 0x28, 0xe0}}

const (
	env10CreateControllerOptions     = 20
	env10CreateControllerWithOptions = 21
	optPutProfileName                = 4 // ICoreWebView2ControllerOptions: get_ProfileName is 3
	ctlMoveFocus                     = 12
)

// setup readies a new page: its settings and what it tells Spark. On the
// window's thread.
func (v *winView) setup() error {
	wv, err := getPointer(v.controller, ctlGetCoreWebView2)
	if err != nil {
		return err
	}
	v.webview = wv
	if settings, err := getPointer(wv, wvGetSettings); err == nil {
		// Pages cannot talk to Spark, nor reach objects of Spark's.
		_ = putBool(settings, setPutWebMessage, false)
		_ = putBool(settings, setPutHostObjects, false)
		// A page's questions are shown in Spark's panel, and answered by the member.
		_ = putBool(settings, setPutScriptDialogs, false)
		_ = putBool(settings, setPutDevTools, false)
		release(settings)
	}
	listen := func(obj unsafe.Pointer, slot int, fn func(args unsafe.Pointer)) error {
		h := newHandler(func(_, args uintptr) {
			if !v.closed {
				fn(ptrOf(args))
			}
		})
		var token int64
		r := comCall(obj, slot, h.ptr(), uintptr(unsafe.Pointer(&token)))
		h.done()
		return failed(r)
	}
	t := v.t
	events := []struct {
		slot int
		fn   func(args unsafe.Pointer)
	}{
		{wvAddNavStarting, func(args unsafe.Pointer) {
			address, _ := getString(args, 3)
			if !t.starting(address) {
				_ = putBool(args, 8, true) // put_Cancel
			}
		}},
		{wvAddSourceChanged, func(unsafe.Pointer) { v.refresh() }},
		{wvAddHistoryChanged, func(unsafe.Pointer) { v.refresh() }},
		{wvAddTitleChanged, func(unsafe.Pointer) { v.refresh() }},
		{wvAddNavCompleted, func(args unsafe.Pointer) {
			ok := getBool(args, 3)
			status := getInt(args, 4)
			v.refresh()
			t.loaded(ok, status)
		}},
		{wvAddScriptDialog, v.dialogOpening},
		{wvAddPermission, func(args unsafe.Pointer) {
			_ = failed(comCall(args, 7, permissionDenied)) // put_State: camera, place, notices... no
		}},
		{wvAddProcessFailed, func(args unsafe.Pointer) {
			// COREWEBVIEW2_PROCESS_FAILED_KIND: only the engine's own process (0)
			// and the page's renderer (1) take the page with them; a frame's
			// renderer, the GPU's and the others' the engine makes anew.
			switch getInt(args, 3) {
			case 0: // the engine's own process: every page went with it
				v.e.browserGone()
				t.crashed()
			case 1:
				t.crashed()
			case 2:
				t.note("The page stopped answering for a while.")
			}
		}},
		{wvAddNewWindow, func(args unsafe.Pointer) {
			// A page that would open another window opens in a new tab (made
			// apart from this page, off this thread), or in this page when no
			// more tabs open.
			address, _ := getString(args, 3)
			_ = putBool(args, 6, true) // put_Handled
			if address != "" && !t.popup(address) {
				_ = putString(v.webview, wvNavigate, address)
			}
		}},
	}
	for _, ev := range events {
		if err := listen(wv, ev.slot, ev.fn); err != nil {
			return err
		}
	}
	if wv4, err := queryInterface(wv, &iidCoreWebView2_4); err == nil {
		_ = listen(wv4, wv4AddDownloadStarting, v.downloadStarting)
		release(wv4)
	}
	return putBool(v.controller, ctlPutIsVisible, false)
}

// refresh tells the tab what the page says of itself. On the window's thread.
func (v *winView) refresh() {
	if v.webview == nil {
		return
	}
	address, _ := getString(v.webview, wvGetSource)
	title, _ := getString(v.webview, wvGetTitle)
	v.t.changed(navState{url: address, title: title, canBack: getBool(v.webview, wvGetCanGoBack), canForward: getBool(v.webview, wvGetCanGoForward)})
}

var dialogKinds = map[int]string{0: "alert", 1: "confirm", 2: "prompt", 3: "leave"}

func (v *winView) dialogOpening(args unsafe.Pointer) {
	kind := dialogKinds[getInt(args, 4)]
	message, _ := getString(args, 5)
	def, _ := getString(args, 7)
	if kind == "" || kind == "alert" {
		_ = failed(comCall(args, 6)) // Accept
		v.t.opened(Dialog{Kind: "alert", Message: message})
		return
	}
	deferral, err := getPointer(args, 10)
	if err != nil {
		return // answered as the engine answers it: no
	}
	v.answerNow(false, "") // one question at a time
	addRef(args)
	v.question, v.deferral = args, deferral
	v.t.opened(Dialog{Kind: kind, Message: message, Default: def})
}

// answerNow answers the open question. On the window's thread.
func (v *winView) answerNow(accept bool, text string) {
	if v.question == nil {
		return
	}
	if accept {
		_ = putString(v.question, 9, text) // put_ResultText
		_ = failed(comCall(v.question, 6)) // Accept
	}
	_ = failed(comCall(v.deferral, 3)) // Complete
	release(v.deferral)
	release(v.question)
	v.question, v.deferral = nil, nil
}

func (v *winView) downloadStarting(args unsafe.Pointer) {
	original, _ := getString(args, 6)
	path := v.t.downloadTo(filepath.Base(original))
	if path == "" {
		_ = putBool(args, 5, true) // put_Cancel
		return
	}
	_ = putString(args, 7, path) // put_ResultFilePath
	_ = putBool(args, 9, true)   // put_Handled: the panel says it, not the engine's own bubble
	v.t.note("Downloading " + filepath.Base(path) + " into /workspace/downloads/ …")
}

func (v *winView) parentMoved() {
	if v.controller != nil && !v.closed {
		_ = failed(comCall(v.controller, ctlNotifyParentMove))
	}
}

func (v *winView) closeNow() {
	if v.closed {
		return
	}
	v.closed = true
	v.answerNow(false, "")
	if v.controller != nil {
		_ = failed(comCall(v.controller, ctlClose))
	}
	if v.webview != nil {
		release(v.webview)
		v.webview = nil
	}
	if v.controller != nil {
		release(v.controller)
		v.controller = nil
	}
	if v.host != 0 {
		procDestroyWindow.Call(v.host)
		v.host = 0
	}
	v.unpop() // its window of its own, if it had one, goes with it
}

// run runs f on the window's thread with the page, unless it was closed.
func (v *winView) run(f func() error) error {
	var err error
	if e := v.ui.do(func() {
		if v.closed || v.webview == nil {
			err = errors.New("the page was closed")
			return
		}
		err = f()
	}, 30*time.Second); e != nil {
		return e
	}
	return err
}

func (v *winView) navigate(address string) error {
	return v.run(func() error { return putString(v.webview, wvNavigate, address) })
}

func (v *winView) back() error {
	return v.run(func() error { return failed(comCall(v.webview, wvGoBack)) })
}

func (v *winView) forward() error {
	return v.run(func() error { return failed(comCall(v.webview, wvGoForward)) })
}

func (v *winView) reload() error {
	return v.run(func() error { return failed(comCall(v.webview, wvReload)) })
}

func (v *winView) stop() error {
	return v.run(func() error { return failed(comCall(v.webview, wvStop)) })
}

type cdpAnswer struct {
	data []byte
	err  error
}

func (v *winView) cdp(ctx context.Context, method string, params any) ([]byte, error) {
	body, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	answer := make(chan cdpAnswer, 1)
	err = v.run(func() error {
		h := newHandler(func(code, result uintptr) {
			text := utf16At(result)
			switch {
			case int32(code) < 0:
				if e := cdpError([]byte(text)); e != nil {
					answer <- cdpAnswer{err: e}
				} else {
					answer <- cdpAnswer{err: fmt.Errorf("%s failed: 0x%08x", method, uint32(code))}
				}
			default:
				if e := cdpError([]byte(text)); e != nil {
					answer <- cdpAnswer{err: e}
				} else {
					answer <- cdpAnswer{data: []byte(text)}
				}
			}
		})
		m, _ := windows.UTF16PtrFromString(method)
		p, _ := windows.UTF16PtrFromString(string(body))
		r := comCall(v.webview, wvCallDevTools, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(p)), h.ptr())
		h.done()
		return failed(r)
	})
	if err != nil {
		return nil, err
	}
	select {
	case a := <-answer:
		return a.data, a.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// hiddenSize is the size a page not shown keeps: as it was last placed, so
// that it lays out as the member would see it and --tab can click in it.
var hiddenSize = rect{w: 1280, h: 800}

// hiddenRect is hiddenSize on the screen Spark is on: at 150% a page laid out
// as a 1280x800 window is 1920x1200 pixels. The UI thread calls it.
func (v *winView) hiddenRect() rect {
	return rect{w: scaled(v.host, hiddenSize.w), h: scaled(v.host, hiddenSize.h)}
}

func (v *winView) place(r rect, visible bool) error {
	return v.ui.do(func() {
		if v.closed || v.controller == nil {
			return
		}
		if !visible && (r.w <= 0 || r.h <= 0) {
			r = v.placed
			if r.w <= 0 || r.h <= 0 {
				r = v.hiddenRect()
			}
		}
		if v.peeking {
			if !visible {
				v.placed, v.visible = r, false // hidden when the picture is taken
				return
			}
			v.peeking, v.shown = false, false
		}
		if v.shown && r == v.placed && visible == v.visible {
			return
		}
		v.shown, v.placed, v.visible = true, r, visible
		flags := uintptr(swpNoActivate | swpHideWindow)
		if visible {
			flags = swpNoActivate | swpShowWindow
		}
		procSetWindowPos.Call(v.host, 0 /* HWND_TOP */, uintptr(r.x), uintptr(r.y), uintptr(r.w), uintptr(r.h), flags)
		putBounds(v.controller, rect{w: r.w, h: r.h})
		_ = putBool(v.controller, ctlPutIsVisible, visible)
		_ = failed(comCall(v.controller, ctlNotifyParentMove))
	}, 10*time.Second)
}

// peek shows a page that is not shown where nobody sees it, left of Spark's
// window, as WebView2 draws nothing of a hidden page and a picture of it never
// comes; done hides it again, unless it was placed or popped out meanwhile.
func (v *winView) peek() (done func()) {
	var peeked bool
	_ = v.ui.do(func() {
		if v.closed || v.controller == nil || v.win != 0 || v.visible || v.peeking {
			return
		}
		r := v.placed
		if r.w <= 0 || r.h <= 0 {
			r = v.hiddenRect()
		}
		v.peeking, peeked = true, true
		procSetWindowPos.Call(v.host, 0, uintptr(-r.w-64), 0, uintptr(r.w), uintptr(r.h), swpNoActivate|swpShowWindow)
		putBounds(v.controller, rect{w: r.w, h: r.h})
		_ = putBool(v.controller, ctlPutIsVisible, true)
		_ = failed(comCall(v.controller, ctlNotifyParentMove))
	}, 10*time.Second)
	if !peeked {
		return func() {}
	}
	return func() {
		_ = v.ui.do(func() {
			if !v.peeking {
				return
			}
			v.peeking = false
			if v.closed || v.controller == nil {
				return
			}
			r := v.placed
			procSetWindowPos.Call(v.host, 0, uintptr(r.x), uintptr(r.y), uintptr(r.w), uintptr(r.h), swpNoActivate|swpHideWindow)
			_ = putBool(v.controller, ctlPutIsVisible, false)
		}, 10*time.Second)
	}
}

// putBounds hands the controller a RECT by value: through a pointer on amd64
// (a 16-byte struct), in two registers on arm64, on the stack on 386.
func putBounds(controller unsafe.Pointer, r rect) {
	bounds := [4]int32{r.x, r.y, r.x + r.w, r.y + r.h}
	switch runtime.GOARCH {
	case "arm64":
		words := (*[2]uintptr)(unsafe.Pointer(&bounds))
		comCall(controller, ctlPutBounds, words[0], words[1])
	case "386":
		comCall(controller, ctlPutBounds, uintptr(bounds[0]), uintptr(bounds[1]), uintptr(bounds[2]), uintptr(bounds[3]))
	default:
		comCall(controller, ctlPutBounds, uintptr(unsafe.Pointer(&bounds)))
	}
}

func (v *winView) answer(accept bool, text string) {
	_ = v.ui.do(func() { v.answerNow(accept, text) }, 10*time.Second)
}

func (v *winView) close() {
	v.e.forget(v)
	v.ui.track(v, false)
	if alive, _, _ := procIsWindow.Call(v.parent); alive == 0 {
		return // gone with Spark's window
	}
	_ = v.ui.do(v.closeNow, 10*time.Second)
}

// removeStore removes a named profile's folder, once WebView2 lets go of it:
// when no page of that profile is open, and at the latest before the engine
// next starts. A folder that is not there is gone. WebView2 keeps the profile
// named X in EBWebView\WV2Profile_x (seen with runtime 158).
func (e *winEngine) removeStore(store string) bool {
	if !isUUID(store) {
		return true
	}
	dir := filepath.Join(e.m.o.Dir, profileDir, "EBWebView", "WV2Profile_"+strings.ToLower(store))
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return true
	}
	return os.RemoveAll(dir) == nil
}
