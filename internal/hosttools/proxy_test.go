package hosttools_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/http/httpproxy"

	"engineering-flow-platform-spark/internal/hosttools"
)

// The connectors' proxy (proxy.go): what each choice hands the tools, that
// the password never comes back out, and what a try of it says.

// testProxyPassword has every kind of character an address must write as
// %XX and JSON must escape; it is made as the test runs, since secret
// scanning reads the source.
func testProxyPassword() string { return strings.Join([]string{"p@ss", "w:rd/", `%+ 1"\<&>`}, "") }

func testProxyUser() string { return strings.Join([]string{"corp", "\\", `demo.member`}, "") }

// percentAll writes every byte but a letter, a digit and -._~ as %XX.
func percentAll(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || strings.IndexByte("-._~", c) >= 0 {
			b.WriteByte(c)
		} else {
			b.WriteString("%" + strings.ToUpper(hexByte(c)))
		}
	}
	return b.String()
}

func hexByte(c byte) string {
	const digits = "0123456789abcdef"
	return string([]byte{digits[c>>4], digits[c&15]})
}

// lowerHex is s with the hex digits of every %XX in small letters.
func lowerHex(s string) string {
	return regexp.MustCompile(`%[0-9A-F]{2}`).ReplaceAllStringFunc(s, strings.ToLower)
}

// inJSON is s as JSON writes it inside a string.
func inJSON(s string) string {
	data, _ := json.Marshal(s)
	return string(data[1 : len(data)-1])
}

// proxyLeak names the form of the password text still holds; "" for none.
func proxyLeak(text string) string {
	user, pass := testProxyUser(), testProxyPassword()
	for _, form := range []string{pass, percentAll(pass), lowerHex(percentAll(pass)), url.QueryEscape(pass), lowerHex(url.QueryEscape(pass)),
		url.PathEscape(pass), inJSON(pass), user + ":" + pass, inJSON(user + ":" + pass), base64.StdEncoding.EncodeToString([]byte(user + ":" + pass))} {
		if strings.Contains(text, form) {
			return form
		}
	}
	return ""
}

// testProxyAddress is the proxy's address as the tools get it.
func testProxyAddress(hostport string) string {
	return "http://" + percentAll(testProxyUser()) + ":" + percentAll(testProxyPassword()) + "@" + hostport
}

var proxyNames = []string{"HTTPS_PROXY", "HTTP_PROXY", "ALL_PROXY", "NO_PROXY", hosttools.ProxyUserVar, hosttools.ProxyPassVar}

// proxyEnv is the proxy part of what a tool is handed.
func proxyEnv(launch hosttools.Launch) map[string]string {
	out := map[string]string{}
	for _, pair := range launch.Env {
		name, value, _ := strings.Cut(pair, "=")
		for _, want := range proxyNames {
			if strings.EqualFold(name, want) {
				out[want] = value
			}
		}
	}
	return out
}

// systemStandIn stands for the system's proxy choice: it answers env and
// keeps the addresses it was asked about.
type systemStandIn struct {
	mu     sync.Mutex
	answer []string
	asked  [][]string
}

func standInSystem(t *testing.T, answer ...string) *systemStandIn {
	s := &systemStandIn{answer: answer}
	t.Cleanup(hosttools.SetSystemProxyEnv(func(targets []string) []string {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.asked = append(s.asked, slices.Clone(targets))
		return slices.Clone(s.answer)
	}))
	for _, name := range append(proxyNames, "AWS_CA_BUNDLE") {
		t.Setenv(name, "")
	}
	return s
}

func (s *systemStandIn) calls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.asked)
}

func (s *systemStandIn) last() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.asked) == 0 {
		return nil
	}
	return s.asked[len(s.asked)-1]
}

func (d *desk) proxyOf(tool string) map[string]string {
	d.t.Helper()
	launch, err := d.m.Lookup(tool)
	if err != nil {
		d.t.Fatalf("%s: %v", tool, err)
	}
	return proxyEnv(launch)
}

func (d *desk) saveProxy(in hosttools.ProxyInput) hosttools.ProxyView {
	d.t.Helper()
	view, err := d.m.SaveProxy(in)
	if err != nil {
		d.t.Fatalf("%+v: %v", in.Mode, err)
	}
	if data, _ := json.Marshal(view); proxyLeak(string(data)) != "" {
		d.t.Fatalf("the page is shown the password: %s", data)
	}
	return view
}

