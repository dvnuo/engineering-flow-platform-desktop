// Package sysproxy finds the proxy this computer uses for an address: the
// variables the app was started with, or else the system's own setting
// (Windows' Internet Options through WinHTTP, a Mac's network settings as
// `scutil --proxy` prints them). Spark's own requests to the Portal go this
// way, and so do the connectors' tools unless the member picked another way
// for them (internal/hosttools, proxy.go).
package sysproxy

import (
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

// Proxy is how to reach a set of addresses from this machine.
type Proxy struct {
	URL     string // the proxy, http://host:port; empty for a direct connection
	NoProxy string // addresses that are reached directly all the same, as NO_PROXY wants them
}

// sysProxy is what the system has configured for the signed-in user:
// Windows' Internet Options, or a Mac's network settings. It is written the
// way Windows writes it, whichever system it was read from.
type sysProxy struct {
	AutoDetect bool
	ScriptURL  string // a proxy auto-configuration script
	Static     string // "host:port", or "http=host:port;https=host:port"
	Bypass     string // "*.corp.example;10.*;<local>"
}

// proxyEnvNames are the variables the tools and Go's own client read.
var proxyEnvNames = []string{"HTTPS_PROXY", "HTTP_PROXY", "ALL_PROXY", "NO_PROXY", "https_proxy", "http_proxy", "all_proxy", "no_proxy"}

// ownProxyEnv reports the proxy variables the app itself was started with. A
// member who set them means them: they are passed on as they are and the
// system's own setting is not consulted.
func ownProxyEnv() []string {
	var set []string
	seen := map[string]bool{} // Windows does not tell HTTPS_PROXY from https_proxy
	for _, name := range proxyEnvNames {
		value := os.Getenv(name)
		if key := strings.ToUpper(name) + "=" + value; value != "" && !seen[key] {
			seen[key] = true
			set = append(set, name+"="+value)
		}
	}
	return set
}

var proxyCache = struct {
	sync.Mutex
	found map[string]cachedProxy
}{found: map[string]cachedProxy{}}

type cachedProxy struct {
	proxy Proxy
	at    time.Time
}

// For is the proxy the system would use for the given addresses,
// which are the ones a tool talks to. With a fixed proxy the answer is the
// same for every address. With a script it is asked per address: the first
// proxy named is used, and the addresses the script wants reached directly are
// excepted. The answer is kept for a few minutes, since asking can take
// seconds.
//
// A Mac's fixed proxy and its exceptions are read; a configuration script on
// a Mac is not run, and the addresses are then reached directly.
func For(targets []string) Proxy {
	key := strings.Join(targets, "\n")
	proxyCache.Lock()
	if hit, ok := proxyCache.found[key]; ok && time.Since(hit.at) < 5*time.Minute {
		proxyCache.Unlock()
		return hit.proxy
	}
	proxyCache.Unlock()

	proxy := resolveProxy(readSysProxy(), targets, scriptProxy)

	proxyCache.Lock()
	proxyCache.found[key] = cachedProxy{proxy, time.Now()}
	proxyCache.Unlock()
	return proxy
}

// resolveProxy applies the system's setting to the targets. ask runs the script
// (or the automatic detection) for one address and returns the proxy it
// names, "" for a direct connection; ok is false when there was no answer.
func resolveProxy(cfg sysProxy, targets []string, ask func(cfg sysProxy, target string) (proxy string, ok bool)) Proxy {
	var out Proxy
	var direct []string
	answered := false
	if cfg.AutoDetect || cfg.ScriptURL != "" {
		for _, target := range targets {
			if _, err := url.Parse(target); err != nil || target == "" {
				continue
			}
			proxy, ok := ask(cfg, target)
			if !ok {
				continue
			}
			answered = true
			if proxy == "" {
				if u, err := url.Parse(target); err == nil && u.Hostname() != "" {
					direct = append(direct, u.Hostname())
				}
			} else if out.URL == "" {
				out.URL = proxyURL(firstProxy(proxy, "https"))
			}
		}
	}
	if !answered && cfg.Static != "" {
		scheme := "https"
		if len(targets) > 0 && strings.HasPrefix(strings.ToLower(targets[0]), "http://") {
			scheme = "http"
		}
		out.URL = proxyURL(firstProxy(cfg.Static, scheme))
		direct = append(direct, noProxyList(cfg.Bypass)...)
	}
	if out.URL == "" {
		return Proxy{}
	}
	out.NoProxy = strings.Join(unique(direct), ",")
	return out
}

// firstProxy picks the proxy for a scheme out of Windows' notation: a single
// "host:port" serves every scheme, "http=a:80;https=b:443" names one each, and
// a script may answer with several separated by semicolons or spaces.
func firstProxy(list, scheme string) string {
	bare, socks := "", ""
	for _, item := range strings.FieldsFunc(list, func(r rune) bool { return r == ';' || r == ' ' }) {
		name, value, named := strings.Cut(item, "=")
		if !named {
			if bare == "" {
				bare = item
			}
			continue
		}
		switch strings.ToLower(name) {
		case scheme:
			return value
		case "socks":
			socks = value
		}
	}
	if bare != "" {
		return bare
	}
	if socks != "" {
		return "socks5://" + strings.TrimPrefix(socks, "socks=")
	}
	return ""
}

func proxyURL(hostPort string) string {
	if hostPort == "" {
		return ""
	}
	if strings.Contains(hostPort, "://") {
		return hostPort
	}
	return "http://" + hostPort
}

// noProxyList turns Windows' exception list into NO_PROXY entries. Windows
// writes patterns ("*.corp.example", "10.*", "<local>"); NO_PROXY takes domain
// suffixes and address ranges. A pattern with no such form is left out, which
// sends that address to the proxy instead of around it.
func noProxyList(bypass string) []string {
	var out []string
	for _, item := range strings.FieldsFunc(bypass, func(r rune) bool { return r == ';' || r == ' ' || r == ',' }) {
		item = strings.ToLower(strings.TrimSpace(item))
		if i := strings.Index(item, "://"); i >= 0 {
			item = item[i+3:]
		}
		switch {
		case item == "":
		case item == "<local>" || item == "<-loopback>":
			out = append(out, "localhost", "127.0.0.1", "::1")
		case item == "*":
			out = append(out, "*")
		case strings.HasPrefix(item, "*."):
			if rest := item[1:]; !strings.Contains(rest, "*") {
				out = append(out, rest) // ".corp.example" covers every host below it
			}
		case strings.HasSuffix(item, ".*"):
			if cidr := wildcardRange(item); cidr != "" {
				out = append(out, cidr)
			}
		case !strings.Contains(item, "*"):
			out = append(out, item)
		}
	}
	return out
}

// NoProxyEntries turns a list of addresses to reach directly, written the way
// Windows writes its exceptions or the way NO_PROXY takes them, into NO_PROXY
// entries; an item of neither form gives none.
func NoProxyEntries(list string) []string {
	return unique(noProxyList(list))
}

// wildcardRange turns "10.*" or "192.168.*" into the range it means.
func wildcardRange(pattern string) string {
	parts := strings.Split(pattern, ".")
	if len(parts) > 4 {
		return ""
	}
	fixed := 0
	for i, p := range parts {
		if p == "*" {
			for _, rest := range parts[i:] {
				if rest != "*" {
					return ""
				}
			}
			break
		}
		if p == "" || len(p) > 3 || strings.Trim(p, "0123456789") != "" {
			return ""
		}
		fixed++
	}
	if fixed == 0 || fixed == 4 {
		return ""
	}
	octets := append(append([]string{}, parts[:fixed]...), "0", "0", "0")[:4]
	return strings.Join(octets, ".") + "/" + []string{"", "8", "16", "24"}[fixed]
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

// Env is the proxy part of a tool's environment: the app's own proxy
// variables when it was started with any, the system's proxy for targets
// otherwise.
func Env(targets []string) []string {
	if own := ownProxyEnv(); len(own) > 0 {
		return own
	}
	proxy := For(targets)
	if proxy.URL == "" {
		return nil
	}
	env := []string{"HTTPS_PROXY=" + proxy.URL, "HTTP_PROXY=" + proxy.URL}
	if proxy.NoProxy != "" {
		env = append(env, "NO_PROXY="+proxy.NoProxy)
	}
	return env
}

// ForRequest is the proxy choice of the app's own requests to the Portal:
// the app's environment when it names one, the system's setting otherwise.
func ForRequest(req *http.Request) (*url.URL, error) {
	if len(ownProxyEnv()) > 0 {
		return http.ProxyFromEnvironment(req)
	}
	host := req.URL.Hostname()
	if host == "localhost" || host == "127.0.0.1" || host == "::1" {
		return nil, nil
	}
	proxy := For([]string{req.URL.Scheme + "://" + req.URL.Host + "/"})
	if proxy.URL == "" {
		return nil, nil
	}
	return url.Parse(proxy.URL)
}
