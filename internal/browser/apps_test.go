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
