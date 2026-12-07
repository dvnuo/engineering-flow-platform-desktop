package hosttools_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"engineering-flow-platform-spark/internal/portalapi"
)

func shareCopy(scope string, image []byte) map[string]any {
	sum := sha256.Sum256(image)
	id := hex.EncodeToString(sum[:])
	return map[string]any{
		"scope": scope, "title": "Why the deploy fails", "assistant_name": "repo-helper",
		"messages": []map[string]any{
			{"role": "user", "kind": "message", "markdown": "Why?", "attachments": []map[string]any{{"name": "error.png", "file_id": id}}},
			{"role": "assistant", "kind": "message", "markdown": "Because."},
		},
		"images": []map[string]any{{"file_id": id, "data": base64.StdEncoding.EncodeToString(image)}},
	}
}

func TestAConversationIsSharedChangedAndTakenBack(t *testing.T) {
	d := newDesk(t)
	ctx := context.Background()
	const key = "ses_abc123"
	if _, err := d.m.Portal().ShareState(ctx, key); err == nil {
		t.Fatal("a share without a sign-in")
	}
	d.signIn()

	st, err := d.m.Portal().ShareState(ctx, key)
	if err != nil || st.Shared || st.GroupName != "Demo team" || !st.AnyoneEnabled {
		t.Fatalf("before sharing: %+v %v", st, err)
	}
	picture := []byte("\x89PNG\r\n\x1a\n a picture")
	st, err = d.m.Portal().Share(ctx, key, shareCopy("group", picture))
	if err != nil || !st.Shared || st.Scope != "group" || st.Messages != 2 || !strings.HasPrefix(st.URL, d.web.URL+"/share/") || st.Updated == "" {
		t.Fatalf("shared: %+v %v", st, err)
	}
	kept, ok := d.portal.SharedCopy(key)
	if !ok || kept.Images != 1 || kept.Scope != "group" {
		t.Fatalf("what the Portal kept: %+v", kept)
	}
	var sent map[string]any
	if json.Unmarshal(kept.Copy, &sent) != nil || sent["title"] != "Why the deploy fails" {
		t.Fatalf("what was sent: %s", kept.Copy)
	}

	again, err := d.m.Portal().Share(ctx, key, shareCopy("members", picture))
	if err != nil || again.URL != st.URL || again.Scope != "members" {
		t.Fatalf("sent again: %+v %v", again, err)
	}
	changed, err := d.m.Portal().SetShareScope(ctx, key, "anyone")
	if err != nil || changed.Scope != "anyone" || changed.URL != st.URL {
		t.Fatalf("for anyone: %+v %v", changed, err)
	}

	d.portal.NoAnyone = true
	if _, err := d.m.Portal().SetShareScope(ctx, key, "anyone"); err == nil || !strings.Contains(err.Error(), "turned off") {
		t.Fatalf("for anyone on a Portal that allows none: %v", err)
	}
	if st, _ := d.m.Portal().ShareState(ctx, key); st.AnyoneEnabled {
		t.Fatalf("the Portal said it allows a link for anyone: %+v", st)
	}

	if err := d.m.Portal().Unshare(ctx, key); err != nil {
		t.Fatal(err)
	}
	if _, ok := d.portal.SharedCopy(key); ok {
		t.Fatal("the copy is still kept")
	}
	if err := d.m.Portal().Unshare(ctx, key); err != nil {
		t.Fatalf("taking back what is not shared: %v", err)
	}
	if _, err := d.m.Portal().SetShareScope(ctx, key, "group"); err == nil {
		t.Fatal("the audience of what is not shared was changed")
	}
}

func TestAPortalWithoutSharesSaysSo(t *testing.T) {
	d := newDesk(t)
	d.portal.Old = true
	d.signIn()
	if _, err := d.m.Portal().ShareState(context.Background(), "ses_abc123"); !errors.Is(err, portalapi.ErrNoShares) {
		t.Fatalf("an older Portal: %v", err)
	}
	if _, err := d.m.Portal().Share(context.Background(), "ses_abc123", shareCopy("group", []byte("x"))); !errors.Is(err, portalapi.ErrNoShares) {
		t.Fatalf("an older Portal: %v", err)
	}
}
