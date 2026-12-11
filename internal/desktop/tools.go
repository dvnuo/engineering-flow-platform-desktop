package desktop

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"engineering-flow-platform-spark/internal/demo/fakegithub"
	"engineering-flow-platform-spark/internal/demo/fakeportal"
	"engineering-flow-platform-spark/internal/demo/mocktool"
	"engineering-flow-platform-spark/internal/hosttools"
	"engineering-flow-platform-spark/internal/portalapi"
	"engineering-flow-platform-spark/internal/sysproxy"
)

// PortalURL is the EFP Portal this build talks to until the member names
// another in Settings: main.PortalURL, which the pipeline sets, handed over
// by Main.
var PortalURL = ""

// mockToolEnv makes this executable answer as the tool it names; the demo
// mode has no real tools to run.
const mockToolEnv = "EFP_DESKTOP_MOCKTOOL"

// evTools carries a hosttools.Status to the UI.
const evTools = "tools:status"

// portalAddress is the Portal in use: the member's own choice, else the build's.
func (a *App) portalAddress() string {
	if set := a.main.Settings().PortalURL; set != "" {
		return set
	}
	address, _ := portalapi.Normalize(PortalURL)
	return address
}

// toolsChanged writes every connected assistant's note again: the tools it
// can run changed, or who is signed in. A tool that was still being fetched
// when an assistant connected reaches it this way.
func (a *App) toolsChanged() {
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

// toolbox is the member's connectors and tools. The demo mode has its own,
// kept apart from the real one and fed by a stand-in Portal inside the app.
func (a *App) toolbox() *hosttools.Manager {
	a.mu.Lock()
	if a.tools != nil {
		defer a.mu.Unlock()
		return a.tools
	}
	s := a.main.Settings()
	m := &hosttools.Manager{
		Lang: func() string { return a.main.Settings().Language },
		Emit: func(st hosttools.Status) {
			a.emit(evTools, st)
			a.noteOutdated(st)
		},
		Changed: a.toolsChanged,
		HTTP:    portalClient(),
	}
	if s.Demo {
		self, _ := os.Executable()
		m.DataDir, m.BinDir = a.demoDir(), filepath.Join(a.demoDir(), "tools-bin")
		m.Stand = self
		m.StandEnv = func(tool string) []string {
			env := []string{mockToolEnv + "=" + tool}
			// mobile-auto's environment starts afresh (hosttools/mobileauto.go):
			// the tests' switch of its stand-in is handed on here.
			if value := os.Getenv(mocktool.MobileFailEnv); value != "" {
				env = append(env, mocktool.MobileFailEnv+"="+value)
			}
			return env
		}
		// Nobody has to press Allow in the demo: the stand-in Portal answers
		// the approval page itself, so the app fetches it in place of a browser.
		m.OpenBrowser = func(address string) error {
			go func() {
				if resp, err := http.Get(address); err == nil {
					_ = resp.Body.Close()
				}
			}()
			return nil
		}
		m.Open(a.demoPortal())
	} else {
		local, err := os.UserCacheDir() // %LocalAppData%: programs do not belong in the roaming profile
		if err != nil {
			local = a.main.Dir()
		}
		m.DataDir, m.BinDir = a.main.Dir(), filepath.Join(local, "Spark", "tools")
		m.Ran = a.recordRun
		m.OpenBrowser = func(address string) error {
			runtime.BrowserOpenURL(a.ctx, address)
			return nil
		}
		m.Open(a.portalAddress())
	}
	m.Appium = a.newAppium(m.DataDir, s.Demo)
	a.tools = m
	a.mu.Unlock()
	go func() { _ = m.Refresh(context.Background()) }()
	return m
}

// named puts the app's name and version on every request, which is how the
// Portal knows a build that is too old for it.
type named struct{ next http.RoundTripper }

func (n named) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set("User-Agent", "Spark/"+Version)
	return n.next.RoundTrip(req)
}

// portalClient is how the app talks to the Portal. Downloads can be long, so
// the client itself sets no time limit; each request carries its own. It
// follows the system's proxy whatever the member chose for the connectors.
func portalClient() *http.Client {
	return clientVia(sysproxy.ForRequest, nil)
}

// connectorClient is how the app reaches a connector's system itself (app
// publishing, to the member's GitHub): through the connectors' proxy, the
// way the connector's tool would, trusting the authorities its Test trusts,
// for the address and for an https:// proxy alike.
func connectorClient(m *hosttools.Manager) *http.Client {
	return clientVia(m.ProxyFor, m.Trusted())
}

