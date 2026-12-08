package browser

// A tab's page in a window of its own, apart from Spark's: the member moves it
// to another screen, lays several side by side (Tile) and watches them while
// the assistant works. The page is not made anew: it is the same page, moved
// out of Spark's window, with what was typed and where it was scrolled. Its
// commands go on as before; what the assistant waits for the member to allow
// is answered in the panel, and the window's title says it waits. Closing the
// window puts the page back in the panel; closing the tab closes the window.

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
)

// windowed is a page that can go into a window of its own (the engines' pages can).
type windowed interface {
	// popOut puts the page into a new window of its own, titled title, and
	// shows it; n is how many such windows are open already, for where it goes.
	// activate brings the window to the front (the member asked for it).
	popOut(n int, title string, activate bool) error
	// dock puts the page back on Spark's window, hidden until it is placed;
	// its window goes.
	dock() error
	// retitle gives the window another title; attention flashes it.
	retitle(title string, attention bool)
	// raise brings the window to the front.
	raise()
	// screen is the work area of the screen the window is on, in the engine's
	// own units (Windows: the screen's pixels; a Mac: points from the top left).
	screen() (rect, error)
	// frame puts the window at r of the screen, in the same units.
	frame(r rect) error
}

var errNoWindows = errors.New("pages cannot go into windows of their own on this computer")

func (t *Tab) isPopped() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.popped
}

// popOut puts t's page into a window of its own; n is how many are open
// already. The assistant's tabs come up without taking the keyboard.
func (t *Tab) popOut(n int) error { return t.popOutAs(n, false) }

func (t *Tab) popOutAs(n int, activate bool) error {
	t.mu.Lock()
	v, popped := t.view, t.popped
	t.mu.Unlock()
	if v == nil {
		return fmt.Errorf("tab [%d] has no page to put in a window: open one first", t.id)
	}
	w, ok := v.(windowed)
	if !ok {
		return errNoWindows
	}
	if popped {
		if activate {
			w.raise()
		}
		return nil
	}
	title, waiting := t.windowTitle()
	if err := w.popOut(n, title, activate); err != nil {
		return err
	}
	t.mu.Lock()
	if t.view == v {
		t.popped, t.titled, t.waited = true, title, waiting
	}
	t.mu.Unlock()
	t.emit()
	return nil
}

// dockBack puts t's page back in the panel.
func (t *Tab) dockBack() error {
	t.mu.Lock()
	v, popped := t.view, t.popped
	t.popped, t.titled, t.waited = false, "", false
	t.mu.Unlock()
	if !popped || v == nil {
		return nil
	}
	var err error
	if w, ok := v.(windowed); ok {
		err = w.dock()
	}
	t.place()
	t.emit()
	return err
}

// docked is the member closing the tab's window: its page goes back to the
// panel. Called on the engine's thread: the move is made off it.
func (t *Tab) docked() {
	go func() { _ = t.dockBack() }()
}

// windowTitle is the title of t's window, and whether it waits for the member.
func (t *Tab) windowTitle() (string, bool) {
	t.mu.Lock()
	page := t.nav.title
	if page == "" {
		page = t.nav.url
	}
	waiting := t.dialog != nil
	t.mu.Unlock()
	t.b.mu.Lock()
	if t.b.ask != nil && t.b.askTab == t {
		waiting = true
	}
	t.b.mu.Unlock()
	profile := ""
	if t.profile != "" {
		profile = t.m.profileLabel(t.profile)
	}
	if t.m.o.Title != nil {
		return t.m.o.Title(t.agent, profile, page, waiting), waiting
	}
	parts := []string{page}
	if profile != "" {
		parts = append(parts, profile)
	}
	return strings.Join(append(parts, t.agent), " · "), waiting
}

// retitle brings the titles of the browser's windows in line with their
// tabs, and flashes the window of one that came to wait for the member.
func (b *agentBrowser) retitle() {
	for _, t := range b.list() {
		t.mu.Lock()
		v, popped, was, waited := t.view, t.popped, t.titled, t.waited
		t.mu.Unlock()
		if !popped || v == nil {
			continue
		}
		title, waiting := t.windowTitle()
		if title == was && waiting == waited {
			continue
		}
		t.mu.Lock()
		if t.view != v || !t.popped {
			t.mu.Unlock()
			continue
		}
		t.titled, t.waited = title, waiting
		t.mu.Unlock()
		if w, ok := v.(windowed); ok {
			w.retitle(title, waiting && !waited)
		}
	}
}

