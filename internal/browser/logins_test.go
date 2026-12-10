package browser

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// sealedHere says whether Spark seals what it keeps on this system.
func sealedHere() bool { return runtime.GOOS == "windows" || runtime.GOOS == "darwin" }

func TestSitesAreHosts(t *testing.T) {
	for in, want := range map[string]string{
		"signin.aws.amazon.com":                     "signin.aws.amazon.com",
		" HTTPS://Signin.AWS.amazon.com/oauth?x=1 ": "signin.aws.amazon.com",
		"example.com:8443/login":                    "example.com",
		"*.example.com":                             "*.example.com",
		"localhost:3000":                            "localhost",
		"http://[::1]:8080/":                        "::1",
	} {
		got, err := cleanSite(in)
		if err != nil || got != want {
			t.Errorf("cleanSite(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "*.", "*.com", "*.com.hk", "*.co.uk", "*.github.io", "exa mple.com", "a..b", ".example.com", "example.com.", "ex_ample.com", "https://"} {
		if got, err := cleanSite(bad); err == nil {
			t.Errorf("cleanSite(%q) = %q is refused", bad, got)
		}
	}
	for _, c := range []struct {
		site, host string
		ok         bool
	}{
		{"signin.aws.amazon.com", "signin.aws.amazon.com", true},
		{"signin.aws.amazon.com", "evil-signin.aws.amazon.com", false},
		{"signin.aws.amazon.com", "aws.amazon.com", false},
		{"*.example.com", "example.com", true},
		{"*.example.com", "login.eu.example.com", true},
		{"*.example.com", "badexample.com", false},
		{"*.example.com", "example.com.evil.net", false},
		{"::1", "[::1]", true},
	} {
		if got := siteMatches(c.site, c.host); got != c.ok {
			t.Errorf("siteMatches(%q, %q) = %v", c.site, c.host, got)
		}
	}
}

func TestSignInOnlyOnSecurePages(t *testing.T) {
	for address, want := range map[string]string{
		"https://Signin.aws.amazon.com/oauth": "signin.aws.amazon.com",
		"http://localhost:3000/login":         "localhost",
		"http://127.0.0.1:8080/":              "127.0.0.1",
		"http://[::1]/":                       "::1",
	} {
		if got, err := signinHost(address); err != nil || got != want {
			t.Errorf("signinHost(%q) = %q, %v", address, got, err)
		}
	}
	for _, bad := range []string{"http://example.com/login", "about:blank", "", "file:///c:/x.html"} {
		if _, err := signinHost(bad); err == nil {
			t.Errorf("signinHost(%q) is refused", bad)
		}
	}
}

func TestOneTimeCodes(t *testing.T) {
	// RFC 6238's SHA1 vectors, the last 6 of their 8 digits.
	key, err := codeKey("gezd gnbv gy3t qojq gezd gnbv gy3t qojq")
	if err != nil || key != "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ" {
		t.Fatalf("codeKey: %q, %v", key, err)
	}
	for at, want := range map[int64]string{59: "287082", 1111111109: "081804", 1234567890: "005924", 2000000000: "279037"} {
		got, err := oneTimeCode(key, time.Unix(at, 0))
		if err != nil || got != want {
			t.Errorf("oneTimeCode at %d = %q, %v; want %q", at, got, err, want)
		}
	}
	if k, err := codeKey("otpauth://totp/AWS:admin?secret=GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ&issuer=AWS"); err != nil || k != key {
		t.Errorf("an otpauth address: %q, %v", k, err)
	}
	for _, bad := range []string{"not a key!", "ABC", "otpauth://totp/x?secret=GEZDGNBVGY3TQOJQ&digits=8", "otpauth://totp/x?secret=GEZDGNBVGY3TQOJQ&algorithm=SHA256"} {
		if _, err := codeKey(bad); err == nil {
			t.Errorf("codeKey(%q) is refused", bad)
		}
	}
}

func TestSavedSignInsAreSealedAndChecked(t *testing.T) {
	m, _ := tabsManager(t)
	prod, err := m.AddProfile("AWS prod", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []LoginInput{
		{Name: "", Sites: []string{"a.example"}, Password: "pw", Profile: AnyProfile},
		{Name: "x", Sites: nil, Password: "pw", Profile: AnyProfile},
		{Name: "x", Sites: []string{"*.com"}, Password: "pw", Profile: AnyProfile},
		{Name: "x", Sites: []string{"a.example"}, Password: "", Profile: AnyProfile},
		{Name: "x", Sites: []string{"a.example"}, Password: "pw", Profile: "no-such"},
		{Name: "x", Sites: []string{"a.example"}, Password: "pw", Profile: AnyProfile, Code: "nope"},
		{Name: "x", Sites: []string{"a.example"}, Password: "pw", Profile: AnyProfile, User: "two\nlines"},
	} {
		if _, err := m.SaveLogin(bad); err == nil {
			t.Errorf("SaveLogin(%+v) is refused", bad)
		}
	}
	saved, err := m.SaveLogin(LoginInput{
		Name: "AWS prod admin", Sites: []string{"https://signin.aws.amazon.com/", "signin.aws.amazon.com"}, Profile: prod.ID,
		Ask: true, User: "admin", Password: "Pa55-secret-word", Code: "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !saved.HasPassword || !saved.HasCode || len(saved.Sites) != 1 {
		t.Fatalf("saved: %+v", saved)
	}
	if _, err := m.SaveLogin(LoginInput{Name: "aws PROD admin", Sites: []string{"x.example"}, Password: "pw", Profile: AnyProfile}); err == nil {
		t.Error("a name in use is refused")
	}

	// What is on disk does not hold the password or the key in the clear (on
	// Windows and a Mac; elsewhere Spark has nothing to seal it with).
	raw, err := os.ReadFile(filepath.Join(m.o.Dir, loginsFile))
	if err != nil {
		t.Fatal(err)
	}
	if sealedHere() && (bytes.Contains(raw, []byte("Pa55-secret-word")) || bytes.Contains(raw, []byte("GEZDGNBV"))) {
		t.Fatal("the password is in the file in the clear")
	}

	// Changed without a password: the saved one stays; the key goes when asked.
	if _, err := m.SaveLogin(LoginInput{ID: saved.ID, Name: "AWS prod admin", Sites: []string{"signin.aws.amazon.com"}, Profile: prod.ID, User: "admin", NoCode: true}); err != nil {
		t.Fatal(err)
	}
	again := New(Options{Dir: m.o.Dir})
	t.Cleanup(again.Shutdown)
	list, err := again.Logins()
	if err != nil || len(list) != 1 || !list[0].HasPassword || list[0].HasCode || list[0].Ask {
		t.Fatalf("read again: %+v, %v", list, err)
	}
	l, err := again.pickLogin("a", prod.ID, "signin.aws.amazon.com", "")
	if err != nil || l.Password != "Pa55-secret-word" {
		t.Fatalf("the password is kept: %v", err)
	}

	// The assistant reads names and sites, never what is in them.
	out, err := again.loginListing("a")
	if err != nil || !strings.Contains(out, `"AWS prod admin" for signin.aws.amazon.com, in the profile AWS prod`) || strings.Contains(out, "Pa55") || strings.Contains(out, "admin\n") {
		t.Fatalf("listing: %q, %v", out, err)
	}
	if err := again.DeleteLogin(saved.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := again.Logins(); len(list) != 0 {
		t.Fatal("deleted")
	}
}

func TestPickingASavedSignIn(t *testing.T) {
	m, _ := tabsManager(t)
	dev, _ := m.AddProfile("dev", "")
	save := func(in LoginInput) {
		t.Helper()
		in.Password = "pw"
		if _, err := m.SaveLogin(in); err != nil {
			t.Fatal(err)
		}
	}
	save(LoginInput{Name: "jira", Sites: []string{"*.atlassian.example"}, Profile: AnyProfile})
	save(LoginInput{Name: "aws dev", Sites: []string{"signin.aws.amazon.com"}, Profile: dev.ID})
	save(LoginInput{Name: "aws dev ro", Sites: []string{"signin.aws.amazon.com"}, Profile: dev.ID, Agents: []string{"b"}})
	save(LoginInput{Name: "aws shared", Sites: []string{"signin.aws.amazon.com"}, Profile: ""})

	for _, c := range []struct {
		agent, profile, host, name string
		want, fails                string
	}{
		{agent: "a", profile: "", host: "acme.atlassian.example", want: "jira"},
		{agent: "a", profile: dev.ID, host: "atlassian.example", want: "jira"},
		{agent: "a", profile: dev.ID, host: "signin.aws.amazon.com", want: "aws dev"},
		{agent: "a", profile: "", host: "signin.aws.amazon.com", want: "aws shared"},
		{agent: "b", profile: dev.ID, host: "signin.aws.amazon.com", fails: "several saved sign-ins"},
		{agent: "b", profile: dev.ID, host: "signin.aws.amazon.com", name: "AWS DEV RO", want: "aws dev ro"},
		{agent: "a", profile: dev.ID, host: "signin.aws.amazon.com", name: "aws dev ro", fails: `no saved sign-in named "aws dev ro"`},
		{agent: "a", profile: "", host: "signin.aws.amazon.com", name: "aws dev", fails: "for the profile dev, not shared"},
		{agent: "a", profile: "", host: "evil.example", name: "jira", fails: "is not for evil.example"},
		{agent: "a", profile: "", host: "evil.example", fails: "no saved sign-in is for evil.example"},
	} {
		got, err := m.pickLogin(c.agent, c.profile, c.host, c.name)
		switch {
		case c.fails != "" && (err == nil || !strings.Contains(err.Error(), c.fails)):
			t.Errorf("pickLogin(%s, %s, %s, %q) = %q, %v; want an error with %q", c.agent, c.profile, c.host, c.name, got.Name, err, c.fails)
		case c.fails == "" && (err != nil || got.Name != c.want):
			t.Errorf("pickLogin(%s, %s, %s, %q) = %q, %v; want %q", c.agent, c.profile, c.host, c.name, got.Name, err, c.want)
		}
	}
}

func TestTheMemberAllowsASignIn(t *testing.T) {
	m, _ := tabsManager(t)
	if _, err := m.SaveLogin(LoginInput{Name: "local", Sites: []string{"localhost"}, Profile: AnyProfile, Ask: true, User: "u", Password: "pw"}); err != nil {
		t.Fatal(err)
	}
	if _, err := do(t, m, "signin"); err == nil || !strings.Contains(err.Error(), "no page is open") {
		t.Fatalf("no page: %v", err)
	}
	must(t, m, "open", "http://localhost:3000/login")

	answer := func(choice string) {
		go func() {
			for range 500 {
				if ask := m.State("a").Ask; ask != nil {
					if ask.Kind != "signin" || ask.Login != "local" || ask.Site != "localhost" {
						t.Errorf("the ask: %+v", ask)
					}
					m.Answer("a", ask.ID, choice)
					return
				}
				time.Sleep(10 * time.Millisecond)
			}
			t.Error("nothing was asked")
		}()
	}
	answer("no")
	if _, err := do(t, m, "signin", "local"); err == nil || !strings.Contains(err.Error(), "did not allow") {
		t.Fatalf("refused: %v", err)
	}
	if list, _ := m.Logins(); !list[0].Ask {
		t.Fatal("still asks")
	}
	// Always: it is not asked again. The fake page has no DevTools, so
	// filling in fails after that.
	answer("always")
	if _, err := do(t, m, "signin"); err == nil {
		t.Fatal("the fake page cannot be filled in")
	}
	if list, _ := m.Logins(); list[0].Ask {
		t.Fatal("always: no more asks")
	}

	must(t, m, "open", "http://example.com/")
	if _, err := do(t, m, "signin"); err == nil || !strings.Contains(err.Error(), "not a secure page") {
		t.Fatalf("http: %v", err)
	}
}

func TestPasswordsFilledInAreNotTold(t *testing.T) {
	m := &Manager{}
	m.filledIn("ab") // too short to take out of every answer
	// Stand-ins, with the characters an address writes otherwise.
	m.filledIn("x@y z&1")
	m.filledIn("x@y")
	for in, want := range map[string]string{
		"pw=x@y z&1 next":       "pw=•••••• next",
		"/done?pw=x%40y+z%261&": "/done?pw=••••••&",
		"/x@y%20z&1/":           "/••••••/",
		"q=x%40y%20z%261":       "q=••••••",
		"x@y alone, ab stays":   "•••••• alone, ab stays",
	} {
		if got := m.scrub(in); got != want {
			t.Errorf("scrub(%q) = %q, want %q", in, got, want)
		}
	}
}
