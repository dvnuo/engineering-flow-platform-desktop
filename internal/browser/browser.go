// Package browser is the web browser beside a conversation: a browser of its
// own for each assistant, with tabs, on the member's computer and network,
// which the member sees in the panel beside the conversation and uses as any
// browser, and which the assistant drives from its sandbox with `efp browser`
// (Command).
//
// Each tab's page is a web view of the system's own engine laid over the panel
// (WebView2 on Windows, see view_windows.go; WKWebView on a Mac, see
// view_darwin.go), in a profile of the browser's own, apart from Spark's page:
// what the member signs in to there stays there, never in the sandbox. The
// shared profile is every assistant's: a site signed in to there is signed in
// for each. A tab may open in a named profile instead (profiles.go), with
// sign-ins of its own, so that one site can be open with several accounts.
// A tab may also go into a window of its own (popout.go), and the assistant may
// sign in with what the member saved (logins.go). Spark reads and drives it through
// the engine's DevTools protocol (on a Mac, which has none, the same calls are
// made with WebKit's own: webkit.go), from a script world of its own in the
// page (helper.js), so the page's scripts cannot see Spark's helper or change
// what it does.
//
// One tab is in use at a time: the one the panel shows, and the one the
// assistant's commands act on. A page that opens a window opens a tab beside
// its own, which comes into use.
//
// What the assistant may do is held in three ways. It never types into a field
// for a password or a one-time code. A click or a key that looks like it sends,
// submits or changes something waits until the member allows it in the panel.
// And the member can take the browser over at any time: what the assistant
// does then waits until they give it back.
package browser

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// Box is where the page goes on Spark's window: a box of Spark's own page, in
// its CSS pixels, and the window's pixels per CSS pixel.
type Box struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
	Scale  float64 `json:"scale"`
}

// rect is a box in the window's own pixels.
type rect struct{ x, y, w, h int32 }

func (b Box) pixels() rect {
	scale := b.Scale
	if !(scale > 0 && scale <= 8) {
		scale = 1
	}
	round := func(v float64) int32 {
		if v < 0 {
			return int32(v*scale - 0.5)
		}
		return int32(v*scale + 0.5)
	}
	x, y := round(b.X), round(b.Y)
	return rect{x: x, y: y, w: max(round(b.X+b.Width)-x, 0), h: max(round(b.Y+b.Height)-y, 0)}
}

