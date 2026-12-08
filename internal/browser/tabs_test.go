package browser

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakePages is an engine whose pages load at once: each page's title is its
// address, and placing it is only remembered.
type fakePages struct {
	mu    sync.Mutex
	views []*fakeView
}

func (e *fakePages) open(_ context.Context, t *Tab) (view, error) {
	v := &fakeView{t: t}
	e.mu.Lock()
	e.views = append(e.views, v)
	e.mu.Unlock()
	return v, nil
}

func (*fakePages) shutdown() {}

// shown are the open pages on the window.
func (e *fakePages) shown() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []string
	for _, v := range e.views {
		v.mu.Lock()
		if v.visible && !v.closed {
			out = append(out, v.at)
		}
		v.mu.Unlock()
	}
	return out
}

type fakeView struct {
	t       *Tab
	mu      sync.Mutex
	at      string
	visible bool
	closed  bool
}

func (v *fakeView) navigate(address string) error {
	go func() {
		if !v.t.starting(address) {
			v.t.loaded(false, webErrorCanceled)
			return
		}
		v.mu.Lock()
		v.at = address
		v.mu.Unlock()
		v.t.changed(navState{url: address, title: "page " + address})
		// A host named broken does not answer.
		v.t.loaded(!strings.Contains(address, "broken"), 0)
	}()
	return nil
}

func (*fakeView) back() error    { return nil }
func (*fakeView) forward() error { return nil }
func (v *fakeView) reload() error {
	v.mu.Lock()
	at := v.at
	v.mu.Unlock()
	return v.navigate(at)
}
func (*fakeView) stop() error { return nil }

func (*fakeView) cdp(context.Context, string, any) ([]byte, error) {
	return nil, errors.New("no DevTools here")
}

func (v *fakeView) place(_ rect, visible bool) error {
	v.mu.Lock()
	v.visible = visible
	v.mu.Unlock()
	return nil
}

func (*fakeView) answer(bool, string) {}

func (v *fakeView) close() {
	v.mu.Lock()
	v.closed = true
	v.mu.Unlock()
}

func tabsManager(t *testing.T) (*Manager, *fakePages) {
	t.Helper()
	m := New(Options{Dir: t.TempDir()})
	pages := &fakePages{}
	m.engine = pages
	t.Cleanup(m.Shutdown)
	m.Place("a", &Box{Width: 800, Height: 600, Scale: 1})
	return m, pages
}

// do runs `efp browser args` for assistant a, as Command does where the
// engine is there.
func do(t *testing.T, m *Manager, args ...string) (string, error) {
	t.Helper()
	return m.browser("a").run(context.Background(), args[0], args[1:], nil)
}

func must(t *testing.T, m *Manager, args ...string) string {
	t.Helper()
	out, err := do(t, m, args...)
	if err != nil {
		t.Fatalf("efp browser %s: %v", strings.Join(args, " "), err)
	}
	return out
}

func wantIn(t *testing.T, out string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(out, want) {
			t.Fatalf("%q is not in:\n%s", want, out)
		}
	}
}

func TestTabsOpenSwitchAndClose(t *testing.T) {
	m, pages := tabsManager(t)

	wantIn(t, must(t, m, "open", "https://one.example"), "Opened", `"page https://one.example"`)
	if out := must(t, m, "where"); strings.Contains(out, "tabs are open") {
		t.Fatalf("one tab is no tab to name: %s", out)
	}
	// Opening without --new stays in the tab in use.
	must(t, m, "open", "https://two.example")
	if s := m.State("a"); len(s.Tabs) != 1 || s.URL != "https://two.example" {
		t.Fatalf("open went to another tab: %+v", s)
	}
	wantIn(t, must(t, m, "open", "https://three.example", "--new"), "(tab [2]; 2 tabs are open)")
	s := m.State("a")
	if len(s.Tabs) != 2 || s.Active != 2 || s.URL != "https://three.example" || !s.Open {
		t.Fatalf("after --new: %+v", s)
	}
	if got := pages.shown(); len(got) != 1 || got[0] != "https://three.example" {
		t.Fatalf("shown: %v", got)
	}
	wantIn(t, must(t, m, "tabs"), ` [1] "page https://two.example" at https://two.example`, `*[2] "page https://three.example"`)

	// The tab in use is the one shown, and the one the commands act on.
	wantIn(t, must(t, m, "tab", "[1]"), "Now at", "https://two.example", "tab [1]")
	if got := pages.shown(); len(got) != 1 || got[0] != "https://two.example" {
		t.Fatalf("shown after tab 1: %v", got)
	}
	wantIn(t, must(t, m, "where"), "https://two.example")
	if _, err := do(t, m, "tab", "9"); err == nil || !strings.Contains(err.Error(), "no tab [9]") {
		t.Fatalf("tab 9: %v", err)
	}
	if _, err := do(t, m, "tab", "two"); err == nil {
		t.Fatal("a tab named by a word went through")
	}

	// Closing the tab in use puts the one after it in use; numbers stay.
	must(t, m, "open", "https://four.example", "--new") // [3], after [1]
	wantIn(t, must(t, m, "tabs"), " [1]", "*[3]", " [2]")
	wantIn(t, must(t, m, "close"), "Closed tab [3]", "https://three.example")
	if s := m.State("a"); s.Active != 2 || len(s.Tabs) != 2 {
		t.Fatalf("after closing [3]: %+v", s)
	}
	wantIn(t, must(t, m, "close", "1"), "Closed tab [1]")
	// The last one closes the browser.
	wantIn(t, must(t, m, "close"), "Closed the browser")
	if s := m.State("a"); len(s.Tabs) != 0 || s.Open {
		t.Fatalf("after the last: %+v", s)
	}
	if _, err := do(t, m, "page"); err == nil || !strings.Contains(err.Error(), "no page is open") {
		t.Fatalf("page after closing: %v", err)
	}
	if got := pages.shown(); len(got) != 0 {
		t.Fatalf("pages left on the window: %v", got)
	}
}

