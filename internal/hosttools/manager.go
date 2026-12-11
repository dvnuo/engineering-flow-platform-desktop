package hosttools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"engineering-flow-platform-spark/internal/localdevices"
	"engineering-flow-platform-spark/internal/portalapi"
	"engineering-flow-platform-spark/internal/secret"
)

// States of a connector, as the UI shows them.
const (
	ConnUnavailable = "unavailable" // the Portal offers no tools for it
	ConnNotSetUp    = "not_set_up"  // the Portal holds no credentials for it
	ConnOff         = "off"
	ConnDownloading = "downloading"
	ConnFailed      = "failed" // the download failed
	ConnReady       = "ready"
)

// viaEntry lists the tools that are reached as `efp <name>` only: the
// sandbox's own rules stop a command of that name before it runs.
var viaEntry = map[string]bool{"aws": true}

// Status is everything the UI shows about the Portal and the tools.
type Status struct {
	Portal      string            `json:"portal"`
	SignedIn    bool              `json:"signedIn"`
	SigningIn   bool              `json:"signingIn"`
	User        string            `json:"user"`
	Error       string            `json:"error"`       // why the last look at the Portal failed
	Outdated    bool              `json:"outdated"`    // the Portal no longer answers this version of the app
	Checked     int64             `json:"checked"`     // when it last succeeded, in Unix seconds
	SettingsURL string            `json:"settingsUrl"` // where connectors are set up
	Connectors  []ConnectorStatus `json:"connectors"`
	// AssistantTypes are the presets of instructions and skills the Portal
	// offers for a new agent.
	AssistantTypes []AssistantType `json:"assistantTypes"`
}

// ConnectorStatus is one connector's row.
type ConnectorStatus struct {
	ID       string       `json:"id"`
	Title    string       `json:"title"`
	About    string       `json:"about"`
	Source   string       `json:"source"`
	On       bool         `json:"on"`
	State    string       `json:"state"`
	Progress float64      `json:"progress"` // 0 to 1 while downloading
	Error    string       `json:"error"`
	Size     int64        `json:"size"` // what switching it on downloads, in bytes
	Tools    []ToolStatus `json:"tools"`
	// LocalDevices says the connector's settings switch on the phones of this
	// computer (mobile-auto's local_devices).
	LocalDevices bool `json:"localDevices"`
	// Test says how its settings are tried on this computer: "" not at all,
	// "whole" as one sign-in, else the name of its form's cards, each tried
	// by its own name (cardtest.go).
	Test string `json:"test"`
}

// ToolStatus is one tool of a connector.
type ToolStatus struct {
	Name      string `json:"name"`
	Command   string `json:"command"` // what the agent types; empty for a helper
	About     string `json:"about"`
	Size      int64  `json:"size"`
	Installed bool   `json:"installed"`
}

