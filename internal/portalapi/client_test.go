package portalapi_test

import (
	"context"
	"net/http"
	"testing"

	"engineering-flow-platform-spark/internal/portalapi"
)

func TestNormalize(t *testing.T) {
	for in, want := range map[string]string{
		"":                             "",
		" portal.example ":             "https://portal.example",
		"https://portal.example/":      "https://portal.example",
		"http://127.0.0.1:8000/efp/":   "http://127.0.0.1:8000/efp",
		"https://portal.example/?a=b#": "https://portal.example",
	} {
		if got, err := portalapi.Normalize(in); err != nil || got != want {
			t.Errorf("%q -> %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"ftp://portal.example", "https://user:" + "x" + "@portal.example", "://x"} {
		if got, err := portalapi.Normalize(bad); err == nil {
			t.Errorf("%q was accepted as %q", bad, got)
		}
	}
}

// The sign-in goes to the Portal and nowhere else.
func TestRequestStaysOnThePortal(t *testing.T) {
	c := portalapi.Client{Session: portalapi.Session{Portal: "https://portal.example/efp", Token: "t0ken"}}
	ctx := context.Background()
	for target, want := range map[string]string{
		"/api/desktop/apps?x=1":                       "https://portal.example/efp/api/desktop/apps?x=1",
		"https://portal.example/efp/api/desktop/kits": "https://portal.example/efp/api/desktop/kits",
	} {
		req, err := c.Request(ctx, http.MethodGet, target, nil)
		if err != nil || req.URL.String() != want {
			t.Fatalf("%s -> %v, %v; want %s", target, req, err, want)
		}
		if req.Header.Get("Authorization") != "Bearer t0ken" || req.Header.Get("Content-Type") != "" {
			t.Fatalf("%s: headers %v", target, req.Header)
		}
	}
	for _, target := range []string{"https://elsewhere.example/api", "http://portal.example/efp/api", "//elsewhere.example/api"} {
		if req, err := c.Request(ctx, http.MethodGet, target, nil); err == nil {
			t.Fatalf("%s was let through as %s", target, req.URL)
		}
	}
	anonymous := portalapi.Client{Session: portalapi.Session{Portal: "https://portal.example"}}
	if req, err := anonymous.Request(ctx, http.MethodGet, "/api/desktop/usage", nil); err != nil || req.Header.Get("Authorization") != "" {
		t.Fatalf("without a sign-in: %v, %v", req, err)
	}
	if _, err := (portalapi.Client{}).Request(ctx, http.MethodGet, "/api/desktop/usage", nil); err == nil {
		t.Fatal("a request went out with no Portal address")
	}
}
