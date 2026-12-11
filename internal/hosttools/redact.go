package hosttools

import (
	"encoding/base64"
	"io"
	"net/url"
	"slices"
	"strings"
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
// password as an address carries them and as a sign-in header does, and the
// password alone, as it is and as each kind of address writes it. A password
// shorter than three characters is taken out only together with the user name:
// alone it would take letters out of every answer. The longest come first, so
// that no part of one is left of another.
func secretForms(user, password string) []string {
	if password == "" {
		return nil
	}
	forms := []string{
		user + ":" + password,
		escapeAll(user) + ":" + escapeAll(password),
		url.UserPassword(user, password).String(),
		url.QueryEscape(user) + ":" + url.QueryEscape(password),
		base64.StdEncoding.EncodeToString([]byte(user + ":" + password)),
	}
	if len(password) >= 3 {
		forms = append(forms, password, escapeAll(password), url.QueryEscape(password), url.PathEscape(password),
			strings.ReplaceAll(url.QueryEscape(password), "+", "%20"),
			strings.TrimPrefix(url.UserPassword("", password).String(), ":"))
	}
	var out []string
	for _, f := range forms {
		if f != "" && !slices.Contains(out, f) {
			out = append(out, f)
		}
	}
	slices.SortStableFunc(out, func(a, b string) int { return len(b) - len(a) })
	return out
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
// as it is the start of a form, waits for the next write or for Flush.
type redactor struct {
	w     io.Writer
	forms []string
	held  string
}

func newRedactor(w io.Writer, forms []string) *redactor {
	return &redactor{w: w, forms: forms}
}

func (r *redactor) Write(p []byte) (int, error) {
	text := hide(r.held+string(p), r.forms)
	keep := startOfForm(text, r.forms)
	r.held = text[len(text)-keep:]
	if _, err := io.WriteString(r.w, text[:len(text)-keep]); err != nil {
		return 0, err
	}
	return len(p), nil
}

// Flush passes on what was held back: the tool has ended.
func (r *redactor) Flush() {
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