func manualProxy(address string) hosttools.ProxyInput {
	return hosttools.ProxyInput{Mode: hosttools.ProxyManual, Address: address, User: testProxyUser(), Password: testProxyPassword(),
		Direct: []string{"*.corp.example, 10.1.2.3"}}
}

func TestProxyChoiceReachesTheToolsWithoutARestart(t *testing.T) {
	system := standInSystem(t, "HTTPS_PROXY=http://system.test:8080", "HTTP_PROXY=http://system.test:8080", "NO_PROXY=.intranet.test")
	t.Setenv("AWS_DEFAULT_REGION", "eu-west-1")
	t.Setenv("AWS_REGION", "")
	d := newDesk(t)
	d.portal.Configure("aws", true)
	d.signIn()
	d.switchOn("jira")
	d.switchOn("aws")
	systemWant := map[string]string{"HTTPS_PROXY": "http://system.test:8080", "HTTP_PROXY": "http://system.test:8080", "NO_PROXY": ".intranet.test"}

	// The system's by default, asked about the connector's addresses and,
	// for AWS, the sign-in of this computer's region too.
	if v := d.m.ProxyView(); v.Mode != hosttools.ProxySystem || v.HasPassword || v.Address != "" || v.Suggest != "https://jira.demo.example" || v.Problem != "" {
		t.Fatalf("%+v", v)
	}
	if got := d.proxyOf("jira"); !maps.Equal(got, systemWant) {
		t.Fatalf("jira: %v", got)
	}
	if got := system.last(); !slices.Equal(got, []string{"https://jira.demo.example"}) {
		t.Fatalf("asked about %v", got)
	}
	if got := d.proxyOf("aws"); !maps.Equal(got, systemWant) {
		t.Fatalf("aws: %v", got)
	}
	if got := system.last(); !slices.Equal(got, []string{"https://adfs.demo.example", "https://sts.amazonaws.com", "https://sts.eu-west-1.amazonaws.com"}) {
		t.Fatalf("asked about %v", got)
	}

	// None: every tool connects directly, and the system is not asked.
	asked := system.calls()
	if v := d.saveProxy(hosttools.ProxyInput{Mode: hosttools.ProxyNone}); v.Mode != hosttools.ProxyNone {
		t.Fatalf("%+v", v)
	}
	for _, tool := range []string{"jira", "aws", "aws-auth"} {
		if got := d.proxyOf(tool); !maps.Equal(got, map[string]string{"NO_PROXY": "*"}) {
			t.Fatalf("%s: %v", tool, got)
		}
	}
	if system.calls() != asked {
		t.Fatal("the system was asked")
	}

	// The member's own, at once, for every address but those reached directly.
	v := d.saveProxy(manualProxy("Proxy.Test:3128"))
	if v.Mode != hosttools.ProxyManual || v.Address != "http://proxy.test:3128" || v.User != testProxyUser() || !v.HasPassword ||
		strings.Join(v.Direct, ",") != ".corp.example,10.1.2.3" || strings.Join(v.Always, ",") != "localhost,127.0.0.1,::1" {
		t.Fatalf("%+v", v)
	}
	address := testProxyAddress("proxy.test:3128")
	want := map[string]string{"HTTPS_PROXY": address, "HTTP_PROXY": address, "NO_PROXY": "localhost,127.0.0.1,::1,.corp.example,10.1.2.3"}
	for _, tool := range []string{"jira", "aws", "aws-auth"} {
		if got := d.proxyOf(tool); !maps.Equal(got, want) {
			t.Fatalf("%s: %v\nwant %v", tool, got, want)
		}
	}
	// The tools read the user name and password back as they were typed, and
	// AWS's sign-in, global or regional, goes the way of the rest.
	u, err := url.Parse(address)
	if pass, _ := u.User.Password(); err != nil || u.User.Username() != testProxyUser() || pass != testProxyPassword() {
		t.Fatalf("%v: %q", err, u.User)
	}
	via := (&httpproxy.Config{HTTPSProxy: address, HTTPProxy: address, NoProxy: want["NO_PROXY"]}).ProxyFunc()
	for target, proxied := range map[string]bool{
		"https://sts.eu-west-1.amazonaws.com": true, "https://sts.amazonaws.com": true, "https://adfs.demo.example": true,
		"https://jira.demo.example": true, "https://jira.corp.example": false, "https://10.1.2.3": false, "https://10.2.3.4": true,
		"http://localhost:8080": false,
	} {
		at, _ := url.Parse(target)
		if p, err := via(at); err != nil || (p != nil) != proxied {
			t.Errorf("%s: %v %v", target, p, err)
		}
	}
	// So do Spark's own requests for a connector.
	if p, err := d.m.ProxyFor(httptest.NewRequest(http.MethodGet, "https://api.github.com/user", nil)); err != nil || p == nil || p.Host != "proxy.test:3128" {
		t.Fatalf("%v %v", p, err)
	}

	// The system's again: what was typed is kept for the next time.
	v = d.saveProxy(hosttools.ProxyInput{Mode: hosttools.ProxySystem})
	if v.Mode != hosttools.ProxySystem || v.Address != "http://proxy.test:3128" || !v.HasPassword {
		t.Fatalf("%+v", v)
	}
	if got := d.proxyOf("jira"); !maps.Equal(got, systemWant) {
		t.Fatalf("jira: %v", got)
	}
	if p, err := d.m.ProxyFor(httptest.NewRequest(http.MethodGet, "https://api.github.com/user", nil)); err != nil || p == nil || p.Host != "system.test:8080" {
		t.Fatalf("%v %v", p, err)
	}

	// Another proxy, or another user name, typed without a password: the one
	// saved stays behind, and goes to no one.
	for _, in := range []hosttools.ProxyInput{
		{Mode: hosttools.ProxyManual, Address: "other.test:3128", User: testProxyUser()},
		{Mode: hosttools.ProxyManual, Address: "proxy.test:3128", User: "someone.else"},
	} {
		d.saveProxy(manualProxy("proxy.test:3128"))
		v = d.saveProxy(in)
		got := d.proxyOf("jira")
		if v.HasPassword || proxyLeak(got["HTTPS_PROXY"]) != "" || strings.Contains(got["HTTPS_PROXY"], ":"+percentAll(testProxyPassword())) {
			t.Fatalf("%+v %v", v, got)
		}
	}
}

