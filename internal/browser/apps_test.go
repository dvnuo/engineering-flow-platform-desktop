package browser

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
)

func TestAnAWSConsoleLinksTokenIsNeverTold(t *testing.T) {
	m := New(Options{Dir: t.TempDir(), ConsoleSignIn: func(_ context.Context, account, region, destination string) (string, error) {
		if account != "dev" || region != "ap-east-1" || destination != "https://ap-east-1.console.aws.amazon.com/ec2/home" {
			return "", errors.New("asked for " + account + " " + region + " " + destination)
		}
		return "https://signin.aws.amazon.com/federation?Action=login&Destination=x&SigninToken=AbC%2Bdef%2F123456789", nil
	}})
	t.Cleanup(m.Shutdown)
	u, err := m.consoleLink(context.Background(), " dev ", "ap-east-1", "https://ap-east-1.console.aws.amazon.com/ec2/home")
	if err != nil {
		t.Fatal(err)
	}
	token := u.Query().Get("SigninToken")
	for _, said := range []string{
		u.String(),
		"opened https://signin.aws.amazon.com/federation?SigninToken=" + url.QueryEscape(token),
		"title " + token,
	} {
		if got := m.scrub(said); strings.Contains(got, token) || strings.Contains(got, url.QueryEscape(token)) {
			t.Errorf("scrub(%q) = %q", said, got)
		}
	}
	// A console page is one of the AWS console's; the link is Spark's to make.
	if _, err := m.appAddress(context.Background(), AppOpen{Region: "ap-east-1", URL: "https://example.com"}); err == nil {
		t.Fatal("a region without an account")
	}
	if _, err := New(Options{Dir: t.TempDir()}).consoleLink(context.Background(), "dev", "", ""); err == nil {
		t.Fatal("a console link with no way to make one")
	}
}

func TestAnAppsBrowserNeverOpensTheMembersProfiles(t *testing.T) {
	m := New(Options{Dir: t.TempDir()})
	t.Cleanup(m.Shutdown)
	work, err := m.AddProfile("work", "")
	if err != nil {
		t.Fatal(err)
	}
	b := m.browser(AppKey("s1"))
	// Its shared profile and its "work" are its own, with storage of their own.
	shared, ok := b.profileByID("")
	if !ok || shared.ID == "" || shared.Store == "" || shared.Name != SharedProfile {
		t.Fatalf("shared: %+v %v", shared, ok)
	}
	if _, ok := b.lookupProfile("work"); ok {
		t.Fatal("the member's profile was found for the app")
	}
	mine, err := b.makeProfile("Work")
	if err != nil || mine.ID == work.ID || mine.Store == "" || !strings.HasPrefix(mine.ID, ownPrefix) {
		t.Fatalf("made %+v %v", mine, err)
	}
	if again, ok := b.lookupProfile("work"); !ok || again.ID != mine.ID {
		t.Fatalf("looked up %+v", again)
	}
	if b.profileName(mine.ID) != "Work" || b.profileName("") != SharedProfile {
		t.Fatal("names")
	}
	if p, _ := b.lookupProfile("default"); p.ID != shared.ID {
		t.Fatal("the shared profile's names")
	}
	if len(m.Profiles()) != 1 {
		t.Fatalf("the member's profiles changed: %+v", m.Profiles())
	}
	// An assistant's browser still uses the member's.
	if p, ok := m.browser("dev").lookupProfile("work"); !ok || p.ID != work.ID {
		t.Fatal("the assistant's profile")
	}
	// They go with the browser, their storage to be removed.
	m.Close(AppKey("s1"))
	stale := m.staleStores()
	for _, s := range []string{shared.Store, mine.Store} {
		if !strings.Contains(strings.Join(stale, " "), s) {
			t.Fatalf("%s not stale: %v", s, stale)
		}
	}
	// Nor does it use the member's saved sign-ins.
	if _, err := m.loginListing(AppKey("s2")); err == nil {
		t.Fatal("an app listed the saved sign-ins")
	}
	tab := &Tab{m: m, b: m.browser(AppKey("s2")), agent: AppKey("s2"), id: 1, allowed: map[string]bool{}}
	if _, err := tab.signin(context.Background(), nil, ""); err == nil || !strings.Contains(err.Error(), "saved sign-ins") {
		t.Fatalf("an app signed in: %v", err)
	}
}

func TestAnAppsStepThatMaySendSomethingIsAskedBySpark(t *testing.T) {
	var asked []Ask
	answer := "once"
	m := New(Options{Dir: t.TempDir(), AppAsk: func(_ context.Context, key string, ask Ask) (string, error) {
		if key != AppKey("s1") {
			return "", errors.New("asked for " + key)
		}
		asked = append(asked, ask)
		return answer, nil
	}})
	t.Cleanup(m.Shutdown)
	b := m.browser(AppKey("s1"))
	tab := &Tab{m: m, b: b, agent: AppKey("s1"), id: 1, allowed: map[string]bool{}}
	if err := tab.permit(context.Background(), `click [3] button "Submit"`, "it may send the form"); err != nil {
		t.Fatal(err)
	}
	answer = "no"
	if err := tab.permit(context.Background(), `press Enter`, "it may send the form"); err == nil {
		t.Fatal("done though the member said no")
	}
	if len(asked) != 2 || asked[0].Action != `click [3] button "Submit"` || asked[0].Why != "it may send the form" {
		t.Fatalf("asked %+v", asked)
	}
	// Nothing reached a panel: an app's browser has none.
	if s := b.state(); s.Ask != nil {
		t.Fatalf("the panel was asked: %+v", s.Ask)
	}
	// Without a way to ask, it is not done.
	plain := New(Options{Dir: t.TempDir()})
	t.Cleanup(plain.Shutdown)
	other := &Tab{m: plain, b: plain.browser(AppKey("s2")), agent: AppKey("s2"), id: 1, allowed: map[string]bool{}}
	if err := other.permit(context.Background(), "click [1]", "x"); err == nil {
		t.Fatal("done with no one to ask")
	}
}