// Ask is a click or a key of the assistant that waits for the member.
type Ask struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`   // "" for what may send something; "signin" for a saved sign-in to use
	Action string `json:"action"` // what the assistant would do, in words: click [3] button "Send"
	Site   string `json:"site"`   // the page's host
	Why    string `json:"why"`    // why it waits
	Tab    int    `json:"tab"`    // the number of the tab it is about
	Login  string `json:"login"`  // the saved sign-in's name, for a sign-in
}

// Dialog is a question a page asked with confirm, prompt or on leaving it,
// which the member answers.
type Dialog struct {
	Kind    string `json:"kind"` // confirm, prompt or leave
	Message string `json:"message"`
	Default string `json:"default"`
}

// State is what the panel shows of an assistant's browser: its tabs, and the
// tab in use.
type State struct {
	Agent      string     `json:"agent"`
	Tabs       []TabState `json:"tabs"`   // in the strip's order
	Active     int        `json:"active"` // the number of the tab in use; 0 when there is none
	Open       bool       `json:"open"`   // the tab in use has a page
	URL        string     `json:"url"`
	Title      string     `json:"title"`
	Loading    bool       `json:"loading"`
	CanBack    bool       `json:"canBack"`
	CanForward bool       `json:"canForward"`
	Held       bool       `json:"held"`    // the member took it over
	Driving    bool       `json:"driving"` // the assistant runs a command now
	Ask        *Ask       `json:"ask"`
	Dialog     *Dialog    `json:"dialog"`  // what the page of the tab in use asks
	Problem    string     `json:"problem"` // why the tab's last page did not open, or that it stopped working
}

// TabState is one tab, as the strip shows it.
type TabState struct {
	ID          int    `json:"id"`
	Title       string `json:"title"`
	URL         string `json:"url"`
	Loading     bool   `json:"loading"`
	Asking      bool   `json:"asking"`      // its page asks the member something
	Profile     string `json:"profile"`     // the profile it is open in; "" for the shared one
	ProfileName string `json:"profileName"` // and its name and colour
	Color       string `json:"color"`
	Popped      bool   `json:"popped"` // it is in a window of its own
}

// maxTabs is how many tabs an assistant's browser keeps open: each is a page
// of the engine's, kept in memory while hidden.
const maxTabs = 8

// Options are what the browser needs of Spark.
type Options struct {
	// Dir is the browser's own folder: its profile (sign-ins, cookies) and
	// the downloads not yet put into a project.
	Dir string
	// Window is Spark's window (on Windows its HWND); 0 while there is none.
	// A Mac's engine finds the window Wails made itself, on the main thread.
	Window func() uintptr
	// Emit tells Spark's page what changed; called in order, off the window's thread.
	Emit func(State)
	// Show is called when the assistant opens a page: the panel may show it.
	Show func(agent string)
	// Attention asks for the member's eye: something waits for them.
	Attention func()
	// Refuse says why Spark does not open an address, "" when it does.
	Refuse func(u *url.URL) string
	// Deliver puts a finished download into the assistant's project, in its
	// downloads folder, and says its path as the sandbox sees it.
	Deliver func(agent, name, file string) (string, error)
	// Profiles tells Spark's page the named profiles, after they changed.
	Profiles func([]Profile)
	// Title is the title of a tab's window of its own: the page's title, the
	// profile's name ("" for the shared one), and whether it waits for the
	// member. Nil for the page's title alone.
	Title func(agent, profile, page string, waiting bool) string
	// Signed tells the member the assistant signed in with a saved sign-in.
	Signed func(agent, login, site string)
	// ConsoleSignIn is a link that opens the AWS console signed in as one of
	// the member's AWS accounts, at destination ("" for its home), in region
	// ("" for the account's first). The link is a credential, made on this
	// computer by the AWS connector's own tool; nil where there is none.
	ConsoleSignIn func(ctx context.Context, account, region, destination string) (string, error)
	// AppAsk asks the member about what an app would do in its browser (key):
	// a click or a key that may send something, or a saved sign-in to use. It
	// answers "once" when they allow it, anything else when not, or an error
	// that says why no one was asked.
	AppAsk func(ctx context.Context, key string, ask Ask) (string, error)
}

// Manager keeps the browser of each assistant.
type Manager struct {
	o      Options
	engine engine

	mu       sync.Mutex
	browsers map[string]*agentBrowser
	shown    string // the assistant whose tab in use is on the window
	box      *Box   // where, in Spark's page
	closed   bool

	profMu   sync.Mutex
	profiles *profileList // read when first asked for (profiles.go)

	loginMu sync.Mutex
	logins  *loginList // read when first asked for (logins.go)
	filled  []string   // the passwords sign-ins filled in since Spark started, as a page may show them (scrub)
	tokens  []string   // the latest AWS console sign-in tokens, as a link carries them (hideToken)

	out     chan State
	stopped chan struct{}
}

// engine is the platform's browser engine.
type engine interface {
	// open makes a page for t, on Spark's window, hidden; it blocks until the
	// page exists or cannot be made.
	open(ctx context.Context, t *Tab) (view, error)
	// shutdown closes every page and the engine.
	shutdown()
}

// clearer is an engine that keeps the profile somewhere of its own rather
// than in the browser's folder (WebKit's data stores, on a Mac): Clear asks it
// to forget what is there.
type clearer interface {
	clear() error
}

// view is one page of the engine.
type view interface {
	navigate(address string) error
	back() error
	forward() error
	reload() error
	stop() error
	// cdp calls a method of the DevTools protocol and returns its result.
	cdp(ctx context.Context, method string, params any) ([]byte, error)
	// place puts the page on the window, or hides it.
	place(r rect, visible bool) error
	// answer answers the page's open dialog.
	answer(accept bool, text string)
	close()
}

// peeker is a view whose engine draws nothing of a page not shown: peek shows
// it where nobody sees it while a picture is taken, and done hides it again.
type peeker interface {
	peek() (done func())
}

// errUnsupported is the answer on a computer whose engine Spark cannot use.
var errUnsupported = errors.New("the browser is not available on this computer yet")

// New makes the manager; no page is made until one is asked for.
func New(o Options) *Manager {
	m := &Manager{o: o, browsers: map[string]*agentBrowser{}, out: make(chan State, 256), stopped: make(chan struct{})}
	m.engine = newEngine(m)
	go m.emitLoop()
	go m.deliverLoop()
	return m
}

// Supported says whether this computer has a browser engine Spark can use.
func Supported() bool { return supported() }

func (m *Manager) emitLoop() {
	for {
		select {
		case s := <-m.out:
			if m.o.Emit != nil {
				m.o.Emit(s)
			}
		case <-m.stopped:
			return
		}
	}
}

func (m *Manager) send(s State) {
	select {
	case m.out <- s:
	case <-m.stopped:
	}
}

// browser is the assistant's browser, made when first asked for.
func (m *Manager) browser(agent string) *agentBrowser {
	m.mu.Lock()
	defer m.mu.Unlock()
	b := m.browsers[agent]
	if b == nil {
		b = &agentBrowser{m: m, agent: agent, next: 1}
		m.browsers[agent] = b
	}
	return b
}

func (m *Manager) existing(agent string) *agentBrowser {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.browsers[agent]
}

// tab is the assistant's tab in use, made (with its browser) when there is none.
func (m *Manager) tab(agent string) *Tab {
	b := m.browser(agent)
	if t := b.current(); t != nil {
		return t
	}
	t, err := b.add(nil, "")
	if err != nil {
		// The browser was closed meanwhile: a tab of its own, which goes with it.
		return &Tab{m: m, b: b, agent: agent, allowed: map[string]bool{}, settled: closedChan()}
	}
	return t
}

// active is the tab in use of agent's browser, if it has one.
func (m *Manager) active(agent string) *Tab {
	if b := m.existing(agent); b != nil {
		return b.current()
	}
	return nil
}

// allTabs is every tab of every assistant.
func (m *Manager) allTabs() []*Tab {
	m.mu.Lock()
	browsers := make([]*agentBrowser, 0, len(m.browsers))
	for _, b := range m.browsers {
		browsers = append(browsers, b)
	}
	m.mu.Unlock()
	var tabs []*Tab
	for _, b := range browsers {
		tabs = append(tabs, b.list()...)
	}
	return tabs
}

func closedChan() chan struct{} {
	c := make(chan struct{})
	close(c)
	return c
}

// Place puts the page of the tab in use of agent's browser on the window, in
// box of Spark's page, and hides every other; a nil box hides them all.
func (m *Manager) Place(agent string, box *Box) {
	m.mu.Lock()
	m.shown, m.box = agent, box
	if box == nil {
		m.shown = ""
	}
	m.mu.Unlock()
	// Hide first, then show: two pages never lie over each other.
	tabs := m.allTabs()
	for _, t := range tabs {
		if !t.b.inUse(t) {
			t.place()
		}
	}
	for _, t := range tabs {
		if t.b.inUse(t) {
			t.place()
		}
	}
}

// placement is where t's page goes now, and whether it shows.
func (m *Manager) placement(t *Tab) (rect, bool) {
	if !t.b.inUse(t) {
		return rect{}, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.shown != t.agent || m.box == nil {
		return rect{}, false
	}
	r := m.box.pixels()
	return r, r.w > 0 && r.h > 0
}

// State is what the panel shows of agent's browser.
func (m *Manager) State(agent string) State {
	if b := m.existing(agent); b != nil {
		return b.state()
	}
	return blankState(agent)
}

func blankState(agent string) State {
	return State{Agent: agent, Tabs: []TabState{}}
}

// Navigate opens an address the member typed, in the tab in use.
func (m *Manager) Navigate(ctx context.Context, agent, address string) error {
	u, err := Address(address)
	if err != nil {
		return err
	}
	if why := m.refuse(u); why != "" {
		return errors.New(why)
	}
	t := m.tab(agent)
	v, err := t.ensure(ctx)
	if err != nil {
		return err
	}
	t.begin()
	return v.navigate(u.String())
}

// Go goes back, forward, reloads or stops, as the member asks.
func (m *Manager) Go(agent, how string) error {
	t := m.active(agent)
	if t == nil {
		return nil
	}
	v := t.current()
	if v == nil {
		return nil
	}
	switch how {
	case "back":
		return v.back()
	case "forward":
		return v.forward()
	case "reload":
		t.begin()
		return v.reload()
	case "stop":
		return v.stop()
	}
	return errors.New("no such move: " + how)
}

// NewTab opens an empty tab beside the one in use, in the profile numbered
// profile ("" for the shared one), for the member, and shows it.
func (m *Manager) NewTab(agent, profile string) error {
	if _, ok := m.profile(profile); !ok {
		return errors.New("there is no such profile")
	}
	b := m.browser(agent)
	t, err := b.add(b.current(), profile)
	if err != nil {
		return err
	}
	b.activate(t, "")
	return nil
}

// SelectTab shows the tab numbered id, as the member picked it.
func (m *Manager) SelectTab(agent string, id int) error {
	b := m.existing(agent)
	if b == nil {
		return errors.New("the browser has no tabs")
	}
	t := b.byID(id)
	if t == nil {
		return fmt.Errorf("there is no tab %d", id)
	}
	b.activate(t, "The member switched to tab [%d]: ")
	if t.isPopped() {
		_ = m.Raise(agent, id) // its page is in its window: that comes to the front
	}
	return nil
}

// CloseTab closes the tab numbered id; closing the last closes the browser.
func (m *Manager) CloseTab(agent string, id int) error {
	b := m.existing(agent)
	if b == nil {
		return nil
	}
	t := b.byID(id)
	if t == nil {
		return fmt.Errorf("there is no tab %d", id)
	}
	if b.count() <= 1 {
		m.Close(agent)
		return nil
	}
	b.remove(t)
	return nil
}

// Hold takes the browser over for the member, or gives it back.
func (m *Manager) Hold(agent string, held bool) {
	b := m.browser(agent)
	b.mu.Lock()
	b.held = held
	b.mu.Unlock()
	b.emit()
}

// Answer is the member's answer to what the assistant asked: once, site (this
// and what follows while the tab stays on that site) or no.
func (m *Manager) Answer(agent, id, choice string) {
	b := m.existing(agent)
	if b == nil {
		return
	}
	b.mu.Lock()
	ch := b.answer
	match := b.ask != nil && b.ask.ID == id
	b.mu.Unlock()
	if !match || ch == nil {
		return
	}
	select {
	case ch <- choice:
	default:
	}
}

// AnswerDialog answers the question the page of the tab in use asked.
func (m *Manager) AnswerDialog(agent string, accept bool, text string) {
	t := m.active(agent)
	if t == nil {
		return
	}
	v := t.current()
	t.mu.Lock()
	had := t.dialog != nil
	t.dialog = nil
	t.mu.Unlock()
	if v != nil && had {
		v.answer(accept, text)
	}
	t.emit()
}

// Close closes agent's browser, every tab of it; its sign-ins stay in the profile.
func (m *Manager) Close(agent string) {
	m.mu.Lock()
	b := m.browsers[agent]
	delete(m.browsers, agent)
	m.mu.Unlock()
	if b != nil {
		b.closeAll()
		if !IsApp(agent) {
			m.send(blankState(agent))
		} else {
			m.dropOwn(b)
		}
	}
}

// CloseAll closes every assistant's browser.
func (m *Manager) CloseAll() {
	m.mu.Lock()
	agents := make([]string, 0, len(m.browsers))
	for agent := range m.browsers {
		agents = append(agents, agent)
	}
	m.mu.Unlock()
	for _, agent := range agents {
		m.Close(agent)
	}
}

// Clear closes every page and forgets what the browser kept: sign-ins,
// cookies, what pages stored. A profile still in use is removed on the next
// start.
func (m *Manager) Clear() error {
	m.CloseAll()
	m.engine.shutdown()
	// The named profiles too: each gets new storage, and the old goes.
	m.rotateStores()
	defer m.sweepStores(1)
	if c, ok := m.engine.(clearer); ok {
		if err := c.clear(); err != nil {
			return err
		}
	}
	profile := filepath.Join(m.o.Dir, profileDir)
	var err error
	for range 20 {
		if err = os.RemoveAll(profile); err == nil {
			return nil
		}
		time.Sleep(250 * time.Millisecond)
	}
	// The engine's own processes hold it a while after it closed.
	_ = os.WriteFile(filepath.Join(m.o.Dir, clearMark), nil, 0o644)
	return nil
}

// Shutdown closes every page; the manager is not used again.
func (m *Manager) Shutdown() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	m.mu.Unlock()
	m.engine.shutdown()
	close(m.stopped)
}

const (
	profileDir   = "profile"
	downloadsDir = "downloads"
	clearMark    = "clear-profile" // the profile is removed before the next start
)

// profilePath is the engine's profile folder, removed first when the member
// asked for that while it was in use; the stores of profiles cleared or
// deleted meanwhile go before the engine starts, too.
func (m *Manager) profilePath() string {
	mark := filepath.Join(m.o.Dir, clearMark)
	if _, err := os.Stat(mark); err == nil {
		if os.RemoveAll(filepath.Join(m.o.Dir, profileDir)) == nil {
			_ = os.Remove(mark)
		}
	}
	m.sweepStores(1)
	return filepath.Join(m.o.Dir, profileDir)
}

func (m *Manager) refuse(u *url.URL) string {
	if why := refusedScheme(u); why != "" {
		return why
	}
	if m.o.Refuse != nil {
		return m.o.Refuse(u)
	}
	return ""
}

func randomID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// ---- one assistant's browser ----

// agentBrowser is one assistant's browser: its tabs, and what the member and
// the assistant are doing with it.
type agentBrowser struct {
	m     *Manager
	agent string
	work  sync.Mutex // one command of the assistant at a time

	mu      sync.Mutex
	tabs    []*Tab // in the strip's order
	active  *Tab   // the tab in use
	next    int    // the number the next tab takes
	gone    bool   // closed: no tab is added any more
	held    bool
	driving bool
	ask     *Ask
	askTab  *Tab // the tab the question is about
	answer  chan string
	popped  map[*Tab]*Tab     // a tab a page opened, by the tab of that page, until a command says it
	notes   []string          // what happened that the assistant has not been told
	waiting map[string]string // downloads on the way: the file -> its name
	own     []storedProfile   // an app's browser: its profiles of its own (profiles.go)
}

func (b *agentBrowser) list() []*Tab {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.tabs)
}

func (b *agentBrowser) count() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.tabs)
}

// current is the tab in use, nil when there is none.
func (b *agentBrowser) current() *Tab {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.active
}

func (b *agentBrowser) inUse(t *Tab) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.active == t
}

func (b *agentBrowser) byID(id int) *Tab {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, t := range b.tabs {
		if t.id == id {
			return t
		}
	}
	return nil
}

func (b *agentBrowser) isHeld() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.held
}

// add makes a tab without a page right after `after` (at the end when it is
// not one of the browser's), in the profile numbered profile ("" for the
// shared one), not in use unless it is the only one.
func (b *agentBrowser) add(after *Tab, profile string) (*Tab, error) {
	p, ok := b.profileByID(profile)
	if !ok {
		return nil, errors.New("there is no such profile")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.addLocked(after, p)
}

// addLocked is add with b.mu held.
func (b *agentBrowser) addLocked(after *Tab, p storedProfile) (*Tab, error) {
	if b.gone {
		return nil, errors.New("the browser was closed")
	}
	if len(b.tabs) >= maxTabs {
		return nil, fmt.Errorf("%d tabs are open, as many as the browser keeps: close one first (efp browser close <n>)", maxTabs)
	}
	t := &Tab{m: b.m, b: b, agent: b.agent, id: b.next, profile: p.ID, store: p.Store, allowed: map[string]bool{}, settled: closedChan()}
	b.next++
	at := len(b.tabs)
	if i := slices.Index(b.tabs, after); i >= 0 {
		at = i + 1
	}
	b.tabs = slices.Insert(b.tabs, at, t)
	if b.active == nil {
		b.active = t
	}
	return t, nil
}

// activate puts t in use: its page shows, the others hide. note, with the
// tab's number in it, is what the assistant is told of it ("" for nothing).
func (b *agentBrowser) activate(t *Tab, note string) {
	b.mu.Lock()
	if b.active == t || !slices.Contains(b.tabs, t) {
		b.mu.Unlock()
		return
	}
	b.active = t
	tabs := slices.Clone(b.tabs)
	b.mu.Unlock()
	for _, o := range tabs {
		if o != t {
			o.place()
		}
	}
	t.place()
	if note != "" {
		b.note(fmt.Sprintf(note, t.id) + t.where())
	}
	b.emit()
}

// remove closes t, one of several tabs; the tab after it (or before, for the
// last) comes into use when t was.
func (b *agentBrowser) remove(t *Tab) {
	b.mu.Lock()
	i := slices.Index(b.tabs, t)
	if i < 0 {
		b.mu.Unlock()
		return
	}
	b.tabs = slices.Delete(b.tabs, i, i+1)
	delete(b.popped, t)
	for opener, popped := range b.popped {
		if popped == t {
			delete(b.popped, opener)
		}
	}
	var next *Tab
	if b.active == t {
		b.active = nil
		if len(b.tabs) > 0 {
			b.active = b.tabs[min(i, len(b.tabs)-1)]
		}
		next = b.active
	}
	b.mu.Unlock()
	t.drop("")
	if next != nil {
		next.place()
	}
	b.emit()
}

// closeAll closes every tab; nothing is added to the browser after it.
func (b *agentBrowser) closeAll() {
	b.mu.Lock()
	b.gone = true
	tabs := b.tabs
	b.tabs, b.active, b.popped = nil, nil, nil
	b.mu.Unlock()
	for _, t := range tabs {
		t.drop("")
	}
}

// refuseFor ends, unallowed, the question about t that waits for the member.
func (b *agentBrowser) refuseFor(t *Tab) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.askTab == t && b.answer != nil {
		select {
		case b.answer <- "no":
		default:
		}
	}
}

func (b *agentBrowser) state() State {
	b.mu.Lock()
	tabs, active := slices.Clone(b.tabs), b.active
	s := State{Agent: b.agent, Held: b.held, Driving: b.driving, Ask: b.ask, Tabs: make([]TabState, 0, len(tabs))}
	b.mu.Unlock()
	for _, t := range tabs {
		var name, color string
		if t.profile != "" {
			name, color = b.profileName(t.profile), "gray"
			if p, ok := b.m.profile(t.profile); ok {
				color = p.Color
			}
		}
		t.mu.Lock()
		s.Tabs = append(s.Tabs, TabState{
			ID: t.id, Title: t.nav.title, URL: t.nav.url, Loading: t.loading, Asking: t.dialog != nil,
			Profile: t.profile, ProfileName: name, Color: color, Popped: t.popped,
		})
		if t == active {
			s.Active, s.Open, s.URL, s.Title, s.Loading = t.id, t.view != nil, t.nav.url, t.nav.title, t.loading
			s.CanBack, s.CanForward, s.Dialog, s.Problem = t.nav.canBack, t.nav.canForward, t.dialog, t.problem
		}
		t.mu.Unlock()
	}
	return s
}

// emit tells the panel of the browser, unless it was closed (Close said so).
func (b *agentBrowser) emit() {
	b.m.mu.Lock()
	live := b.m.browsers[b.agent] == b
	b.m.mu.Unlock()
	if live {
		if !IsApp(b.agent) { // an app's browser has no panel
			b.m.send(b.state())
		}
		b.retitle() // the tabs in windows of their own say it in their titles
	}
}

func (b *agentBrowser) note(line string) {
	b.mu.Lock()
	b.notes = append(b.notes, line)
	if len(b.notes) > 50 {
		b.notes = b.notes[len(b.notes)-50:]
	}
	b.mu.Unlock()
}

// forget drops the notes that say line, which an error says instead.
func (b *agentBrowser) forget(line string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.notes = slices.DeleteFunc(b.notes, func(n string) bool { return strings.Contains(n, line) })
}

// takeNotes are what happened that the assistant has not been told yet.
func (b *agentBrowser) takeNotes() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	notes := b.notes
	b.notes = nil
	return notes
}

// takePopped is the tab a page of t opened since it was last asked, if any.
func (b *agentBrowser) takePopped(t *Tab) *Tab {
	b.mu.Lock()
	defer b.mu.Unlock()
	p := b.popped[t]
	delete(b.popped, t)
	return p
}

// ---- one tab ----

// Tab is one tab of an assistant's browser: its page, and what it says of itself.
type Tab struct {
	m       *Manager
	b       *agentBrowser
	agent   string
	id      int        // its number in the browser, which stays while it is open
	profile string     // the profile it is open in, for good; "" for the shared one
	store   string     // and that profile's storage when the tab was made ("" for the shared one's)
	make    sync.Mutex // one page made at a time

	mu      sync.Mutex
	view    view
	nav     navState
	loading bool
	settled chan struct{} // closed when the page has loaded
	dialog  *Dialog
	problem string
	allowed map[string]bool // sites where the member allowed what sends
	world   world
	popped  bool   // its page is in a window of its own (popout.go)
	titled  string // the title that window shows
	waited  bool   // and whether it showed the tab waiting for the member
}

// navState is what the page says of itself.
type navState struct {
	url, title          string
	canBack, canForward bool
}

// world is Spark's script world in the page's current document.
type world struct {
	loader string
	id     int64
}

func (t *Tab) current() view {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.view
}

// ensure makes the page when there is none.
func (t *Tab) ensure(ctx context.Context) (view, error) {
	if v := t.current(); v != nil {
		return v, nil
	}
	t.make.Lock()
	defer t.make.Unlock()
	if v := t.current(); v != nil {
		return v, nil
	}
	t.m.mu.Lock()
	closed := t.m.closed
	t.m.mu.Unlock()
	if closed {
		return nil, errors.New("Spark is closing")
	}
	v, err := t.m.engine.open(ctx, t)
	if err != nil {
		return nil, err
	}
	t.mu.Lock()
	t.view, t.problem, t.world = v, "", world{}
	t.mu.Unlock()
	if !t.b.has(t) {
		// The tab was closed while its page was made.
		t.drop("")
		return nil, errors.New("the tab was closed")
	}
	t.place()
	t.emit()
	return v, nil
}

func (b *agentBrowser) has(t *Tab) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Contains(b.tabs, t)
}

func (t *Tab) place() {
	t.mu.Lock()
	v, popped := t.view, t.popped
	t.mu.Unlock()
	if v == nil || popped {
		return // a page in a window of its own fills that window, wherever the panel is
	}
	r, visible := t.m.placement(t)
	_ = v.place(r, visible)
}

// drop closes the page, saying why when it went wrong.
func (t *Tab) drop(problem string) {
	t.mu.Lock()
	v := t.view
	t.view, t.nav, t.loading, t.world, t.dialog = nil, navState{}, false, world{}, nil
	t.popped, t.titled, t.waited = false, "", false // its window goes with the page
	t.problem = problem
	t.release()
	t.mu.Unlock()
	// What waited for the member's answer ends with the page: not allowed.
	t.b.refuseFor(t)
	if v != nil {
		v.close()
	}
}

// release ends the wait for a page to load; t.mu is held.
func (t *Tab) release() {
	select {
	case <-t.settled:
	default:
		close(t.settled)
	}
}

// begin is called as a page starts to load.
func (t *Tab) begin() {
	t.mu.Lock()
	if !t.loading {
		t.loading = true
		t.settled = make(chan struct{})
	}
	t.problem = ""
	t.mu.Unlock()
	t.emit()
}

// failed ends a load that did not start: why goes to the panel and the assistant.
func (t *Tab) failed(why string) {
	t.mu.Lock()
	t.loading = false
	t.problem = why
	t.release()
	t.mu.Unlock()
	t.note(why)
	t.emit()
}

func (t *Tab) emit() { t.b.emit() }

// note keeps a line for the assistant; one of a tab not in use says which.
func (t *Tab) note(line string) {
	if !t.b.inUse(t) && t.b.count() > 1 {
		line = fmt.Sprintf("In tab [%d]: %s", t.id, line)
	}
	t.b.note(line)
}

// ---- what the page tells: called on the engine's thread, and quick ----

// starting says whether the page may go to address.
func (t *Tab) starting(address string) bool {
	u, err := url.Parse(address)
	why := "Spark could not read the address"
	if err == nil {
		why = t.m.refuse(u)
	}
	if why == "" {
		if u.Scheme == "http" || u.Scheme == "https" {
			t.begin()
		}
		return true
	}
	line := "Spark did not open " + clipText(address, 200) + ": " + why
	t.note(line)
	t.mu.Lock()
	t.problem = line
	t.mu.Unlock()
	t.emit()
	return false
}

// changed is what the page says of itself now.
func (t *Tab) changed(n navState) {
	t.mu.Lock()
	t.nav = n
	if n.url != "" && !strings.HasPrefix(n.url, "about:") {
		t.allowedHost(n.url)
	}
	t.mu.Unlock()
	t.emit()
}

// allowedHost keeps a site's permission only while the tab stays on it;
// t.mu is held.
func (t *Tab) allowedHost(address string) {
	host := hostOf(address)
	for site := range t.allowed {
		if site != host {
			delete(t.allowed, site)
		}
	}
}

// loaded is the end of a page's loading.
func (t *Tab) loaded(ok bool, status int) {
	t.mu.Lock()
	t.loading = false
	problem := ""
	if !ok && status != webErrorCanceled && t.problem == "" {
		t.problem = "the page did not load: " + webError(status)
		problem = t.problem
	}
	t.release()
	t.mu.Unlock()
	if problem != "" {
		t.note(problem)
	}
	t.emit()
}

// opened is a page's question; an alert is answered at once, and its text
// told to the assistant.
func (t *Tab) opened(d Dialog) {
	if d.Kind == "alert" {
		t.note("The page said: " + clipText(d.Message, 500))
		return
	}
	if IsApp(t.agent) {
		// An app's page is answered by no one: what it asks is turned down.
		if v := t.current(); v != nil {
			go v.answer(false, "")
		}
		return
	}
	t.mu.Lock()
	t.dialog = &d
	t.mu.Unlock()
	if !t.b.inUse(t) {
		t.note(fmt.Sprintf("The page asks the member %q and waits for their answer in the panel.", clipText(d.Message, 300)))
	}
	t.emit()
	if t.m.o.Attention != nil {
		go t.m.o.Attention()
	}
}

// crashed is the end of the page's process: the page is closed, and made
// anew when next asked for.
func (t *Tab) crashed() {
	go func() {
		t.drop("the page stopped working; open it again")
		t.note("The page stopped working and was closed; open it again with efp browser open.")
		t.emit()
	}()
}

// popup opens address, which the page would open in a window of its own, in a
// tab beside this one: in use, when this one was. It says whether it did; at
// the limit of tabs it did not, and the page goes there itself.
func (t *Tab) popup(address string) bool {
	u, err := url.Parse(address)
	if err != nil {
		return false
	}
	if why := t.m.refuse(u); why != "" {
		t.note("Spark did not open " + clipText(address, 200) + ": " + why)
		return true
	}
	b := t.b
	// The new tab opens in this one's profile: a page's window shares its sign-ins.
	prof := storedProfile{Profile: Profile{ID: t.profile}, Store: t.store}
	b.mu.Lock()
	p, err := b.addLocked(t, prof)
	if err != nil {
		b.mu.Unlock()
		t.note("The page opened " + clipText(address, 200) + " in this tab, as " + err.Error())
		return false
	}
	// The new tab waits for its page (settle), as one that loads; it is set
	// before anything can find the tab.
	p.mu.Lock()
	p.loading, p.settled = true, make(chan struct{})
	p.nav = navState{url: address}
	p.mu.Unlock()
	show := b.active == t
	// What the assistant did in the tab in use: the command says it (after).
	said := b.driving && show
	if said {
		if b.popped == nil {
			b.popped = map[*Tab]*Tab{}
		}
		b.popped[t] = p
	}
	b.mu.Unlock()
	if !said {
		// The member, or the page itself: the assistant hears of it next time.
		if show {
			b.note(fmt.Sprintf("The page opened tab [%d], which is now the one in use, at %s.", p.id, clipText(address, 200)))
		} else {
			t.note(fmt.Sprintf("The page opened tab [%d] at %s.", p.id, clipText(address, 200)))
		}
	}
	go func() {
		if show {
			b.activate(p, "")
		} else {
			b.emit()
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		v, err := p.ensure(ctx)
		if err == nil && t.isPopped() {
			// What a page in a window of its own opens goes into a window too,
			// where the member is looking.
			_ = p.popOut(len(b.m.poppedTabs()))
		}
		if err == nil {
			err = v.navigate(u.String())
		}
		if err != nil {
			p.failed("the new tab did not open " + clipText(address, 200) + ": " + err.Error())
		}
	}()
	return true
}

// downloadTo is where a download goes first: the browser's own folder. It
// reaches the project once it is complete (deliverLoop).
func (t *Tab) downloadTo(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	if name == "" || name == "." || name == ".." {
		name = "download"
	}
	dir := filepath.Join(t.m.o.Dir, downloadsDir, randomID())
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return ""
	}
	path := filepath.Join(dir, name)
	b := t.b
	b.mu.Lock()
	if b.waiting == nil {
		b.waiting = map[string]string{}
	}
	b.waiting[path] = name
	b.mu.Unlock()
	return path
}

// deliverLoop moves the downloads that are complete into their projects.
func (m *Manager) deliverLoop() {
	tick := time.NewTicker(1500 * time.Millisecond)
	defer tick.Stop()
	sizes := map[string]int64{}
	for {
		select {
		case <-m.stopped:
			return
		case <-tick.C:
		}
		m.mu.Lock()
		browsers := make([]*agentBrowser, 0, len(m.browsers))
		for _, b := range m.browsers {
			browsers = append(browsers, b)
		}
		m.mu.Unlock()
		for _, b := range browsers {
			b.mu.Lock()
			waiting := make(map[string]string, len(b.waiting))
			for path, name := range b.waiting {
				waiting[path] = name
			}
			b.mu.Unlock()
			for path, name := range waiting {
				info, err := os.Stat(path)
				if err != nil {
					continue // not complete yet: the engine writes it under another name
				}
				if sizes[path] != info.Size()+1 {
					sizes[path] = info.Size() + 1 // seen once; taken when it has not grown
					continue
				}
				delete(sizes, path)
				b.mu.Lock()
				delete(b.waiting, path)
				b.mu.Unlock()
				guest, err := "", errors.New("Spark cannot put files into projects")
				if m.o.Deliver != nil {
					guest, err = m.o.Deliver(b.agent, name, path)
				}
				if err != nil {
					b.note("A download, " + name + ", could not be put into the project: " + err.Error())
				} else {
					b.note("Downloaded " + guest)
				}
				_ = os.RemoveAll(filepath.Dir(path))
			}
		}
	}
}

// ---- the member's permission ----

// permit waits for the member to allow what the assistant would do in t; the
// site is the page's host.
func (t *Tab) permit(ctx context.Context, action, why string) error {
	t.mu.Lock()
	site := hostOf(t.nav.url)
	allowed := site != "" && t.allowed[site]
	t.mu.Unlock()
	if allowed {
		return nil
	}
	choice, err := t.ask(ctx, &Ask{Action: action, Site: site, Why: why, Tab: t.id})
	if err != nil {
		return err
	}
	switch choice {
	case "site":
		t.mu.Lock()
		if site != "" {
			t.allowed[site] = true
		}
		t.mu.Unlock()
		return nil
	case "once":
		return nil
	}
	return errors.New("the member did not allow it. Ask them what they want instead")
}

// ask puts a question about t to the member in the panel, and waits for their
// answer: the choice they made.
func (t *Tab) ask(ctx context.Context, ask *Ask) (string, error) {
	b := t.b
	ask.ID = randomID()
	if IsApp(t.agent) {
		// An app's browser has no panel: Spark asks the member itself, when
		// they are there to answer.
		if t.m.o.AppAsk == nil {
			return "", errors.New("no one can allow it here, so it was not done")
		}
		return t.m.o.AppAsk(ctx, t.agent, *ask)
	}
	ch := make(chan string, 1)
	b.mu.Lock()
	b.ask, b.askTab, b.answer = ask, t, ch
	b.mu.Unlock()
	b.emit()
	if t.m.o.Attention != nil {
		go t.m.o.Attention()
	}
	defer func() {
		b.mu.Lock()
		if b.ask == ask {
			b.ask, b.askTab, b.answer = nil, nil, nil
		}
		b.mu.Unlock()
		b.emit()
	}()
	timer := time.NewTimer(permitWait)
	defer timer.Stop()
	select {
	case choice := <-ch:
		return choice, nil
	case <-timer.C:
		return "", errors.New("the member did not answer in " + permitWait.String() + ", so it was not done. Ask them in the conversation")
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// permitWait is how long a click or a key that sends something waits for the member.
const permitWait = 5 * time.Minute

func hostOf(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

func clipText(s string, n int) string {
	if len([]rune(s)) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}
