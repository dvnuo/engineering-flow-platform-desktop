package desktop

// The browser beside a conversation (internal/browser): a browser with tabs for each
// assistant on the member's computer, which the member sees and uses in the
// panel's Browser tab and the assistant drives with `efp browser`. The page
// is in the main window alone, laid over the tab where the page asks
// (BrowserPlace).

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"engineering-flow-platform-spark/internal/attach"
	"engineering-flow-platform-spark/internal/browser"
	"engineering-flow-platform-spark/internal/hosttools"
	"engineering-flow-platform-spark/internal/nativewin"
)

// Events the page hears of the browser.
const (
	evBrowserState    = "browser:state"    // browser.State: what the panel shows
	evBrowserShow     = "browser:show"     // {agent}: the assistant opened a page
	evBrowserProfiles = "browser:profiles" // []browser.Profile: the named profiles changed
	evBrowserSigned   = "browser:signed"   // {agent, name, site}: the assistant signed in with a saved sign-in
)

var (
	browserMu  sync.Mutex
	browserSup struct {
		once sync.Once
		yes  bool
	}
)

// browserSupported says whether this computer has the engine the browser needs.
func browserSupported() bool {
	browserSup.once.Do(func() { browserSup.yes = browser.Supported() })
	return browserSup.yes
}

// browsers is the browser of every assistant, made when first asked for.
func (a *App) browsers() *browser.Manager {
	browserMu.Lock()
	defer browserMu.Unlock()
	if a.web != nil {
		return a.web
	}
	a.web = browser.New(browser.Options{
		Dir:    filepath.Join(a.main.Dir(), "browser"),
		Window: nativewin.Handle,
		Emit:   func(s browser.State) { a.emit(evBrowserState, s) },
		Show: func(agent string) {
			if !browser.IsApp(agent) { // an app's browser has no panel to show
				a.emit(evBrowserShow, map[string]string{"agent": agent})
			}
		},
		Attention: nativewin.Attention,
		Refuse:    a.refuseAddress,
		Deliver:   a.deliverDownload,
		Profiles:  func(p []browser.Profile) { a.emit(evBrowserProfiles, p) },
		Title:     a.browserTitle,
		Signed: func(agent, login, site string) {
			if !browser.IsApp(agent) {
				a.emit(evBrowserSigned, map[string]string{"agent": agent, "name": login, "site": site})
			}
		},
		ConsoleSignIn: func(ctx context.Context, account, region, destination string) (string, error) {
			return a.toolbox().ConsoleSignIn(ctx, account, region, destination)
		},
		AppAsk: a.appBrowserAsk,
	})
	return a.web
}

// browserOff says whether the member switched the browser off, or this
// computer has none.
func (a *App) browserOff() bool {
	return !browserSupported() || a.main.Settings().NoBrowser
}

// BrowserPlace puts the page of agent's browser over box of the page, in its
// CSS pixels; nil hides every page (the tab is not shown, or something of
// Spark's lies over it).
func (a *App) BrowserPlace(agent string, box *browser.Box) {
	if !browserSupported() {
		return
	}
	a.browsers().Place(agent, box)
}

// BrowserState is what the Browser tab shows of agent's browser.
func (a *App) BrowserState(agent string) browser.State {
	if !browserSupported() {
		return browser.State{Agent: agent}
	}
	return a.browsers().State(agent)
}

