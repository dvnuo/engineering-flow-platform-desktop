package hosttools

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/url"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// proxyTestPassword is a password with every kind of character an address
// must write as %XX and JSON must escape, made as the test runs: secret
// scanning reads the source.
func proxyTestPassword() string { return strings.Join([]string{"p@ss", "w:rd/", `%+ 1"\<&>`}, "") }

func proxyTestUser() string { return strings.Join([]string{"corp", "\\", `demo.member`}, "") }

// lowerHex is s with the hex digits of every %XX in small letters.
func lowerHex(s string) string {
	return regexp.MustCompile(`%[0-9A-F]{2}`).ReplaceAllStringFunc(s, strings.ToLower)
}

// jsonOf is s as JSON writes it inside a string, HTML's characters escaped or not.
func jsonOf(s string, escapeHTML bool) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(escapeHTML)
	_ = enc.Encode(s)
	return strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(b.String()), `"`), `"`)
}

// passwordForms are the ways a password shows in what a tool prints.
func passwordForms(user, pass string) []string {
	pair := user + ":" + pass
	return []string{pass, escapeAll(pass), lowerHex(escapeAll(pass)), url.QueryEscape(pass), lowerHex(url.QueryEscape(pass)), url.PathEscape(pass),
		jsonOf(pass, true), jsonOf(pass, false), pair, jsonOf(pair, true), jsonOf(pair, false), base64.StdEncoding.EncodeToString([]byte(pair))}
}

// leak names the form of the password text still holds; "" for none.
func leak(text, user, pass string) string {
	for _, form := range passwordForms(user, pass) {
		if strings.Contains(text, form) {
			return form
		}
	}
	return ""
}

func TestRedactorTakesThePasswordOutWhereverItIsCut(t *testing.T) {
	user, pass := proxyTestUser(), proxyTestPassword()
	p := proxySetting{Mode: ProxyManual, Address: "http://proxy.test:3128", User: user, Password: pass}
	forms := p.hidden()
	values := append(passwordForms(user, pass), url.UserPassword(user, pass).String(), lowerHex(escapeAll(user)+":"+escapeAll(pass)))
	var text, want strings.Builder
	text.WriteString("HTTPS_PROXY=" + p.url() + "\n")
	want.WriteString("HTTPS_PROXY=http://" + hiddenMark + "@proxy.test:3128\n")
	for i, v := range values {
		text.WriteString("v" + string(rune('a'+i)) + "=" + v + ";\n")
		want.WriteString("v" + string(rune('a'+i)) + "=" + hiddenMark + ";\n")
	}
	text.WriteString("end\n")
	want.WriteString("end\n")
	for cut := 0; cut <= text.Len(); cut++ {
		var b strings.Builder
		r := newRedactor(&b, forms)
		_, _ = r.Write([]byte(text.String()[:cut]))
		_, _ = r.Write([]byte(text.String()[cut:]))
		r.Flush()
		if got := b.String(); got != want.String() {
			t.Fatalf("cut at %d: %q is left in\n%s", cut, leak(got, user, pass), got)
		}
	}
	// A byte at a time.
	var b strings.Builder
	r := newRedactor(&b, forms)
	for i := 0; i < text.Len(); i++ {
		_, _ = r.Write([]byte{text.String()[i]})
	}
	r.Flush()
	if b.String() != want.String() {
		t.Fatalf("%q is left in\n%s", leak(b.String(), user, pass), b.String())
	}
	// Nothing to hide: what comes goes on as it is.
	var plain strings.Builder
	r = newRedactor(&plain, nil)
	_, _ = r.Write([]byte(text.String()))
	if plain.String() != text.String() {
		t.Fatalf("%q", plain.String())
	}
}

func TestAShortPasswordIsHiddenOnlyWithItsUserName(t *testing.T) {
	answer := `{"ok":true,"key":"PROJ-1234","note":"abcdefg"}`
	for _, pass := range []string{"true", "1234", "abcdefg"} {
		forms := secretForms("me", pass)
		if got := hide(answer, forms); got != answer {
			t.Errorf("%s: %s", pass, got)
		}
		said := "proxy=http://me:" + pass + "@proxy.test:3128 " + jsonOf("me:"+pass, true)
		if got := hide(said, forms); got != "proxy=http://"+hiddenMark+"@proxy.test:3128 "+hiddenMark {
			t.Errorf("%s: %s", pass, got)
		}
	}
	// Eight characters: alone too.
	pass := strings.Repeat("ab", 4)
	if got := hide("note="+pass, secretForms("me", pass)); got != "note="+hiddenMark {
		t.Fatal(got)
	}
	if secretForms("me", "") != nil {
		t.Fatal("forms of no password")
	}
}

