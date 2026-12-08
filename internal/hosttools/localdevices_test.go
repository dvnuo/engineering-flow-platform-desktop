package hosttools

import (
	"fmt"
	"net"
	"net/http"
	"testing"
)

// appiumHelper stands in for the member's Appium: it answers its status on
// the port it is given.
func appiumHelper(args []string) int {
	port := ""
	for i, a := range args {
		if a == "--port" && i+1 < len(args) {
			port = args[i+1]
		}
	}
	l, err := net.Listen("tcp4", "127.0.0.1:"+port)
	if err != nil {
		fmt.Println("Error: listen EADDRINUSE")
		return 1
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/status", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"value":{"ready":true,"build":{"version":"3.1.0"}}}`)
	})
	mux.HandleFunc("/appium/sessions", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"value":[]}`)
	})
	_ = http.Serve(l, mux)
	return 0
}

func TestNeedsAppium(t *testing.T) {
	for _, c := range []struct {
		args         []string
		defaultLocal bool
		want         bool
	}{
		{[]string{"run", "start", "--provider", "local", "--device", "local:emulator-5554"}, false, true},
		{[]string{"run", "start", "--provider=local"}, false, true},
		{[]string{"run", "start", "--device", "local:R58M"}, false, true},
		{[]string{"run", "start", "--device=local:R58M"}, false, true},
		{[]string{"run", "start", "--device", "Google Pixel 8"}, false, false},
		{[]string{"run", "start", "--provider", "browserstack"}, true, false},
		{[]string{"run", "start"}, true, true},
		{[]string{"tap", "--run-id", "run-1", "--ref", "obs-1:e1"}, true, true},
		{[]string{"tap", "--run-id", "run-1"}, false, false},
		{[]string{"device", "list", "--provider", "local"}, false, false},
		{[]string{"app", "list"}, true, false},
		{[]string{"auth", "status"}, true, false},
		{[]string{"run", "start", "--provider", "local", "--help"}, false, false},
		{[]string{"doctor"}, false, true},
		{[]string{"doctor", "--provider", "browserstack"}, true, false},
		{[]string{"--json", "doctor"}, false, true},
	} {
		if got := needsAppium(c.args, c.defaultLocal); got != c.want {
			t.Errorf("needsAppium(%q, %v) = %v, want %v", c.args, c.defaultLocal, got, c.want)
		}
	}
}
