package hosttools

// The connectors' proxy: how the tools Spark runs for the member's connectors
// reach the systems behind them. The member picks it under Connectors → This
// computer → Proxy, and it stays on this computer: it is never sent to the
// Portal, whose own proxy is a pod's and which leaves it out of what it sends
// (the Portal's tools_config.py, POD_ONLY_KEYS, since its first desktop
// configuration). Three choices:
//
//   - system, the default: the proxy this computer uses for the connector's
//     addresses (internal/sysproxy), as before there was a choice;
//   - none: every tool connects directly. No proxy variable is set, and
//     NO_PROXY=* tells a tool that would read the system's setting by itself
//     not to; mobile-auto and BrowserStack Local are told in their settings;
//   - manual: one proxy for every address but the ones to reach directly
//     (localhost, 127.0.0.1 and ::1 always among them), with a user name and a
//     password when the proxy asks for them. They go into the proxy's address,
//     each byte but a letter, a digit and -._~ written as %XX, and mobile-auto,
//     which takes them apart, gets them in variables of their own. The proxy
//     is http:// or https://; an https:// one is reached over TLS, which
//     mobile-auto and BrowserStack Local cannot do, so they are not given it.
//
// It reaches every tool through its environment (environmentLocked,
// mobileAutoLocked) and Spark's own requests for a connector (app publishing's
// to GitHub) through ProxyFor. Spark's requests to the Portal and its updates
// follow the system whatever is chosen here; so does the browser beside a
// conversation. The password is sealed for this account of this computer
// (internal/secret), never shown again, and taken out of what a tool prints
// (redact.go).

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode"

	"golang.org/x/net/http/httpproxy"

	"engineering-flow-platform-spark/internal/secret"
	"engineering-flow-platform-spark/internal/sysproxy"
)

// The choices of the connectors' proxy.
const (
	ProxySystem = "system"
	ProxyNone   = "none"
	ProxyManual = "manual"
)

// proxyFile is where the setting is kept, in the tools' folder.
const proxyFile = "proxy.json"

// alwaysDirect are the addresses every tool reaches directly.
var alwaysDirect = []string{"localhost", "127.0.0.1", "::1"}

// The variables mobile-auto reads the proxy's user name and password from
// (its proxy_user_env and proxy_pass_env).
const (
	proxyUserVar = "SPARK_PROXY_USER"
	proxyPassVar = "SPARK_PROXY_PASSWORD"
)

// systemProxyEnv is the proxy part of a tool's environment when the system
// decides; the tests put a stand-in in its place.
var systemProxyEnv = sysproxy.Env

// proxySetting is the setting as Spark uses it.
type proxySetting struct {
	Mode     string
	Address  string   // http://host:port or https://host:port; kept when another choice is made, for the next time
	User     string   // "" when the proxy asks for no sign-in
	Direct   []string // the addresses to reach directly, as the member wrote them
	Password string
}

// keptProxy is the setting as it is kept on disk.
type keptProxy struct {
	Mode    string   `json:"mode"`
	Address string   `json:"address,omitempty"`
	User    string   `json:"user,omitempty"`
	Direct  []string `json:"direct,omitempty"`
	// Password is sealed for this account of this computer (internal/secret).
	Password []byte `json:"password,omitempty"`
}

// ProxyView is the setting as the page shows it: never the password.
type ProxyView struct {
	Mode        string   `json:"mode"`
	Address     string   `json:"address"`
	User        string   `json:"user"`
	HasPassword bool     `json:"hasPassword"`
	Direct      []string `json:"direct"`
	// Always are the addresses every tool reaches directly, listed or not.
	Always []string `json:"always"`
	// Suggest is an address of one of the member's connectors, to try.
	Suggest string `json:"suggest"`
	// Problem says why the kept setting could not be read whole.
	Problem string `json:"problem"`
}

