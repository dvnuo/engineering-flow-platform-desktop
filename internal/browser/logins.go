package browser

// Saved sign-ins: a user name and a password the member saved in Spark for
// some sites, which the assistant may sign in with (efp browser signin) without
// ever seeing them. They are kept on this computer alone, sealed for the
// member's account (internal/secret), and never go to the Portal or the
// sandbox. Spark fills them in itself, from its own script world in the page:
//
//   - only on a page of one of the sign-in's sites, over https (or a page of
//     this computer), checked in Go and again in the page as it is filled;
//   - only in the profile the sign-in is for, and for the assistants it is for;
//   - after the member allowed it in the panel, unless they said not to ask
//     for that sign-in again.
//
// A one-time code is the member's to type, unless they saved the key that
// makes the codes; Spark then makes one, and fills it in as it does the
// password. The assistant's own typing still never goes into a field for a
// password or a code.

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/net/publicsuffix"

	"engineering-flow-platform-spark/internal/secret"
)

// errAppSignin says why an app uses no saved sign-in: they are the member's,
// saved for their assistants.
var errAppSignin = errors.New("an app uses none of the member's saved sign-ins: they are for the member's assistants. " +
	"An AWS console opens signed in with open --aws")

// AnyProfile is the profile of a sign-in used in every profile.
const AnyProfile = "*"

const loginsFile = "logins.sealed"

// maxLogins is how many sign-ins Spark keeps.
const maxLogins = 100

type savedLogin struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Sites    []string `json:"sites"` // hosts; *.example.com is example.com and every host under it
	Profile  string   `json:"profile"`
	Agents   []string `json:"agents,omitempty"` // the assistants that may use it; every one when empty
	Ask      bool     `json:"ask"`              // the member allows each use
	User     string   `json:"user"`
	Password string   `json:"password"`
	Code     string   `json:"code,omitempty"` // the key of the one-time codes (base32), "" for none
	Used     int64    `json:"used,omitempty"` // when it was last used, in Unix seconds
	UsedBy   string   `json:"usedBy,omitempty"`
}

type loginList struct {
	Logins []savedLogin `json:"logins"`
	err    error        // the file could not be read: nothing is written over it
}

// Login is a saved sign-in as Spark's page shows it: never its password, nor
// the key of its codes.
type Login struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Sites       []string `json:"sites"`
	Profile     string   `json:"profile"` // a profile's id, "" for the shared one, "*" for any
	Agents      []string `json:"agents"`
	Ask         bool     `json:"ask"`
	User        string   `json:"user"`
	HasPassword bool     `json:"hasPassword"`
	HasCode     bool     `json:"hasCode"`
	Used        int64    `json:"used"`
	UsedBy      string   `json:"usedBy"`
}

// LoginInput is a sign-in as the member saves it. An empty Password or Code
// keeps the one kept; NoCode forgets the key of the codes.
type LoginInput struct {
	ID       string   `json:"id"` // "" for a new one
	Name     string   `json:"name"`
	Sites    []string `json:"sites"`
	Profile  string   `json:"profile"`
	Agents   []string `json:"agents"`
	Ask      bool     `json:"ask"`
	User     string   `json:"user"`
	Password string   `json:"password"`
	Code     string   `json:"code"`
	NoCode   bool     `json:"noCode"`
}

func (l savedLogin) view() Login {
	return Login{
		ID: l.ID, Name: l.Name, Sites: slices.Clone(l.Sites), Profile: l.Profile, Agents: append([]string{}, l.Agents...), Ask: l.Ask,
		User: l.User, HasPassword: l.Password != "", HasCode: l.Code != "", Used: l.Used, UsedBy: l.UsedBy,
	}
}

