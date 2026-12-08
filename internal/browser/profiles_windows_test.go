//go:build windows

package browser

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"
)

// These drive real WebView2 pages too (SPARK_BROWSER_TESTS=1): named
// profiles, saved sign-ins, and pages in windows of their own.

// sent is what the sign-in pages' last form sent: user, pw and code.
var sent struct {
	sync.Mutex
	got string
}

func lastSent() string {
	sent.Lock()
	defer sent.Unlock()
	return sent.got
}

func signinServer(t *testing.T) *httptest.Server {
	field := func(r *http.Request, name string) string { return html.EscapeString(r.FormValue(name)) }
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		switch r.URL.Path {
		case "/set":
			http.SetCookie(w, &http.Cookie{Name: "who", Value: r.FormValue("v"), Path: "/"})
			fmt.Fprint(w, "<title>Set</title><p>set</p>")
		case "/show":
			who := "none"
			if c, err := r.Cookie("who"); err == nil {
				who = c.Value
			}
			fmt.Fprintf(w, "<title>Show</title><p>cookie %s</p>", html.EscapeString(who))
		case "/login": // the user name and the password on one page
			fmt.Fprint(w, `<title>Sign in</title><form method="post" action="/done">
<label>Email <input type="email" name="user" autocomplete="username"></label>
<label>Password <input type="password" name="pw"></label><button>Sign in</button></form>
<form role="search" action="/s"><input name="q" placeholder="Search"></form>`)
		case "/step1": // the user name first, then the password, then a code
			fmt.Fprint(w, `<title>Step 1</title><form method="post" action="/step2"><input name="login" placeholder="User name"><button>Next</button></form>`)
		case "/step2":
			fmt.Fprintf(w, `<title>Step 2</title><p>for %s</p><form method="post" action="/otp"><input type="hidden" name="user" value="%s">
<input type="password" name="pw" placeholder="Password"><button>Sign in</button></form>`, field(r, "login"), field(r, "login"))
		case "/otp":
			fmt.Fprintf(w, `<title>Code</title><form method="post" action="/done"><input type="hidden" name="user" value="%s"><input type="hidden" name="pw" value="%s">
<label>Verification code <input name="code" autocomplete="one-time-code" inputmode="numeric"></label><button>Verify</button></form>`, field(r, "user"), field(r, "pw"))
		case "/done":
			sent.Lock()
			sent.got = fmt.Sprintf("user=%s pw=%s code=%s", r.FormValue("user"), r.FormValue("pw"), r.FormValue("code"))
			sent.Unlock()
			fmt.Fprintf(w, "<title>Welcome</title><p>user=%s pw=%s code=%s</p>", field(r, "user"), field(r, "pw"), field(r, "code"))
		case "/get": // a form that sends the password in the address
			fmt.Fprint(w, `<title>Old sign-in</title><form method="get" action="/done">
<input name="user" autocomplete="username"><input type="password" name="pw"><button>Sign in</button></form>`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestProfilesKeepRealCookiesApart(t *testing.T) {
	h := newHarness(t)
	srv := signinServer(t)

	h.must("open", srv.URL+"/set?v=shared")
	contains(t, h.must("open", "--profile", "Other", srv.URL+"/show"), `Made the profile "Other"`, `in the profile "Other"`)
	contains(t, h.must("page"), "cookie none")
	h.must("open", "--profile", "shared", srv.URL+"/show")
	contains(t, h.must("page"), "cookie shared")

	// A tab not in use, by --tab: the page goes on loading and is read where it is.
	h.must("open", "--tab", "2", srv.URL+"/set?v=other")
	contains(t, h.must("open", "--tab", "2", srv.URL+"/show"), "Opened")
	contains(t, h.must("page", "--tab", "2"), "cookie other")
	contains(t, h.must("reload", "--tab", "1,3"), "Tab [1]:", "Tab [3]:")
	contains(t, h.must("page", "--tab", "3"), "cookie shared")
	if h.m.State("a").Active != 3 {
		t.Fatal("--tab leaves the tab in use as it was")
	}
	// A picture of a tab that is not shown.
	out := h.must("shot", "--tab", "2")
	contains(t, out, "Read the file")
	h.mu.Lock()
	last := h.shots[len(h.shots)-1]
	h.mu.Unlock()
	size, err := png.DecodeConfig(bytes.NewReader(last))
	if err != nil || size.Width != 960 || size.Height != 700 {
		t.Fatalf("the picture of a hidden tab: %+v, %v", size, err)
	}
	contains(t, h.must("where"), `tab [3]`) // still shown, as it was

	// Cleared, the profile keeps nothing; its tabs close, and WebView2's
	// folder of it goes once no page uses it.
	p, _ := h.m.profileNamed("Other")
	kept := filepath.Join(h.m.o.Dir, profileDir, "EBWebView", "WV2Profile_"+strings.ToLower(p.Store))
	if _, err := os.Stat(kept); err != nil {
		var found []string
		_ = filepath.WalkDir(h.m.o.Dir, func(path string, d os.DirEntry, err error) error {
			if err == nil && d.IsDir() && strings.Count(strings.TrimPrefix(path, h.m.o.Dir), string(filepath.Separator)) <= 4 {
				found = append(found, strings.TrimPrefix(path, h.m.o.Dir))
			}
			return nil
		})
		t.Fatalf("the profile's folder is not where Spark removes it from: %v\n%s", err, strings.Join(found, "\n"))
	}
	if err := h.m.ClearProfile(p.ID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return len(h.m.staleStores()) == 0 })
	if _, err := os.Stat(kept); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the cleared profile's folder is still there: %v", err)
	}
	h.must("open", "--profile", "Other", srv.URL+"/show")
	contains(t, h.must("page"), "cookie none")
}

func TestAnAppsPagesSeeNoneOfTheMembersCookies(t *testing.T) {
	h := newHarness(t)
	srv := signinServer(t)
	h.must("open", srv.URL+"/set?v=shared")
	h.must("open", "--profile", "Work", srv.URL+"/set?v=work")

	key := AppKey("s1")
	ctx := context.Background()
	first, err := h.m.OpenForApp(ctx, key, AppOpen{URL: srv.URL + "/show"})
	if err != nil || first.Profile != SharedProfile {
		t.Fatalf("open: %+v %v", first, err)
	}
	read := func(args ...string) string {
		out, err := h.m.Command(ctx, key, args, nil)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		return out
	}
	contains(t, read("page"), "cookie none")
	work, err := h.m.OpenForApp(ctx, key, AppOpen{URL: srv.URL + "/show", Profile: "Work"})
	if err != nil {
		t.Fatal(err)
	}
	contains(t, read("page", "--tab", fmt.Sprint(work.Tab)), "cookie none")
	// Its own cookies stay its own, apart from the assistant's.
	read("open", "--tab", fmt.Sprint(work.Tab), srv.URL+"/set?v=app")
	read("open", "--tab", fmt.Sprint(work.Tab), srv.URL+"/show")
	contains(t, read("page", "--tab", fmt.Sprint(work.Tab)), "cookie app")
	h.must("open", "--profile", "Work", srv.URL+"/show")
	contains(t, h.must("page"), "cookie work")
	if len(h.m.Profiles()) != 1 {
		t.Fatalf("the member's profiles: %+v", h.m.Profiles())
	}
	// Closed, its profiles' storage goes.
	h.m.Close(key)
	waitFor(t, func() bool { return len(h.m.staleStores()) == 0 })
}

func TestASavedSignInIsFilledIn(t *testing.T) {
	h := newHarness(t)
	srv := signinServer(t)
	if _, err := h.m.SaveLogin(LoginInput{Name: "test", Sites: []string{"127.0.0.1"}, Profile: AnyProfile, User: "me@example.com", Password: "Pa55 word<&>"}); err != nil {
		t.Fatal(err)
	}

	h.must("open", srv.URL+"/login")
	out := h.must("signin")
	contains(t, out, `Filled in the user name and the password of the saved sign-in "test" and sent it.`)
	if strings.Contains(out, "Pa55") {
		t.Fatal("the assistant is told the password")
	}
	if got := lastSent(); got != "user=me@example.com pw=Pa55 word<&> code=" {
		t.Fatalf("the site got %q", got)
	}
	// Where the page shows the password, the assistant reads dots.
	contains(t, h.must("page"), "user=me@example.com pw=•••••• code=")
	h.must("back")
	if page := h.must("page"); strings.Contains(page, "Pa55") {
		t.Fatalf("the page text shows the password: %s", page)
	}
	// A form sent with GET puts it in the address: dots there too.
	h.must("open", srv.URL+"/get")
	out = h.must("signin")
	contains(t, out, "pw=••••••")
	for _, cmd := range [][]string{{"where"}, {"tabs"}, {"page"}} {
		if got := h.must(cmd...); strings.Contains(got, "Pa55") || strings.Contains(got, "word%3C") {
			t.Fatalf("efp browser %s shows the password: %s", cmd[0], got)
		}
	}

	// Two steps and a code the sign-in keeps the key of; asked once.
	key := "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"
	if _, err := h.m.SaveLogin(LoginInput{Name: "two steps", Sites: []string{"localhost"}, Profile: AnyProfile, Ask: true, User: "admin", Password: "pw2", Code: key}); err != nil {
		t.Fatal(err)
	}
	local := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)
	h.must("open", local+"/step1")
	h.answer("once")
	contains(t, h.must("signin", "two steps"), "the user name, the password and a one-time code")
	got := lastSent()
	ok := false
	for _, at := range []time.Time{time.Now(), time.Now().Add(-30 * time.Second)} {
		code, _ := oneTimeCode(key, at)
		ok = ok || got == "user=admin pw=pw2 code="+code
	}
	if !ok {
		t.Fatalf("the site got %q", got)
	}
	h.mu.Lock()
	last := h.asked[len(h.asked)-1]
	h.mu.Unlock()
	if last.Kind != "signin" || last.Login != "two steps" {
		t.Fatalf("the member was asked: %+v", last)
	}

	// Another site: refused, nothing filled in.
	h.must("open", local+"/login")
	h.fails(`"test" is not for localhost`, "signin", "test")
}