func TestARedactorAfterItsFlush(t *testing.T) {
	pass := proxyTestPassword()
	forms := secretForms(proxyTestUser(), pass)

	// What a program the tool left running writes after the end is passed on
	// at once, whole forms still taken out.
	var b strings.Builder
	r := newRedactor(&b, forms)
	_, _ = r.Write([]byte("before\n"))
	r.Flush()
	_, _ = r.Write([]byte("late " + pass + " " + pass[:4]))
	if got := b.String(); got != "before\nlate "+hiddenMark+" "+pass[:4] {
		t.Fatalf("%q", got)
	}

	// A Flush that comes while a write is under way waits for it: what was
	// held back comes after what was written before it.
	out := &slowWriter{entered: make(chan struct{}), release: make(chan struct{})}
	r = newRedactor(out, forms)
	go func() { _, _ = r.Write([]byte("first " + pass[:5])) }()
	<-out.entered
	flushed := make(chan struct{})
	go func() { r.Flush(); close(flushed) }()
	select {
	case <-flushed:
	case <-time.After(150 * time.Millisecond):
	}
	close(out.release)
	<-flushed
	if got := out.String(); got != "first "+pass[:5] {
		t.Fatalf("%q", got)
	}
}

// slowWriter holds its first write until it is let go.
type slowWriter struct {
	mu      sync.Mutex
	b       strings.Builder
	calls   int
	entered chan struct{}
	release chan struct{}
}

