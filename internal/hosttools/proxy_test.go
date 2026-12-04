package hosttools

import (
	"strings"
	"testing"
)

func TestFixedProxy(t *testing.T) {
	never := func(winProxy, string) (string, bool) { t.Fatal("no script to ask"); return "", false }
	cases := []struct {
		static, bypass string
		targets        []string
		url, noProxy   string
	}{
		{"proxy.corp.example:8080", "", []string{"https://jira.corp.example"}, "http://proxy.corp.example:8080", ""},
		{"http=web:80;https=secure:443;ftp=files:21", "", []string{"https://jira.corp.example"}, "http://secure:443", ""},
		{"http=web:80;https=secure:443", "", []string{"http://jenkins.corp.example"}, "http://web:80", ""},
		{"http://proxy:3128", "*.corp.example;10.*;192.168.*;172.16.1.*;<local>;build01", nil, "http://proxy:3128",
			".corp.example,10.0.0.0/8,192.168.0.0/16,172.16.1.0/24,localhost,127.0.0.1,::1,build01"},
		{"proxy:8080", "*corp*;10.*.5.*;https://*.internal.example", nil, "http://proxy:8080", ".internal.example"},
		{"", "*.corp.example", []string{"https://jira.corp.example"}, "", ""},
	}
	for _, c := range cases {
		got := resolveProxy(winProxy{Static: c.static, Bypass: c.bypass}, c.targets, never)
		if got.URL != c.url || got.NoProxy != c.noProxy {
			t.Errorf("%q with %q: %+v, want %q and %q", c.static, c.bypass, got, c.url, c.noProxy)
		}
	}
}

func TestScriptProxyIsAskedPerAddress(t *testing.T) {
	script := func(_ winProxy, target string) (string, bool) {
		switch {
		case strings.Contains(target, "intranet"):
			return "", true // direct
		case strings.Contains(target, "broken"):
			return "", false
		}
		return "pac-proxy.corp.example:8080;backup.corp.example:8080", true
	}
	cfg := winProxy{ScriptURL: "http://wpad.corp.example/proxy.pac", Static: "ignored:1", Bypass: "*.ignored"}

	got := resolveProxy(cfg, []string{"https://jira.intranet.example/", "https://sts.amazonaws.com", "https://broken.example"}, script)
	if got.URL != "http://pac-proxy.corp.example:8080" || got.NoProxy != "jira.intranet.example" {
		t.Fatalf("%+v", got)
	}
	// Every address direct: no proxy at all.
	if got := resolveProxy(cfg, []string{"https://jira.intranet.example/"}, script); got.URL != "" || got.NoProxy != "" {
		t.Fatalf("%+v", got)
	}
	// The script gave no answer: fall back on the fixed proxy beside it.
	if got := resolveProxy(cfg, []string{"https://broken.example"}, script); got.URL != "http://ignored:1" || got.NoProxy != ".ignored" {
		t.Fatalf("%+v", got)
	}
}

func TestSystemProxyAnswers(t *testing.T) {
	// Whatever this machine has set: the call must come back, twice the same.
	first := SystemProxy([]string{"https://example.com/"})
	second := SystemProxy([]string{"https://example.com/"})
	if first != second {
		t.Fatalf("%+v then %+v", first, second)
	}
	t.Logf("this machine: %+v", first)
}

func TestProxyEnvKeepsWhatTheMemberSet(t *testing.T) {
	for _, name := range proxyEnvNames {
		t.Setenv(name, "")
	}
	t.Setenv("HTTPS_PROXY", "http://mine:3128")
	t.Setenv("NO_PROXY", ".local")
	got := strings.Join(proxyEnv([]string{"https://jira.example"}), " ")
	if got != "HTTPS_PROXY=http://mine:3128 NO_PROXY=.local" {
		t.Fatalf("%q", got)
	}
}