func TestARealPageInAWindowOfItsOwn(t *testing.T) {
	h := newHarness(t)
	srv := testServer(t)
	h.must("open", srv.URL)
	h.must("open", "--new", srv.URL+"/next?q=two")

	// A tab not shown lays out as in the panel: --tab types and clicks in it.
	h.must("type", "--tab", "1", "input[name=q]", "hidden", "--enter")
	contains(t, h.must("page", "--tab", "1"), "You searched hidden")
	h.must("back", "--tab", "1")
	contains(t, h.must("click", "--tab", "1", "#tell"), "The page said: hi there")
	contains(t, h.must("where"), "tab [2]")

	contains(t, h.must("window"), "Tab [2] is in a window of its own")
	tab := h.m.browser("a").byID(2)
	v := tab.current().(*winView)
	if windowOf(v) == 0 {
		t.Fatal("no window")
	}
	// It goes on working there: read, pictures, other tabs.
	contains(t, h.must("page"), "You searched two")
	contains(t, h.must("shot"), "Read the file")
	h.must("tab", "1")
	contains(t, h.must("where", "--tab", "2"), "(in a window of its own)")

	// Two of them side by side.
	contains(t, h.must("window", "1,2", "--tile"), "side by side")
	one := h.m.browser("a").byID(1).current().(*winView)
	var a, b winRect
	procGetWindowRect.Call(windowOf(one), uintptr(unsafe.Pointer(&a)))
	procGetWindowRect.Call(windowOf(v), uintptr(unsafe.Pointer(&b)))
	if a.right > b.left+16 && b.right > a.left+16 && a.bottom > b.top+16 && b.bottom > a.top+16 {
		t.Fatalf("the windows lie over each other: %+v %+v", a, b)
	}

	// The member closes a window: the page comes back to the panel.
	procPostMessage.Call(windowOf(v), wmClose, 0, 0)
	waitFor(t, func() bool { return !tab.isPopped() })
	waitFor(t, func() bool { return windowOf(v) == 0 })
	contains(t, h.must("window", "--back"), "Put tab [1] back in the panel")
	contains(t, h.must("window", "--back"), "No tab is in a window of its own.")
}

// windowOf reads the page's own window on its thread: 0 when docked.
func windowOf(v *winView) uintptr {
	var win uintptr
	_ = v.ui.do(func() { win = v.win }, 5*time.Second)
	return win
}
