package browser

// Apps (internal/apps) have browsers of their own, apart from the assistants':
// one for each open session of an app that was allowed the browser, named by
// its key (AppKey), never shown in the panel. An app does in it what an
// assistant does in its own, with the same commands (Command): it opens pages,
// in a named profile or signed in to one of the member's AWS consoles, reads
// them, clicks and types, takes their pictures and puts them in windows of
// their own on the member's screen. What may send something waits for the
// member, as it does for an assistant, in a question of Spark's (AppAsk); a
// question a page asks is turned down, and downloads go to the app's own
// folder. The methods below are the same commands for an app's code, with
// answers it reads without parsing text. The browser closes with the session.

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// appPrefix starts the key of an app's browser.
const appPrefix = "app:"

// AppKey is the key of the browser of an app's session.
func AppKey(session string) string { return appPrefix + session }

// IsApp says whether a browser's key is an app's.
func IsApp(key string) bool { return strings.HasPrefix(key, appPrefix) }

// AppTab is one tab of an app's browser, as the app sees it.
type AppTab struct {
	Tab     int    `json:"tab"`
	Profile string `json:"profile"` // its profile's name; "shared" for the shared one
	URL     string `json:"url"`
	Title   string `json:"title"`
	Loading bool   `json:"loading"`
	Window  bool   `json:"window"` // in a window of its own on the member's screen
}

// AppOpen is a page an app opens.
type AppOpen struct {
	// URL is the page: https://..., or with AWS a page of the AWS console
	// ("" for its home).
	URL string
	// Profile names the profile the tab opens in, made when it is not there;
	// "" is the shared one, or with AWS the account's own (its name).
	Profile string
	// AWS is one of the member's AWS accounts: the page opens signed in to
	// its console, with the role its command line uses.
	AWS    string
	Region string // with AWS: the console's region; the account's first by default
	// Tab is a tab of the app's to open the page in, in place of a new one.
	Tab int
}

// OpenForApp opens a page in the browser of key, in a new tab unless o names
// one, and waits for it to load (at most 45 seconds).
func (m *Manager) OpenForApp(ctx context.Context, key string, o AppOpen) (AppTab, error) {
	if !Supported() {
		return AppTab{}, errUnsupported
	}
	b := m.browser(key)
	b.work.Lock()
	defer b.work.Unlock()

	profile := strings.TrimSpace(o.Profile)
	if profile == "" && o.AWS != "" {
		profile = strings.TrimSpace(o.AWS)
	}
	var t *Tab
	if o.Tab > 0 {
		if t = b.byID(o.Tab); t == nil {
			return AppTab{}, fmt.Errorf("there is no tab %d", o.Tab)
		}
		if profile != "" {
			if p, ok := m.profileNamed(profile); !ok || p.ID != t.profile {
				return AppTab{}, fmt.Errorf("tab %d is in another profile: a tab keeps its profile; open a new tab", o.Tab)
			}
		}
	}
	address, err := m.appAddress(ctx, o)
	if err != nil {
		return AppTab{}, err
	}
	made := false
	if t == nil {
		id := ""
		if profile != "" {
			p, ok := m.profileNamed(profile)
			if !ok {
				if b.count() >= maxTabs {
					return AppTab{}, fmt.Errorf("%d tabs are open, as many as the browser keeps: close one first", maxTabs)
				}
				added, err := m.AddProfile(profile, "")
				if err != nil {
					return AppTab{}, err
				}
				p = storedProfile{Profile: added}
			}
			id = p.ID
		}
		var last *Tab
		if tabs := b.list(); len(tabs) > 0 {
			last = tabs[len(tabs)-1]
		}
		if t, err = b.add(last, id); err != nil {
			return AppTab{}, err
		}
		made = true
	}
	if err := t.start(ctx, address); err != nil {
		if made {
			b.remove(t)
		}
		return AppTab{}, err
	}
	t.settle(ctx, 45*time.Second)
	t.mu.Lock()
	problem := t.problem
	t.mu.Unlock()
	if problem != "" {
		if made {
			b.remove(t)
		}
		return AppTab{}, errors.New(m.scrub(problem))
	}
	return t.appTab(), nil
}

// appAddress is the address an app's page opens at: the address it gave, or
// for an AWS account a link that signs in to its console.
func (m *Manager) appAddress(ctx context.Context, o AppOpen) (*url.URL, error) {
	if o.AWS == "" {
		if strings.TrimSpace(o.Region) != "" {
			return nil, errors.New("a region goes with an AWS account")
		}
		u, err := Address(o.URL)
		if err != nil {
			return nil, err
		}
		if why := m.refuse(u); why != "" {
			return nil, errors.New(why)
		}
		return u, nil
	}
	return m.consoleLink(ctx, o.AWS, o.Region, o.URL)
}

// consoleLink is a link that opens the AWS console signed in as account, at
// the console page destination ("" for its home). The link is a credential:
// whatever shows it to an assistant or an app shows it without its token.
func (m *Manager) consoleLink(ctx context.Context, account, region, destination string) (*url.URL, error) {
	if m.o.ConsoleSignIn == nil {
		return nil, errors.New("Spark cannot sign in to an AWS console here")
	}
	if strings.TrimSpace(destination) != "" {
		u, err := Address(destination)
		if err != nil {
			return nil, err
		}
		destination = u.String()
	}
	link, err := m.o.ConsoleSignIn(ctx, strings.TrimSpace(account), strings.TrimSpace(region), destination)
	if err != nil {
		return nil, err
	}
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil || u.Scheme != "https" {
		return nil, errors.New("the AWS sign-in gave no link Spark can open")
	}
	m.hideToken(u.Query().Get("SigninToken"))
	return u, nil
}

