package browser

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAddress(t *testing.T) {
	for _, c := range []struct{ in, want, fails string }{
		{in: "example.com", want: "https://example.com"},
		{in: "  example.com/a?b=1#c ", want: "https://example.com/a?b=1#c"},
		{in: "localhost:3000/x", want: "http://localhost:3000/x"},
		{in: "app.localhost", want: "http://app.localhost"},
		{in: "10.0.0.5:8080", want: "http://10.0.0.5:8080"},
		{in: "[::1]:8080", want: "http://[::1]:8080"},
		{in: "HTTPS://Example.com", want: "https://Example.com"},
		{in: "about:blank", want: "about:blank"},
		{in: "", fails: "name an address"},
		{in: "two words", fails: "is not an address"},
		{in: "file:///C:/Windows/win.ini", fails: "files of this computer"},
		{in: "javascript:alert(1)", fails: "web pages only"},
		{in: "ms-settings://display", fails: "web pages only"},
		{in: "about:settings", fails: "web pages only"},
		{in: "https://", fails: "has no host"},
		{in: "mailto:a@example.com", fails: "web pages only"},
		{in: "data:text/html,hi", fails: "web pages only"},
		{in: "intranet:8080/x", want: "https://intranet:8080/x"},
		{in: "localhost:3000", want: "http://localhost:3000"},
	} {
		u, err := Address(c.in)
		if c.fails != "" {
			if err == nil || !strings.Contains(err.Error(), c.fails) {
				t.Errorf("Address(%q) = %v, %v; want an error with %q", c.in, u, err, c.fails)
			}
			continue
		}
		if err != nil || u.String() != c.want {
			t.Errorf("Address(%q) = %v, %v; want %s", c.in, u, err, c.want)
		}
	}
}

func TestRefusedScheme(t *testing.T) {
	for raw, ok := range map[string]bool{
		"https://a.example": true, "http://a.example": true, "blob:https://a.example/1": true,
		"about:blank": true, "about:srcdoc": true,
		"file:///C:/x": false, "about:settings": false, "edge://settings": false, "chrome://version": false,
		"javascript:void(0)": false, "data:text/html,hi": false, "mailto:a@example.com": false,
	} {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if got := refusedScheme(u) == ""; got != ok {
			t.Errorf("refusedScheme(%s) lets it go: %v, want %v", raw, got, ok)
		}
	}
}

func TestParseKey(t *testing.T) {
	enter, err := parseKey("Enter")
	if err != nil || !enter.isEnter() || enter.printable {
		t.Fatalf("Enter = %+v, %v", enter, err)
	}
	all, err := parseKey("Control+A")
	if err != nil || all.modifiers != modCtrl || all.def.text != "" || all.def.key != "a" || all.printable {
		t.Fatalf("Control+A = %+v, %v", all, err)
	}
	if p, _ := parseKey("ctrl+a"); p.modifiers != modCtrl || p.def.code != "KeyA" || p.def.vk != 'A' {
		t.Fatalf("ctrl+a = %+v", p)
	}
	if p, _ := parseKey("Shift+Tab"); p.modifiers != modShift || p.def.key != "Tab" {
		t.Fatalf("Shift+Tab = %+v", p)
	}
	if p, _ := parseKey("Control++"); p.def.key != "+" || p.modifiers != modCtrl {
		t.Fatalf("Control++ = %+v", p)
	}
	if p, _ := parseKey("Control+Shift+A"); p.modifiers != modCtrl|modShift {
		t.Fatalf("Control+Shift+A = %+v", p)
	}
	if p, _ := parseKey("A"); p.modifiers != modShift || p.def.text != "A" || !p.printable {
		t.Fatalf("A = %+v", p)
	}
	if p, _ := parseKey("x"); !p.printable || p.def.text != "x" {
		t.Fatalf("x = %+v", p)
	}
	if p, _ := parseKey("Space"); !p.printable || p.def.key != " " {
		t.Fatalf("Space = %+v", p)
	}
	if p, _ := parseKey("7"); p.def.code != "Digit7" {
		t.Fatalf("7 = %+v", p)
	}
	for _, bad := range []string{"", "Hyper+A", "Enterr", "ab"} {
		if _, err := parseKey(bad); err == nil {
			t.Errorf("parseKey(%q) took it", bad)
		}
	}
	events := enter.events()
	if len(events) != 2 || events[0]["type"] != "keyDown" || events[0]["text"] != "\r" || events[1]["type"] != "keyUp" {
		t.Fatalf("Enter's events = %v", events)
	}
	if e := all.events(); e[0]["type"] != "rawKeyDown" {
		t.Fatalf("a shortcut types nothing: %v", e)
	}
}

