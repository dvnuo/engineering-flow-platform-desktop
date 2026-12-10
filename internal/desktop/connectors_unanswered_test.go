package desktop

// Which failed calls to the Portal may have been done there all the same.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"engineering-flow-platform-spark/internal/portalapi"
)

// What tells an answer that did not come from one the Portal gave, by the
// errors a call to it ends with.
func TestWhichFailedCallsMayHaveBeenDone(t *testing.T) {
	reached := func(err error) error { return fmt.Errorf("the EFP Portal cannot be reached: %w", err) }
	// A real call to a Portal that is not there, made as the Portal's client makes it.
	closed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := closed.Addr().String()
	_ = closed.Close()
	_, refusedDial := http.Post("http://"+address+"/api/desktop/connectors/jira/mode", "application/json", strings.NewReader("{}"))
	if refusedDial == nil {
		t.Fatal("a Portal that is not there answered")
	}
	for _, c := range []struct {
		err  error
		done bool
	}{
		{&portalapi.Refusal{Code: 502, Status: "502 Bad Gateway"}, true},
		{&portalapi.Refusal{Code: 504, Status: "504 Gateway Timeout"}, true},
		{&portalapi.Refusal{Code: 500, Status: "500 Internal Server Error"}, true},
		{reached(&url.Error{Op: "Put", URL: "https://portal.example", Err: io.EOF}), true},
		{reached(&url.Error{Op: "Put", URL: "https://portal.example", Err: context.DeadlineExceeded}), true},
		{context.DeadlineExceeded, true},
		{&portalapi.Refusal{Code: 400, Status: "400 Bad Request"}, false},
		{&portalapi.Refusal{Code: 403, Status: "403 Forbidden"}, false},
		{errors.New("Confluence instance 1 needs a name."), false}, // a 409 or 422 in the Portal's own words
		{portalapi.ErrSignedOut, false},
		{portalapi.ErrTooOld, false},
		{portalapi.ErrNoConnectorForms, false},
		{reached(&url.Error{Op: "Put", URL: "https://portal.example", Err: &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}}), false},
		{reached(refusedDial), false},
	} {
		if got := unanswered(c.err); got != c.done {
			t.Errorf("%v: may have been done %v, not %v", c.err, got, c.done)
		}
	}
}
