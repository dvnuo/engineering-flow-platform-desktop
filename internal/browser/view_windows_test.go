//go:build windows

package browser

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// These tests drive a real WebView2 page in a window of their own, which
// shows on the screen while they run; they run when SPARK_BROWSER_TESTS=1.

var (
	procGetMessageW      = user32.NewProc("GetMessageW")
	procTranslateMessage = user32.NewProc("TranslateMessage")
	procDispatchMessageW = user32.NewProc("DispatchMessageW")
	procPostMessage      = user32.NewProc("PostMessageW")
)

type winMsg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      [2]int32
	private uint32
}

// testWindow is a window on a thread of its own with its message loop, as
// Spark's window is.
func testWindow(t *testing.T) uintptr {
	t.Helper()
	ready := make(chan uintptr, 1)
	go func() {
		runtime.LockOSThread()
		_ = windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED)
		class, _ := windows.UTF16PtrFromString("SparkBrowserTestWindow")
		instance, _, _ := procGetModuleHandleW.Call(0)
		wc := wndClassEx{wndProc: procDefWindowProcW.Addr(), instance: instance, className: class}
		wc.size = uint32(unsafe.Sizeof(wc))
		procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		title, _ := windows.UTF16PtrFromString("Spark browser test")
		const overlapped, visible = 0x00CF0000, 0x10000000
		hwnd, _, _ := procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(title)), overlapped|visible|wsClipChildren,
			80, 80, 1000, 760, 0, 0, instance, 0)
		ready <- hwnd
		var msg winMsg
		for {
			r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
			if int32(r) <= 0 {
				return
			}
			procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
			procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
		}
	}()
	hwnd := <-ready
	if hwnd == 0 {
		t.Fatal("no window")
	}
	t.Cleanup(func() { procPostMessage.Call(hwnd, 0x0010 /* WM_CLOSE */, 0, 0) })
	return hwnd
}

const testPage = `<!doctype html><html><head><title>Spark test</title></head><body>
<h1>Hello from the test</h1>
<form role="search" action="/next"><input name="q" placeholder="Search"><button>Search</button></form>
<form action="/sent" method="get"><textarea name="body" aria-label="Message"></textarea><button id="send">Send</button></form>
<label>Password <input type="password" id="pw"></label>
<label>Pick <select id="pick"><option value="1">One</option><option value="2">Two</option></select></label>
<button id="ask" onclick="document.getElementById('said').textContent = confirm('Sure?') ? 'confirmed' : 'declined'">Ask</button>
<button id="tell" onclick="alert('hi there')">Tell</button>
<p id="said">nothing yet</p>
<a id="pop" href="/popup" target="_blank">Pop</a>
<a id="file" href="/file.txt">File</a>
<div style="height:3000px">tall</div>
<p id="end">The end</p>
</body></html>`

func testServer(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			fmt.Fprint(w, testPage)
		case "/next":
			fmt.Fprintf(w, "<title>Next page</title><p>You searched %s</p>", r.URL.Query().Get("q"))
		case "/sent":
			fmt.Fprintf(w, "<title>Sent</title><p>Sent %s</p>", r.URL.Query().Get("body"))
		case "/popup":
			fmt.Fprint(w, "<title>Popup</title><p>popped</p>")
		case "/file.txt":
			w.Header().Set("Content-Disposition", `attachment; filename="file.txt"`)
			fmt.Fprint(w, "the file's text")
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

type harness struct {
	t      *testing.T
	m      *Manager
	mu     sync.Mutex
	choice string // the member's answer to the next question
	asked  []Ask
	shots  [][]byte
	got    chan string // downloads delivered
	dir    string
}

func newHarness(t *testing.T) *harness {
	if os.Getenv("SPARK_BROWSER_TESTS") != "1" {
		t.Skip("set SPARK_BROWSER_TESTS=1 to drive a real WebView2 page in a window")
	}
	if !Supported() {
		t.Skip("no WebView2 runtime")
	}
	hwnd := testWindow(t)
	h := &harness{t: t, got: make(chan string, 4), dir: t.TempDir()}
	h.m = New(Options{
		Dir:    filepath.Join(h.dir, "browser"),
		Window: func() uintptr { return hwnd },
		Emit: func(s State) {
			if s.Ask == nil {
				return
			}
			h.mu.Lock()
			choice := h.choice
			h.asked = append(h.asked, *s.Ask)
			h.mu.Unlock()
			if choice != "" {
				go h.m.Answer(s.Agent, s.Ask.ID, choice)
			}
		},
		Refuse: func(u *url.URL) string {
			if u.Port() == "1" {
				return "that is Spark's own"
			}
			return ""
		},
		Deliver: func(agent, name, file string) (string, error) {
			data, err := os.ReadFile(file)
			if err != nil {
				return "", err
			}
			h.got <- name + ":" + string(data)
			return "/workspace/downloads/" + name, nil
		},
	})
	t.Cleanup(h.m.Shutdown)
	h.m.Place("a", &Box{X: 0, Y: 0, Width: 960, Height: 700, Scale: 1})
	return h
}

func (h *harness) answer(choice string) {
	h.mu.Lock()
	h.choice = choice
	h.mu.Unlock()
}

func (h *harness) run(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	return h.m.Command(ctx, "a", args, func(name string, png []byte) (string, error) {
		h.mu.Lock()
		h.shots = append(h.shots, png)
		h.mu.Unlock()
		return "/workspace/.spark/shots/browser.png", nil
	})
}

func (h *harness) must(args ...string) string {
	h.t.Helper()
	out, err := h.run(args...)
	if err != nil {
		h.t.Fatalf("efp browser %s: %v", strings.Join(args, " "), err)
	}
	return out
}

func (h *harness) fails(want string, args ...string) {
	h.t.Helper()
	out, err := h.run(args...)
	if err == nil || !strings.Contains(err.Error(), want) {
		h.t.Fatalf("efp browser %s = %q, %v; want an error with %q", strings.Join(args, " "), out, err, want)
	}
}

func contains(t *testing.T, out string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(out, want) {
			t.Fatalf("%q is not in:\n%s", want, out)
		}
	}
}