func TestParseArgs(t *testing.T) {
	a, err := parseArgs([]string{"#q", "hello world", "--enter", "--timeout", "5", "--", "--not-an-option"}, "enter", "timeout=")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(a.words, "|") != "#q|hello world|--not-an-option" || !a.has("enter") || a.flags["timeout"] != "5" {
		t.Fatalf("%+v", a)
	}
	if a, err := parseArgs([]string{"--timeout=9"}, "timeout="); err != nil || a.flags["timeout"] != "9" {
		t.Fatalf("%+v, %v", a, err)
	}
	if _, err := parseArgs([]string{"--force"}, "enter"); err == nil || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("an unknown option went through: %v", err)
	}
	if _, err := parseArgs([]string{"--timeout"}, "timeout="); err == nil {
		t.Fatal("an option without its value went through")
	}
}

func TestBoxPixels(t *testing.T) {
	r := Box{X: 10.2, Y: 20.6, Width: 300.5, Height: 200.2, Scale: 1.5}.pixels()
	if r != (rect{x: 15, y: 31, w: 451, h: 300}) {
		t.Fatalf("%+v", r)
	}
	// A scale the page could not have means 1.
	if r := (Box{X: 1, Y: 2, Width: 3, Height: 4, Scale: 0}).pixels(); r != (rect{1, 2, 3, 4}) {
		t.Fatalf("%+v", r)
	}
	if r := (Box{Width: -5, Height: 10, Scale: 1}).pixels(); r.w != 0 {
		t.Fatalf("a negative width: %+v", r)
	}
}

// A manager whose engine makes no page: what does not need one.
func testManager(t *testing.T, emit func(State)) *Manager {
	t.Helper()
	m := New(Options{Dir: t.TempDir(), Emit: emit})
	m.engine = noPages{}
	t.Cleanup(m.Shutdown)
	return m
}

type noPages struct{}

func (noPages) open(context.Context, *Tab) (view, error) { return nil, errUnsupported }
func (noPages) shutdown()                                {}

func TestTheMemberAllowsOnceForTheSiteOrNot(t *testing.T) {
	answers := make(chan string, 8)
	var m *Manager
	m = testManager(t, func(s State) {
		if s.Ask != nil {
			go m.Answer(s.Agent, s.Ask.ID, <-answers)
		}
	})
	tab := m.tab("a")
	tab.changed(navState{url: "https://mail.example.com/compose"})
	ctx := context.Background()

	answers <- "no"
	if err := tab.permit(ctx, `click [1] button "Send"`, "it submits a form"); err == nil || !strings.Contains(err.Error(), "did not allow") {
		t.Fatalf("no: %v", err)
	}
	answers <- "once"
	if err := tab.permit(ctx, "click", "why"); err != nil {
		t.Fatalf("once: %v", err)
	}
	// Once is once: the next asks again.
	answers <- "site"
	if err := tab.permit(ctx, "click", "why"); err != nil {
		t.Fatalf("site: %v", err)
	}
	// The site's permission holds on the site without asking...
	tab.changed(navState{url: "https://mail.example.com/inbox"})
	if err := tab.permit(ctx, "click", "why"); err != nil {
		t.Fatalf("on the site: %v", err)
	}
	if len(answers) != 0 {
		t.Fatal("asked again on the site")
	}
	// ...and ends when the browser leaves it.
	tab.changed(navState{url: "https://other.example.org/"})
	tab.changed(navState{url: "https://mail.example.com/compose"})
	answers <- "no"
	if err := tab.permit(ctx, "click", "why"); err == nil {
		t.Fatal("the permission outlived leaving the site")
	}
	// A question nobody answers ends with the command's context.
	short, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	m.o.Emit = nil
	if err := tab.permit(short, "click", "why"); err == nil {
		t.Fatal("an unanswered question went through")
	}
	if s := m.State("a"); s.Ask != nil {
		t.Fatalf("the question stays after it ended: %+v", s.Ask)
	}
}