// Manager knows the member's connectors and tools: it signs in to the Portal,
// keeps what the Portal says, downloads the tools of the connectors the member
// switches on, and tells the runner how to start one.
type Manager struct {
	DataDir string // settings, sealed copies, tool configuration, the log
	BinDir  string // the downloaded tools

	Lang        func() string          // the app's language, for the page the browser shows
	OpenBrowser func(url string) error // shows the Portal's approval page
	Emit        func(Status)           // something the UI shows changed
	Changed     func()                 // the commands an agent can run changed
	HTTP        *http.Client
	// Ran, when set, hears of every tool run that Log records, an agent's or
	// an app's; it should return quickly.
	Ran func(Record)

	// Stand, when set, is run in place of every tool, with StandEnv added to
	// its environment: the demo mode has no real tools to run.
	Stand    string
	StandEnv func(tool string) []string

	// Appium, when set, is the member's Appium that Spark runs for the phones
	// of this computer (localdevices.go).
	Appium *localdevices.Appium

	mu        sync.Mutex
	sess      portalapi.Session
	portal    string
	profile   *Profile
	on        map[string]bool
	paths     map[string]string  // tool -> its program on disk
	jobs      map[string]*job    // connector -> its download
	failed    map[string]string  // connector -> why its download failed
	helpers   map[string]*holder // connector -> what its tool left running (mobile-auto)
	signIns   *signIns           // the AWS sign-ins made with the connector's settings as they are (signin.go)
	problem   string
	outdated  bool // the Portal refused this version of the app; the tools wait for the update
	checked   time.Time
	signingIn context.CancelFunc
	logMu     sync.Mutex
	kitMu     sync.Mutex // one assistant type's files are fetched at a time

	// proxy is how the tools reach their systems, as the member chose it
	// (proxy.go); proxyProblem says why what was kept could not be read whole.
	proxy        proxySetting
	proxyProblem string

	// bundle is the file of certificate authorities every tool gets as
	// AWS_CA_BUNDLE (certs.go); empty for none. certMu lets one refresh of it
	// run at a time, certGen numbers them (only the newest may change the
	// file), certCtx ends them when the app closes, and certRuns is what
	// Close waits for.
	bundle   string
	certMu   sync.Mutex
	certGen  uint64
	certCtx  context.Context
	certStop context.CancelFunc
	certRuns sync.WaitGroup
}

type job struct {
	total  int64
	done   map[string]int64 // tool -> bytes that have arrived
	cancel context.CancelFunc
}

func (m *Manager) client() *http.Client {
	if m.HTTP != nil {
		return m.HTTP
	}
	return http.DefaultClient
}

// Portal is a client of the EFP Portal with the sign-in as it stands. A call
// of it that hears the sign-in has ended, or that this Spark is too old for
// the Portal, tells ended.
func (m *Manager) Portal() portalapi.Client {
	m.mu.Lock()
	s := m.sess
	m.mu.Unlock()
	c := m.portalFor(s)
	c.Ended = m.ended
	return c
}

// ended has Refresh ask again, which is where the app takes note of a
// sign-in that has ended or of a Spark too old for the Portal.
func (m *Manager) ended(ctx context.Context) { _ = m.Refresh(ctx) }

// portalFor is a client of the EFP Portal with the given sign-in, one that
// tells nobody of the sign-in's end.
func (m *Manager) portalFor(s portalapi.Session) portalapi.Client {
	return portalapi.Client{Session: s, HTTP: m.client(), Lang: m.Lang}
}

func (m *Manager) dir(parts ...string) string {
	return filepath.Join(append([]string{m.DataDir, "tools"}, parts...)...)
}

// Open loads what an earlier run left: the sign-in, the Portal's last answer
// and the switches. Nothing is fetched; Refresh does that.
func (m *Manager) Open(portal string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.on, m.paths, m.jobs, m.failed = map[string]bool{}, map[string]string{}, map[string]*job{}, map[string]string{}
	m.portal = portal
	m.certCtx, m.certStop = context.WithCancel(context.Background())
	m.bundle = ""
	// No gh or inspect-image runs, nor apps' questions, yet: a folder there is
	// what a run the app's end cut short left behind.
	_ = os.RemoveAll(m.ghRuns())
	_ = os.RemoveAll(m.inspectImageRuns())
	_ = os.RemoveAll(m.dir("ask"))
	// The proxy belongs to this computer, not to the sign-in: signing out keeps it.
	m.loadProxyLocked()

	var state struct {
		On []string `json:"on"`
	}
	if data, err := os.ReadFile(m.dir("state.json")); err == nil && json.Unmarshal(data, &state) == nil {
		for _, id := range state.On {
			m.on[id] = true
		}
	}
	var s portalapi.Session
	if m.unsealInto("session.bin", &s) && s.Portal == portal && s.Token != "" {
		m.sess = s
		var p Profile
		if m.unsealInto("profile.bin", &p) {
			m.profile = &p
			// The file the last run made serves until the next refresh.
			if p.Certificates != nil {
				m.bundle = latestBundle(m.dir("certs"))
			}
		}
	}
	m.applyLocked()
}

