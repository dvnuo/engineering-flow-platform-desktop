package hosttools_test

import (
	"context"
	"errors"
	"testing"

	"engineering-flow-platform-spark/internal/hosttools"
	"engineering-flow-platform-spark/internal/portalapi"
)

// A report of what Spark used goes with the sign-in when it asks for one and
// there is one, and without one otherwise.
func TestAUsageReportGoesWithTheSignInOrWithout(t *testing.T) {
	d := newDesk(t)
	ctx := context.Background()
	report := map[string]any{"installation": "6f1c2a0e-3b7d-4c55-9a51-0d2f6c1e8b42", "calls": []any{}, "activity": []any{}}

	if d.m.SignedIn() {
		t.Fatal("signed in before signing in")
	}
	if err := d.m.PostUsage(ctx, report, true); err != nil {
		t.Fatalf("without a sign-in: %v", err)
	}
	d.signIn()
	if !d.m.SignedIn() {
		t.Fatal("not signed in after signing in")
	}
	if err := d.m.PostUsage(ctx, report, true); err != nil {
		t.Fatal(err)
	}
	if err := d.m.PostUsage(ctx, report, false); err != nil {
		t.Fatal(err)
	}
	got := d.portal.Reports()
	if len(got) != 3 || got[0].Member || !got[1].Member || got[2].Member {
		t.Fatalf("reports: %+v", got)
	}

	// A sign-in the Portal ended is noticed here too, and the next report goes without it.
	d.portal.RevokeAll()
	if err := d.m.PostUsage(ctx, report, true); !errors.Is(err, portalapi.ErrSignedOut) {
		t.Fatalf("with an ended sign-in: %v", err)
	}
	if d.m.SignedIn() {
		t.Fatal("still signed in after the Portal ended the sign-in")
	}
	if err := d.m.PostUsage(ctx, report, true); err != nil {
		t.Fatal(err)
	}
	if got := d.portal.Reports(); got[len(got)-1].Member {
		t.Fatal("sent with a sign-in that ended")
	}
}

func TestEveryRunThatIsLoggedIsHeard(t *testing.T) {
	d := newDesk(t)
	var heard []hosttools.Record
	d.m.Ran = func(rec hosttools.Record) { heard = append(heard, rec) }
	d.m.Log(hosttools.Record{Agent: "app:app-1", Tool: "jira", Exit: 1})
	if len(heard) != 1 || heard[0].Tool != "jira" || heard[0].Exit != 1 {
		t.Fatalf("heard: %+v", heard)
	}
}