// ProxyInput is the setting as the member saves or tries it. The address,
// user name, password and list count with manual alone; with another choice
// the ones kept stay as they are. An empty Password keeps the one kept;
// ClearPassword forgets it.
type ProxyInput struct {
	Mode          string   `json:"mode"`
	Address       string   `json:"address"`
	User          string   `json:"user"`
	Password      string   `json:"password"`
	ClearPassword bool     `json:"clearPassword"`
	Direct        []string `json:"direct"`
}

// loadProxyLocked reads the kept setting; with none, the system decides.
func (m *Manager) loadProxyLocked() {
	m.proxy, m.proxyProblem = proxySetting{Mode: ProxySystem}, ""
	data, err := os.ReadFile(m.dir(proxyFile))
	if err != nil {
		return
	}
	var kept keptProxy
	if json.Unmarshal(data, &kept) != nil {
		m.proxyProblem = "The proxy setting kept on this computer could not be read; the system's proxy is used. Choose again and save."
		return
	}
	p := proxySetting{Mode: kept.Mode, Address: kept.Address, User: kept.User, Direct: kept.Direct}
	if p.Mode != ProxyNone && p.Mode != ProxyManual {
		p.Mode = ProxySystem
	}
	if len(kept.Password) > 0 {
		plain, err := secret.Unseal(kept.Password)
		if err != nil {
			// Sealed by another account of this computer, or damaged.
			m.proxyProblem = "The proxy's password could not be read on this computer. Type it again and save."
		} else {
			p.Password = string(plain)
		}
	}
	m.proxy = p
}