// loginsLocked is the list as kept; m.loginMu is held.
func (m *Manager) loginsLocked() *loginList {
	if m.logins != nil {
		return m.logins
	}
	l := &loginList{}
	if sealed, err := os.ReadFile(filepath.Join(m.o.Dir, loginsFile)); err == nil {
		if plain, err := secret.Unseal(sealed); err != nil {
			l.err = fmt.Errorf("the saved sign-ins could not be read on this computer: %w", err)
		} else if err := json.Unmarshal(plain, l); err != nil {
			l.err = fmt.Errorf("the saved sign-ins could not be read: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		l.err = fmt.Errorf("the saved sign-ins could not be read: %w", err)
	}
	m.logins = l
	return l
}

func (m *Manager) saveLoginsLocked() error {
	l := m.logins
	if l.err != nil {
		return l.err
	}
	plain, err := json.Marshal(l)
	if err != nil {
		return err
	}
	sealed, err := secret.Seal(plain)
	if err != nil {
		return fmt.Errorf("the sign-ins could not be sealed for this computer: %w", err)
	}
	if err := os.MkdirAll(m.o.Dir, 0o755); err != nil {
		return err
	}
	path := filepath.Join(m.o.Dir, loginsFile)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, sealed, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Logins are the saved sign-ins, as Spark's page shows them.
func (m *Manager) Logins() ([]Login, error) {
	m.loginMu.Lock()
	defer m.loginMu.Unlock()
	l := m.loginsLocked()
	out := make([]Login, 0, len(l.Logins))
	for _, s := range l.Logins {
		out = append(out, s.view())
	}
	return out, l.err
}

// SaveLogin keeps a sign-in the member made or changed.
func (m *Manager) SaveLogin(in LoginInput) (Login, error) {
	name := cleanName(in.Name)
	switch n := len([]rune(name)); {
	case n == 0:
		return Login{}, errors.New("name the sign-in")
	case n > 60:
		return Login{}, errors.New("a sign-in's name is at most 60 characters")
	}
	var sites []string
	for _, s := range in.Sites {
		if strings.TrimSpace(s) == "" {
			continue
		}
		site, err := cleanSite(s)
		if err != nil {
			return Login{}, err
		}
		if !slices.Contains(sites, site) {
			sites = append(sites, site)
		}
	}
	if len(sites) == 0 {
		return Login{}, errors.New("name at least one site the sign-in is for")
	}
	if len(sites) > 20 {
		return Login{}, errors.New("a sign-in is for at most 20 sites")
	}
	if in.Profile != AnyProfile {
		if _, ok := m.profile(in.Profile); !ok {
			return Login{}, errors.New("the profile chosen is no longer there (it was deleted): pick another profile for the sign-in")
		}
	}
	code := ""
	if c := strings.TrimSpace(in.Code); c != "" && !in.NoCode {
		key, err := codeKey(c)
		if err != nil {
			return Login{}, err
		}
		code = key
	}
	if strings.ContainsAny(in.User, "\r\n") {
		return Login{}, errors.New("the user name is one line")
	}
	agents := []string{}
	for _, a := range in.Agents {
		if a = strings.TrimSpace(a); a != "" && !slices.Contains(agents, a) {
			agents = append(agents, a)
		}
	}

	m.loginMu.Lock()
	defer m.loginMu.Unlock()
	l := m.loginsLocked()
	if l.err != nil {
		return Login{}, l.err
	}
	for _, s := range l.Logins {
		if s.ID != in.ID && strings.EqualFold(s.Name, name) {
			return Login{}, fmt.Errorf("there is a sign-in named %q already", s.Name)
		}
	}
	was := slices.Clone(l.Logins)
	i := -1
	if in.ID != "" {
		if i = slices.IndexFunc(l.Logins, func(s savedLogin) bool { return s.ID == in.ID }); i < 0 {
			return Login{}, errors.New("there is no such sign-in")
		}
	} else {
		if len(l.Logins) >= maxLogins {
			return Login{}, fmt.Errorf("%d sign-ins are saved, as many as Spark keeps", maxLogins)
		}
		if in.Password == "" {
			return Login{}, errors.New("type the password")
		}
		l.Logins = append(l.Logins, savedLogin{ID: randomID()})
		i = len(l.Logins) - 1
	}
	s := &l.Logins[i]
	s.Name, s.Sites, s.Profile, s.Agents, s.Ask, s.User = name, sites, in.Profile, agents, in.Ask, strings.TrimSpace(in.User)
	if in.Password != "" {
		s.Password = in.Password
	}
	if in.NoCode {
		s.Code = ""
	} else if code != "" {
		s.Code = code
	}
	view := s.view()
	if err := m.saveLoginsLocked(); err != nil {
		l.Logins = was
		return Login{}, err
	}
	return view, nil
}

// DeleteLogin forgets a saved sign-in.
func (m *Manager) DeleteLogin(id string) error {
	m.loginMu.Lock()
	defer m.loginMu.Unlock()
	l := m.loginsLocked()
	if l.err != nil {
		return l.err
	}
	i := slices.IndexFunc(l.Logins, func(s savedLogin) bool { return s.ID == id })
	if i < 0 {
		return nil
	}
	was := slices.Clone(l.Logins)
	l.Logins = slices.Delete(l.Logins, i, i+1)
	if err := m.saveLoginsLocked(); err != nil {
		l.Logins = was
		return err
	}
	return nil
}

// cleanSite is a site as a sign-in keeps it: a host in small letters, or
// *.host for it and every host under it. An address pasted whole gives its host.
func cleanSite(s string) (string, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if strings.Contains(s, "://") {
		u, err := url.Parse(s)
		if err != nil || u.Hostname() == "" {
			return "", fmt.Errorf("%q is not a site: write its host, as signin.aws.amazon.com", s)
		}
		s = u.Hostname()
	} else {
		s, _, _ = strings.Cut(s, "/")
		if h, _, err := net.SplitHostPort(s); err == nil {
			s = h
		}
	}
	s = strings.Trim(s, "[]")
	wild := strings.HasPrefix(s, "*.")
	host := strings.TrimPrefix(s, "*.")
	if host == "" || strings.HasPrefix(host, ".") || strings.HasSuffix(host, ".") || strings.Contains(host, "..") {
		return "", fmt.Errorf("%q is not a site: write its host, as signin.aws.amazon.com", s)
	}
	for _, r := range host {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '.' || r == ':') {
			return "", fmt.Errorf("%q is not a site: write its host as the browser shows it", s)
		}
	}
	// *.com.hk or *.github.io would be every one's sites under it.
	if suffix, _ := publicsuffix.PublicSuffix(host); wild && (!strings.Contains(host, ".") || suffix == host) {
		return "", fmt.Errorf("%q is too wide: name the site under which every host is meant, as *.example.com", s)
	}
	return s, nil
}

// siteMatches says whether host is site's: the host itself, or one under it
// for *.example.com.
func siteMatches(site, host string) bool {
	host = strings.ToLower(strings.Trim(host, "[]"))
	if rest, ok := strings.CutPrefix(site, "*."); ok {
		return host == rest || strings.HasSuffix(host, "."+rest)
	}
	return host == site
}

func (l savedLogin) forHost(host string) bool {
	return slices.ContainsFunc(l.Sites, func(s string) bool { return siteMatches(s, host) })
}

func (l savedLogin) forAgent(agent string) bool {
	return len(l.Agents) == 0 || slices.Contains(l.Agents, agent)
}

func (l savedLogin) forProfile(profile string) bool {
	return l.Profile == AnyProfile || l.Profile == profile
}

// loopbackHost says whether host is this computer, where a page needs no https.
func loopbackHost(host string) bool {
	host = strings.Trim(host, "[]")
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// signinHost is the host of address, a page a saved sign-in may go into.
func signinHost(address string) (string, error) {
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" {
		return "", errors.New("no page is open to sign in to: efp browser open <address> first")
	}
	host := strings.ToLower(u.Hostname())
	if u.Scheme == "https" || (u.Scheme == "http" && loopbackHost(host)) {
		return host, nil
	}
	return "", fmt.Errorf("%s is not a secure page (https): Spark fills in no saved sign-in there", host)
}

// pickLogin is the sign-in agent may use in a tab of profile on host: the one
// named name, or the only one there is.
func (m *Manager) pickLogin(agent, profile, host, name string) (savedLogin, error) {
	m.loginMu.Lock()
	defer m.loginMu.Unlock()
	l := m.loginsLocked()
	if l.err != nil {
		return savedLogin{}, l.err
	}
	var mine, here []savedLogin
	for _, s := range l.Logins {
		if !s.forAgent(agent) {
			continue
		}
		mine = append(mine, s)
		if s.forHost(host) && s.forProfile(profile) {
			here = append(here, s)
		}
	}
	names := func(list []savedLogin) string {
		quoted := make([]string, 0, len(list))
		for _, s := range list {
			quoted = append(quoted, fmt.Sprintf("%q", s.Name))
		}
		return strings.Join(quoted, ", ")
	}
	if name = cleanName(name); name != "" {
		i := slices.IndexFunc(mine, func(s savedLogin) bool { return strings.EqualFold(s.Name, name) })
		if i < 0 {
			if len(mine) == 0 {
				return savedLogin{}, fmt.Errorf("there is no saved sign-in named %q: the member saves them in Spark, under Connectors → Browser", name)
			}
			return savedLogin{}, fmt.Errorf("there is no saved sign-in named %q; there are %s (efp browser logins)", name, names(mine))
		}
		s := mine[i]
		switch {
		case !s.forHost(host):
			return savedLogin{}, fmt.Errorf("%q is not for %s: it is for %s", s.Name, host, strings.Join(s.Sites, ", "))
		case !s.forProfile(profile):
			return savedLogin{}, fmt.Errorf("%q is for the profile %s, not %s: open the page in a tab of that profile (efp browser open --profile …)", s.Name, m.profileLabel(s.Profile), m.profileLabel(profile))
		}
		return s, nil
	}
	switch len(here) {
	case 0:
		if len(mine) == 0 {
			return savedLogin{}, fmt.Errorf("no sign-in is saved for %s: ask the member to sign in in the panel, or to save one in Spark, under Connectors → Browser", host)
		}
		return savedLogin{}, fmt.Errorf("no saved sign-in is for %s in the profile %s; there are %s (efp browser logins). Ask the member to sign in in the panel", host, m.profileLabel(profile), names(mine))
	case 1:
		return here[0], nil
	}
	return savedLogin{}, fmt.Errorf("several saved sign-ins are for %s: %s. Name one: efp browser signin <name>", host, names(here))
}

// used notes that agent used the sign-in numbered id.
func (m *Manager) used(id, agent string) {
	if IsApp(agent) && m.o.Title != nil {
		agent = m.o.Title(agent, "", "", false) // the app's name, not its session's key
	}
	m.loginMu.Lock()
	defer m.loginMu.Unlock()
	l := m.loginsLocked()
	for i := range l.Logins {
		if l.Logins[i].ID == id {
			l.Logins[i].Used, l.Logins[i].UsedBy = time.Now().Unix(), agent
			_ = m.saveLoginsLocked()
			return
		}
	}
}

// stopAsking is the member saying a sign-in may be used without asking them.
func (m *Manager) stopAsking(id string) {
	m.loginMu.Lock()
	defer m.loginMu.Unlock()
	l := m.loginsLocked()
	for i := range l.Logins {
		if l.Logins[i].ID == id {
			l.Logins[i].Ask = false
			_ = m.saveLoginsLocked()
			return
		}
	}
}

// loginListing is the sign-ins agent may use, for the assistant: their names
// and sites, never what is in them.
func (m *Manager) loginListing(agent string) (string, error) {
	if IsApp(agent) {
		return "", errAppSignin
	}
	m.loginMu.Lock()
	l := m.loginsLocked()
	var mine []savedLogin
	for _, s := range l.Logins {
		if s.forAgent(agent) {
			mine = append(mine, s)
		}
	}
	err := l.err
	m.loginMu.Unlock()
	if err != nil {
		return "", err
	}
	if len(mine) == 0 {
		return "No sign-in is saved for you. The member saves them in Spark, under Connectors → Browser; until then they sign in in the panel.", nil
	}
	lines := []string{"The sign-ins the member saved for you (efp browser signin <name> fills one in; you never see what is in it):"}
	for _, s := range mine {
		line := fmt.Sprintf("  %q for %s", s.Name, strings.Join(s.Sites, ", "))
		switch s.Profile {
		case AnyProfile:
		case "":
			line += ", in the shared profile"
		default:
			line += ", in the profile " + m.profileLabel(s.Profile)
		}
		if s.Ask {
			line += "; the member allows each use"
		}
		if s.Code != "" {
			line += "; Spark fills in its one-time codes"
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n"), nil
}

// ---- the one-time codes (RFC 6238) ----

// codeKey is the key of the one-time codes as the member gives it: the key
// itself (base32, with spaces or not), or an otpauth:// address with it.
func codeKey(s string) (string, error) {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(strings.ToLower(s), "otpauth://") {
		u, err := url.Parse(s)
		if err != nil {
			return "", errors.New("that otpauth address could not be read")
		}
		if alg := strings.ToUpper(u.Query().Get("algorithm")); alg != "" && alg != "SHA1" {
			return "", errors.New("Spark makes codes with SHA1 only, as most sites do")
		}
		if d := u.Query().Get("digits"); d != "" && d != "6" {
			return "", errors.New("Spark makes codes of 6 digits only, as most sites do")
		}
		if p := u.Query().Get("period"); p != "" && p != "30" {
			return "", errors.New("Spark makes codes that last 30 seconds only, as most sites do")
		}
		s = u.Query().Get("secret")
	}
	key := strings.ToUpper(strings.Map(func(r rune) rune {
		if r == ' ' || r == '-' || r == '=' {
			return -1
		}
		return r
	}, s))
	if b, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(key); err != nil || len(b) < 10 {
		return "", errors.New("that is not the key of one-time codes: it is letters A to Z and digits 2 to 7, as the site showed it")
	}
	return key, nil
}

// oneTimeCode is the code key makes at.
func oneTimeCode(key string, at time.Time) (string, error) {
	k, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(key)
	if err != nil {
		return "", err
	}
	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], uint64(at.Unix()/30))
	mac := hmac.New(sha1.New, k)
	mac.Write(counter[:])
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	n := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", n%1000000), nil
}

// ---- signing in ----

// filledIn keeps a password a sign-in is about to fill in, as it is and as an
// address carries it, so that scrub takes it out of what the assistant reads.
func (m *Manager) filledIn(password string) {
	if len(password) < 3 { // a shorter one would take letters out of every answer
		return
	}
	m.loginMu.Lock()
	defer m.loginMu.Unlock()
	next := slices.Clone(m.filled) // scrub reads the one before without the lock
	for _, form := range []string{password, url.QueryEscape(password), url.PathEscape(password), strings.ReplaceAll(url.QueryEscape(password), "+", "%20")} {
		if !slices.Contains(next, form) {
			next = append(next, form)
		}
	}
	// The longest first, so that no part of one is left of another.
	slices.SortFunc(next, func(a, b string) int { return len(b) - len(a) })
	m.filled = next
}

// scrub takes the passwords sign-ins filled in out of what the assistant is
// told: a page that sends its form with GET puts the password in its address.
func (m *Manager) scrub(text string) string {
	m.loginMu.Lock()
	filled, tokens := m.filled, m.tokens
	m.loginMu.Unlock()
	for _, p := range filled {
		text = strings.ReplaceAll(text, p, "••••••")
	}
	for _, p := range tokens {
		text = strings.ReplaceAll(text, p, "••••••")
	}
	return text
}

// maxTokens is how many forms of the latest AWS sign-in tokens scrub takes
// out: a token works once, within minutes, and a page leaves its link as it
// signs in.
const maxTokens = 64

// hideToken keeps the sign-in token of an AWS console link, as it is and as an
// address carries it, so that scrub takes it out of what an assistant or an
// app is told: a page that does not sign in stays at the link.
func (m *Manager) hideToken(token string) {
	if len(token) < 8 {
		return
	}
	m.loginMu.Lock()
	defer m.loginMu.Unlock()
	next := slices.Clone(m.tokens)
	for _, form := range []string{token, url.QueryEscape(token), url.PathEscape(token)} {
		if !slices.Contains(next, form) {
			next = append(next, form)
		}
	}
	if len(next) > maxTokens {
		next = next[len(next)-maxTokens:]
	}
	m.tokens = next
}

// signinStep is what the page asks for now, as the helper reads it.
type signinStep struct {
	Password bool `json:"password"` // a field for the password shows
	User     bool `json:"user"`     // a field for the user name shows
	Code     bool `json:"code"`     // a field for a one-time code shows
}

func jsList(list []string) string {
	b, _ := json.Marshal(list)
	return string(b)
}

// andList is a, b and c.
func andList(items []string) string {
	if len(items) < 2 {
		return strings.Join(items, "")
	}
	return strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1]
}

// signin signs in in t with a saved sign-in: the one named name, or the only
// one there is for the page's site.
func (t *Tab) signin(ctx context.Context, v view, name string) (string, error) {
	if IsApp(t.agent) {
		return "", errAppSignin
	}
	if err := t.mayAct(); err != nil {
		return "", err
	}
	start := t.navNow()
	host, err := signinHost(start.url)
	if err != nil {
		return "", err
	}
	l, err := t.m.pickLogin(t.agent, t.profile, host, name)
	if err != nil {
		return "", err
	}
	if l.Ask {
		ask := &Ask{Kind: "signin", Action: fmt.Sprintf("sign in with %q", l.Name), Login: l.Name, Site: host, Tab: t.id}
		choice, err := t.ask(ctx, ask)
		if err != nil {
			return "", err
		}
		switch choice {
		case "always":
			t.m.stopAsking(l.ID)
		case "once":
		default:
			return "", errors.New("the member did not allow the sign-in. Ask them what they want instead")
		}
		if err := t.mayAct(); err != nil {
			return "", err
		}
	}
	// The page may have moved on meanwhile: it is the sign-in's still.
	if now, err := signinHost(t.navNow().url); err != nil || !l.forHost(now) {
		return "", errors.New("the page went elsewhere meanwhile: open the sign-in page again")
	}

	var step struct {
		Step string `json:"step"` // what was filled in last: user, password, or none
		User bool   `json:"user"` // the user name was filled in
	}
	filled := []string{}
	t.m.filledIn(l.Password)
	fill := func() error {
		expr := fmt.Sprintf("__spark.signin(%s, %s, %s)", jsList(l.Sites), js(l.User), js(l.Password))
		if err := t.eval(ctx, v, expr, &step); err != nil {
			return signinError(err)
		}
		if step.User && !slices.Contains(filled, "the user name") {
			filled = append(filled, "the user name")
		}
		return nil
	}
	if err := fill(); err != nil {
		return "", err
	}
	if step.Step == "none" {
		return "", errors.New("the page has no field to sign in with: read it (efp browser page), and open its sign-in first")
	}
	if step.Step == "user" {
		// The user name first; the password comes on a page of its own.
		if err := t.enter(ctx, v); err != nil {
			return "", err
		}
		next, err := t.waitStep(ctx, v, 20*time.Second, func(s signinStep) bool { return s.Password })
		if err != nil {
			return "", err
		}
		if !next.Password {
			return "", errors.New("the user name was filled in, and no field for the password came: read the page (efp browser page)" + t.after(start, true))
		}
		at, err := signinHost(t.navNow().url)
		if err != nil || !l.forHost(at) {
			return "", fmt.Errorf("the sign-in went on to %s, which is not one of %q's sites (%s): the member adds it to the sign-in, or signs in in the panel", at, l.Name, strings.Join(l.Sites, ", "))
		}
		if err := fill(); err != nil {
			return "", err
		}
	}
	if step.Step != "password" {
		return "", errors.New("no field for the password came: read the page (efp browser page)")
	}
	filled = append(filled, "the password")
	if err := t.enter(ctx, v); err != nil {
		return "", err
	}
	after, _ := t.waitStep(ctx, v, 4*time.Second, func(s signinStep) bool { return s.Code })
	codeNote := ""
	if after.Code {
		at, err := signinHost(t.navNow().url)
		switch {
		case l.Code == "":
			codeNote = "The page asks for a one-time code: the member types it in the panel. Ask them, then go on."
			if t.m.o.Show != nil {
				t.m.o.Show(t.agent)
			}
			if t.m.o.Attention != nil {
				go t.m.o.Attention()
			}
		case err != nil || !l.forHost(at):
			codeNote = fmt.Sprintf("The page asks for a one-time code, on %s, which is not one of %q's sites: the member types it in the panel.", at, l.Name)
		default:
			code, err := oneTimeCode(l.Code, time.Now())
			if err != nil {
				return "", err
			}
			var ok bool
			if err := t.eval(ctx, v, fmt.Sprintf("__spark.signinCode(%s, %s)", jsList(l.Sites), js(code)), &ok); err != nil {
				return "", signinError(err)
			}
			if !ok {
				codeNote = "The page asks for a one-time code in a way Spark cannot fill in: the member types it in the panel."
			} else {
				filled = append(filled, "a one-time code")
				if err := t.enter(ctx, v); err != nil {
					return "", err
				}
			}
		}
	}
	t.m.used(l.ID, t.agent)
	if t.m.o.Signed != nil {
		t.m.o.Signed(t.agent, l.Name, host)
	}
	out := fmt.Sprintf("Filled in %s of the saved sign-in %q and sent it.", andList(filled), l.Name)
	if codeNote != "" {
		out += "\n" + codeNote
	} else if again, err := t.readStep(ctx, v); err == nil && again.Password {
		out += "\nThe page still asks for a password: the sign-in may have been refused. Read the page (efp browser page); do not try again on your own."
	}
	return out + t.after(start, true), nil
}

// enter presses Enter where the helper left the focus: it sends what was filled in.
func (t *Tab) enter(ctx context.Context, v view) error {
	key, _ := parseKey("Enter")
	if err := t.input(ctx, v, "Input.dispatchKeyEvent", key.events()); err != nil {
		return err
	}
	t.settle(ctx, 20*time.Second)
	return nil
}

func (t *Tab) readStep(ctx context.Context, v view) (signinStep, error) {
	var s signinStep
	err := t.eval(ctx, v, "__spark.signinStep()", &s)
	return s, err
}

// waitStep waits, at most within, until the page asks for what done says.
func (t *Tab) waitStep(ctx context.Context, v view, within time.Duration, done func(signinStep) bool) (signinStep, error) {
	until := time.Now().Add(within)
	for {
		s, err := t.readStep(ctx, v)
		if err == nil && done(s) {
			return s, nil
		}
		if time.Now().After(until) {
			return s, nil
		}
		if !sleep(ctx, 300*time.Millisecond) {
			return s, ctx.Err()
		}
	}
}

// signinError is what the helper threw, said for the assistant.
func signinError(err error) error {
	if strings.Contains(err.Error(), "spark:site") {
		return errors.New("the page is not one of the sign-in's sites any more (or not secure): Spark filled in nothing")
	}
	return err
}