func TestAFailedNewTabGivesBackTheOneInUse(t *testing.T) {
	m, _ := tabsManager(t)
	must(t, m, "open", "https://one.example")
	must(t, m, "open", "https://two.example", "--new")
	must(t, m, "open", "https://three.example", "--new")
	must(t, m, "tab", "1")
	if _, err := do(t, m, "open", "https://broken.example", "--new"); err == nil || !strings.Contains(err.Error(), "did not load") {
		t.Fatalf("a page that does not load: %v", err)
	}
	if s := m.State("a"); len(s.Tabs) != 3 || s.Active != 1 || s.URL != "https://one.example" {
		t.Fatalf("after the failed tab: %+v", s)
	}
}

// What the member did between two commands is told by the next one, before
// what that command did: a smoke run's click said the page opened tab [3],
// now in use, and only then that the member had switched to tab [1] earlier,
// which read as if tab [1] were in use.
func TestWhatTheMemberDidIsToldFirst(t *testing.T) {
	m, _ := tabsManager(t)
	must(t, m, "open", "https://one.example")
	must(t, m, "open", "https://two.example", "--new")
	if err := m.SelectTab("a", 1); err != nil {
		t.Fatal(err)
	}
	out := must(t, m, "open", "https://three.example", "--new")
	switched, opened := strings.Index(out, "The member switched to tab [1]"), strings.Index(out, "Opened")
	if switched < 0 || opened < switched {
		t.Fatalf("the member's switch is not told first:\n%s", out)
	}
	// A command that only reads tells it too, and the next does not again.
	if err := m.SelectTab("a", 2); err != nil {
		t.Fatal(err)
	}
	wantIn(t, must(t, m, "tabs"), "The member switched to tab [2]", "*[2]")
	if out := must(t, m, "where"); strings.Contains(out, "switched") {
		t.Fatalf("told twice: %s", out)
	}
	// A page that does not load: the error says why once, and what else
	// happened meanwhile is still told.
	b := m.browser("a")
	b.note("Downloaded /workspace/downloads/a.pdf")
	out, err := do(t, m, "open", "https://broken.example")
	if err == nil || !strings.Contains(out, "a.pdf") {
		t.Fatalf("the download is not told: %q, %v", out, err)
	}
	if notes := b.takeNotes(); len(notes) != 0 {
		t.Fatalf("left untold: %q", notes)
	}
}

func TestTabsHaveALimit(t *testing.T) {
	m, _ := tabsManager(t)
	must(t, m, "open", "https://example.com/0")
	for i := 1; i < maxTabs; i++ {
		must(t, m, "open", fmt.Sprintf("https://example.com/%d", i), "--new")
	}
	if _, err := do(t, m, "open", "https://example.com/x", "--new"); err == nil || !strings.Contains(err.Error(), "close one first") {
		t.Fatalf("past the limit: %v", err)
	}
	if err := m.NewTab("a", ""); err == nil {
		t.Fatal("the member's new tab went past the limit")
	}
	// At the limit a page's new window opens in its own tab.
	if m.active("a").popup("https://example.com/pop") {
		t.Fatal("a popup made a tab past the limit")
	}
	wantIn(t, must(t, m, "close", "--all"), "Closed the browser")
}

