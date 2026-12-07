package sysproxy

import (
	"strings"
	"testing"
)

// What a Mac prints for `scutil --proxy` with a proxy set by hand in System
// Settings, and what the tools are then given.
func TestAMacsFixedProxyIsReadFromScutil(t *testing.T) {
	cfg := parseScutil(`<dictionary> {
  ExceptionsList : <array> {
    0 : *.local
    1 : 169.254/16
    2 : 10/8
    3 : *.corp.example
    4 : intranet.example
  }
  ExcludeSimpleHostnames : 1
  FTPPassive : 1
  HTTPEnable : 1
  HTTPPort : 8080
  HTTPProxy : proxy.example
  HTTPSEnable : 1
  HTTPSPort : 8443
  HTTPSProxy : secure-proxy.example
  ProxyAutoConfigEnable : 0
  ProxyAutoDiscoveryEnable : 0
  SOCKSEnable : 0
}
`)
	if cfg.Static != "http=proxy.example:8080;https=secure-proxy.example:8443" || cfg.ScriptURL != "" || cfg.AutoDetect {
		t.Fatalf("read as %+v", cfg)
	}
	if cfg.Bypass != "*.local;169.254.0.0/16;10.0.0.0/8;*.corp.example;intranet.example;<local>" {
		t.Fatalf("the exceptions were read as %q", cfg.Bypass)
	}
	never := func(sysProxy, string) (string, bool) { return "", false }
	proxy := resolveProxy(cfg, []string{"https://jira.example/"}, never)
	if proxy.URL != "http://secure-proxy.example:8443" {
		t.Fatalf("the proxy for an https address is %q", proxy.URL)
	}
	for _, want := range []string{".local", "169.254.0.0/16", "10.0.0.0/8", ".corp.example", "intranet.example", "localhost"} {
		if !strings.Contains(","+proxy.NoProxy+",", ","+want+",") {
			t.Errorf("NO_PROXY %q lacks %s", proxy.NoProxy, want)
		}
	}
	if plain := resolveProxy(cfg, []string{"http://old.example/"}, never); plain.URL != "http://proxy.example:8080" {
		t.Errorf("the proxy for an http address is %q", plain.URL)
	}
}

func TestAMacWithoutAProxyOrWithOnlyAScriptGoesDirect(t *testing.T) {
	never := func(sysProxy, string) (string, bool) { return "", false }
	for name, out := range map[string]string{
		"nothing set":                  "<dictionary> {\n  HTTPEnable : 0\n  HTTPSEnable : 0\n  ProxyAutoConfigEnable : 0\n}\n",
		"a proxy that is switched off": "<dictionary> {\n  HTTPSEnable : 0\n  HTTPSPort : 8080\n  HTTPSProxy : proxy.example\n}\n",
		"no answer at all":             "",
	} {
		if cfg := parseScutil(out); cfg != (sysProxy{}) {
			t.Errorf("%s: read as %+v", name, cfg)
		}
	}
	// A configuration script is named, and not run on a Mac: the address is reached directly.
	cfg := parseScutil("<dictionary> {\n  ProxyAutoConfigEnable : 1\n  ProxyAutoConfigURLString : http://wpad.example/proxy.pac\n}\n")
	if cfg.ScriptURL != "http://wpad.example/proxy.pac" || cfg.Static != "" {
		t.Fatalf("read as %+v", cfg)
	}
	if proxy := resolveProxy(cfg, []string{"https://jira.example/"}, never); proxy.URL != "" {
		t.Errorf("a script nobody ran gave the proxy %q", proxy.URL)
	}
	// A script and a fixed proxy together: the fixed one is used.
	cfg = parseScutil("<dictionary> {\n  HTTPSEnable : 1\n  HTTPSPort : 3128\n  HTTPSProxy : 10.1.2.3\n  ProxyAutoConfigEnable : 1\n  ProxyAutoConfigURLString : http://wpad.example/proxy.pac\n  SOCKSEnable : 1\n  SOCKSPort : 1080\n  SOCKSProxy : socks.example\n}\n")
	if proxy := resolveProxy(cfg, []string{"https://jira.example/"}, never); proxy.URL != "http://10.1.2.3:3128" {
		t.Errorf("with a script and a fixed proxy the proxy is %q (%+v)", proxy.URL, cfg)
	}
}

func TestAMacsExceptionsAreWrittenAsNoProxyReadsThem(t *testing.T) {
	for item, want := range map[string]string{
		"169.254/16":      "169.254.0.0/16",
		"10/8":            "10.0.0.0/8",
		"192.168.1/24":    "192.168.1.0/24",
		"10.0.0.0/8":      "10.0.0.0/8",
		"*.local":         "*.local",
		"host.example":    "host.example",
		" spaced.example": "spaced.example",
		"10/40":           "",
		"a b":             "",
		"":                "",
	} {
		if got := macException(item); got != want {
			t.Errorf("macException(%q) = %q, want %q", item, got, want)
		}
	}
}