// saveProxyLocked keeps the setting.
func (m *Manager) saveProxyLocked(p proxySetting) error {
	kept := keptProxy{Mode: p.Mode, Address: p.Address, User: p.User, Direct: p.Direct}
	if p.Password != "" {
		sealed, err := secret.Seal([]byte(p.Password))
		if err != nil {
			return fmt.Errorf("the proxy's password could not be sealed for this computer: %w", err)
		}
		kept.Password = sealed
	}
	data, err := json.MarshalIndent(kept, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(m.dir(), 0o700); err != nil {
		return err
	}
	return writeFile(m.dir(proxyFile), data, 0o600)
}

// ProxyView is the connectors' proxy as the page shows it.
func (m *Manager) ProxyView() ProxyView {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.proxyViewLocked()
}

func (m *Manager) proxyViewLocked() ProxyView {
	p := m.proxy
	return ProxyView{Mode: p.Mode, Address: p.Address, User: p.User, HasPassword: p.Password != "",
		Direct: append([]string{}, p.Direct...), Always: append([]string{}, alwaysDirect...),
		Suggest: m.suggestLocked(), Problem: m.proxyProblem}
}

// suggestLocked is an address to try: one of a connector that is switched on,
// else of any connector.
func (m *Manager) suggestLocked() string {
	if m.profile == nil {
		return ""
	}
	for _, on := range []bool{true, false} {
		for _, c := range m.profile.Connectors {
			if on && !m.on[c.ID] {
				continue
			}
			for _, h := range c.Hosts {
				if u, err := url.Parse(h); err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != "" {
					return u.Scheme + "://" + u.Host
				}
			}
		}
	}
	return ""
}

// SaveProxy keeps the member's choice. The next tool run follows it; one that
// is running goes on as it started.
func (m *Manager) SaveProxy(in ProxyInput) (ProxyView, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, err := m.proxy.with(in)
	if err != nil {
		return ProxyView{}, err
	}
	if err := m.saveProxyLocked(p); err != nil {
		return ProxyView{}, err
	}
	m.proxy, m.proxyProblem = p, ""
	return m.proxyViewLocked(), nil
}

// with is the setting as in changes it: what was kept stays where in says
// nothing new.
func (p proxySetting) with(in ProxyInput) (proxySetting, error) {
	out := p
	out.Mode = strings.TrimSpace(in.Mode)
	switch out.Mode {
	case "":
		out.Mode = ProxySystem
	case ProxySystem, ProxyNone, ProxyManual:
	default:
		return proxySetting{}, fmt.Errorf("%q is not a choice of proxy: pick the system's, none, or one of your own", out.Mode)
	}
	if in.ClearPassword {
		out.Password = ""
	}
	if out.Mode != ProxyManual {
		return out, nil
	}
	address, err := cleanProxyAddress(in.Address)
	if err != nil {
		return proxySetting{}, err
	}
	user := strings.TrimSpace(in.User)
	if !printableASCII(user) || len(user) > 256 {
		return proxySetting{}, errors.New("the proxy's user name is at most 256 characters, each an English letter, a digit, a space or a sign on the keyboard: " +
			"the AWS CLI and other tools cannot send other characters to a proxy")
	}
	if !printableASCII(in.Password) || len(in.Password) > 1024 {
		return proxySetting{}, errors.New("the proxy's password is at most 1024 characters, each an English letter, a digit, a space or a sign on the keyboard: " +
			"the AWS CLI and other tools cannot send other characters to a proxy")
	}
	if strings.HasPrefix(in.Password, " ") || strings.HasSuffix(in.Password, " ") {
		return proxySetting{}, errors.New("the proxy's password begins or ends with a space, which mobile-auto takes off before it signs in: " +
			"it would send another password, so a password like that cannot be used here")
	}
	direct, err := cleanDirect(in.Direct)
	if err != nil {
		return proxySetting{}, err
	}
	if in.Password != "" {
		out.Password = in.Password
	} else if proxyHostPort(address) != proxyHostPort(p.Address) || user != p.User {
		// The one kept goes with the proxy and the user name it was saved
		// for: it is not handed to another. The same proxy reached over
		// http:// in place of https:// (proxy_is_http) keeps it.
		out.Password = ""
	}
	out.Address, out.User, out.Direct = address, user, direct
	if out.User == "" && out.Password != "" {
		return proxySetting{}, errors.New("a password needs the user name it goes with: type the user name, or remove the password")
	}
	return out, nil
}

// proxyHostPort is a kept proxy address without its scheme.
func proxyHostPort(address string) string {
	if _, rest, ok := strings.Cut(address, "://"); ok {
		return rest
	}
	return address
}

// printableASCII says whether s holds printable ASCII alone, a space to ~: what
// the AWS CLI and the other Python tools can send to a proxy as a sign-in
// (botocore and requests fail on anything else, or send it as Latin-1).
func printableASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] > 0x7e {
			return false
		}
	}
	return true
}

// cleanProxyAddress is a proxy's address as Spark keeps it, http://host:port,
// or https://host:port for a proxy reached over TLS. The errors never repeat
// what was typed: it may hold a password.
func cleanProxyAddress(typed string) (string, error) {
	typed = strings.TrimSpace(typed)
	if typed == "" {
		return "", errors.New("type the proxy's address, such as proxy.example.com:8080")
	}
	raw := typed
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		if host, _, _ := strings.Cut(raw[strings.Index(raw, "://")+3:], "/"); strings.Count(host, ":") > 1 && !strings.Contains(host, "[") {
			return "", errors.New("write an IPv6 address in brackets, such as [fd00::1]:8080")
		}
		return "", errors.New("the proxy's address is not one Spark can read: type host:port, such as proxy.example.com:8080")
	}
	scheme := strings.ToLower(u.Scheme)
	switch {
	case strings.HasPrefix(scheme, "socks"):
		return "", errors.New("a SOCKS proxy is not supported: the AWS CLI, the tools' own clients and BrowserStack Local cannot use one. Type the HTTP proxy")
	case scheme != "http" && scheme != "https":
		return "", errors.New("the proxy's address is host:port, http://host:port or https://host:port")
	}
	switch {
	case u.User != nil:
		return "", errors.New("type the user name and the password in their own boxes, not in the address")
	case u.Hostname() == "" || strings.ContainsAny(u.Hostname(), " \t%"):
		return "", errors.New("the proxy's address needs its host, such as proxy.example.com:8080")
	case u.Port() == "":
		return "", errors.New("the proxy's address needs its port, such as proxy.example.com:8080")
	case (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "":
		return "", errors.New("the proxy's address is its host and port alone, such as proxy.example.com:8080")
	}
	if port, err := strconv.Atoi(u.Port()); err != nil || port < 1 || port > 65535 {
		return "", errors.New("the proxy's port is a number from 1 to 65535")
	}
	return scheme + "://" + strings.ToLower(u.Host), nil
}

