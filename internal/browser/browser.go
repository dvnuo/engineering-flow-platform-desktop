// Package browser is the web browser beside a conversation: a page of its own
// for each assistant, on the member's computer and network, which the member
// sees in the panel beside the conversation and uses as any browser, and which
// the assistant drives from its sandbox with `efp browser` (Command).
//
// The page is a web view of the system's own engine laid over the panel
// (WebView2 on Windows, see view_windows.go; WKWebView on a Mac, see
// view_darwin.go), with a profile of its own: what the member signs in to
// there stays there, never in the sandbox. Spark reads and drives it through
// the engine's DevTools protocol (on a Mac, which has none, the same calls are
// made with WebKit's own: webkit.go), from a script world of its own in the
// page (helper.js), so the page's scripts cannot see Spark's helper or change
// what it does.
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
	"net/url"
	"os"
	"path/filepath"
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
	Action string `json:"action"` // what the assistant would do, in words: click [3] button "Send"
	Site   string `json:"site"`   // the page's host
	Why    string `json:"why"`    // why it waits
}

// Dialog is a question a page asked with confirm, prompt or on leaving it,
// which the member answers.
type Dialog struct {
	Kind    string `json:"kind"` // confirm, prompt or leave
	Message string `json:"message"`
	Default string `json:"default"`
}

// State is what the panel shows of an assistant's browser.
type State struct {
	Agent      string  `json:"agent"`
	Open       bool    `json:"open"` // it has a page
	URL        string  `json:"url"`
	Title      string  `json:"title"`
	Loading    bool    `json:"loading"`
	CanBack    bool    `json:"canBack"`
	CanForward bool    `json:"canForward"`
	Held       bool    `json:"held"`    // the member took it over
	Driving    bool    `json:"driving"` // the assistant runs a command now
	Ask        *Ask    `json:"ask"`
	Dialog     *Dialog `json:"dialog"`
	Problem    string  `json:"problem"` // why the last page did not open, or that it stopped working
}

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
}

