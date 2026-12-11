package hosttools

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/url"
	"slices"
	"strings"
	"sync"
)

// The connectors' proxy may ask for a password (proxy.go). The tools get it in
// their environment, inside the proxy's address, and a tool that prints its
// environment, a verbose request or an error with the address in it would
// hand it to whoever reads its output. So what a tool prints is passed through
// a redactor before it reaches the sandbox or an app, and the same forms are
// taken out of the log and of what the member is shown.

// hiddenMark is what stands in the place of a password.
const hiddenMark = "••••••"

// secretForms are the ways a proxy's password shows in text: the user name and
// password as an address carries them, as a sign-in header does and as JSON
// writes them, and the password alone, as it is and as each kind of address
// and JSON write it; every %XX also as %xx. The password alone is taken out
// only when it is at least passwordAlone long: a short or common one ("true",
// "1234") would take words out of a tool's JSON and digits out of an issue key
// (PROJ-1234). The longest come first, so that no part of one is left of
// another.
func secretForms(user, password string) []string {
	if password == "" {
		return nil
	}
	pair := user + ":" + password
	forms := []string{
		pair,
		escapeAll(user) + ":" + escapeAll(password),
		url.UserPassword(user, password).String(),
		url.QueryEscape(user) + ":" + url.QueryEscape(password),
		base64.StdEncoding.EncodeToString([]byte(pair)),
		jsonText(pair, true), jsonText(pair, false),
	}
	if len(password) >= passwordAlone {
		forms = append(forms, password, escapeAll(password), url.QueryEscape(password), url.PathEscape(password),
			strings.ReplaceAll(url.QueryEscape(password), "+", "%20"),
			strings.TrimPrefix(url.UserPassword("", password).String(), ":"),
			jsonText(password, true), jsonText(password, false))
	}
	var out []string
	for _, f := range forms {
		for _, form := range []string{f, lowerEscapes(f)} {
			if form != "" && !slices.Contains(out, form) {
				out = append(out, form)
			}
		}
	}
	slices.SortStableFunc(out, func(a, b string) int { return len(b) - len(a) })
	return out
}

// passwordAlone is how long a password is for it to be taken out where it
// comes without its user name.
const passwordAlone = 8

// jsonText is s as Go's encoding/json writes it inside a string, with HTML's
// characters escaped (json.Marshal) or not (an Encoder told not to).
func jsonText(s string, escapeHTML bool) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(escapeHTML)
	_ = enc.Encode(s)
	text := strings.TrimSuffix(b.String(), "\n")
	return text[1 : len(text)-1]
}

// lowerEscapes is s with the hex digits of every %XX in small letters, as
// some programs write them.
func lowerEscapes(s string) string {
	b := []byte(s)
	for i := 0; i+2 < len(b); i++ {
		if b[i] == '%' && isHex(b[i+1]) && isHex(b[i+2]) {
			b[i+1], b[i+2] = toLowerHex(b[i+1]), toLowerHex(b[i+2])
			i += 2
		}
	}
	return string(b)
}

func isHex(c byte) bool { return '0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F' }

func toLowerHex(c byte) byte {
	if 'A' <= c && c <= 'F' {
		return c + 'a' - 'A'
	}
	return c
}

// escapeAll writes every byte but a letter, a digit and -._~ as %XX: the form
// of a user name and a password in a proxy's address that every tool reads
// back the same way.
func escapeAll(s string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || c == '-' || c == '.' || c == '_' || c == '~' {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hex[c>>4])
		b.WriteByte(hex[c&15])
	}
	return b.String()
}

// hide is text with every one of forms taken out.
func hide(text string, forms []string) string {
	for _, f := range forms {
		if strings.Contains(text, f) {
			text = strings.ReplaceAll(text, f, hiddenMark)
		}
	}
	return text
}

// redactor passes what a tool prints on with every one of forms taken out. A
// form can be cut in two between two writes, so the end of what came, as far
// as it is the start of a form, waits for the next write or for Flush. Write
// and Flush may come at once (exec's copy of a tool's output goes on past
// WaitDelay, while the tool's end is being told): one waits for the other.
type redactor struct {
	mu      sync.Mutex
	w       io.Writer
	forms   []string
	held    string
	flushed bool
}

func newRedactor(w io.Writer, forms []string) *redactor {
	return &redactor{w: w, forms: forms}
}

func (r *redactor) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	text := hide(r.held+string(p), r.forms)
	keep := 0
	if !r.flushed {
		keep = startOfForm(text, r.forms)
	}
	r.held = text[len(text)-keep:]
	if _, err := io.WriteString(r.w, text[:len(text)-keep]); err != nil {
		return 0, err
	}
	return len(p), nil
}

// Flush passes on what was held back: the tool has ended. What comes after it
// (from a program the tool left running) goes on as it comes, whole forms
// still taken out: nothing would pass on what was held.
func (r *redactor) Flush() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.flushed = true
	if r.held != "" {
		_, _ = io.WriteString(r.w, hide(r.held, r.forms))
		r.held = ""
	}
}

// startOfForm is how many bytes at the end of text are the start of a form.
func startOfForm(text string, forms []string) int {
	longest := 0
	for _, f := range forms {
		for k := min(len(f)-1, len(text)); k > longest; k-- {
			if strings.HasSuffix(text, f[:k]) {
				longest = k
				break
			}
		}
	}
	return longest
}