// cleanDirect is the list of addresses to reach directly as it is kept: each
// item once, in small letters, *.domain as .domain. Host names, .domain and
// single IP addresses alone: a range (10.0.0.0/8, Windows' 10.*) or <local>
// Go's tools read and the AWS CLI does not, so the same address would go one
// way with one tool and another way with the next.
func cleanDirect(typed []string) ([]string, error) {
	var out []string
	for _, line := range typed {
		for _, item := range strings.FieldsFunc(line, func(r rune) bool { return r == ',' || r == ';' || unicode.IsSpace(r) }) {
			item = strings.ToLower(item)
			if strings.HasPrefix(item, "*.") {
				item = item[1:]
			}
			switch {
			case strings.ContainsAny(item, "/*<>"):
				return nil, fmt.Errorf("%q stands for more than one address, which not every tool reads (the AWS CLI does not): "+
					"list the host names, a .domain, or single IP addresses", clipText(item, 60))
			case !directAddress(item):
				return nil, fmt.Errorf("%q is not an address to reach directly: write a host name, .domain for every host under it, or one IP address", clipText(item, 60))
			}
			if !slices.Contains(out, item) {
				out = append(out, item)
			}
		}
	}
	if len(out) > 200 {
		return nil, errors.New("the list of addresses to reach directly holds at most 200")
	}
	return out, nil
}

// directAddress says whether item is a host name, .domain, or one IP address.
func directAddress(item string) bool {
	if net.ParseIP(item) != nil {
		return true
	}
	name := strings.TrimPrefix(item, ".")
	if name == "" || len(name) > 253 {
		return false
	}
	for _, label := range strings.Split(name, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := 0; i < len(label); i++ {
			if c := label[i]; !('a' <= c && c <= 'z' || '0' <= c && c <= '9' || c == '-' || c == '_') {
				return false
			}
		}
	}
	return true
}

// noProxy is the NO_PROXY of a manual setting: the addresses always reached
// directly, then the member's.
func (p proxySetting) noProxy() []string {
	out := append([]string{}, alwaysDirect...)
	for _, item := range p.Direct {
		if !slices.Contains(out, item) {
			out = append(out, item)
		}
	}
	return out
}

// url is the proxy's address with the user name and password in it.
func (p proxySetting) url() string {
	if p.User == "" {
		return p.Address
	}
	userinfo := escapeAll(p.User)
	if p.Password != "" {
		userinfo += ":" + escapeAll(p.Password)
	}
	return strings.Replace(p.Address, "://", "://"+userinfo+"@", 1)
}

// env is the proxy part of a tool's environment, for the addresses it talks to.
func (p proxySetting) env(targets []string) []string {
	switch p.Mode {
	case ProxyNone:
		return []string{"NO_PROXY=*"}
	case ProxyManual:
		address := p.url()
		return []string{"HTTPS_PROXY=" + address, "HTTP_PROXY=" + address, "NO_PROXY=" + strings.Join(p.noProxy(), ",")}
	}
	return systemProxyEnv(targets)
}

// hidden are the forms of the password that are taken out of what a tool prints.
func (p proxySetting) hidden() []string {
	if p.Mode != ProxyManual {
		return nil
	}
	return secretForms(p.User, p.Password)
}

