package portalapi

import (
	"context"
	"errors"
	"net/http"
	"net/url"
)

// ShareState is how a conversation is shared on the Portal, as it last said.
type ShareState struct {
	Shared bool   `json:"shared"`
	URL    string `json:"url,omitempty"`   // the read-only page
	Scope  string `json:"scope,omitempty"` // group, members or anyone
	// When the link was made, and when the copy was last sent (UTC, as the Portal writes a time).
	Created  string `json:"created,omitempty"`
	Updated  string `json:"updated,omitempty"`
	Messages int    `json:"messages,omitempty"`
	// What the member may choose: their group's name, and whether this Portal
	// allows a link for anyone.
	GroupName     string `json:"groupName"`
	AnyoneEnabled bool   `json:"anyoneEnabled"`
}

type shareAnswer struct {
	Shared        bool   `json:"shared"`
	URL           string `json:"url"`
	Scope         string `json:"scope"`
	CreatedAt     string `json:"created_at"`
	UpdatedAt     string `json:"updated_at"`
	MessageCount  int    `json:"message_count"`
	GroupName     string `json:"group_name"`
	AnyoneEnabled bool   `json:"anyone_enabled"`
}

func (a shareAnswer) state(portal string) ShareState {
	return ShareState{
		Shared: a.Shared, URL: onPortal(portal, a.URL), Scope: a.Scope, Created: a.CreatedAt, Updated: a.UpdatedAt,
		Messages: a.MessageCount, GroupName: a.GroupName, AnyoneEnabled: a.AnyoneEnabled,
	}
}

// ErrNoShares says the Portal has no address for shared conversations: it is
// older than the app.
var ErrNoShares = errors.New("this EFP Portal cannot keep shared conversations yet; it needs a newer version")

func sharePath(key string) string { return "/api/desktop/shares/" + url.PathEscape(key) }

// ShareState asks the Portal whether a conversation is shared, and with whom
// it may be.
func (c Client) ShareState(ctx context.Context, key string) (ShareState, error) {
	var answer shareAnswer
	err := c.write(ctx, http.MethodGet, sharePath(key), nil, &answer)
	if errors.Is(err, ErrNoSupport) {
		return ShareState{}, ErrNoShares
	}
	if err != nil {
		return ShareState{}, err
	}
	return answer.state(c.Portal), nil
}

// Share sends the Portal the copy of a conversation, which replaces the one
// sent before under the same link.
func (c Client) Share(ctx context.Context, key string, body any) (ShareState, error) {
	var answer shareAnswer
	err := c.write(ctx, http.MethodPut, sharePath(key), body, &answer)
	if errors.Is(err, ErrNoSupport) {
		return ShareState{}, ErrNoShares
	}
	if err != nil {
		return ShareState{}, err
	}
	return answer.state(c.Portal), nil
}

// SetShareScope changes who may open a conversation's link.
func (c Client) SetShareScope(ctx context.Context, key, scope string) (ShareState, error) {
	var answer shareAnswer
	err := c.write(ctx, http.MethodPatch, sharePath(key), map[string]string{"scope": scope}, &answer)
	if errors.Is(err, ErrNoSupport) {
		return ShareState{}, errors.New("this conversation is no longer shared")
	}
	if err != nil {
		return ShareState{}, err
	}
	return answer.state(c.Portal), nil
}

// Unshare takes a conversation's link away. One that was not shared is not an error.
func (c Client) Unshare(ctx context.Context, key string) error {
	err := c.write(ctx, http.MethodDelete, sharePath(key), nil, nil)
	if errors.Is(err, ErrNoSupport) {
		return nil
	}
	return err
}
