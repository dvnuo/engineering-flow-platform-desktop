package desktop

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/chat"
	"engineering-flow-platform-spark/internal/demo/fakeportal"
	"engineering-flow-platform-spark/internal/hosttools"
	"engineering-flow-platform-spark/internal/opencode"
	"engineering-flow-platform-spark/internal/store"
	"engineering-flow-platform-spark/internal/usage"
)

func TestWhatIsUsedGoesToThePortalOutsideTheDemo(t *testing.T) {
	portal := fakeportal.New()
	web := httptest.NewServer(portal)
	defer web.Close()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := st.Settings()
	s.PortalURL = web.URL
	if err := st.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	a := &App{main: st, hubs: map[string]*chat.Hub{}, used: usage.Open(st.Dir(), Version, "windows-amd64")}
	t.Cleanup(a.resetTools)

	now := time.Now()
	a.recordCall(opencode.Usage{MessageID: "msg_1", Turn: "msg_u", Model: "copilot/gpt-6-sol", Input: 10, CacheRead: 300, Output: 5,
		Created: now.Add(-2 * time.Second).UnixMilli(), Completed: now.UnixMilli()})
	a.recordRun(hosttools.Record{Agent: "demo", Tool: "jira", Exit: 2})
	a.recordRun(hosttools.Record{Agent: hosttools.TestAgent, Tool: "confluence", Exit: 1}) // a card's test: not counted
	a.recordOpen("app-1")
	a.sendUsage(context.Background())

	// The day totals ask for the sign-in, which there is not; the request was
	// recorded without one.
	reports := portal.Reports()
	if len(reports) != 2 || reports[0].Member || reports[1].Member {
		t.Fatalf("reports: %+v", reports)
	}
	if body := reports[0].Body; body["installation"] != a.used.Installation() || body["version"] != Version || len(body["activity"].([]any)) != 2 {
		t.Errorf("the day totals: %+v", body)
	}
	calls := reports[1].Body["calls"].([]any)
	call := calls[0].(map[string]any)
	if len(calls) != 1 || call["id"] != "msg_1" || call["turn"] != "msg_u" || call["ms"] != 2000.0 || call["cache_read"] != 300.0 || call["failed"] != false {
		t.Errorf("the call: %+v", calls)
	}
	if calls, days := a.used.Waiting(); calls != 0 || days != 0 {
		t.Errorf("waiting after sending: %d calls, %d days", calls, days)
	}

	// A tool the app refused did not run; a request that ended long before
	// Spark saw it goes without the sign-in; a new Portal gets nothing of the old one's.
	a.recordRun(hosttools.Record{Tool: "jira", Exit: hosttools.ExitRefused})
	if _, days := a.used.Waiting(); days != 0 {
		t.Error("a refused tool request was counted")
	}
	a.recordCall(opencode.Usage{MessageID: "msg_old", Completed: now.Add(-time.Hour).UnixMilli()})
	a.recordOpen("app-1")
	s.PortalURL = "http://127.0.0.1:9"
	if _, err := a.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	if calls, days := a.used.Waiting(); calls != 0 || days != 0 {
		t.Errorf("waiting after the Portal changed: %d calls, %d days", calls, days)
	}

	// The demo mode records nothing and sends nothing.
	s.Demo = true
	if err := st.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	a.recordCall(opencode.Usage{MessageID: "msg_2", Completed: now.UnixMilli()})
	a.recordRun(hosttools.Record{Tool: "jira"})
	a.recordOpen("app-1")
	if calls, days := a.used.Waiting(); calls != 0 || days != 0 {
		t.Errorf("the demo recorded %d calls, %d days", calls, days)
	}
}
