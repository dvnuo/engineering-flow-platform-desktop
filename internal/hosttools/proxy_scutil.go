package hosttools

import (
	"strconv"
	"strings"
)

// parseScutil reads what `scutil --proxy` prints on a Mac, the proxy of the
// network service in use as System Settings shows it:
//
//	<dictionary> {
//	  ExceptionsList : <array> {
//	    0 : *.local
//	    1 : 169.254/16
//	  }
//	  HTTPEnable : 1
//	  HTTPPort : 8080
//	  HTTPProxy : proxy.example
//	  HTTPSEnable : 1
//	  HTTPSPort : 8080
//	  HTTPSProxy : proxy.example
//	  ProxyAutoConfigEnable : 0
//	}
//
// The answer is in Windows' notation, which the rest of this package reads.
// It is kept apart from the call itself so that it is tested on any system.
func parseScutil(out string) sysProxy {
	values := map[string]string{}
	var exceptions []string
	inList := false
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if inList {
			if line == "}" {
				inList = false
			} else if _, value, ok := strings.Cut(line, " : "); ok {
				exceptions = append(exceptions, strings.TrimSpace(value))
			}
			continue
		}
		name, value, ok := strings.Cut(line, " : ")
		if !ok {
			continue
		}
		name, value = strings.TrimSpace(name), strings.TrimSpace(value)
		if name == "ExceptionsList" {
			inList = strings.HasSuffix(value, "{")
			continue
		}
		values[name] = value
	}

	var cfg sysProxy
	var static []string
	for _, kind := range []struct{ key, scheme string }{{"HTTP", "http"}, {"HTTPS", "https"}, {"SOCKS", "socks"}} {
		host := values[kind.key+"Proxy"]
		if values[kind.key+"Enable"] != "1" || host == "" || strings.ContainsAny(host, " ;=") {
			continue
		}
		if port, err := strconv.Atoi(values[kind.key+"Port"]); err == nil && port > 0 && port < 65536 {
			if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
				host = "[" + host + "]" // an IPv6 address
			}
			host += ":" + strconv.Itoa(port)
		}
		static = append(static, kind.scheme+"="+host)
	}
	cfg.Static = strings.Join(static, ";")
	if values["ProxyAutoConfigEnable"] == "1" {
		cfg.ScriptURL = values["ProxyAutoConfigURLString"]
	}
	cfg.AutoDetect = values["ProxyAutoDiscoveryEnable"] == "1"

	var bypass []string
	for _, item := range exceptions {
		if item = macException(item); item != "" {
			bypass = append(bypass, item)
		}
	}
	if values["ExcludeSimpleHostnames"] == "1" {
		bypass = append(bypass, "<local>")
	}
	cfg.Bypass = strings.Join(bypass, ";")
	return cfg
}

// macException writes one of a Mac's proxy exceptions the way NO_PROXY reads
// it. A Mac shortens an address range ("169.254/16", "10/8"); the full form
// has all four numbers.
func macException(item string) string {
	item = strings.TrimSpace(item)
	if item == "" || strings.ContainsAny(item, " ;") {
		return ""
	}
	address, bits, ranged := strings.Cut(item, "/")
	if !ranged {
		return item
	}
	parts := strings.Split(address, ".")
	if n, err := strconv.Atoi(bits); err != nil || n < 0 || n > 32 || len(parts) > 4 {
		return ""
	}
	for _, part := range parts {
		if n, err := strconv.Atoi(part); err != nil || n < 0 || n > 255 {
			return item // not numbers: left as it is written
		}
	}
	for len(parts) < 4 {
		parts = append(parts, "0")
	}
	return strings.Join(parts, ".") + "/" + bits
}