func TestAPageThatOpensAWindowOpensATab(t *testing.T) {
	m, pages := tabsManager(t)
	must(t, m, "open", "https://mail.example")
	opener := m.active("a")

	// What the assistant set off: the command says it, and waits for the page.
	b := m.browser("a")
	b.setDriving(true)
	if !opener.popup("https://docs.example/a") {
		t.Fatal("the popup was not taken")
	}
	opener.settle(context.Background(), 5*time.Second)
	out := opener.after(navState{}, true)
	b.setDriving(false)
	wantIn(t, out, "opened a new tab, [2], which is now the one in use", "https://docs.example/a", "(tab [2]; 2 tabs are open)")
	if s := m.State("a"); s.Active != 2 || s.URL != "https://docs.example/a" {
		t.Fatalf("after the popup: %+v", s)
	}
	if got := pages.shown(); len(got) != 1 || got[0] != "https://docs.example/a" {
		t.Fatalf("shown: %v", got)
	}

	// What the member set off: the assistant hears of it with its next
	// command, whatever that is, and only once.
	m.active("a").popup("https://docs.example/b")
	waitFor(t, func() bool { s := m.State("a"); return s.Open && s.URL == "https://docs.example/b" })
	wantIn(t, must(t, m, "where"), "https://docs.example/b", "opened tab [3], which is now the one in use")
	if out := must(t, m, "tabs"); strings.Contains(out, "opened tab [3]") {
		t.Fatalf("told twice: %s", out)
	}
	// A tab opens beside the page that opened it.
	var order []int
	for _, tab := range m.State("a").Tabs {
		order = append(order, tab.ID)
	}
	if fmt.Sprint(order) != "[1 2 3]" {
		t.Fatalf("order %v", order)
	}

	// What Spark keeps out opens no tab, and the page does not go there either.
	m.o.Refuse = func(u *url.URL) string {
		if u.Hostname() == "own.example" {
			return "that address is Spark's own"
		}
		return ""
	}
	if !m.active("a").popup("https://own.example/x") {
		t.Fatal("a refused address went to the page")
	}
	if n := len(m.State("a").Tabs); n != 3 {
		t.Fatalf("a refused address made a tab: %d", n)
	}
	out, err := do(t, m, "page")
	if err == nil || !strings.Contains(out, "Spark's own") {
		t.Fatalf("the refusal is not told: %q, %v", out, err)
	}
}

func TestTheMemberPicksAndClosesTabs(t *testing.T) {
	m, pages := tabsManager(t)
	must(t, m, "open", "https://one.example")
	must(t, m, "open", "https://two.example", "--new")

	if err := m.SelectTab("a", 1); err != nil {
		t.Fatal(err)
	}
	if got := pages.shown(); len(got) != 1 || got[0] != "https://one.example" {
		t.Fatalf("shown: %v", got)
	}
	// The assistant hears that the member switched, before the command's
	// error (the stand-in page cannot be read).
	out, err := do(t, m, "page")
	if err == nil || !strings.Contains(out, "The member switched to tab [1]") || strings.Contains(err.Error(), "switched") {
		t.Fatalf("not told of the switch first: %q, %v", out, err)
	}

	// A new tab of the member's has no page until they type an address.
	if err := m.NewTab("a", ""); err != nil {
		t.Fatal(err)
	}
	s := m.State("a")
	if s.Active != 3 || s.Open || len(s.Tabs) != 3 || s.Tabs[1].ID != 3 {
		t.Fatalf("the member's new tab: %+v", s)
	}
	if got := pages.shown(); len(got) != 0 {
		t.Fatalf("a page shows over the new tab: %v", got)
	}
	if err := m.Navigate(context.Background(), "a", "three.example"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return m.State("a").URL == "https://three.example" })
	if n := len(m.State("a").Tabs); n != 3 {
		t.Fatalf("typing an address made a tab: %d", n)
	}

	if err := m.CloseTab("a", 9); err == nil {
		t.Fatal("closed a tab that is not there")
	}
	for _, id := range []int{3, 1, 2} {
		if err := m.CloseTab("a", id); err != nil {
			t.Fatal(err)
		}
	}
	if s := m.State("a"); len(s.Tabs) != 0 {
		t.Fatalf("tabs left: %+v", s.Tabs)
	}
	if got := pages.shown(); len(got) != 0 {
		t.Fatalf("pages left: %v", got)
	}
}

func TestAQuestionEndsWithItsTab(t *testing.T) {
	m, _ := tabsManager(t)
	must(t, m, "open", "https://one.example")
	first := m.active("a")
	must(t, m, "open", "https://two.example", "--new")
	done := make(chan error, 1)
	go func() { done <- first.permit(context.Background(), "click", "why") }()
	waitFor(t, func() bool { return m.State("a").Ask != nil })
	if err := m.CloseTab("a", 2); err != nil { // another tab: the question stays
		t.Fatal(err)
	}
	select {
	case err := <-done:
		t.Fatalf("closing another tab ended the question: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	m.Close("a")
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "did not allow") {
			t.Fatalf("closed while asked: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the question outlived its tab")
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for range 200 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("it did not happen")
}
