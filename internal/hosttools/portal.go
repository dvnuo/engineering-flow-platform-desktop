package hosttools

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Profile is what the Portal tells a signed-in desktop: the member's
// connectors as the tools want them configured, and where to fetch the tools.
type Profile struct {
	User struct {
		Username string `json:"username"`
		Name     string `json:"name"`
	} `json:"user"`
	// SettingsURL is the Portal page where the member sets connectors up.
	SettingsURL string      `json:"settings_url"`
	Connectors  []Connector `json:"connectors"`
	Tools       []Tool      `json:"tools"`
	// AssistantTypes are the presets an agent can be started from; a Portal
	// from before the app knew of them sends none.
	AssistantTypes []AssistantType `json:"assistant_types"`
}

// Connector is one system the member's tools can reach.
type Connector struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	About string `json:"about"`
	// Configured says the Portal holds everything the tools need. Source says
	// whose settings they are: the member's own, their group's or the platform's.
	Configured bool     `json:"configured"`
	Source     string   `json:"source"`
	Tools      []string `json:"tools"`
	Hosts      []string `json:"hosts"` // the addresses it talks to, for the proxy choice
	// Config is the tools' configuration file for this connector. Where a
	// credential belongs it says ${NAME}, and Secrets holds the value: the
	// file on disk never contains one.
	Config  json.RawMessage   `json:"config"`
	Secrets map[string]string `json:"secrets"`
}

// session is the sign-in kept on this machine.
type session struct {
	Portal string `json:"portal"`
	Token  string `json:"token"`
	User   string `json:"user"`
}

// ErrSignedOut says the Portal no longer accepts this machine's sign-in.
var ErrSignedOut = errors.New("the sign-in to the EFP Portal has ended")

// ErrTooOld says the Portal no longer answers this version of the app (426).
// The app says which version it is in its User-Agent, on every request.
var ErrTooOld = errors.New("this version of Spark is too old for the EFP Portal. Update Spark to go on")

// ErrNoSupport says the Portal has no such address: it has no desktop side,
// or it is from before the app asked for this.
var ErrNoSupport = errors.New("this EFP Portal has no desktop support yet (it answered 404)")

// secretName is what a credential's variable may be called. The prefix keeps
// the Portal from setting any variable that means something to Windows or to
// a tool, such as PATH.
var secretName = regexp.MustCompile(`^EFPD_[A-Z0-9_]{1,56}$`)