func TestProxySettingSurvivesARestart(t *testing.T) {
	standInSystem(t)
	d := newDesk(t)
	d.signIn()
	d.switchOn("jira")
	saved := d.saveProxy(manualProxy("proxy.test:3128"))
	before := d.proxyOf("jira")
	if before["HTTPS_PROXY"] != testProxyAddress("proxy.test:3128") {
		t.Fatalf("%v", before)
	}

	d.open()
	if got := d.m.ProxyView(); !slices.Equal(got.Direct, saved.Direct) || got.Mode != saved.Mode || got.Address != saved.Address ||
		got.User != saved.User || !got.HasPassword || got.Problem != "" {
		t.Fatalf("%+v", got)
	}
	if got := d.proxyOf("jira"); !maps.Equal(got, before) {
		t.Fatalf("%v\nwant %v", got, before)
	}
	file := filepath.Join(d.data, "tools", "proxy.json")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" && proxyLeak(string(data)) != "" { // elsewhere but a Mac it is kept as it is (internal/secret)
		t.Fatalf("the password is kept in the clear:\n%s", data)
	}
	// Signing out keeps it: it belongs to this computer.
	d.m.SignOut()
	if got := d.m.ProxyView(); got.Mode != hosttools.ProxyManual || !got.HasPassword {
		t.Fatalf("%+v", got)
	}

	// What cannot be read: the system's, and the member is told.
	if err := os.WriteFile(file, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	d.open()
	if got := d.m.ProxyView(); got.Mode != hosttools.ProxySystem || got.Problem == "" {
		t.Fatalf("%+v", got)
	}
	if got := d.saveProxy(hosttools.ProxyInput{Mode: hosttools.ProxyNone}); got.Problem != "" {
		t.Fatalf("%+v", got)
	}
}