// proxyEnvLocked is the proxy part of a tool's environment.
func (m *Manager) proxyEnvLocked(targets []string) []string {
	return m.proxy.env(targets)
}

// mobileAutoProxy puts the proxy into mobile-auto's settings, where it reads
// it: its BrowserStack client from browserstack.http_proxy, BrowserStack
// Local from browserstack.local, which would otherwise find the system's by
// itself. With the system's proxy nothing changes: mobile-auto finds it as it
// always has. Otherwise whatever came in those fields is replaced. The user
// name and password are not written: the fields name variables, which are
// returned to go into mobile-auto's environment. The two reach a proxy over
// plain HTTP alone: with an https:// one the fields that came are taken out
// and none are written, and the page says the Mobile tab and BrowserStack
// Local need an http:// proxy.
func (p proxySetting) mobileAutoProxy(section map[string]any) []string {
	account, _ := section["browserstack"].(map[string]any)
	if account == nil || (p.Mode != ProxyNone && p.Mode != ProxyManual) {
		return nil // only the phones of this computer, through the Appium on it; or the system's proxy
	}
	delete(account, "http_proxy")
	local, _ := account["local"].(map[string]any)
	for _, name := range []string{"proxy_host", "proxy_port", "proxy_user_env", "proxy_pass_env", "force_proxy", "disable_proxy_discovery"} {
		delete(local, name)
	}
	both := map[string]any{}
	var env []string
	switch p.Mode {
	case ProxyNone:
		both["disable_proxy_discovery"] = true
	case ProxyManual:
		u, err := url.Parse(p.Address)
		if err != nil || u.Scheme != "http" {
			return nil
		}
		port, _ := strconv.Atoi(u.Port())
		host := u.Hostname()
		if strings.Contains(host, ":") {
			host = "[" + host + "]" // an IPv6 address, as mobile-auto reads one (its httpclient's parseProxyHost)
		}
		both["proxy_host"], both["proxy_port"] = host, port
		if p.User != "" {
			both["proxy_user_env"] = proxyUserVar
			env = append(env, proxyUserVar+"="+p.User)
		}
		if p.Password != "" {
			both["proxy_pass_env"] = proxyPassVar
			env = append(env, proxyPassVar+"="+p.Password)
		}
	}
	client := map[string]any{}
	for name, value := range both {
		client[name] = value
	}
	if p.Mode == ProxyManual {
		client["no_proxy_hosts"] = p.noProxy()
	}
	account["http_proxy"] = client
	if local == nil {
		local = map[string]any{}
	}
	for name, value := range both {
		local[name] = value
	}
	account["local"] = local
	return env
}

// ProxyFor is the proxy of a request Spark makes itself for a connector (app
// publishing's to the member's GitHub): the connectors' proxy, chosen for the
// request's address as for a tool's.
func (m *Manager) ProxyFor(req *http.Request) (*url.URL, error) {
	m.mu.Lock()
	p := m.proxy
	m.mu.Unlock()
	return proxyOf(p.env([]string{req.URL.Scheme + "://" + req.URL.Host + "/"}), req.URL)
}

// proxyOf is the proxy that a tool given env uses for target, by Go's own
// rules (which the tools' clients follow): nil for a direct connection.
func proxyOf(env []string, target *url.URL) (*url.URL, error) {
	var cfg httpproxy.Config
	for _, pair := range env {
		name, value, _ := strings.Cut(pair, "=")
		switch strings.ToUpper(name) {
		case "HTTPS_PROXY":
			cfg.HTTPSProxy = value
		case "HTTP_PROXY":
			cfg.HTTPProxy = value
		case "NO_PROXY":
			cfg.NoProxy = value
		}
	}
	return cfg.ProxyFunc()(target)
}

