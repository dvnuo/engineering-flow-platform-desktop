package hosttools

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

// proxyTestPassword is a password with every kind of character an address
// must write as %XX, made as the test runs: secret scanning reads the source.
func proxyTestPassword() string { return strings.Join([]string{"p@ss", "w:rd/", "ä%+ 1"}, "") }

const proxyTestUser = `corp\demo.member`

// leak names the form of the password text still holds; "" for none.
func leak(text, user, pass string) string {
	for _, form := range []string{pass, escapeAll(pass), url.QueryEscape(pass), url.PathEscape(pass), user + ":" + pass,
		base64.StdEncoding.EncodeToString([]byte(user + ":" + pass))} {
		if strings.Contains(text, form) {
			return form
		}
	}
	return ""
}

func TestRedactorTakesThePasswordOutWhereverItIsCut(t *testing.T) {
	user, pass := proxyTestUser, proxyTestPassword()
	p := proxySetting{Mode: ProxyManual, Address: "http://proxy.test:3128", User: user, Password: pass}
	forms := p.hidden()
	text := "HTTPS_PROXY=" + p.url() + "\nraw=" + pass + "\npair=" + user + ":" + pass +
		"\nbasic=Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+pass)) +
		"\nquery=" + url.QueryEscape(pass) + "\ngo=" + url.UserPassword(user, pass).String() + "\nend\n"
	for cut := 0; cut <= len(text); cut++ {
		var b strings.Builder
		r := newRedactor(&b, forms)
		_, _ = r.Write([]byte(text[:cut]))
		_, _ = r.Write([]byte(text[cut:]))
		r.Flush()
		got := b.String()
		if form := leak(got, user, pass); form != "" {
			t.Fatalf("cut at %d: %q is left in\n%s", cut, form, got)
		}
		if !strings.Contains(got, hiddenMark+"@proxy.test:3128\n") || !strings.HasSuffix(got, "\nend\n") || strings.Count(got, hiddenMark) != 6 {
			t.Fatalf("cut at %d:\n%s", cut, got)
		}
	}
	// A byte at a time.
	var b strings.Builder
	r := newRedactor(&b, forms)
	for i := 0; i < len(text); i++ {
		_, _ = r.Write([]byte{text[i]})
	}
	r.Flush()
	if form := leak(b.String(), user, pass); form != "" || !strings.HasSuffix(b.String(), "\nend\n") {
		t.Fatalf("%q is left in\n%s", form, b.String())
	}
	// Nothing to hide: what comes goes on as it is.
	var plain strings.Builder
	r = newRedactor(&plain, nil)
	_, _ = r.Write([]byte(text))
	if plain.String() != text {
		t.Fatalf("%q", plain.String())
	}
}

func TestAShortPasswordIsHiddenOnlyWithItsUserName(t *testing.T) {
	forms := secretForms("me", "ab")
	got := hide("labels=ab; proxy=http://me:ab@proxy.test:3128", forms)
	if got != "labels=ab; proxy=http://"+hiddenMark+"@proxy.test:3128" {
		t.Fatal(got)
	}
	if secretForms("me", "") != nil {
		t.Fatal("forms of no password")
	}
}