func TestProxyPasswordNeverReachesTheSandbox(t *testing.T) {
	standInSystem(t)
	d := newDesk(t)
	d.signIn()
	d.switchOn("jira")
	d.saveProxy(manualProxy("proxy.test:3128"))
	var mu sync.Mutex
	var ran []hosttools.Record
	d.m.Ran = func(r hosttools.Record) {
		mu.Lock()
		ran = append(ran, r)
		mu.Unlock()
	}

	// A tool that prints its environment, through the runner, as an assistant calls it.
	workspace := t.TempDir()
	runner := &hosttools.Runner{Agent: "demo", Folder: filepath.Join(workspace, ".spark"), Workspace: workspace,
		Poll: 20 * time.Millisecond, Lookup: d.m.Lookup, Log: d.m.Log}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { runner.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	time.Sleep(80 * time.Millisecond)
	answer, err := hosttools.Call(context.Background(), runner.Folder, []string{"jira", "proxy-env"}, "/workspace", nil)
	if err != nil || answer.Exit != 0 {
		t.Fatalf("%v %+v", err, answer)
	}
	mark := hosttools.HiddenMark
	for _, said := range []string{answer.Out, answer.Err} {
		if form := proxyLeak(said); form != "" {
			t.Fatalf("the sandbox is handed %q:\n%s", form, said)
		}
	}
	for _, line := range []string{"HTTPS_PROXY=http://" + mark + "@proxy.test:3128\n", "decoded=" + mark + "\n", "split=" + mark + "\n",
		"NO_PROXY=localhost,127.0.0.1,::1,.corp.example,10.1.2.3\n"} {
		if !strings.Contains(answer.Out, line) {
			t.Errorf("%q is not in\n%s", line, answer.Out)
		}
	}
	if !strings.Contains(answer.Err, "proxyconnect tcp: http://"+mark+"@proxy.test:3128: connection refused") {
		t.Errorf("%s", answer.Err)
	}

	// An app's run of the connector.
	work := t.TempDir()
	res, err := d.m.RunConnector(context.Background(), hosttools.ConnectorRun{App: "proxy check", Connector: "jira", Args: []string{"proxy-env"},
		Dir: work, Allowed: []string{work}, Timeout: time.Minute})
	if err != nil || res.Exit != 0 || proxyLeak(res.Out+res.Err) != "" || !strings.Contains(res.Out, "decoded="+mark+"\n") {
		t.Fatalf("%v %+v", err, res)
	}

	// The connector card's Test, whose answer names the proxy.
	card, err := d.m.TestCard(context.Background(), "jira", "proxied")
	if err != nil || card.OK || !strings.Contains(card.Message, "http://"+mark+"@proxy.test:3128") || proxyLeak(card.Message+card.Hint) != "" {
		t.Fatalf("%v %+v", err, card)
	}

	// The record of what ran, and what Spark writes there itself.
	d.m.Log(hosttools.Record{Time: time.Now(), Tool: "jira", Args: []string{"--proxy", testProxyAddress("proxy.test:3128")},
		Note: "failed through " + testProxyAddress("proxy.test:3128")})
	time.Sleep(100 * time.Millisecond)
	log, err := os.ReadFile(filepath.Join(d.data, "logs", "tools.log"))
	if err != nil || proxyLeak(string(log)) != "" || !strings.Contains(string(log), "failed through http://"+mark+"@proxy.test:3128") {
		t.Fatalf("%v:\n%s", err, log)
	}
	mu.Lock()
	shown, _ := json.Marshal(ran)
	mu.Unlock()
	if proxyLeak(string(shown)) != "" || !bytes.Contains(shown, []byte(`"tool":"jira"`)) {
		t.Fatalf("%s", shown)
	}

	// None of it for a member whose proxy asks for no password: nothing is held back.
	d.saveProxy(hosttools.ProxyInput{Mode: hosttools.ProxyManual, Address: "proxy.test:3128", ClearPassword: true})
	if launch, err := d.m.Lookup("jira"); err != nil || len(launch.Hide) != 0 {
		t.Fatalf("%v %q", err, launch.Hide)
	}
}

func TestBrowserStackIsToldTheProxy(t *testing.T) {
	system := standInSystem(t, "HTTPS_PROXY=http://system.test:8080")
	d := newDesk(t)
	d.signIn()
	d.switchOn("browserstack")
	read := func() (hosttools.Launch, map[string]any, string) {
		t.Helper()
		launch, err := d.m.Lookup("mobile-auto")
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(env(launch, "EFP_CONFIG"))
		var config struct {
			MobileAuto map[string]any `json:"mobile-auto"`
		}
		if err != nil || json.Unmarshal(data, &config) != nil {
			t.Fatalf("%v:\n%s", err, data)
		}
		account, _ := config.MobileAuto["browserstack"].(map[string]any)
		if account["access_key"] != "made-up-browserstack-key" {
			t.Fatalf("%s", data)
		}
		return launch, account, string(data)
	}
	show := func(v any) string { data, _ := json.Marshal(v); return string(data) }

	// The system's: the settings as the Portal sent them.
	launch, account, _ := read()
	if _, has := account["http_proxy"]; has {
		t.Fatalf("%s", show(account))
	}
	if _, has := account["local"]; has {
		t.Fatalf("%s", show(account))
	}
	if got := proxyEnv(launch); !maps.Equal(got, map[string]string{"HTTPS_PROXY": "http://system.test:8080"}) {
		t.Fatalf("%v", got)
	}
	if got := system.last(); !slices.Equal(got, []string{"https://api-cloud.browserstack.com", "https://hub.browserstack.com", "https://local-downloads.browserstack.com"}) {
		t.Fatalf("asked about %v", got)
	}

	// None: neither mobile-auto nor BrowserStack Local looks for one.
	d.saveProxy(hosttools.ProxyInput{Mode: hosttools.ProxyNone})
	launch, account, _ = read()
	if show(account["http_proxy"]) != `{"disable_proxy_discovery":true}` || show(account["local"]) != `{"disable_proxy_discovery":true}` {
		t.Fatalf("%s", show(account))
	}
	if got := proxyEnv(launch); !maps.Equal(got, map[string]string{"NO_PROXY": "*"}) {
		t.Fatalf("%v", got)
	}

	// The member's own: in the settings where mobile-auto reads it, the user
	// name and password in variables of their own.
	d.saveProxy(manualProxy("proxy.test:3128"))
	launch, account, text := read()
	if got := show(account["http_proxy"]); got != `{"no_proxy_hosts":["localhost","127.0.0.1","::1",".corp.example","10.1.2.3"],"proxy_host":"proxy.test",`+
		`"proxy_pass_env":"SPARK_PROXY_PASSWORD","proxy_port":3128,"proxy_user_env":"SPARK_PROXY_USER"}` {
		t.Fatal(got)
	}
	if got := show(account["local"]); got != `{"proxy_host":"proxy.test","proxy_pass_env":"SPARK_PROXY_PASSWORD","proxy_port":3128,"proxy_user_env":"SPARK_PROXY_USER"}` {
		t.Fatal(got)
	}
	address := testProxyAddress("proxy.test:3128")
	if got := proxyEnv(launch); !maps.Equal(got, map[string]string{"HTTPS_PROXY": address, "HTTP_PROXY": address,
		"NO_PROXY": "localhost,127.0.0.1,::1,.corp.example,10.1.2.3", "SPARK_PROXY_USER": testProxyUser(), "SPARK_PROXY_PASSWORD": testProxyPassword()}) {
		t.Fatalf("%v", got)
	}
	if proxyLeak(text) != "" || !slices.Contains(launch.Hide, testProxyPassword()) {
		t.Fatalf("%q\n%s", launch.Hide, text)
	}

	// The system's again: the fields go.
	d.saveProxy(hosttools.ProxyInput{Mode: hosttools.ProxySystem})
	launch, account, _ = read()
	if _, has := account["http_proxy"]; has || proxyEnv(launch)[hosttools.ProxyPassVar] != "" {
		t.Fatalf("%s %v", show(account), proxyEnv(launch))
	}
}

// connectProxy stands for a company proxy: it opens a way to an address it
// knows (CONNECT) for a member who signs in with Basic.
type connectProxy struct {
	routes map[string]string // the address asked for → where it is
	refuse map[string]int    // the address asked for → the proxy's own answer
}

func (p *connectProxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte(testProxyUser()+":"+testProxyPassword()))
	if r.Header.Get("Proxy-Authorization") != want {
		w.Header().Set("Proxy-Authenticate", `Basic realm="stand-in"`)
		http.Error(w, "sign in", http.StatusProxyAuthRequired)
		return
	}
	if status, refused := p.refuse[r.Host]; refused {
		http.Error(w, "not from here", status)
		return
	}
	to, known := p.routes[r.Host]
	if r.Method != http.MethodConnect || !known {
		http.Error(w, "no way there", http.StatusBadGateway)
		return
	}
	upstream, err := net.Dial("tcp", to)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	conn, rw, err := http.NewResponseController(w).Hijack()
	if err != nil {
		_ = upstream.Close()
		return
	}
	_, _ = rw.WriteString("HTTP/1.1 200 Connection established\r\n\r\n")
	_ = rw.Flush()
	go func() {
		_, _ = io.Copy(upstream, rw)
		_ = upstream.Close()
	}()
	_, _ = io.Copy(conn, upstream)
	_ = conn.Close()
}

