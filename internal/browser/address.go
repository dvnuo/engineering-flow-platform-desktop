package browser

import (
	"errors"
	"net"
	"net/url"
	"strings"
)

// Address reads an address the member or the assistant typed: a web address,
// with https:// added when it has no scheme (http:// for this computer and
// numbered addresses, which seldom have certificates).
func Address(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("name an address: https://...")
	}
	if !strings.Contains(raw, "://") && !hasScheme(raw) {
		if strings.ContainsAny(raw, " \t") {
			return nil, errors.New(quote(raw) + " is not an address")
		}
		host := raw
		if i := strings.IndexAny(host, "/?#"); i >= 0 {
			host = host[:i]
		}
		scheme := "https://"
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		if host == "localhost" || strings.HasSuffix(host, ".localhost") || net.ParseIP(strings.Trim(host, "[]")) != nil {
			scheme = "http://"
		}
		raw = scheme + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, errors.New(quote(raw) + " is not an address")
	}
	u.Scheme = strings.ToLower(u.Scheme)
	if u.Scheme == "about" && u.Opaque == "blank" {
		return u, nil
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		if why := refusedScheme(u); why != "" {
			return nil, errors.New(why)
		}
		return nil, errors.New("Spark's browser opens web pages only (http:// and https://), not " + u.Scheme + ": addresses")
	}
	if u.Host == "" {
		return nil, errors.New(quote(raw) + " has no host")
	}
	return u, nil
}

// hasScheme says whether raw starts with a scheme without "//", such as
// about:, mailto: or javascript:, rather than a host and its port
// (localhost:3000, intranet:8080).
func hasScheme(raw string) bool {
	i := strings.IndexByte(raw, ':')
	if i <= 0 {
		return false
	}
	head, rest := raw[:i], raw[i+1:]
	for j, r := range head {
		letter := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
		if !letter && (j == 0 || !(r >= '0' && r <= '9' || r == '+' || r == '-')) {
			return false // a dot, or anything else: a host
		}
	}
	return strings.ToLower(head) != "localhost" && (rest == "" || rest[0] < '0' || rest[0] > '9')
}

// refusedScheme says why the browser does not go to u, "" when it may: web
// pages, the blank page, and what a page makes itself (blob:). Files of this
// computer, the engine's own pages and other programs' addresses are kept out:
// what the browser shows reaches the assistant, and the assistant reaches this
// computer only through its project folder.
func refusedScheme(u *url.URL) string {
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "blob":
		return ""
	case "about":
		if u.Opaque == "blank" || u.Opaque == "srcdoc" {
			return ""
		}
	case "file":
		return "files of this computer are not opened in Spark's browser; put them into the project folder instead"
	}
	return "Spark's browser opens web pages only, not " + u.Scheme + ": addresses"
}

// webErrorCanceled is the engine's status of a navigation that was stopped:
// by Spark refusing it, or by another that took its place.
const webErrorCanceled = 14

// webError says a navigation's status (COREWEBVIEW2_WEB_ERROR_STATUS) in words.
func webError(status int) string {
	switch status {
	case 1, 2, 3, 4, 5:
		return "its certificate is not valid"
	case 6, 12:
		return "the server could not be reached"
	case 7:
		return "it took too long"
	case 9, 10, 11:
		return "the connection was broken"
	case 13:
		return "the host name was not found"
	case 15:
		return "a redirect failed"
	case 17:
		return "it asks for a sign-in the browser does not have"
	case 18:
		return "the proxy asks for a sign-in"
	}
	return "an error happened"
}

func quote(s string) string {
	return `"` + clipText(s, 120) + `"`
}