func TestProxyAddressesAndDirectLists(t *testing.T) {
	for typed, want := range map[string]string{
		"Proxy.Example.com:8080":          "http://proxy.example.com:8080",
		" http://proxy.example.com:3128/": "http://proxy.example.com:3128",
		"HTTP://10.0.0.1:80":              "http://10.0.0.1:80",
		"[fd00::1]:3128":                  "http://[fd00::1]:3128",
	} {
		if got, err := cleanProxyAddress(typed); err != nil || got != want {
			t.Errorf("%q: %q, %v", typed, got, err)
		}
	}
	pass := proxyTestPassword()
	for _, typed := range []string{"", "proxy.example.com", "https://proxy.example.com:443", "socks5://proxy.example.com:1080",
		"socks5h://proxy.example.com:1080", "ftp://proxy.example.com:21", "http://me:" + url.QueryEscape(pass) + "@proxy.example.com:8080",
		"proxy.example.com:0", "proxy.example.com:70000", "proxy.example.com:80/path", "proxy.example.com:80?x=1", ":8080"} {
		got, err := cleanProxyAddress(typed)
		if err == nil {
			t.Errorf("%q was taken as %q", typed, got)
			continue
		}
		if leak(err.Error(), "me", pass) != "" {
			t.Errorf("the error repeats the password: %v", err)
		}
	}

	direct, err := cleanDirect([]string{"*.Corp.Example; 10.*", " .other.example ,jira.example:8443", "*.corp.example", "192.168.1.0/24"})
	if err != nil || strings.Join(direct, ",") != "*.corp.example,10.*,.other.example,jira.example:8443,192.168.1.0/24" {
		t.Fatalf("%q, %v", direct, err)
	}
	p := proxySetting{Mode: ProxyManual, Address: "http://proxy.test:3128", Direct: direct}
	if got := strings.Join(p.noProxy(), ","); got != "localhost,127.0.0.1,::1,.corp.example,10.0.0.0/8,.other.example,jira.example:8443,192.168.1.0/24" {
		t.Fatal(got)
	}
	for _, bad := range [][]string{{"a*b.example"}, {"*.*.example"}, {strings.Repeat("x", 254)}} {
		if _, err := cleanDirect(bad); err == nil {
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
	// An empty password keeps the one kept; clearPassword forgets it, in any choice.
	got, err = kept.with(ProxyInput{Mode: ProxyManual, Address: "proxy.test:3128", User: "me"})
	if err != nil || got.Password != pass || len(got.Direct) != 0 {
		t.Fatalf("%+v, %v", got, err)
	}
	if got, err = kept.with(ProxyInput{Mode: ProxySystem, ClearPassword: true}); err != nil || got.Password != "" || got.User != "me" {
		t.Fatalf("%+v, %v", got, err)
	}
	if got, err = kept.with(ProxyInput{}); err != nil || got.Mode != ProxySystem {
		t.Fatalf("%+v, %v", got, err)
	}
	for _, in := range []ProxyInput{
		{Mode: "pac"},
		{Mode: ProxyManual, Address: "proxy.test:3128", User: "", Password: pass},
		{Mode: ProxyManual, Address: "proxy.test:3128", User: "me", Password: "two\nlines"},
		{Mode: ProxyManual, Address: "proxy.test:3128", User: "me\tyou"},
		{Mode: ProxyManual, Address: "https://proxy.test:3128"},
	} {
		if _, err := (proxySetting{Mode: ProxySystem}).with(in); err == nil {
			t.Errorf("%+v was taken", in)
		} else if strings.Contains(err.Error(), pass) {
			t.Errorf("the error repeats the password: %v", err)
		}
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
	p := proxySetting{Mode: ProxyManual, Address: "http://proxy.test:3128", User: proxyTestUser, Password: pass, Direct: []string{"*.corp.example", "10.*"}}
	env := p.mobileAutoProxy(s)
	if strings.Join(env, "\n") != proxyUserVar+"="+proxyTestUser+"\n"+proxyPassVar+"="+pass {
		t.Fatal(env)
	}
	account = s["browserstack"].(map[string]any)
	if got := show(account["http_proxy"]); got != `{"no_proxy_hosts":["localhost","127.0.0.1","::1",".corp.example"],"proxy_host":"proxy.test","proxy_pass_env":"SPARK_PROXY_PASSWORD","proxy_port":3128,"proxy_user_env":"SPARK_PROXY_USER"}` {
		t.Fatal(got)
	}
	if got := show(account["local"]); got != `{"force_local":true,"mode":"auto","proxy_host":"proxy.test","proxy_pass_env":"SPARK_PROXY_PASSWORD","proxy_port":3128,"proxy_user_env":"SPARK_PROXY_USER"}` {
		t.Fatal(got)
	}
	if leak(show(s), proxyTestUser, pass) != "" {
		t.Fatal("the settings hold the password")
	}
	// No sign-in: no variables.
	s = section()
	if env := (proxySetting{Mode: ProxyManual, Address: "http://proxy.test:3128"}).mobileAutoProxy(s); env != nil ||
		strings.Contains(show(s), "_env") {
		t.Fatalf("%v %s", env, show(s))
	}
}