func (m *Manager) unsealInto(name string, out any) bool {
	data, err := os.ReadFile(m.dir(name))
	if err != nil {
		return false
	}
	plain, err := secret.Unseal(data)
	if err != nil {
		return false // sealed by another account of this computer, or damaged: as good as absent
	}
	return json.Unmarshal(plain, out) == nil
}

func (m *Manager) sealFrom(name string, value any) {
	plain, err := json.Marshal(value)
	if err != nil {
		return
	}
	sealed, err := secret.Seal(plain)
	if err != nil {
		return
	}
	_ = os.MkdirAll(m.dir(), 0o700)
	_ = writeFile(m.dir(name), sealed, 0o600)
}

// writeFile replaces a file in one step, so that a reader never sees half of it.
func writeFile(path string, data []byte, mode os.FileMode) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	_ = os.Chmod(path, 0o644) // a read-only file cannot be replaced on Windows
	return os.Rename(tmp, path)
}

func (m *Manager) saveSwitchesLocked() {
	var on []string
	for id, yes := range m.on {
		if yes {
			on = append(on, id)
		}
	}
	sort.Strings(on)
	data, _ := json.MarshalIndent(map[string]any{"on": on}, "", "  ")
	_ = os.MkdirAll(m.dir(), 0o700)
	_ = writeFile(m.dir("state.json"), data, 0o600)
}

// SetPortal changes the Portal the app talks to. A sign-in belongs to one
// Portal, so changing the address ends it.
func (m *Manager) SetPortal(portal string) {
	m.mu.Lock()
	if portal == m.portal {
		m.mu.Unlock()
		return
	}
	m.portal = portal
	m.forgetLocked()
	m.mu.Unlock()
	m.notify(true)
}

// forgetLocked drops the sign-in and everything that came with it. The
// downloaded tools stay: they hold no credentials and are checked again
// against the Portal's checksums before they are used.
func (m *Manager) forgetLocked() {
	if m.signingIn != nil {
		m.signingIn()
		m.signingIn = nil
	}
	for _, j := range m.jobs {
		j.cancel()
	}
	m.sess, m.profile, m.problem, m.checked = portalapi.Session{}, nil, "", time.Time{}
	m.outdated = false
	m.jobs, m.failed = map[string]*job{}, map[string]string{}
	_ = os.Remove(m.dir("session.bin"))
	_ = os.Remove(m.dir("profile.bin"))
	m.stopCertificatesLocked()
	m.applyLocked()
}