// appTab is t as its app sees it.
func (t *Tab) appTab() AppTab {
	t.mu.Lock()
	tab := AppTab{Tab: t.id, URL: t.nav.url, Title: t.nav.title, Loading: t.loading, Window: t.popped}
	profile := t.profile
	t.mu.Unlock()
	tab.Profile = t.m.profileLabel(profile)
	tab.URL, tab.Title = t.m.scrub(tab.URL), t.m.scrub(tab.Title)
	return tab
}

// appTab finds the app's tab numbered id.
func (m *Manager) appTab(key string, id int) (*agentBrowser, *Tab, error) {
	b := m.existing(key)
	if b == nil {
		return nil, nil, errors.New("the app has opened no page")
	}
	t := b.byID(id)
	if t == nil {
		return nil, nil, fmt.Errorf("there is no tab %d", id)
	}
	return b, t, nil
}

// TabsForApp are the tabs of the browser of key, in order.
func (m *Manager) TabsForApp(key string) []AppTab {
	out := []AppTab{}
	if b := m.existing(key); b != nil {
		for _, t := range b.list() {
			out = append(out, t.appTab())
		}
	}
	return out
}

// WaitForApp waits until the page of tab shows text, or an element the CSS
// selector finds (or until it is gone), for at most timeout (60 seconds at
// most). It says whether it came to that.
func (m *Manager) WaitForApp(ctx context.Context, key string, tab int, text, selector string, gone bool, timeout time.Duration) (bool, error) {
	b, t, err := m.appTab(key, tab)
	if err != nil {
		return false, err
	}
	b.work.Lock()
	defer b.work.Unlock()
	if (text == "") == (selector == "") {
		return false, errors.New("wait for a text or for a selector, one of them")
	}
	v, err := t.page()
	if err != nil {
		return false, err
	}
	timeout = min(max(timeout, time.Second), time.Minute)
	expr := fmt.Sprintf("__spark.has(%s, %s, %t)", js(text), js(selector), gone)
	until := time.Now().Add(timeout)
	for {
		if err := t.mayRead(); err != nil {
			return false, err
		}
		var met bool
		err := t.eval(ctx, v, expr, &met)
		if err != nil && strings.Contains(err.Error(), "is not a CSS selector") {
			return false, err
		}
		if err == nil && met {
			return true, nil
		}
		if time.Now().After(until) {
			return false, nil
		}
		if !sleep(ctx, 250*time.Millisecond) {
			return false, ctx.Err()
		}
	}
}

// ShotForApp is a picture of the page of tab, as PNG: what shows, or with
// full all of it.
func (m *Manager) ShotForApp(ctx context.Context, key string, tab int, full bool) ([]byte, error) {
	b, t, err := m.appTab(key, tab)
	if err != nil {
		return nil, err
	}
	b.work.Lock()
	defer b.work.Unlock()
	v, err := t.page()
	if err != nil {
		return nil, err
	}
	var png []byte
	keep := func(_ string, data []byte) (string, error) {
		png = data
		return "", nil
	}
	if _, err := t.shot(ctx, v, "", full, keep); err != nil {
		return nil, err
	}
	return png, nil
}

// ReloadForApp loads the page of tab again and waits for it.
func (m *Manager) ReloadForApp(ctx context.Context, key string, tab int) (AppTab, error) {
	b, t, err := m.appTab(key, tab)
	if err != nil {
		return AppTab{}, err
	}
	b.work.Lock()
	defer b.work.Unlock()
	v, err := t.page()
	if err != nil {
		return AppTab{}, err
	}
	if _, err := t.move(ctx, v, "reload"); err != nil {
		return AppTab{}, errors.New(m.scrub(err.Error()))
	}
	return t.appTab(), nil
}

// WindowForApp puts the app's tabs (every one when none is named) into
// windows of their own on the member's screen, laid side by side with tile;
// back puts them back out of sight.
func (m *Manager) WindowForApp(key string, tabs []int, tile, back bool) error {
	b := m.existing(key)
	if b == nil {
		return errors.New("the app has opened no page")
	}
	b.work.Lock()
	defer b.work.Unlock()
	if len(tabs) == 0 && !back {
		for _, t := range b.list() {
			tabs = append(tabs, t.id)
		}
	}
	args := []string{}
	for _, id := range slices.Compact(slices.Sorted(slices.Values(tabs))) {
		args = append(args, strconv.Itoa(id))
	}
	switch {
	case back:
		args = append(args, "--back")
	case tile:
		args = append(args, "--tile")
	}
	_, err := b.window(args)
	return err
}

// CloseForApp closes the app's tab numbered tab, or with 0 its whole browser.
func (m *Manager) CloseForApp(key string, tab int) error {
	if tab == 0 {
		m.Close(key)
		return nil
	}
	b, t, err := m.appTab(key, tab)
	if err != nil {
		return err
	}
	b.work.Lock()
	defer b.work.Unlock()
	if b.count() <= 1 {
		m.Close(key)
		return nil
	}
	b.remove(t)
	return nil
}