// What a try of the proxy came to.
const (
	ProxyReached     = "reached"           // the address answered
	ProxyAuth        = "proxy_auth"        // the proxy asked for a sign-in (407)
	ProxyUnreachable = "proxy_unreachable" // the proxy could not be reached
	ProxyRefused     = "proxy_refused"     // the proxy would not open the way to the address (403, or another 4xx)
	ProxyNoRoute     = "no_route"          // the proxy could not reach the address (502, 503, 504); directly, Spark could not
	ProxyCertificate = "certificate"       // the address's certificate is not trusted
	ProxyIsHTTP      = "proxy_is_http"     // an https:// proxy answered in plain HTTP: it is an http:// one
	ProxyFailed      = "failed"            // something else; Detail says what
)

// ProxyTest is how a try of the connectors' proxy ended.
type ProxyTest struct {
	Outcome string `json:"outcome"`
	Address string `json:"address"`          // what was asked for, as Spark read it
	Via     string `json:"via"`              // the proxy that was used, without its user name and password; "" for directly
	Status  int    `json:"status,omitempty"` // the answer's status: the address's, or the proxy's when it refused
	Detail  string `json:"detail,omitempty"` // what went wrong, as Go says it
}

// proxyTestTime is how long a try may take.
const proxyTestTime = 30 * time.Second

// TestProxy reaches address the way a connector's tool would with the setting
// as in has it, saved or not: the proxy it would use, the user name and
// password, the addresses reached directly, and the certificate authorities
// the tools trust (this computer's and the company's list, certs.go). The
// error says why it could not try at all.
func (m *Manager) TestProxy(ctx context.Context, in ProxyInput, address string) (ProxyTest, error) {
	m.mu.Lock()
	p, err := m.proxy.with(in)
	bundle := m.toolsBundleLocked()
	m.mu.Unlock()
	if err != nil {
		return ProxyTest{}, err
	}
	target, err := testTarget(address)
	if err != nil {
		return ProxyTest{}, err
	}
	forms := p.hidden()
	test := ProxyTest{Address: target.String()}
	proxy, err := proxyOf(p.env([]string{target.Scheme + "://" + target.Host + "/"}), target)
	if err != nil {
		test.Outcome, test.Detail = ProxyFailed, hide("the proxy's address could not be read: "+err.Error(), forms)
		return test, nil
	}
	if proxy != nil {
		shown := *proxy
		shown.User = nil
		test.Via = shown.String()
	}

	var connect atomic.Int32 // the proxy's answer to the request to open a way to the address
	transport := &http.Transport{
		Proxy:                 func(*http.Request) (*url.URL, error) { return proxy, nil },
		DialContext:           (&net.Dialer{Timeout: 15 * time.Second}).DialContext,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 20 * time.Second,
		DisableKeepAlives:     true,
		TLSClientConfig:       &tls.Config{RootCAs: trusted(bundle)},
		OnProxyConnectResponse: func(_ context.Context, _ *url.URL, _ *http.Request, res *http.Response) error {
			connect.Store(int32(res.StatusCode))
			return nil
		},
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	ctx, cancel := context.WithTimeout(ctx, proxyTestTime)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return ProxyTest{}, err
	}
	resp, err := client.Do(req)
	if err == nil {
		_, _ = io.CopyN(io.Discard, resp.Body, 64<<10)
		_ = resp.Body.Close()
		test.Status = resp.StatusCode
		switch {
		case proxy != nil && target.Scheme == "http" && resp.StatusCode == http.StatusProxyAuthRequired:
			test.Outcome = ProxyAuth
		case proxy != nil && target.Scheme == "http" && resp.StatusCode == http.StatusForbidden:
			test.Outcome = ProxyRefused // as a company proxy refuses an address; one that answers 403 itself looks the same
		case proxy != nil && target.Scheme == "http" && (resp.StatusCode == http.StatusBadGateway ||
			resp.StatusCode == http.StatusServiceUnavailable || resp.StatusCode == http.StatusGatewayTimeout):
			test.Outcome = ProxyNoRoute // a gateway's answer: the proxy's own
		default:
			test.Outcome = ProxyReached
		}
		return test, nil
	}
	test.Detail = hide(clipText(errorWords(err), 400), forms)
	var op *net.OpError
	var verify *tls.CertificateVerificationError
	var unknown x509.UnknownAuthorityError
	var invalid x509.CertificateInvalidError
	var name x509.HostnameError
	switch status := int(connect.Load()); {
	case status == http.StatusProxyAuthRequired:
		test.Outcome, test.Status = ProxyAuth, status
	case status >= 400 && status < 500:
		test.Outcome, test.Status = ProxyRefused, status
	case status != 0 && status != http.StatusOK:
		test.Outcome, test.Status = ProxyNoRoute, status
	case proxy != nil && proxy.Scheme == "https" && errors.As(err, &op) && op.Op == "proxyconnect" && beforeCertificate(op.Err):
		test.Outcome = ProxyIsHTTP
	case errors.As(err, &op) && op.Op == "proxyconnect" && !errors.As(err, &verify):
		test.Outcome = ProxyUnreachable
	case errors.As(err, &verify) || errors.As(err, &unknown) || errors.As(err, &invalid) || errors.As(err, &name):
		test.Outcome = ProxyCertificate
	case proxy == nil && errors.As(err, &op) && op.Op == "dial":
		test.Outcome = ProxyNoRoute
	default:
		test.Outcome = ProxyFailed
	}
	return test, nil
}