// poppedTabs are the tabs in windows of their own, by assistant and then as
// their strips have them.
func (m *Manager) poppedTabs() []*Tab {
	m.mu.Lock()
	agents := make([]string, 0, len(m.browsers))
	for agent := range m.browsers {
		agents = append(agents, agent)
	}
	browsers := make(map[string]*agentBrowser, len(m.browsers))
	for agent, b := range m.browsers {
		browsers[agent] = b
	}
	m.mu.Unlock()
	slices.Sort(agents)
	var out []*Tab
	for _, agent := range agents {
		for _, t := range browsers[agent].list() {
			if t.isPopped() {
				out = append(out, t)
			}
		}
	}
	return out
}

// tabOf is agent's tab numbered id, or its tab in use for 0.
func (m *Manager) tabOf(agent string, id int) (*Tab, error) {
	b := m.existing(agent)
	if b == nil {
		return nil, errors.New("the browser has no tabs")
	}
	t := b.current()
	if id != 0 {
		t = b.byID(id)
	}
	if t == nil {
		return nil, fmt.Errorf("there is no tab %d", id)
	}
	return t, nil
}

// PopOut puts agent's tab numbered id (0: the tab in use) into a window of
// its own, as the member asked, and brings it to the front.
func (m *Manager) PopOut(agent string, id int) error {
	t, err := m.tabOf(agent, id)
	if err != nil {
		return err
	}
	return t.popOutAs(len(m.poppedTabs()), true)
}

// Dock puts agent's tab numbered id (0: the tab in use) back in the panel.
func (m *Manager) Dock(agent string, id int) error {
	t, err := m.tabOf(agent, id)
	if err != nil {
		return err
	}
	return t.dockBack()
}

// Raise brings the window of agent's tab numbered id to the front.
func (m *Manager) Raise(agent string, id int) error {
	t, err := m.tabOf(agent, id)
	if err != nil {
		return err
	}
	if v := t.current(); v != nil && t.isPopped() {
		if w, ok := v.(windowed); ok {
			w.raise()
		}
	}
	return nil
}

// Tile lays every page in a window of its own side by side over the screen
// where agent's first one is (else the first of any assistant's).
func (m *Manager) Tile(agent string) error {
	tabs := m.poppedTabs()
	if len(tabs) == 0 {
		return errors.New("no page is in a window of its own")
	}
	first := tabs[0]
	for _, t := range tabs {
		if t.agent == agent {
			first = t
			break
		}
	}
	var lead windowed
	if v := first.current(); v != nil {
		lead, _ = v.(windowed)
	}
	if lead == nil {
		return errNoWindows
	}
	area, err := lead.screen()
	if err != nil {
		return err
	}
	// That screen's own windows first, then the rest, in their order.
	slices.SortStableFunc(tabs, func(a, b *Tab) int {
		switch {
		case a == first:
			return -1
		case b == first:
			return 1
		}
		return 0
	})
	boxes := grid(area, len(tabs))
	var failed error
	for i, t := range tabs {
		v := t.current()
		if v == nil {
			continue
		}
		if w, ok := v.(windowed); ok {
			if err := w.frame(boxes[i]); err != nil && failed == nil {
				failed = err
			}
		}
	}
	return failed
}

// grid lays n windows over area in rows: as many columns as make the windows
// about as wide as tall on a wide screen, and the windows of the last row
// wider to fill it.
func grid(area rect, n int) []rect {
	if n <= 0 || area.w <= 0 || area.h <= 0 {
		return nil
	}
	cols := int(math.Ceil(math.Sqrt(float64(n))))
	rows := (n + cols - 1) / cols
	switch {
	case n == 2:
		cols, rows = 2, 1
	case n == 3 && area.w >= 2*area.h:
		cols, rows = 3, 1
	}
	if area.h > area.w {
		// A screen on its side: the windows go one under the other.
		cols, rows = rows, cols
	}
	out := make([]rect, 0, n)
	for i := 0; i < n; i++ {
		row, col := i/cols, i%cols
		inRow := cols
		if row == rows-1 {
			inRow = n - row*cols
		}
		x0 := area.x + int32(int64(area.w)*int64(col)/int64(inRow))
		x1 := area.x + int32(int64(area.w)*int64(col+1)/int64(inRow))
		y0 := area.y + int32(int64(area.h)*int64(row)/int64(rows))
		y1 := area.y + int32(int64(area.h)*int64(row+1)/int64(rows))
		out = append(out, rect{x: x0, y: y0, w: x1 - x0, h: y1 - y0})
	}
	return out
}