func (w *slowWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	w.calls++
	first := w.calls == 1
	w.mu.Unlock()
	if first {
		close(w.entered)
		<-w.release
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.Write(p)
}

func (w *slowWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.String()
}

var _ io.Writer = (*slowWriter)(nil)

func TestProxyAddressesAndDirectLists(t *testing.T) {
	for typed, want := range map[string]string{
		"Proxy.Example.com:8080":          "http://proxy.example.com:8080",
		" http://proxy.example.com:3128/": "http://proxy.example.com:3128",
		"HTTP://10.0.0.1:80":              "http://10.0.0.1:80",
		"[fd00::1]:3128":                  "http://[fd00::1]:3128",
		"HTTPS://Proxy.Example.com:443/":  "https://proxy.example.com:443",
	} {
		if got, err := cleanProxyAddress(typed); err != nil || got != want {
			t.Errorf("%q: %q, %v", typed, got, err)
		}
	}
	pass := proxyTestPassword()
	for _, typed := range []string{"", "proxy.example.com", "https://proxy.example.com", "socks5://proxy.example.com:1080",
		"socks5h://proxy.example.com:1080", "ftp://proxy.example.com:21", "http://me:" + url.QueryEscape(pass) + "@proxy.example.com:8080",
		"proxy.example.com:0", "proxy.example.com:70000", "proxy.example.com:80/path", "proxy.example.com:80?x=1", ":8080",
		"fd00::1:3128", "http://fd00::1:3128"} {
		got, err := cleanProxyAddress(typed)
		if err == nil {
			t.Errorf("%q was taken as %q", typed, got)
			continue
		}
		if leak(err.Error(), "me", pass) != "" {
			t.Errorf("the error repeats the password: %v", err)
		}
	}
	// An IPv6 address without brackets: the member is told to add them.
	for _, typed := range []string{"fd00::1:3128", "http://fd00::1:3128"} {
		if _, err := cleanProxyAddress(typed); err == nil || !strings.Contains(err.Error(), "in brackets") {
			t.Errorf("%q: %v", typed, err)
		}
	}

	direct, err := cleanDirect([]string{"*.Corp.Example; 10.1.2.3", " .other.example ,jira.example", "*.corp.example", "fd00::5 build_01.lab"})
	if err != nil || strings.Join(direct, ",") != ".corp.example,10.1.2.3,.other.example,jira.example,fd00::5,build_01.lab" {
		t.Fatalf("%q, %v", direct, err)
	}
	p := proxySetting{Mode: ProxyManual, Address: "http://proxy.test:3128", Direct: direct}
	if got := strings.Join(p.noProxy(), ","); got != "localhost,127.0.0.1,::1,.corp.example,10.1.2.3,.other.example,jira.example,fd00::5,build_01.lab" {
		t.Fatal(got)
	}
	// Ranges and <local>: not every tool reads them, and the member is told so.
	for _, item := range []string{"10.*", "10.0.0.0/8", "<local>", "*", "192.168.*.*", "fd00::/8"} {
		if _, err := cleanDirect([]string{"jira.example, " + item}); err == nil || !strings.Contains(err.Error(), "not every tool reads") {
			t.Errorf("%q: %v", item, err)
		}
	}
	for _, bad := range []string{"a*b.example", "*.*.example", strings.Repeat("x", 254), "jira.example:8443", "-x.example", "x..example", "[fd00::5]"} {
		if _, err := cleanDirect([]string{bad}); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
	many := make([]string, 201)
	for i := range many {
		many[i] = "h" + strings.Repeat("x", i%50) + ".example" + string(rune('a'+i%26)) + strings.Repeat("y", i/26)
	}
	if _, err := cleanDirect(many); err == nil {
		t.Error("201 addresses were taken")
	}
}

func TestProxyChoiceChanges(t *testing.T) {
	pass := proxyTestPassword()
	kept := proxySetting{Mode: ProxyManual, Address: "http://proxy.test:3128", User: "me", Password: pass, Direct: []string{".corp.example"}}
	// Another choice keeps what was typed for the next time.
	got, err := kept.with(ProxyInput{Mode: ProxyNone, Address: "ignored:1"})
	if err != nil || got.Mode != ProxyNone || got.Address != kept.Address || got.Password != pass || len(got.Direct) != 1 {
		t.Fatalf("%+v, %v", got, err)
	}
	// An empty password keeps the one kept, for the proxy and the user name
	// it was saved with however the address is typed; clearPassword forgets
	// it, in any choice.
	for _, address := range []string{"proxy.test:3128", "HTTP://Proxy.Test:3128/"} {
		got, err = kept.with(ProxyInput{Mode: ProxyManual, Address: address, User: " me "})
		if err != nil || got.Password != pass || len(got.Direct) != 0 {
			t.Fatalf("%+v, %v", got, err)
		}
	}
	if got, err = (proxySetting{Mode: ProxyNone, Address: kept.Address, User: "me", Password: pass}).with(ProxyInput{Mode: ProxyManual, Address: "proxy.test:3128", User: "me"}); err != nil || got.Password != pass {
		t.Fatalf("%+v, %v", got, err)
	}
	if got, err = kept.with(ProxyInput{Mode: ProxySystem, ClearPassword: true}); err != nil || got.Password != "" || got.User != "me" {
		t.Fatalf("%+v, %v", got, err)
	}
	if got, err = kept.with(ProxyInput{}); err != nil || got.Mode != ProxySystem {
		t.Fatalf("%+v, %v", got, err)
	}
	// Another proxy, or another user name: the kept password is not handed to it.
	for _, in := range []ProxyInput{
		{Mode: ProxyManual, Address: "other.test:3128", User: "me"},
		{Mode: ProxyManual, Address: "proxy.test:8080", User: "me"},
		{Mode: ProxyManual, Address: "proxy.test:3128", User: "you"},
	} {
		if got, err = kept.with(in); err != nil || got.Password != "" {
			t.Errorf("%+v: %+v, %v", in, got, err)
		}
	}
	// With a password typed, it is that one.
	if got, err = kept.with(ProxyInput{Mode: ProxyManual, Address: "other.test:3128", User: "me", Password: "x" + pass}); err != nil || got.Password != "x"+pass {
		t.Fatalf("%+v, %v", got, err)
	}

	accented := strings.Join([]string{"p", "\u00e4", "ssword"}, "")
	for _, in := range []ProxyInput{
		{Mode: "pac"},
		{Mode: ProxyManual, Address: "proxy.test:3128", User: "", Password: pass},
		{Mode: ProxyManual, Address: "proxy.test:3128", User: "me", Password: "two\nlines"},
		{Mode: ProxyManual, Address: "proxy.test:3128", User: "me\tyou"},
		{Mode: ProxyManual, Address: "socks5://proxy.test:3128"},
		// Printable ASCII alone, and no space at either end of the password.
		{Mode: ProxyManual, Address: "proxy.test:3128", User: "m\u00e9", Password: pass},
		{Mode: ProxyManual, Address: "proxy.test:3128", User: "me", Password: accented},
		{Mode: ProxyManual, Address: "proxy.test:3128", User: "me", Password: "tab\t" + pass},
		{Mode: ProxyManual, Address: "proxy.test:3128", User: "me", Password: " " + pass},
		{Mode: ProxyManual, Address: "proxy.test:3128", User: "me", Password: pass + " "},
		{Mode: ProxyManual, Address: "proxy.test:3128", User: "me", Direct: []string{"10.0.0.0/8"}},
	} {
		_, err := (proxySetting{Mode: ProxySystem}).with(in)
		switch {
		case err == nil:
			t.Errorf("%+v was taken", in)
		case strings.Contains(err.Error(), pass) || strings.Contains(err.Error(), accented):
			t.Errorf("the error repeats the password: %v", err)
		}
	}
	if _, err := (proxySetting{Mode: ProxySystem}).with(ProxyInput{Mode: ProxyManual, Address: "proxy.test:3128", User: "me", Password: accented}); err == nil ||
		!strings.Contains(err.Error(), "cannot send other characters") {
		t.Errorf("%v", err)
	}
	if _, err := (proxySetting{Mode: ProxySystem}).with(ProxyInput{Mode: ProxyManual, Address: "proxy.test:3128", User: "me", Password: pass + " "}); err == nil ||
		!strings.Contains(err.Error(), "begins or ends with a space") {
		t.Errorf("%v", err)
	}
}

func TestMobileAutoIsToldTheProxyInItsOwnSettings(t *testing.T) {
	section := func() map[string]any {
		return map[string]any{"default_provider": "browserstack", "browserstack": map[string]any{
			"username": "demo", "access_key": "${EFPD_S1}",
			"http_proxy": map[string]any{"proxy_host": "from.portal", "proxy_port": 1},
			"local":      map[string]any{"mode": "auto", "proxy_host": "from.portal", "force_local": true},
		}}
	}
	pass := proxyTestPassword()

	// The system's: as it came.
	s := section()
	if env := (proxySetting{Mode: ProxySystem}).mobileAutoProxy(s); env != nil || !reflect.DeepEqual(s, section()) {
		t.Fatalf("%v\n%v", env, s)
	}
	// Only this computer's phones: nothing to tell.
	phones := map[string]any{"local_devices": map[string]any{"enabled": true}}
	if env := (proxySetting{Mode: ProxyManual, Address: "http://proxy.test:3128"}).mobileAutoProxy(phones); env != nil || len(phones) != 1 {
		t.Fatalf("%v %v", env, phones)
	}

	show := func(v any) string { data, _ := json.Marshal(v); return string(data) }
	s = section()
	if env := (proxySetting{Mode: ProxyNone}).mobileAutoProxy(s); env != nil {
		t.Fatal(env)
	}
	account := s["browserstack"].(map[string]any)
	if got := show(account["http_proxy"]); got != `{"disable_proxy_discovery":true}` {
		t.Fatal(got)
	}
	if got := show(account["local"]); got != `{"disable_proxy_discovery":true,"force_local":true,"mode":"auto"}` {
		t.Fatal(got)
	}

	s = section()
	p := proxySetting{Mode: ProxyManual, Address: "http://proxy.test:3128", User: proxyTestUser(), Password: pass, Direct: []string{".corp.example", "10.1.2.3"}}
	env := p.mobileAutoProxy(s)
	if strings.Join(env, "\n") != proxyUserVar+"="+proxyTestUser()+"\n"+proxyPassVar+"="+pass {
		t.Fatal(env)
	}
	account = s["browserstack"].(map[string]any)
	if got := show(account["http_proxy"]); got != `{"no_proxy_hosts":["localhost","127.0.0.1","::1",".corp.example","10.1.2.3"],"proxy_host":"proxy.test","proxy_pass_env":"SPARK_PROXY_PASSWORD","proxy_port":3128,"proxy_user_env":"SPARK_PROXY_USER"}` {
		t.Fatal(got)
	}
	if got := show(account["local"]); got != `{"force_local":true,"mode":"auto","proxy_host":"proxy.test","proxy_pass_env":"SPARK_PROXY_PASSWORD","proxy_port":3128,"proxy_user_env":"SPARK_PROXY_USER"}` {
		t.Fatal(got)
	}
	if leak(show(s), proxyTestUser(), pass) != "" {
		t.Fatal("the settings hold the password")
	}
	// No sign-in: no variables.
	s = section()
	if env := (proxySetting{Mode: ProxyManual, Address: "http://proxy.test:3128"}).mobileAutoProxy(s); env != nil ||
		strings.Contains(show(s), "_env") {
		t.Fatalf("%v %s", env, show(s))
	}
	// An https:// proxy: mobile-auto and BrowserStack Local reach a proxy over
	// plain HTTP alone, so the fields that came go and none are written.
	s = section()
	if env := (proxySetting{Mode: ProxyManual, Address: "https://proxy.test:3129", User: proxyTestUser(), Password: pass}).mobileAutoProxy(s); env != nil {
		t.Fatal(env)
	}
	account = s["browserstack"].(map[string]any)
	if got := show(account); got != `{"access_key":"${EFPD_S1}","local":{"force_local":true,"mode":"auto"},"username":"demo"}` {
		t.Fatal(got)
	}
	// An IPv6 proxy, in brackets as mobile-auto reads a host.
	s = section()
	(proxySetting{Mode: ProxyManual, Address: "http://[fd00::5]:3128"}).mobileAutoProxy(s)
	account = s["browserstack"].(map[string]any)
	if got := show(account["http_proxy"].(map[string]any)["proxy_host"]) + show(account["local"].(map[string]any)["proxy_host"]); got != `"[fd00::5]""[fd00::5]"` {
		t.Fatal(got)
	}
}