func TestAWrongAnswerIsIgnored(t *testing.T) {
	m := testManager(t, nil)
	m.Answer("nobody", "x", "once") // no tab: nothing happens
	tab := m.tab("a")
	done := make(chan error, 1)
	go func() { done <- tab.permit(context.Background(), "click", "why") }()
	var id string
	for range 100 {
		if s := m.State("a"); s.Ask != nil {
			id = s.Ask.ID
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if id == "" {
		t.Fatal("no question")
	}
	m.Answer("a", "not-"+id, "once")
	select {
	case err := <-done:
		t.Fatalf("an answer to another question went through: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	m.Answer("a", id, "once")
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestCommandsWithoutAPage(t *testing.T) {
	m := testManager(t, nil)
	run := func(args ...string) (string, error) {
		return m.Command(context.Background(), "a", args, func(string, []byte) (string, error) { return "", nil })
	}
	if out, err := run("--help"); err != nil || !strings.Contains(out, "efp browser open") {
		t.Fatalf("help = %q, %v", out, err)
	}
	if _, err := run("fly"); err == nil {
		t.Fatal("an unknown command went through")
	}
	if _, err := run("page"); err == nil || !strings.Contains(err.Error(), "no page is open") {
		t.Fatalf("page without one: %v", err)
	}
	if _, err := run("open", "file:///C:/x"); err == nil || !strings.Contains(err.Error(), "files of this computer") {
		t.Fatalf("file: %v", err)
	}
	if _, err := run("open", "https://example.com"); err == nil || !strings.Contains(err.Error(), "not available") {
		t.Fatalf("an engine that makes no page: %v", err)
	}
	m.Hold("a", true)
	if _, err := run("open", "https://example.com"); err == nil || !strings.Contains(err.Error(), "took the browser over") {
		t.Fatalf("held: %v", err)
	}
}

func TestClearRemovesTheProfile(t *testing.T) {
	m := testManager(t, nil)
	profile := filepath.Join(m.o.Dir, profileDir)
	if err := os.MkdirAll(filepath.Join(profile, "Default"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := m.Clear(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(profile); !os.IsNotExist(err) {
		t.Fatalf("the profile is still there: %v", err)
	}
	// One that was in use goes before the next start.
	_ = os.MkdirAll(profile, 0o755)
	_ = os.WriteFile(filepath.Join(m.o.Dir, clearMark), nil, 0o644)
	if got := m.profilePath(); got != profile {
		t.Fatal(got)
	}
	if _, err := os.Stat(profile); !os.IsNotExist(err) {
		t.Fatal("the marked profile was kept")
	}
}

func TestShortcutsThatOnlyEditNeedNoAnswer(t *testing.T) {
	for spec, harmless := range map[string]bool{
		"Control+A": true, "Control+c": true, "Control+V": true, "Control+Shift+Z": true,
		"Control+Enter": false, "Alt+S": false, "Control+S": false, "Meta+A": false, "Enter": false, "a": false,
	} {
		p, err := parseKey(spec)
		if err != nil {
			t.Fatal(err)
		}
		if got := harmlessShortcut(p); got != harmless {
			t.Errorf("harmlessShortcut(%s) = %v", spec, got)
		}
	}
}

func TestClosingEndsAQuestionThatWaits(t *testing.T) {
	m := testManager(t, nil)
	tab := m.tab("a")
	done := make(chan error, 1)
	go func() { done <- tab.permit(context.Background(), "click", "why") }()
	for range 100 {
		if s := m.State("a"); s.Ask != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	m.Close("a")
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "did not allow") {
			t.Fatalf("closed while asked: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the question outlived the page")
	}
}