// testTarget is the address a try reaches: https:// when none is named.
func testTarget(address string) (*url.URL, error) {
	address = strings.TrimSpace(address)
	if address == "" {
		return nil, errors.New("type an address to reach, such as https://jira.example.com")
	}
	if !strings.Contains(address, "://") {
		address = "https://" + address
	}
	u, err := url.Parse(address)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" {
		return nil, errors.New("the address to reach is an http:// or https:// address, such as https://jira.example.com")
	}
	if u.User != nil {
		return nil, errors.New("the address to reach holds no user name or password")
	}
	return u, nil
}

// beforeCertificate says whether the TLS handshake with an https:// proxy
// failed before any certificate came: the proxy answered in plain HTTP ("first
// record does not look like a TLS handshake"), ended the connection, or sent
// an alert. A certificate that is not trusted came, and is not this.
func beforeCertificate(err error) bool {
	var verify *tls.CertificateVerificationError
	var unknown x509.UnknownAuthorityError
	var invalid x509.CertificateInvalidError
	var name x509.HostnameError
	var record tls.RecordHeaderError
	switch {
	case errors.As(err, &verify) || errors.As(err, &unknown) || errors.As(err, &invalid) || errors.As(err, &name):
		return false
	case errors.As(err, &record), errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return true
	}
	return strings.Contains(err.Error(), "tls: ")
}

// toolsBundleLocked is the file of certificate authorities the tools get as
// AWS_CA_BUNDLE: the member's own when they set one (bundleEnvLocked), else
// the company's list.
func (m *Manager) toolsBundleLocked() string {
	if own := os.Getenv(bundleVar); own != "" {
		return own
	}
	return m.bundle
}

// Trusted are the certificate authorities Spark's own requests for a
// connector trust (ProxyFor): those of the Test, for the address and for an
// https:// proxy alike.
func (m *Manager) Trusted() *x509.CertPool {
	m.mu.Lock()
	bundle := m.toolsBundleLocked()
	m.mu.Unlock()
	return trusted(bundle)
}

// trusted are the certificate authorities the tools trust: this computer's,
// and those of the file the tools get as AWS_CA_BUNDLE (the company's).
func trusted(bundle string) *x509.CertPool {
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	if bundle != "" {
		if data, err := os.ReadFile(bundle); err == nil {
			pool.AppendCertsFromPEM(data)
		}
	}
	return pool
}

// errorWords is an error as Go says it, without the request it was about.
func errorWords(err error) string {
	var u *url.Error
	if errors.As(err, &u) {
		err = u.Err
	}
	return err.Error()
}