// BrowserNavigate opens an address the member typed in the tab.
func (a *App) BrowserNavigate(agent, address string) error {
	if a.browserOff() {
		return errors.New("the browser is switched off in Connectors")
	}
	if _, ok := a.data().Agent(agent); !ok {
		return errors.New("no assistant named " + agent)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	return a.browsers().Navigate(ctx, agent, address)
}

// BrowserGo goes back, forward, reloads or stops.
func (a *App) BrowserGo(agent, how string) error {
	if !browserSupported() {
		return nil
	}
	return a.browsers().Go(agent, how)
}

// BrowserHold takes the browser over for the member, or gives it back to the assistant.
func (a *App) BrowserHold(agent string, held bool) {
	if browserSupported() {
		a.browsers().Hold(agent, held)
	}
}

// BrowserAnswer is the member's answer to what the assistant would do: once, site or no.
func (a *App) BrowserAnswer(agent, id, choice string) {
	if browserSupported() {
		a.browsers().Answer(agent, id, choice)
	}
}

// BrowserDialog answers the question the page asked.
func (a *App) BrowserDialog(agent string, accept bool, text string) {
	if browserSupported() {
		a.browsers().AnswerDialog(agent, accept, text)
	}
}

// BrowserNewTab opens an empty tab beside the one in use, in the profile
// numbered profile ("" for the shared one), and shows it.
func (a *App) BrowserNewTab(agent, profile string) error {
	if a.browserOff() {
		return errors.New("the browser is switched off in Connectors")
	}
	if _, ok := a.data().Agent(agent); !ok {
		return errors.New("no assistant named " + agent)
	}
	return a.browsers().NewTab(agent, profile)
}

// BrowserPopOut puts agent's tab numbered id (0: the one in use) into a
// window of its own and brings it to the front.
func (a *App) BrowserPopOut(agent string, id int) error {
	if !browserSupported() {
		return nil
	}
	if a.browserOff() {
		return errors.New("the browser is switched off in Connectors")
	}
	return a.browsers().PopOut(agent, id)
}

// BrowserDock puts the tab's page back in the panel.
func (a *App) BrowserDock(agent string, id int) error {
	if !browserSupported() {
		return nil
	}
	return a.browsers().Dock(agent, id)
}

// BrowserRaise brings the tab's window to the front.
func (a *App) BrowserRaise(agent string, id int) error {
	if !browserSupported() {
		return nil
	}
	if a.browserOff() {
		return errors.New("the browser is switched off in Connectors")
	}
	return a.browsers().Raise(agent, id)
}

// BrowserTile lays agent's pages in windows of their own side by side.
func (a *App) BrowserTile(agent string) error {
	if !browserSupported() {
		return nil
	}
	if a.browserOff() {
		return errors.New("the browser is switched off in Connectors")
	}
	return a.browsers().Tile(agent)
}

// ---- profiles and saved sign-ins: kept on this computer alone ----

// BrowserProfiles are the named profiles; the shared one is not among them.
func (a *App) BrowserProfiles() []browser.Profile {
	return a.browsers().Profiles()
}

// BrowserAddProfile makes a named profile, empty.
func (a *App) BrowserAddProfile(name, color string) (browser.Profile, error) {
	return a.browsers().AddProfile(name, color)
}

// BrowserSaveProfile renames a profile, or gives it another colour.
func (a *App) BrowserSaveProfile(id, name, color string) error {
	return a.browsers().SaveProfile(id, name, color)
}

// BrowserClearProfile forgets what a profile kept; its tabs close.
func (a *App) BrowserClearProfile(id string) error {
	return a.browsers().ClearProfile(id)
}

// BrowserDeleteProfile removes a profile and what it kept; its tabs close.
func (a *App) BrowserDeleteProfile(id string) error {
	return a.browsers().DeleteProfile(id)
}

// BrowserLogins are the saved sign-ins, without their passwords.
func (a *App) BrowserLogins() ([]browser.Login, error) {
	return a.browsers().Logins()
}

// BrowserSaveLogin saves a sign-in, sealed on this computer.
func (a *App) BrowserSaveLogin(in browser.LoginInput) (browser.Login, error) {
	return a.browsers().SaveLogin(in)
}

// BrowserDeleteLogin removes a saved sign-in.
func (a *App) BrowserDeleteLogin(id string) error {
	return a.browsers().DeleteLogin(id)
}

// browserTitle is the title of a tab's window of its own, in the member's
// language: whether it waits for them, the page, the profile, the assistant.
func (a *App) browserTitle(agent, profile, page string, waiting bool) string {
	parts := []string{}
	if waiting {
		parts = append(parts, "⏳ "+a.words().browserWaiting)
	}
	if page = strings.TrimSpace(page); page != "" {
		parts = append(parts, page)
	}
	if profile != "" {
		parts = append(parts, profile)
	}
	if browser.IsApp(agent) {
		parts = append(parts, fmt.Sprintf(a.words().appWindow, a.appSessionName(agent)))
	} else {
		parts = append(parts, a.shownNameOf(agent))
	}
	return strings.Join(parts, " · ")
}

// BrowserSelectTab shows the tab numbered id; the assistant's commands act on it.
func (a *App) BrowserSelectTab(agent string, id int) error {
	if !browserSupported() {
		return nil
	}
	return a.browsers().SelectTab(agent, id)
}

// BrowserCloseTab closes the tab numbered id; the last one closes the browser.
func (a *App) BrowserCloseTab(agent string, id int) error {
	if !browserSupported() {
		return nil
	}
	return a.browsers().CloseTab(agent, id)
}

// BrowserClose closes agent's browser, every tab of it.
func (a *App) BrowserClose(agent string) {
	if browserSupported() {
		a.browsers().Close(agent)
	}
}

// BrowserOutside opens the page in the member's own browser.
func (a *App) BrowserOutside(agent string) {
	if address := a.BrowserState(agent).URL; address != "" {
		openExternal(a.ctx, address)
	}
}

// BrowserClear closes every page and forgets the browser's sign-ins, cookies
// and what pages stored.
func (a *App) BrowserClear() error {
	if !browserSupported() {
		return nil
	}
	return a.browsers().Clear()
}

// browserSwitched brings the assistants' commands in line with the switch,
// and closes the pages when it was switched off.
func (a *App) browserSwitched(off bool) {
	if off && browserSupported() {
		a.browsers().CloseAll()
	}
	a.mu.Lock()
	hubs := make([]interface{ RefreshTools() }, 0, len(a.hubs))
	for _, h := range a.hubs {
		hubs = append(hubs, h)
	}
	a.mu.Unlock()
	for _, h := range hubs {
		h.RefreshTools()
	}
}

// refuseAddress keeps the browser away from Spark's own servers on this
// computer: they are Spark's way to its pages and windows, not the assistant's.
func (a *App) refuseAddress(u *url.URL) string {
	host := strings.Trim(u.Hostname(), "[]")
	loopback := host == "localhost" || strings.HasSuffix(host, ".localhost")
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		loopback = true
	}
	if !loopback {
		return ""
	}
	port := u.Port()
	if port == "" {
		return ""
	}
	var own []string
	a.appsMu.Lock()
	if a.apps != nil {
		own = append(own, a.apps.server.Host())
	}
	a.appsMu.Unlock()
	if b := a.bridge.Load(); b != nil {
		own = append(own, b.Host())
	}
	for _, at := range own {
		if _, p, err := net.SplitHostPort(at); err == nil && p == port {
			return "that address is Spark's own, not a page"
		}
	}
	return ""
}