// Manager keeps the browser of each assistant.
type Manager struct {
	o      Options
	engine engine

	mu     sync.Mutex
	tabs   map[string]*Tab
	shown  string // the assistant whose page is on the window
	box    *Box   // where, in Spark's page
	closed bool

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

// errUnsupported is the answer on a computer whose engine Spark cannot use.
var errUnsupported = errors.New("the browser is not available on this computer yet")

// New makes the manager; no page is made until one is asked for.
func New(o Options) *Manager {
	m := &Manager{o: o, tabs: map[string]*Tab{}, out: make(chan State, 256), stopped: make(chan struct{})}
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

// tab is the assistant's browser, made when first asked for.
func (m *Manager) tab(agent string) *Tab {
	m.mu.Lock()
	defer m.mu.Unlock()
	t := m.tabs[agent]
	if t == nil {
		t = &Tab{m: m, agent: agent, allowed: map[string]bool{}, settled: closedChan()}
		m.tabs[agent] = t
	}
	return t
}

func (m *Manager) existing(agent string) *Tab {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.tabs[agent]
}

func closedChan() chan struct{} {
	c := make(chan struct{})
	close(c)
	return c
}

// Place puts the page of agent's browser on the window, in box of Spark's
// page, and hides every other; a nil box hides them all.
func (m *Manager) Place(agent string, box *Box) {
	m.mu.Lock()
	m.shown, m.box = agent, box
	if box == nil {
		m.shown = ""
	}
	tabs := make([]*Tab, 0, len(m.tabs))
	for _, t := range m.tabs {
		tabs = append(tabs, t)
	}
	m.mu.Unlock()
	for _, t := range tabs {
		t.place()
	}
}

// placement is where t's page goes now, and whether it shows.
func (m *Manager) placement(t *Tab) (rect, bool) {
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
	if t := m.existing(agent); t != nil {
		return t.state()
	}
	return State{Agent: agent}
}

// Navigate opens an address the member typed.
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
	t := m.existing(agent)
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

// Hold takes the browser over for the member, or gives it back.
func (m *Manager) Hold(agent string, held bool) {
	t := m.tab(agent)
	t.mu.Lock()
	t.held = held
	t.mu.Unlock()
	t.emit()
}

// Answer is the member's answer to what the assistant asked: once, site (this
// and what follows while the browser stays on that site) or no.
func (m *Manager) Answer(agent, id, choice string) {
	t := m.existing(agent)
	if t == nil {
		return
	}
	t.mu.Lock()
	ch := t.answer
	match := t.ask != nil && t.ask.ID == id
	t.mu.Unlock()
	if !match || ch == nil {
		return
	}
	select {
	case ch <- choice:
	default:
	}
}

// AnswerDialog answers the question the page asked.
func (m *Manager) AnswerDialog(agent string, accept bool, text string) {
	t := m.existing(agent)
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

// Close closes agent's browser; its sign-ins stay in the profile.
func (m *Manager) Close(agent string) {
	m.mu.Lock()
	t := m.tabs[agent]
	delete(m.tabs, agent)
	m.mu.Unlock()
	if t != nil {
		t.drop("")
		select {
		case m.out <- State{Agent: agent}:
		case <-m.stopped:
		}
	}
}

// CloseAll closes every assistant's browser.
func (m *Manager) CloseAll() {
	m.mu.Lock()
	agents := make([]string, 0, len(m.tabs))
	for agent := range m.tabs {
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
// asked for that while it was in use.
func (m *Manager) profilePath() string {
	mark := filepath.Join(m.o.Dir, clearMark)
	if _, err := os.Stat(mark); err == nil {
		if os.RemoveAll(filepath.Join(m.o.Dir, profileDir)) == nil {
			_ = os.Remove(mark)
		}
	}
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

// Tab is one assistant's browser: its page, and what the member and the
// assistant are doing with it.
type Tab struct {
	m     *Manager
	agent string
	work  sync.Mutex // one command of the assistant at a time
	make  sync.Mutex // one page made at a time

	mu      sync.Mutex
	view    view
	nav     navState
	loading bool
	settled chan struct{} // closed when the page has loaded
	held    bool
	driving bool
	ask     *Ask
	answer  chan string
	dialog  *Dialog
	problem string
	allowed map[string]bool // sites where the member allowed what sends
	notes   []string        // what happened that the assistant has not been told
	world   world
	waiting map[string]string // downloads on the way: the file -> its name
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
	t.place()
	t.emit()
	return v, nil
}

func (t *Tab) place() {
	v := t.current()
	if v == nil {
		return
	}
	r, visible := t.m.placement(t)
	_ = v.place(r, visible)
}

// drop closes the page, saying why when it went wrong.
func (t *Tab) drop(problem string) {
	t.mu.Lock()
	v := t.view
	t.view, t.nav, t.loading, t.world, t.dialog = nil, navState{}, false, world{}, nil
	t.problem = problem
	t.release()
	if t.answer != nil {
		// What waited for the member's answer ends with the page: not allowed.
		select {
		case t.answer <- "no":
		default:
		}
	}
	t.mu.Unlock()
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

func (t *Tab) state() State {
	t.mu.Lock()
	defer t.mu.Unlock()
	return State{
		Agent: t.agent, Open: t.view != nil, URL: t.nav.url, Title: t.nav.title, Loading: t.loading,
		CanBack: t.nav.canBack, CanForward: t.nav.canForward, Held: t.held, Driving: t.driving,
		Ask: t.ask, Dialog: t.dialog, Problem: t.problem,
	}
}

func (t *Tab) emit() {
	s := t.state()
	select {
	case t.m.out <- s:
	case <-t.m.stopped:
	}
}

func (t *Tab) note(line string) {
	t.mu.Lock()
	t.notes = append(t.notes, line)
	if len(t.notes) > 50 {
		t.notes = t.notes[len(t.notes)-50:]
	}
	t.mu.Unlock()
}

// takeNotes are what happened that the assistant has not been told yet.
func (t *Tab) takeNotes() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	notes := t.notes
	t.notes = nil
	return notes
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

// allowedHost keeps a site's permission only while the browser stays on it;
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
	if !ok && status != webErrorCanceled && t.problem == "" {
		t.problem = "the page did not load: " + webError(status)
		t.notes = append(t.notes, t.problem)
	}
	t.release()
	t.mu.Unlock()
	t.emit()
}

// opened is a page's question; an alert is answered at once, and its text
// told to the assistant.
func (t *Tab) opened(d Dialog) {
	if d.Kind == "alert" {
		t.note("The page said: " + clipText(d.Message, 500))
		return
	}
	t.mu.Lock()
	t.dialog = &d
	t.mu.Unlock()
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
	t.mu.Lock()
	if t.waiting == nil {
		t.waiting = map[string]string{}
	}
	t.waiting[path] = name
	t.mu.Unlock()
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
		tabs := make([]*Tab, 0, len(m.tabs))
		for _, t := range m.tabs {
			tabs = append(tabs, t)
		}
		m.mu.Unlock()
		for _, t := range tabs {
			t.mu.Lock()
			waiting := make(map[string]string, len(t.waiting))
			for path, name := range t.waiting {
				waiting[path] = name
			}
			t.mu.Unlock()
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
				t.mu.Lock()
				delete(t.waiting, path)
				t.mu.Unlock()
				guest, err := "", errors.New("Spark cannot put files into projects")
				if m.o.Deliver != nil {
					guest, err = m.o.Deliver(t.agent, name, path)
				}
				if err != nil {
					t.note("A download, " + name + ", could not be put into the project: " + err.Error())
				} else {
					t.note("Downloaded " + guest)
				}
				_ = os.RemoveAll(filepath.Dir(path))
			}
		}
	}
}

// ---- the member's permission ----

// permit waits for the member to allow what the assistant would do; site is
// the page's host.
func (t *Tab) permit(ctx context.Context, action, why string) error {
	t.mu.Lock()
	site := hostOf(t.nav.url)
	if site != "" && t.allowed[site] {
		t.mu.Unlock()
		return nil
	}
	ask := &Ask{ID: randomID(), Action: action, Site: site, Why: why}
	ch := make(chan string, 1)
	t.ask, t.answer = ask, ch
	t.mu.Unlock()
	t.emit()
	if t.m.o.Attention != nil {
		go t.m.o.Attention()
	}
	defer func() {
		t.mu.Lock()
		if t.ask == ask {
			t.ask, t.answer = nil, nil
		}
		t.mu.Unlock()
		t.emit()
	}()
	timer := time.NewTimer(permitWait)
	defer timer.Stop()
	select {
	case choice := <-ch:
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
	case <-timer.C:
		return errors.New("the member did not answer in " + permitWait.String() + ", so it was not done. Ask them in the conversation")
	case <-ctx.Done():
		return ctx.Err()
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