func TestTheBrowserDrivesARealPage(t *testing.T) {
	h := newHarness(t)
	srv := testServer(t)

	contains(t, h.must("open", srv.URL), "Opened", `"Spark test"`)
	page := h.must("page")
	contains(t, page, `heading1 "Hello from the test"`, `textbox "Search"`, `button "Send"`, `(secret: the member types it)`, `select "Pick" = "One" of One | Two`)

	// Searching is no question for the member; it goes to the next page.
	out := h.must("type", "input[name=q]", "spark", "--enter")
	contains(t, out, "typed into", "Now at", `"Next page"`)
	contains(t, h.must("page"), "You searched spark")
	contains(t, h.must("back"), `"Spark test"`)

	// Sending waits for the member: no, then once.
	h.must("type", "textarea", "hello")
	h.answer("no")
	h.fails("did not allow", "click", "#send")
	h.answer("once")
	contains(t, h.must("click", "#send"), "clicked", `"Sent"`)
	h.mu.Lock()
	asked := len(h.asked)
	h.mu.Unlock()
	if asked < 2 {
		t.Fatalf("the member was asked %d times", asked)
	}
	h.must("back")

	// Spark never types a password.
	h.fails("password", "type", "#pw", "secret")

	// A list takes the option.
	contains(t, h.must("type", "#pick", "Two"), `= "Two"`)

	// An alert is answered at once; a confirm waits for the member.
	contains(t, h.must("click", "#tell"), "The page said: hi there")
	contains(t, h.must("click", "#ask"), `asks the member "Sure?"`)
	if s := h.m.State("a"); s.Dialog == nil || s.Dialog.Kind != "confirm" {
		t.Fatalf("the question is not shown: %+v", s.Dialog)
	}
	h.fails("waits for their answer", "click", "#tell")
	h.m.AnswerDialog("a", true, "")
	contains(t, h.must("wait", "confirmed"), "waited")

	// A page that would open a window opens a tab beside it, which comes into use.
	contains(t, h.must("click", "#pop"), "opened a new tab, [2], which is now the one in use", `"Popup"`)
	contains(t, h.must("page"), "popped")
	contains(t, h.must("tabs"), ` [1] "Spark test"`, `*[2] "Popup"`)
	contains(t, h.must("open", srv.URL+"/next?q=tabs", "--new"), `"Next page"`, "(tab [3]; 3 tabs are open)")
	contains(t, h.must("tab", "1"), `"Spark test"`)
	contains(t, h.must("page"), "Hello from the test")
	contains(t, h.must("close", "2"), "Closed tab [2]")
	contains(t, h.must("close", "3"), "Closed tab [3]")
	if s := h.m.State("a"); len(s.Tabs) != 1 || s.Active != 1 {
		t.Fatalf("tabs left: %+v", s)
	}

	// Scrolling, and a picture.
	contains(t, h.must("scroll", "down"), "scrolled to")
	contains(t, h.must("scroll", "#end"), "scrolled to")
	contains(t, h.must("shot"), "browser.png")
	h.mu.Lock()
	shot := h.shots[len(h.shots)-1]
	h.mu.Unlock()
	if !bytes.HasPrefix(shot, []byte("\x89PNG")) || len(shot) < 1000 {
		t.Fatalf("the picture is %d bytes", len(shot))
	}

	// A download goes to the project.
	h.must("scroll", "top")
	h.must("click", "#file")
	select {
	case got := <-h.got:
		if got != "file.txt:the file's text" {
			t.Fatalf("delivered %q", got)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the download did not arrive")
	}

	// What Spark keeps out.
	h.fails("files of this computer", "open", "file:///C:/Windows/win.ini")
	h.fails("Spark's own", "open", "http://127.0.0.1:1/")

	// The member takes it over.
	h.m.Hold("a", true)
	h.fails("took the browser over", "click", "#tell")
	contains(t, h.must("where"), "taken the browser over")
	h.m.Hold("a", false)
	h.must("click", "#tell")

	// Hidden, the page still reads.
	h.m.Place("", nil)
	contains(t, h.must("page"), "Hello from the test")
	h.must("close")
	h.fails("no page is open", "page")
}