// NormalizePortal tidies an address a person typed: "portal.example" becomes
// "https://portal.example".
func NormalizePortal(address string) (string, error) {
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

func token(bytes int) string {
	raw := make([]byte, bytes)
	_, _ = rand.Read(raw)
	return base64.RawURLEncoding.EncodeToString(raw)
}

// request builds a request to the Portal that carries this machine's sign-in.
// target is a path on the Portal; a full address is accepted only when it is
// the Portal itself, so the sign-in is never sent anywhere else.
func portalRequest(ctx context.Context, s session, method, target string, body io.Reader) (*http.Request, error) {
	base, err := url.Parse(s.Portal)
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
	if s.Token != "" {
		req.Header.Set("Authorization", "Bearer "+s.Token)
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return req, nil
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

// call sends a request and reads a JSON answer into out.
func call(client *http.Client, req *http.Request, out any) error {
	resp, err := client.Do(req)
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

var signInPages = map[string][2]string{
	"en":         {"Spark is signed in", "You can close this tab and go back to Spark."},
	"zh-Hans":    {"Spark 已登录", "可以关闭这个标签页，回到 Spark。"},
	"zh-Hant-HK": {"Spark 已登入", "可以關閉這個分頁，返回 Spark。"},
}

var signInRefused = map[string][2]string{
	"en":         {"Spark was not signed in", "The request was cancelled. You can close this tab."},
	"zh-Hans":    {"Spark 没有登录", "请求已取消，可以关闭这个标签页。"},
	"zh-Hant-HK": {"Spark 沒有登入", "要求已取消，可以關閉這個分頁。"},
}

func resultPage(lang string, texts map[string][2]string) string {
	text, ok := texts[lang]
	if !ok {
		text = texts["en"]
	}
	return `<!doctype html><html lang="` + html.EscapeString(lang) + `"><head><meta charset="utf-8"><title>` + html.EscapeString(text[0]) +
		`</title><meta name="viewport" content="width=device-width, initial-scale=1"><style>` +
		`body{font:15px/1.6 system-ui,"Segoe UI","Microsoft YaHei",sans-serif;margin:0;min-height:100vh;display:grid;place-items:center;background:#fff;color:#212121}` +
		`main{max-width:26rem;padding:2rem}h1{font-size:1.15rem;margin:0 0 .4rem}p{margin:0;color:#606060}` +
		`@media(prefers-color-scheme:dark){body{background:#191919;color:#f5f5f5}p{color:#b8b8b8}}</style></head>` +
		`<body><main><h1>` + html.EscapeString(text[0]) + `</h1><p>` + html.EscapeString(text[1]) + `</p></main></body></html>`
}

// signIn lets the member approve this machine in their browser, where they
// are signed in to the Portal already, and returns the sign-in the Portal
// then issues.
//
// The browser is sent to the Portal with a challenge. The member approves, and
// the Portal sends the browser back to a page this app serves on this machine
// only (127.0.0.1), with a code. The app trades the code, together with the
// secret the challenge was made from, for a token. A code that another program
// on this PC caught is worth nothing without that secret.
func signIn(ctx context.Context, client *http.Client, portal, lang string, open func(string) error) (session, error) {
	verifier, state := token(32), token(16)
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return session{}, fmt.Errorf("this PC refused to open a local port for the sign-in: %w", err)
	}
	type answer struct {
		code string
		err  error
	}
	answers := make(chan answer, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		query := r.URL.Query()
		if query.Get("state") != state {
			http.Error(w, "This page does not belong to a sign-in that is under way.", http.StatusBadRequest)
			return
		}
		got := answer{code: query.Get("code")}
		if got.code == "" {
			got.err = errors.New("the request was cancelled on the EFP Portal")
			_, _ = io.WriteString(w, resultPage(lang, signInRefused))
		} else {
			_, _ = io.WriteString(w, resultPage(lang, signInPages))
		}
		select {
		case answers <- got:
		default:
		}
	})
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = server.Serve(listener) }()
	defer server.Close()

	name, _ := os.Hostname()
	query := url.Values{
		"challenge": {challenge},
		"state":     {state},
		"port":      {strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)},
		"name":      {name},
	}
	if err := open(portal + "/desktop/authorize?" + query.Encode()); err != nil {
		return session{}, fmt.Errorf("the browser could not be opened: %w", err)
	}

	var got answer
	select {
	case got = <-answers:
	case <-ctx.Done():
		return session{}, ctx.Err()
	case <-time.After(5 * time.Minute):
		return session{}, errors.New("nobody approved the sign-in within five minutes")
	}
	if got.err != nil {
		return session{}, got.err
	}

	body, _ := json.Marshal(map[string]string{"code": got.code, "verifier": verifier, "name": name})
	exchange, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	s := session{Portal: portal}
	req, err := portalRequest(exchange, s, http.MethodPost, "/api/desktop/token", bytes.NewReader(body))
	if err != nil {
		return session{}, err
	}
	var issued struct {
		Token string `json:"token"`
		User  struct {
			Username string `json:"username"`
			Name     string `json:"name"`
		} `json:"user"`
	}
	if err := call(client, req, &issued); err != nil {
		if errors.Is(err, ErrSignedOut) {
			err = errors.New("the EFP Portal did not accept the sign-in")
		}
		return session{}, err
	}
	if issued.Token == "" {
		return session{}, errors.New("the EFP Portal issued no sign-in")
	}
	s.Token = issued.Token
	s.User = issued.User.Name
	if s.User == "" {
		s.User = issued.User.Username
	}
	return s, nil
}
