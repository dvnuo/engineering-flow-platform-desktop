package portalapi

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
	"strconv"
	"time"

	"engineering-flow-platform-spark/internal/platform"
)

func token(bytes int) string {
	raw := make([]byte, bytes)
	_, _ = rand.Read(raw)
	return base64.RawURLEncoding.EncodeToString(raw)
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

// SignIn lets the member approve this machine in their browser, where they
// are signed in to the Portal already, and returns the sign-in the Portal
// then issues.
//
// The browser is sent to the Portal with a challenge. The member approves, and
// the Portal sends the browser back to a page this app serves on this machine
// only (127.0.0.1), with a code. The app trades the code, together with the
// secret the challenge was made from, for a token. A code that another program
// on this PC caught is worth nothing without that secret.
func SignIn(ctx context.Context, client *http.Client, portal, lang string, open func(string) error) (Session, error) {
	verifier, state := token(32), token(16)
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return Session{}, fmt.Errorf("this PC refused to open a local port for the sign-in: %w", err)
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
		return Session{}, fmt.Errorf("the browser could not be opened: %w", err)
	}

	var got answer
	select {
	case got = <-answers:
	case <-ctx.Done():
		return Session{}, ctx.Err()
	case <-time.After(5 * time.Minute):
		return Session{}, errors.New("nobody approved the sign-in within five minutes")
	}
	if got.err != nil {
		return Session{}, got.err
	}

	body, _ := json.Marshal(map[string]string{"code": got.code, "verifier": verifier, "name": name})
	exchange, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	c := Client{Session: Session{Portal: portal}, HTTP: client}
	req, err := c.Request(exchange, http.MethodPost, "/api/desktop/token", bytes.NewReader(body))
	if err != nil {
		return Session{}, err
	}
	var issued struct {
		Token string `json:"token"`
		User  struct {
			Username string `json:"username"`
			Name     string `json:"name"`
		} `json:"user"`
	}
	if err := c.do(req, &issued); err != nil {
		if errors.Is(err, ErrSignedOut) {
			err = errors.New("the EFP Portal did not accept the sign-in")
		}
		return Session{}, err
	}
	if issued.Token == "" {
		return Session{}, errors.New("the EFP Portal issued no sign-in")
	}
	s := c.Session
	s.Token = issued.Token
	s.User = issued.User.Name
	if s.User == "" {
		s.User = issued.User.Username
	}
	return s, nil
}

// SignOut ends the sign-in on the Portal as well. Nothing is said of how it
// went: the copy on this machine is gone either way.
func (c Client) SignOut(ctx context.Context) {
	if c.Token == "" {
		return
	}
	ask, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if req, err := c.Request(ask, http.MethodDelete, "/api/desktop/token", nil); err == nil {
		_ = c.do(req, nil)
	}
}

// Profile asks for what a signed-in desktop is told, into out (a
// hosttools.Profile): the member's connectors as the tools want them
// configured, the tools on offer for this computer's platform, and the
// assistant types. Their names and descriptions come in the member's
// language. Ended is not told: the holder of the sign-in reads this answer
// itself.
func (c Client) Profile(ctx context.Context, out any) error {
	ask, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	// The tools differ by platform: the Portal is told which this computer is.
	req, err := c.Request(ask, http.MethodGet, platform.WithQuery("/api/desktop/profile", platform.Name()), nil)
	if err != nil {
		return err
	}
	c.speak(req)
	return c.do(req, out)
}