// SignIn sends the member to the Portal to approve this machine, and waits
// for that. It returns when signed in, refused, or cancelled.
func (m *Manager) SignIn() error {
	m.mu.Lock()
	portal := m.portal
	if portal == "" {
		m.mu.Unlock()
		return errors.New("no EFP Portal address is set. Enter it in Settings first")
	}
	if m.signingIn != nil {
		m.signingIn() // a second click starts over
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.signingIn = cancel
	lang := "en"
	if m.Lang != nil {
		lang = m.Lang()
	}
	m.mu.Unlock()
	m.notify(false)

	s, err := portalapi.SignIn(ctx, m.client(), portal, lang, m.OpenBrowser)

	m.mu.Lock()
	current := ctx.Err() == nil
	if current {
		m.signingIn = nil
	}
	cancel()
	if err != nil || !current || m.portal != portal {
		m.mu.Unlock()
		m.notify(false)
		if err == nil {
			err = context.Canceled
		}
		return err
	}
	m.sess, m.problem = s, ""
	m.sealFrom("session.bin", s)
	m.mu.Unlock()
	m.notify(false)
	return m.Refresh(context.Background())
}

// CancelSignIn stops waiting for the browser.
func (m *Manager) CancelSignIn() {
	m.mu.Lock()
	if m.signingIn != nil {
		m.signingIn()
		m.signingIn = nil
	}
	m.mu.Unlock()
	m.notify(false)
}

// SignOut ends the sign-in here and on the Portal.
func (m *Manager) SignOut() {
	m.mu.Lock()
	s := m.sess
	m.forgetLocked()
	m.mu.Unlock()
	m.notify(true)
	m.portalFor(s).SignOut(context.Background())
}

// Refresh asks the Portal for the member's connectors and the tools on offer,
// and fetches the tools of the connectors that are switched on.
func (m *Manager) Refresh(ctx context.Context) error {
	m.mu.Lock()
	s := m.sess
	m.mu.Unlock()
	if s.Token == "" {
		return nil
	}
	var p Profile
	err := m.portalFor(s).Profile(ctx, &p)

	m.mu.Lock()
	if m.sess != s { // signed out, or the Portal changed, while asking
		m.mu.Unlock()
		return nil
	}
	if errors.Is(err, portalapi.ErrSignedOut) {
		m.forgetLocked()
		m.problem = "The sign-in to the EFP Portal has ended. Sign in again."
		m.mu.Unlock()
		m.notify(true)
		return err
	}
	if errors.Is(err, portalapi.ErrTooOld) {
		// The sign-in is kept, for the updated app; until then no tool runs:
		// a Portal sets a minimum when an older app must not go on.
		changed := !m.outdated
		m.outdated, m.problem = true, err.Error()
		m.mu.Unlock()
		m.notify(changed)
		return err
	}
	if err != nil {
		m.problem = err.Error() // what was known before stays in use
		m.mu.Unlock()
		m.notify(false)
		return err
	}
	m.profile, m.problem, m.checked = &p, "", time.Now()
	m.outdated = false
	m.sealFrom("profile.bin", &p)
	m.applyLocked()
	m.startCertificatesLocked(s, p.Certificates)
	var fetch []string
	for _, c := range p.Connectors {
		if m.on[c.ID] && c.Configured && m.missingLocked(c) > 0 && m.jobs[c.ID] == nil {
			fetch = append(fetch, c.ID)
		}
	}
	m.mu.Unlock()
	for _, id := range fetch {
		m.download(id)
	}
	m.notify(true)
	return nil
}

func (m *Manager) tool(name string) (Tool, bool) {
	if m.profile == nil {
		return Tool{}, false
	}
	for _, t := range m.profile.Tools {
		if t.Name == name {
			return t, true
		}
	}
	return Tool{}, false
}

func (m *Manager) connector(id string) (Connector, bool) {
	if m.profile == nil {
		return Connector{}, false
	}
	for _, c := range m.profile.Connectors {
		if c.ID == id {
			return c, true
		}
	}
	return Connector{}, false
}

// offered lists the tools of a connector that the Portal has for download.
func (m *Manager) offered(c Connector) []Tool {
	var list []Tool
	for _, name := range c.Tools {
		if t, ok := m.tool(name); ok {
			list = append(list, t)
		}
	}
	return list
}

// missingLocked is how many bytes switching a connector on still has to fetch.
func (m *Manager) missingLocked(c Connector) int64 {
	var bytes int64
	for _, t := range m.offered(c) {
		if _, ok := installedPath(m.BinDir, t); !ok {
			bytes += t.Size
		}
	}
	return bytes
}

// applyLocked brings the machine in line with what is known: which programs
// are on disk, and the configuration files of the connectors that are on.
func (m *Manager) applyLocked() {
	m.paths = map[string]string{}
	keep := map[string]bool{}
	if m.profile != nil {
		for _, c := range m.profile.Connectors {
			for _, t := range m.offered(c) {
				if path, ok := installedPath(m.BinDir, t); ok {
					m.paths[t.Name] = path
				} else if path, ok := anyInstalled(m.BinDir, t); ok {
					m.paths[t.Name] = path
				}
			}
			if !m.on[c.ID] || !c.Configured || !c.hasConfig() || !safeName(c.ID) {
				continue
			}
			name := c.ID + ".yaml" // JSON, which the tools' YAML reader takes as it is
			keep[name] = true
			path := m.dir("config", name)
			if old, err := os.ReadFile(path); err == nil && string(old) == string(c.Config) {
				continue
			}
			// What the tools wrote down goes with the settings it was made with,
			// and so does what they left running.
			m.endHelpersLocked(c.ID)
			_ = os.RemoveAll(m.stateDir(c.ID))
			_ = os.MkdirAll(m.dir("config"), 0o700)
			// Read-only: a tool asked to "log in" would otherwise write the
			// credentials it was handed into this file.
			if writeFile(path, c.Config, 0o600) == nil {
				_ = os.Chmod(path, 0o400)
			}
		}
	}
	if old, err := os.ReadDir(m.dir("config")); err == nil {
		for _, e := range old {
			if !keep[e.Name()] {
				path := m.dir("config", e.Name())
				_ = os.Chmod(path, 0o644)
				_ = os.Remove(path)
				if id := strings.TrimSuffix(e.Name(), ".yaml"); safeName(id) {
					m.endHelpersLocked(id)
					_ = os.RemoveAll(m.stateDir(id))
				}
			}
		}
	}
	if m.Appium != nil && !m.localDevicesWantedLocked() {
		m.Appium.Stop()
	}
}

// SetEnabled is the connector's switch. Switching on fetches the connector's
// tools when they are not on this machine yet; the call returns at once and
// the download goes on in the background.
func (m *Manager) SetEnabled(id string, on bool) error {
	m.mu.Lock()
	c, ok := m.connector(id)
	switch {
	case m.sess.Token == "":
		m.mu.Unlock()
		return errors.New("sign in to the EFP Portal first")
	case !ok:
		m.mu.Unlock()
		return fmt.Errorf("the EFP Portal lists no connector %q", id)
	case on && !c.Configured:
		m.mu.Unlock()
		return fmt.Errorf("%s is not set up on the EFP Portal yet", c.Title)
	case on && len(m.offered(c)) == 0:
		m.mu.Unlock()
		return fmt.Errorf("the EFP Portal offers no tools for %s yet", c.Title)
	}
	m.on[id] = on
	delete(m.failed, id)
	if !on {
		if j := m.jobs[id]; j != nil {
			j.cancel()
			delete(m.jobs, id)
		}
	}
	m.saveSwitchesLocked()
	m.applyLocked()
	fetch := on && m.missingLocked(c) > 0 && m.jobs[id] == nil
	m.mu.Unlock()
	if fetch {
		m.download(id)
	}
	m.notify(true)
	return nil
}

// download fetches the tools a connector lacks, in the background.
func (m *Manager) download(id string) {
	m.mu.Lock()
	c, ok := m.connector(id)
	if !ok || m.jobs[id] != nil {
		m.mu.Unlock()
		return
	}
	s := m.sess
	var need []Tool
	j := &job{done: map[string]int64{}}
	for _, t := range m.offered(c) {
		if _, ok := installedPath(m.BinDir, t); !ok {
			need = append(need, t)
			j.total += t.Size
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	j.cancel = cancel
	m.jobs[id] = j
	delete(m.failed, id)
	m.mu.Unlock()
	m.notify(false)

	go func() {
		defer cancel()
		portal := m.portalFor(s)
		request := func(ctx context.Context, url string) (*http.Request, error) {
			return portal.Request(ctx, http.MethodGet, url, nil)
		}
		var failure error
		lastShown := time.Now()
		for _, t := range need {
			name := t.Name
			_, err := install(ctx, m.client(), request, m.BinDir, t, func(done int64) {
				m.mu.Lock()
				j.done[name] = done
				show := time.Since(lastShown) > 200*time.Millisecond
				if show {
					lastShown = time.Now()
				}
				m.mu.Unlock()
				if show {
					m.notify(false)
				}
			})
			if err != nil {
				failure = err
				break
			}
		}
		m.mu.Lock()
		if m.jobs[id] != j { // switched off, or signed out, meanwhile
			m.mu.Unlock()
			return
		}
		delete(m.jobs, id)
		if failure != nil {
			m.failed[id] = failure.Error()
		}
		m.applyLocked()
		m.mu.Unlock()
		m.notify(true)
	}()
}

// notify tells the UI, and when commands changed, the connected agents.
func (m *Manager) notify(commands bool) {
	if m.Emit != nil {
		m.Emit(m.Status())
	}
	if commands && m.Changed != nil {
		m.Changed()
	}
}

// Status is the current state, for the UI.
func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := Status{Portal: m.portal, SignedIn: m.sess.Token != "", SigningIn: m.signingIn != nil, User: m.sess.User,
		Error: m.problem, Outdated: m.outdated, Connectors: []ConnectorStatus{}, AssistantTypes: m.assistantTypesLocked()}
	if !m.checked.IsZero() {
		st.Checked = m.checked.Unix()
	}
	if m.profile == nil {
		return st
	}
	if m.profile.User.Name != "" {
		st.User = m.profile.User.Name
	}
	st.SettingsURL = m.profile.SettingsURL
	if strings.HasPrefix(st.SettingsURL, "/") {
		st.SettingsURL = m.portal + st.SettingsURL
	}
	for _, c := range m.profile.Connectors {
		row := ConnectorStatus{ID: c.ID, Title: c.Title, About: c.About, Source: c.Source, On: m.on[c.ID], Tools: []ToolStatus{},
			LocalDevices: c.hasLocalDevices()}
		offered := m.offered(c)
		whole := len(offered) > 0
		for _, t := range offered {
			if t.Name == connectorTests[c.ID].tool && !t.Hidden {
				row.Test = c.test()
			}
			_, installed := installedPath(m.BinDir, t)
			whole = whole && installed
			command := t.Name
			switch {
			case t.Hidden:
				command = ""
			case viaEntry[t.Name]:
				command = Entry + " " + t.Name
			}
			row.Tools = append(row.Tools, ToolStatus{Name: t.Name, Command: command, About: t.About, Size: t.Size, Installed: installed})
			if !installed {
				row.Size += t.Size
			}
		}
		switch j := m.jobs[c.ID]; {
		case len(offered) == 0:
			row.State, row.On = ConnUnavailable, false
		case !c.Configured:
			row.State, row.On = ConnNotSetUp, false
		case !row.On:
			row.State = ConnOff
		case j != nil:
			row.State = ConnDownloading
			var done int64
			for _, n := range j.done {
				done += n
			}
			if j.total > 0 {
				row.Progress = min(1, float64(done)/float64(j.total))
			}
		case m.failed[c.ID] != "":
			row.State, row.Error = ConnFailed, m.failed[c.ID]
		case whole:
			row.State = ConnReady
		default:
			row.State = ConnFailed
			row.Error = "The tools are not on this PC. Switch the connector off and on to fetch them."
		}
		st.Connectors = append(st.Connectors, row)
	}
	return st
}

func (c Connector) hasConfig() bool {
	return len(c.Config) > 0 && string(c.Config) != "null"
}

// usable says whether a connector's tools may run right now.
func (m *Manager) usableLocked(c Connector) bool {
	return m.sess.Token != "" && !m.outdated && m.on[c.ID] && c.Configured
}

// Commands lists what a connected agent can run.
func (m *Manager) Commands() []Command {
	m.mu.Lock()
	defer m.mu.Unlock()
	var list []Command
	if m.profile == nil {
		return list
	}
	for _, c := range m.profile.Connectors {
		if !m.usableLocked(c) {
			continue
		}
		for _, t := range m.offered(c) {
			if t.Hidden || m.paths[t.Name] == "" {
				continue
			}
			list = append(list, Command{Name: t.Name, ViaEntry: viaEntry[t.Name], About: t.About})
		}
	}
	return list
}

// Lookup says how to start a tool, or why it cannot be started. The reason is
// read by the agent, so it names what the member can do.
func (m *Manager) Lookup(tool string) (Launch, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.sess.Token == "" {
		return Launch{}, errors.New("Spark is not signed in to the EFP Portal. The member can sign in under Connectors in Spark")
	}
	if m.outdated {
		return Launch{}, errors.New("this version of Spark is too old for the EFP Portal, so its tools are paused. The member can update Spark: it shows how")
	}
	if m.profile == nil {
		return Launch{}, errors.New("Spark has not heard from the EFP Portal yet. Try again in a moment")
	}
	for _, c := range m.profile.Connectors {
		for _, t := range m.offered(c) {
			if t.Name != tool {
				continue
			}
			switch {
			case !c.Configured:
				return Launch{}, fmt.Errorf("%s is not set up: the %s connector has no credentials on the EFP Portal. The member can add them there", tool, c.Title)
			case !m.on[c.ID]:
				return Launch{}, fmt.Errorf("%s is switched off. The member can switch the %s connector on in Spark, under Connectors", tool, c.Title)
			case m.paths[tool] == "" && m.jobs[c.ID] != nil:
				return Launch{}, fmt.Errorf("%s is still being downloaded. Try again in a moment", tool)
			case m.paths[tool] == "":
				return Launch{}, fmt.Errorf("%s is not on this PC yet. The member can switch the %s connector off and on in Spark to fetch it", tool, c.Title)
			}
			launch := Launch{Path: m.paths[tool], Env: m.environmentLocked(c, t)}
			m.factsLocked(c, t, &launch) // for the log of a run that fails (runlog.go)
			switch tool {
			case ghTool:
				if err := m.ghLocked(c, &launch); err != nil {
					return Launch{}, err
				}
			case inspectImageTool:
				if err := m.inspectImageLocked(c, &launch); err != nil {
					return Launch{}, err
				}
			case mobileAutoTool:
				if err := m.mobileAutoLocked(c, &launch); err != nil {
					return Launch{}, err
				}
			case awsAuthTool:
				launch.SignIns = m.signInsLocked(c)
			}
			launch.withToolLogs()
			if m.Stand != "" {
				launch.Path = m.Stand
				if m.StandEnv != nil {
					launch.Env = append(launch.Env, m.StandEnv(tool)...)
				}
			}
			launch.Hide = m.proxy.hidden()
			return launch, nil
		}
	}
	return Launch{}, fmt.Errorf("%s is not a tool Spark runs. `%s` alone lists the ones it does", tool, Entry)
}

// inherited are the variables of the app's own environment a tool does not
// get: its settings come from the Portal and from the lines added below.
func inherited(name string) bool {
	upper := strings.ToUpper(name)
	if strings.HasPrefix(upper, "EFP_") || strings.HasPrefix(upper, "EFPD_") {
		// The tools take any EFP_ variable that names a setting as their whole
		// configuration and then ignore the file they are pointed at.
		return false
	}
	if strings.HasPrefix(upper, "GH_") {
		// The member's own GitHub CLI settings and sign-in (gh.go).
		return false
	}
	switch upper {
	case "INSPECT_IMAGE_CONFIG", // inspect-image would read it before EFP_CONFIG
		"GITHUB_TOKEN", "GITHUB_ENTERPRISE_TOKEN",
		"ATLASSIAN_CONFIG", "KUBECONFIG", "AWS_SHARED_CREDENTIALS_FILE", "AWS_CONFIG_FILE", "AWS_PROFILE", "AWS_DEFAULT_PROFILE",
		"AD_PASS", "SAML2AWS_PASSWORD", "PATH",
		"HTTPS_PROXY", "HTTP_PROXY", "ALL_PROXY", "NO_PROXY", proxyUserVar, proxyPassVar:
		return false
	}
	return true
}

// environmentLocked builds the whole environment of one tool: this machine's
// own, the connectors' proxy (proxy.go), the connector's settings and
// credentials, and files of the app's own for what the tools write down.
func (m *Manager) environmentLocked(c Connector, t Tool) []string {
	var env []string
	for _, pair := range os.Environ() {
		if name, _, ok := strings.Cut(pair, "="); ok && name != "" && inherited(name) {
			env = append(env, pair)
		}
	}
	// The connector's own programs come first: one of them may start another.
	var path []string
	for _, other := range m.offered(c) {
		if program := m.paths[other.Name]; program != "" {
			path = append(path, filepath.Dir(program))
		}
	}
	path = append(path, os.Getenv("PATH"))
	env = append(env, "PATH="+strings.Join(unique(path), string(os.PathListSeparator)))
	env = append(env, m.proxyEnvLocked(withComputerSTS(c.Hosts))...)
	env = append(env, m.bundleEnvLocked()...)

	// Sign-ins the tools make are kept apart from the member's own: an agent
	// uses what the Portal gave it, not whatever this PC is signed in to.
	env = append(env,
		"AWS_SHARED_CREDENTIALS_FILE="+m.dir("aws", "credentials"),
		"AWS_CONFIG_FILE="+m.dir("aws", "config"),
		"KUBECONFIG="+m.dir("kube", "config"),
	)
	_ = os.MkdirAll(m.dir("aws"), 0o700)
	_ = os.MkdirAll(m.dir("kube"), 0o700)

	// gh reads none of it: it gets its sign-in in its own form (gh.go).
	if t.Config && c.hasConfig() && t.Name != ghTool {
		env = append(env, "EFP_CONFIG="+m.dir("config", c.ID+".yaml"))
		for name, value := range c.Secrets {
			if secretName.MatchString(name) && value != "" {
				env = append(env, name+"="+value)
			}
		}
	}
	return env
}

// Log appends one line to the record of what was run. The proxy's password
// is taken out of it first: the one the run was handed, and the one set now;
// so is every credential of the member's connectors (runlog.go).
func (m *Manager) Log(rec Record) {
	m.mu.Lock()
	now := m.proxy.hidden()
	credentials := m.credentialFormsLocked()
	m.mu.Unlock()
	clean := func(text string) string { return hideForms(hide(hide(text, rec.hide), now), credentials) }
	rec.Note = clean(rec.Note)
	if len(rec.Args) > 0 {
		args := make([]string, len(rec.Args))
		for i, a := range rec.Args {
			args[i] = clean(a)
		}
		rec.Args = args
	}
	if m.Ran != nil {
		m.Ran(rec)
	}
	line, err := json.Marshal(rec)
	if err != nil {
		return
	}
	m.logMu.Lock()
	defer m.logMu.Unlock()
	dir := filepath.Join(m.DataDir, "logs")
	_ = os.MkdirAll(dir, 0o700)
	path := filepath.Join(dir, "tools.log")
	if info, err := os.Stat(path); err == nil && info.Size() > 5<<20 {
		_ = os.Remove(path + ".1")
		_ = os.Rename(path, path+".1")
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(line, '\n'))
}

// Close stops what runs in the background.
func (m *Manager) Close() {
	m.mu.Lock()
	if m.certStop != nil {
		m.certStop()
	}
	m.mu.Unlock()
	m.certRuns.Wait()

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.signingIn != nil {
		m.signingIn()
		m.signingIn = nil
	}
	for _, j := range m.jobs {
		j.cancel()
	}
	m.jobs = map[string]*job{}
}

func unique(list []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, item := range list {
		if item != "" && !seen[item] {
			seen[item] = true
			out = append(out, item)
		}
	}
	return out
}