// deliverDownload puts a finished download into the assistant's project, in
// its downloads folder, never through a link the sandbox left on the way.
func (a *App) deliverDownload(agent, name, file string) (string, error) {
	if browser.IsApp(agent) {
		return a.deliverAppDownload(agent, name, file)
	}
	info, ok := a.data().Agent(agent)
	if !ok {
		return "", errors.New("the assistant is gone")
	}
	dir := filepath.Join(info.Workspace, "downloads")
	if err := attach.MakeDir(info.Workspace, dir); err != nil {
		return "", err
	}
	in, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer in.Close()
	saved, err := attach.Write(dir, name, in)
	if err != nil {
		return "", err
	}
	return "/workspace/downloads/" + saved, nil
}

// ---- efp browser ----

// browserBuiltin is efp browser for an assistant.
func (a *App) browserBuiltin(agent string) hosttools.Builtin {
	return hosttools.Builtin{
		Command: hosttools.Command{
			Name: "browser", ViaEntry: true,
			About: "use the web browser in the panel beside the conversation, on the member's computer: open pages in tabs, read them, " +
				"click and type, take pictures; what is signed in there is shared with the member and their other assistants " +
				"unless a profile of its own is named (`efp browser --help`)",
		},
		Off: a.browserOff,
		Run: func(ctx context.Context, call hosttools.BuiltinCall) int {
			if _, ok := a.data().Agent(agent); !ok {
				_, _ = call.Stderr.Write([]byte("efp browser: the assistant is gone\n"))
				return 1
			}
			save := func(name string, png []byte) (string, error) { return call.SaveShot(name, "browser-", png) }
			out, err := a.browsers().Command(ctx, agent, call.Args, save)
			if out != "" {
				if !strings.HasSuffix(out, "\n") {
					out += "\n"
				}
				_, _ = call.Stdout.Write([]byte(out))
			}
			if err != nil {
				sub := ""
				if len(call.Args) > 0 {
					sub = " " + call.Args[0]
				}
				_, _ = call.Stderr.Write([]byte("efp browser" + sub + ": " + err.Error() + "\n"))
				return 1
			}
			return 0
		},
	}
}
