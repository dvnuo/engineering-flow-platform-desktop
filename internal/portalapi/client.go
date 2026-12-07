// Package portalapi is Spark's client of the EFP Portal: the calls of its
// desktop side (docs/DESKTOP_CONTRACT.md of the Portal), what they send and
// what the answers and errors mean. It keeps nothing: the sign-in, and what
// comes of the member's connectors and tools, belong to internal/hosttools,
// whose Manager holds the sign-in and hands out a Client for it.
package portalapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Session is a sign-in to the Portal, as Spark keeps it on this machine. It
// holds the member's token: a Session, or a Client carrying one, is never
// handed to the page or written to a log.
type Session struct {
	Portal string `json:"portal"`
	Token  string `json:"token"`
	User   string `json:"user"`
}

// Client makes calls to one Portal, with one sign-in or with the Portal's
// address alone. It is a value made for a call or a few: hosttools' Manager
// gives one for the sign-in as it stands (Manager.Portal).
type Client struct {
	Session
	HTTP *http.Client // nil: http.DefaultClient
	// Lang gives the member's language, sent as Accept-Language with the
	// calls whose answers carry words for people. nil sends none.
	Lang func() string
	// Ended is told when a call that needs the sign-in hears that it has
	// ended (401) or that this Spark is too old for the Portal (426), so that
	// whoever holds the sign-in takes note. nil tells nobody.
	Ended func(ctx context.Context)
}

// ErrSignedOut says the Portal no longer accepts this machine's sign-in.
var ErrSignedOut = errors.New("the sign-in to the EFP Portal has ended")

// ErrTooOld says the Portal no longer answers this version of the app (426).
// The app says which version it is in its User-Agent, on every request.
var ErrTooOld = errors.New("this version of Spark is too old for the EFP Portal. Update Spark to go on")

// ErrNoSupport says the Portal has no such address: it has no desktop side,
// or it is from before the app asked for this.
var ErrNoSupport = errors.New("this EFP Portal has no desktop support yet (it answered 404)")

var errNoSignIn = errors.New("sign in to the EFP Portal first")

// Normalize tidies an address a person typed: "portal.example" becomes
// "https://portal.example".
func Normalize(address string) (string, error) {
	address = strings.TrimSpace(address)
	if address == "" {
		return "", nil
	}
	if !strings.Contains(address, "://") {
		address = "https://" + address
	}
	u, err := url.Parse(address)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil {
		return "", fmt.Errorf("%q is not a web address", address)
	}
	u.RawQuery, u.Fragment = "", ""
	u.Path = strings.TrimRight(u.Path, "/")
	return u.String(), nil
}

func (c Client) client() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

// Request builds a request to the Portal that carries the sign-in. target is
// a path on the Portal; a full address is accepted only when it is the Portal
// itself, so the sign-in is never sent anywhere else.
func (c Client) Request(ctx context.Context, method, target string, body io.Reader) (*http.Request, error) {
	base, err := url.Parse(c.Portal)
	if err != nil || base.Host == "" {
		return nil, errors.New("no EFP Portal address is set")
	}
	ref, err := url.Parse(target)
	if err != nil {
		return nil, err
	}
	full := ref
	if !ref.IsAbs() && ref.Host == "" {
		full = base.JoinPath(ref.Path)
		full.RawQuery = ref.RawQuery
	}
	if full.Scheme != base.Scheme || full.Host != base.Host {
		return nil, fmt.Errorf("%s is not on the EFP Portal", target)
	}
	req, err := http.NewRequestWithContext(ctx, method, full.String(), body)
	if err != nil {
		return nil, err
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return req, nil
}

// speak asks for the answer in the member's language.
func (c Client) speak(req *http.Request) {
	if c.Lang != nil {
		if lang := c.Lang(); lang != "" {
			req.Header.Set("Accept-Language", lang)
		}
	}
}

// note tells Ended of an answer that says the sign-in has ended or the app is too old.
func (c Client) note(ctx context.Context, err error) {
	if c.Ended != nil && (errors.Is(err, ErrSignedOut) || errors.Is(err, ErrTooOld)) {
		c.Ended(ctx) // the same answer there, which is where the app takes note of it
	}
}

// Refusal is the Portal's answer of an error status, with its own words when
// it gave any.
type Refusal struct {
	Code   int
	Status string // as "422 Unprocessable Entity"
	Detail string
}

func (r *Refusal) Error() string {
	if r.Detail != "" {
		return fmt.Sprintf("the EFP Portal answered %s: %s", r.Status, r.Detail)
	}
	return fmt.Sprintf("the EFP Portal answered %s", r.Status)
}

// do sends a request and reads a JSON answer into out.
func (c Client) do(req *http.Request, out any) error {
	resp, err := c.client().Do(req)
	if err != nil {
		return fmt.Errorf("the EFP Portal cannot be reached: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return fmt.Errorf("the EFP Portal cannot be reached: %w", err)
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return ErrSignedOut
	case resp.StatusCode == http.StatusUpgradeRequired:
		return ErrTooOld
	case resp.StatusCode == http.StatusNotFound:
		return ErrNoSupport
	case resp.StatusCode < 200 || resp.StatusCode > 299:
		refused := &Refusal{Code: resp.StatusCode, Status: resp.Status}
		var problem struct {
			Detail any `json:"detail"`
		}
		if json.Unmarshal(data, &problem) == nil {
			if text, ok := problem.Detail.(string); ok {
				refused.Detail = text
			}
		}
		return refused
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("the EFP Portal's answer could not be read: %w", err)
	}
	return nil
}

// send makes one call that needs the sign-in, in the member's language, with
// up to limit to get there. A 401 or 426 is told to Ended.
func (c Client) send(ctx context.Context, limit time.Duration, method, path string, body, out any) error {
	if c.Token == "" {
		return errNoSignIn
	}
	var payload io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		payload = bytes.NewReader(data)
	}
	ask, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	req, err := c.Request(ask, method, path, payload)
	if err != nil {
		return err
	}
	c.speak(req)
	err = c.do(req, out)
	c.note(ctx, err)
	return err
}

// read is a send that only reads, which has less time. A 404 is a Portal
// from before Spark asked for this.
func (c Client) read(ctx context.Context, path string, out any) error {
	err := c.send(ctx, 45*time.Second, http.MethodGet, path, nil, out)
	if errors.Is(err, ErrNoSupport) {
		err = errors.New("this EFP Portal does not offer that to Spark yet (it answered 404)")
	}
	return err
}

// write is a send with longer than a read to get there, for the calls about
// shares, connector forms and publishing, reads among them: a copy of a
// conversation can be megabytes. A 404 is left as ErrNoSupport, for the
// caller to say what it means there.
func (c Client) write(ctx context.Context, method, path string, body, out any) error {
	return c.send(ctx, 3*time.Minute, method, path, body, out)
}

// problem reads why the Portal refused, in its own words when it gave any.
func problem(resp *http.Response) error {
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	var problem struct {
		Detail any `json:"detail"`
	}
	if json.Unmarshal(data, &problem) == nil {
		if text, ok := problem.Detail.(string); ok && text != "" {
			return errors.New(text)
		}
	}
	return fmt.Errorf("the EFP Portal answered %s", resp.Status)
}

// onPortal makes an address the Portal gave one a browser can open: a path is
// on the Portal, and anything else has to be a web address.
func onPortal(portal, address string) string {
	switch {
	case strings.HasPrefix(address, "/"):
		return portal + address
	case strings.HasPrefix(address, "https://"), strings.HasPrefix(address, "http://"):
		return address
	}
	return ""
}