func closedAddress(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := l.Addr().String()
	_ = l.Close()
	return address
}

func TestProxyTestSaysHowItEnded(t *testing.T) {
	site := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	defer site.Close()
	stand := &connectProxy{routes: map[string]string{"example.com:443": site.Listener.Addr().String()}, refuse: map[string]int{
		"blocked.example.com:443": http.StatusForbidden, "blocked.example.com": http.StatusForbidden, "rude.example.com:443": http.StatusMethodNotAllowed,
		"busy.example.com:443": http.StatusServiceUnavailable, "busy.example.com": http.StatusServiceUnavailable,
	}}
	front := httptest.NewServer(stand)
	defer front.Close()
	proxyAt := front.Listener.Addr().String()
	closed := closedAddress(t)
	standInSystem(t, "HTTPS_PROXY="+testProxyAddress(proxyAt), "HTTP_PROXY="+testProxyAddress(proxyAt))
	d := newDesk(t)
	d.signIn()
	d.m.WaitCertificates()

	try := func(in hosttools.ProxyInput, address string) hosttools.ProxyTest {
		t.Helper()
		got, err := d.m.TestProxy(context.Background(), in, address)
		if err != nil {
			t.Fatalf("%s: %v", address, err)
		}
		if data, _ := json.Marshal(got); proxyLeak(string(data)) != "" {
			t.Fatalf("the page is shown the password: %s", data)
		}
		return got
	}
	manual := manualProxy(proxyAt)
	via := "http://" + proxyAt

	// A certificate the tools do not trust.
	if got := try(manual, "https://example.com/"); got.Outcome != hosttools.ProxyCertificate || got.Via != via || got.Detail == "" {
		t.Fatalf("%+v", got)
	}
	// With the company's list of authorities, which holds it: reached.
	bundle := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(bundle, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: site.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	d.m.SetBundle(bundle)
	if got := try(manual, "example.com"); got.Outcome != hosttools.ProxyReached || got.Status != http.StatusNoContent || got.Via != via ||
		got.Address != "https://example.com" {
		t.Fatalf("%+v", got)
	}
	// The proxy refuses the sign-in, or wants one.
	wrong := manual
	wrong.Password = strings.Join([]string{"not", "it"}, "-")
	if got := try(wrong, "https://example.com/"); got.Outcome != hosttools.ProxyAuth || got.Status != http.StatusProxyAuthRequired {
		t.Fatalf("%+v", got)
	}
	anonymous := manual
	anonymous.User, anonymous.Password = "", ""
	if got := try(anonymous, "https://example.com/"); got.Outcome != hosttools.ProxyAuth || got.Status != http.StatusProxyAuthRequired {
		t.Fatalf("%+v", got)
	}
	// The proxy cannot reach the address.
	if got := try(manual, "https://nowhere.example.com/"); got.Outcome != hosttools.ProxyNoRoute || got.Status != http.StatusBadGateway || got.Via != via {
		t.Fatalf("%+v", got)
	}
	// The proxy refuses the address: through CONNECT, or as its answer to a
	// plain http:// request; a gateway's answer is the proxy's no route.
	for address, want := range map[string]struct {
		outcome string
		status  int
	}{
		"https://blocked.example.com/": {hosttools.ProxyRefused, http.StatusForbidden},
		"http://blocked.example.com/":  {hosttools.ProxyRefused, http.StatusForbidden},
		"https://rude.example.com/":    {hosttools.ProxyRefused, http.StatusMethodNotAllowed},
		"https://busy.example.com/":    {hosttools.ProxyNoRoute, http.StatusServiceUnavailable},
		"http://busy.example.com/":     {hosttools.ProxyNoRoute, http.StatusServiceUnavailable},
	} {
		if got := try(manual, address); got.Outcome != want.outcome || got.Status != want.status || got.Via != via {
			t.Errorf("%s: %+v", address, got)
		}
	}
	// The proxy is not there.
	gone := manual
	gone.Address = closed
	if got := try(gone, "https://example.com/"); got.Outcome != hosttools.ProxyUnreachable || got.Via != "http://"+closed || got.Detail == "" {
		t.Fatalf("%+v", got)
	}
	// Directly: reached, or not.
	none := hosttools.ProxyInput{Mode: hosttools.ProxyNone}
	if got := try(none, site.URL); got.Outcome != hosttools.ProxyReached || got.Via != "" || got.Status != http.StatusNoContent {
		t.Fatalf("%+v", got)
	}
	if got := try(none, "https://"+closed); got.Outcome != hosttools.ProxyNoRoute || got.Via != "" {
		t.Fatalf("%+v", got)
	}
	// The system's, as the tools would get it, shown without its sign-in.
	if got := try(hosttools.ProxyInput{Mode: hosttools.ProxySystem}, "https://example.com"); got.Outcome != hosttools.ProxyReached || got.Via != via {
		t.Fatalf("%+v", got)
	}
	// A blank password is the one saved; trying saves nothing.
	d.saveProxy(manual)
	blank := manual
	blank.Password = ""
	if got := try(blank, "https://example.com"); got.Outcome != hosttools.ProxyReached {
		t.Fatalf("%+v", got)
	}
	try(hosttools.ProxyInput{Mode: hosttools.ProxyNone}, site.URL)
	if v := d.m.ProxyView(); v.Mode != hosttools.ProxyManual || !v.HasPassword {
		t.Fatalf("%+v", v)
	}
	// Another proxy, which would take the same sign-in: the saved password is
	// not handed to it.
	second := httptest.NewServer(&connectProxy{routes: stand.routes})
	defer second.Close()
	elsewhere := blank
	elsewhere.Address = second.Listener.Addr().String()
	if got := try(elsewhere, "https://example.com"); got.Outcome != hosttools.ProxyAuth || got.Via != "http://"+elsewhere.Address {
		t.Fatalf("%+v", got)
	}
	// Not tried at all.
	for _, c := range []struct {
		in      hosttools.ProxyInput
		address string
	}{{manual, ""}, {manual, "ftp://example.com"}, {manual, "https://me:x@example.com"}, {hosttools.ProxyInput{Mode: hosttools.ProxyManual, Address: "socks5://" + proxyAt}, "https://example.com"}} {
		if got, err := d.m.TestProxy(context.Background(), c.in, c.address); err == nil {
			t.Errorf("%q was tried: %+v", c.address, got)
		}
	}
}

// An https:// proxy is reached over TLS, with the authorities the Test
// trusts: the tools get it as it is written, with its scheme, and so do
// Spark's own requests for a connector. A proxy that speaks plain HTTP,
// saved as https://, is told as that.
func TestAnHTTPSProxy(t *testing.T) {
	site := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	defer site.Close()
	routes := map[string]string{"example.com:443": site.Listener.Addr().String()}
	secure := httptest.NewTLSServer(&connectProxy{routes: routes})
	defer secure.Close()
	plain := httptest.NewServer(&connectProxy{routes: routes})
	defer plain.Close()
	standInSystem(t)
	d := newDesk(t)
	d.signIn()
	d.switchOn("jira")
	d.m.WaitCertificates()
	// httptest gives every server one certificate, for 127.0.0.1 and example.com.
	bundle := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(bundle, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: site.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	d.m.SetBundle(bundle)
	try := func(in hosttools.ProxyInput) hosttools.ProxyTest {
		t.Helper()
		got, err := d.m.TestProxy(context.Background(), in, "https://example.com/")
		if err != nil {
			t.Fatal(err)
		}
		if data, _ := json.Marshal(got); proxyLeak(string(data)) != "" {
			t.Fatalf("the page is shown the password: %s", data)
		}
		return got
	}

	secureAt := secure.Listener.Addr().String()
	if got := try(manualProxy("https://" + secureAt)); got.Outcome != hosttools.ProxyReached || got.Status != http.StatusNoContent || got.Via != "https://"+secureAt {
		t.Fatalf("through an https:// proxy: %+v", got)
	}
	plainAt := plain.Listener.Addr().String()
	if got := try(manualProxy("HTTPS://" + plainAt)); got.Outcome != hosttools.ProxyIsHTTP || got.Via != "https://"+plainAt || got.Detail == "" {
		t.Fatalf("a plain HTTP proxy saved as https://: %+v", got)
	}
	if got := try(manualProxy("http://" + plainAt)); got.Outcome != hosttools.ProxyReached {
		t.Fatalf("the same proxy as http://: %+v", got)
	}

	// The tools, and Spark's own requests, get it with its scheme.
	v := d.saveProxy(manualProxy("https://Proxy.Test:3129"))
	if v.Address != "https://proxy.test:3129" {
		t.Fatalf("%+v", v)
	}
	address := strings.Replace(testProxyAddress("proxy.test:3129"), "http://", "https://", 1)
	want := map[string]string{"HTTPS_PROXY": address, "HTTP_PROXY": address, "NO_PROXY": "localhost,127.0.0.1,::1,.corp.example,10.1.2.3"}
	if got := d.proxyOf("jira"); !maps.Equal(got, want) {
		t.Fatalf("%v\nwant %v", got, want)
	}
	req, _ := http.NewRequest(http.MethodGet, "https://api.github.com/user", nil)
	if u, err := d.m.ProxyFor(req); err != nil || u == nil || u.Scheme != "https" || u.Host != "proxy.test:3129" {
		t.Fatalf("Spark's own request goes through %v, %v", u, err)
	}
}

// What the Mobile tab's recording core prints, on either output, reaches the
// member (its first line, and its last ones when it fails) without the
// password: through the pipes its setup made, or a writer of its own.
func TestARecordingCoreSaysNoPassword(t *testing.T) {
	standInSystem(t)
	d := newDesk(t)
	d.signIn()
	d.switchOn("jira")
	d.saveProxy(manualProxy("proxy.test:3128"))
	mark := hosttools.HiddenMark
	for _, both := range []bool{true, false} {
		var stdout, stderr io.ReadCloser
		var said bytes.Buffer
		b, err := d.m.StartBackground("jira", []string{"proxy-env"}, t.TempDir(), nil, func(cmd *exec.Cmd) error {
			var err error
			if stdout, err = cmd.StdoutPipe(); err != nil {
				return err
			}
			if both {
				stderr, err = cmd.StderrPipe()
				return err
			}
			cmd.Stderr = &said
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		errOut := make(chan []byte, 1)
		go func() {
			if stderr == nil {
				errOut <- nil
				return
			}
			data, _ := io.ReadAll(stderr)
			errOut <- data
		}()
		out, _ := io.ReadAll(stdout)
		piped := <-errOut
		select {
		case <-b.Done():
		case <-time.After(20 * time.Second):
			t.Fatal("it did not end")
		}
		told := string(piped) + said.String()
		for _, text := range []string{string(out), told} {
			if form := proxyLeak(text); form != "" {
				t.Fatalf("both pipes %v: %q is in\n%s", both, form, text)
			}
		}
		if !strings.Contains(string(out), "HTTPS_PROXY=http://"+mark+"@proxy.test:3128\n") || !strings.Contains(string(out), "split="+mark+"\n") ||
			!strings.Contains(told, "proxyconnect tcp: http://"+mark+"@proxy.test:3128: connection refused") {
			t.Fatalf("both pipes %v:\n%s\n%s", both, out, told)
		}
	}
}

// The record of what ran takes out the password the run was handed, also
// when another one is saved while it runs.
func TestTheRecordHidesThePasswordItsRunWasGiven(t *testing.T) {
	standInSystem(t)
	d := newDesk(t)
	d.signIn()
	d.switchOn("jira")
	d.saveProxy(manualProxy("proxy.test:3128"))

	workspace := t.TempDir()
	runner := &hosttools.Runner{Agent: "demo", Folder: filepath.Join(workspace, ".spark"), Workspace: workspace,
		Poll: 20 * time.Millisecond, Lookup: d.m.Lookup, Log: d.m.Log}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { runner.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	time.Sleep(80 * time.Millisecond)

	gate := t.TempDir()
	answered := make(chan error, 1)
	go func() {
		answer, err := hosttools.Call(context.Background(), runner.Folder, []string{"jira", "gate", gate, testProxyAddress("proxy.test:3128")}, "/workspace", nil)
		if err == nil && (answer.Exit != 0 || proxyLeak(answer.Out+answer.Err) != "") {
			err = errors.New(answer.Out + answer.Err)
		}
		answered <- err
	}()
	for started := time.Now(); ; {
		if _, err := os.Stat(filepath.Join(gate, "started")); err == nil {
			break
		}
		if time.Since(started) > time.Minute {
			t.Fatal("the tool did not start")
		}
		time.Sleep(25 * time.Millisecond)
	}
	// The member saves another password while it runs.
	other := manualProxy("proxy.test:3128")
	other.Password = "x" + testProxyPassword()
	d.saveProxy(other)
	if err := os.WriteFile(filepath.Join(gate, "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := <-answered; err != nil {
		t.Fatal(err)
	}
	logged := filepath.Join(d.data, "logs", "tools.log")
	for i := 0; ; i++ {
		data, _ := os.ReadFile(logged)
		if bytes.Contains(data, []byte(`"gate"`)) {
			if form := proxyLeak(string(data)); form != "" || !bytes.Contains(data, []byte("http://"+hosttools.HiddenMark+"@proxy.test:3128")) {
				t.Fatalf("%q is in the record:\n%s", form, data)
			}
			break
		}
		if i == 200 {
			t.Fatalf("not logged:\n%s", data)
		}
		time.Sleep(25 * time.Millisecond)
	}
}
