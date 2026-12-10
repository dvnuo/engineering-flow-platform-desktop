package desktop

// A call that never reached the Portal did nothing there, also when it went
// by way of a proxy or stopped at the Portal's certificate; one whose answer
// was not waited for to the end may have.

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestACallThatNeverReachedThePortalWasNotDone(t *testing.T) {
	reached := func(err error) error { return fmt.Errorf("the EFP Portal cannot be reached: %w", err) }
	closed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	nowhere := &url.URL{Scheme: "http", Host: closed.Addr().String()}
	_ = closed.Close()
	call := func(client *http.Client, address string) error {
		t.Helper()
		resp, err := client.Post(address+"/api/desktop/connectors/jira/mode", "application/json", strings.NewReader("{}"))
		if err == nil {
			_ = resp.Body.Close()
			t.Fatalf("%s answered %s", address, resp.Status)
		}
		return reached(err)
	}

	// A proxy that is not there: the call is a dial of the proxy, which the
	// error calls proxyconnect.
	viaProxy := call(&http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(nowhere)}}, "http://portal.example")
	// A Portal whose certificate this computer does not trust: the call ends
	// at the handshake.
	portal := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer portal.Close()
	untrusted := call(&http.Client{Transport: &http.Transport{}}, portal.URL)
	for _, err := range []error{viaProxy, untrusted} {
		if unanswered(err) {
			t.Errorf("%v: taken for a call that may have been done", err)
		}
	}

	// The Portal took the call and did not answer in time, as the app's
	// client waits for an answer no longer than a minute: it may have done it.
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { time.Sleep(2 * time.Second) }))
	defer slow.Close()
	late := call(&http.Client{Transport: &http.Transport{ResponseHeaderTimeout: 200 * time.Millisecond}}, slow.URL)
	if !unanswered(late) {
		t.Errorf("%v: taken for a call that was not done", late)
	}
}