// clientVia is a client through proxy; roots are the authorities it trusts,
// nil for this computer's.
func clientVia(proxy func(*http.Request) (*url.URL, error), roots *x509.CertPool) *http.Client {
	var config *tls.Config
	if roots != nil {
		config = &tls.Config{RootCAs: roots}
	}
	return &http.Client{Transport: named{&http.Transport{
		Proxy:                 proxy,
		TLSClientConfig:       config,
		DialContext:           (&net.Dialer{Timeout: 20 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout:   20 * time.Second,
		ResponseHeaderTimeout: 60 * time.Second,
		IdleConnTimeout:       90 * time.Second,
	}}}
}

// demoPortal starts the stand-in Portal and returns its address.
func (a *App) demoPortal() string {
	if a.demoPortalURL != "" {
		return a.demoPortalURL
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return ""
	}
	portal := fakeportal.New()
	portal.Keep = true // a sign-in from an earlier run of the demo still counts
	portal.Pace = 70 * time.Millisecond
	// The GitHub the demo publishes apps to, under the same address: its
	// token is the demo's GitHub connector's.
	github := fakegithub.New("made-up-github-token")
	github.Login = "demo-member"
	portal.UseGitHub(github)
	mux := http.NewServeMux()
	mux.Handle("/github-api/", http.StripPrefix("/github-api", github.API()))
	mux.Handle("/", portal)
	go func() { _ = http.Serve(listener, mux) }()
	a.demoPortalURL = "http://" + listener.Addr().String()
	a.demoGitHubAPI = a.demoPortalURL + "/github-api"
	return a.demoPortalURL
}

// resetTools drops the toolbox, so that the next use builds it for the
// settings as they are now.
func (a *App) resetTools() {
	a.mu.Lock()
	m := a.tools
	a.tools = nil
	a.mu.Unlock()
	// The recording core lets go of its devices through Appium: it ends first.
	a.stopMobile()
	if m != nil {
		m.Close()
		if m.Appium != nil {
			m.Appium.Stop()
		}
	}
}

// watchTools looks at the Portal now and then, so that a change made there
// (new credentials, a rebuilt tool, a sign-in that was ended) arrives without
// the member doing anything.
func (a *App) watchTools(ctx context.Context) {
	tick := time.NewTicker(15 * time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			_ = a.toolbox().Refresh(ctx)
		}
	}
}

// ToolsStatus reports the Portal sign-in and the connectors.
func (a *App) ToolsStatus() hosttools.Status { return a.toolbox().Status() }

// RefreshTools asks the Portal again.
func (a *App) RefreshTools() (hosttools.Status, error) {
	m := a.toolbox()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	err := m.Refresh(ctx)
	return m.Status(), err
}

// ConnectorForm reads a connector's settings from the Portal as a form for
// the page to draw (the Portal's DESKTOP_CONTRACT.md, section 13).
func (a *App) ConnectorForm(id string) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	return a.toolbox().Portal().ConnectorForm(ctx, id)
}

// SaveConnector stores a connector's form on the Portal as the member's own
// settings, the way the Portal's Connectors page does.
func (a *App) SaveConnector(id string, body map[string]any) (portalapi.ConnectorSaved, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	return a.toolbox().SaveConnector(ctx, id, body)
}

// SetConnectorMode makes a connector follow the member's group's Default
// connectors ("system") or the member's own ("custom").
func (a *App) SetConnectorMode(id, mode string) (portalapi.ConnectorSaved, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	return a.toolbox().SetConnectorMode(ctx, id, mode)
}

// TestConnectorCard tries a connector on this computer, with the connector's
// own tool and the settings last saved: the card of that name, or with "" a
// connector that is one sign-in.
func (a *App) TestConnectorCard(id, name string) (hosttools.CardTest, error) {
	ctx, cancel := context.WithTimeout(context.Background(), hosttools.TestTime()+30*time.Second)
	defer cancel()
	return a.toolbox().TestCard(ctx, id, name)
}

// ConnectorProxy is how the connectors' tools reach their systems from this
// computer, as the member chose it (never its password).
func (a *App) ConnectorProxy() hosttools.ProxyView {
	return a.toolbox().ProxyView()
}

// SaveConnectorProxy keeps the member's choice on this computer; the next
// tool run follows it.
func (a *App) SaveConnectorProxy(in hosttools.ProxyInput) (hosttools.ProxyView, error) {
	return a.toolbox().SaveProxy(in)
}

// TestConnectorProxy reaches an address the way a connector's tool would with
// the setting as the form has it, saved or not.
func (a *App) TestConnectorProxy(in hosttools.ProxyInput, address string) (hosttools.ProxyTest, error) {
	return a.toolbox().TestProxy(context.Background(), in, address)
}

// PortalSignIn opens the Portal's approval page in the browser and waits for
// the member to answer there.
func (a *App) PortalSignIn() (hosttools.Status, error) {
	m := a.toolbox()
	err := m.SignIn()
	return m.Status(), err
}

// PortalCancelSignIn stops waiting for the browser.
func (a *App) PortalCancelSignIn() hosttools.Status {
	m := a.toolbox()
	m.CancelSignIn()
	return m.Status()
}

// PortalSignOut ends the sign-in on this PC and on the Portal.
func (a *App) PortalSignOut() hosttools.Status {
	m := a.toolbox()
	m.SignOut()
	return m.Status()
}

// SetToolConnector is a connector's switch. Switching on fetches its tools.
func (a *App) SetToolConnector(id string, on bool) (hosttools.Status, error) {
	m := a.toolbox()
	err := m.SetEnabled(id, on)
	return m.Status(), err
}
