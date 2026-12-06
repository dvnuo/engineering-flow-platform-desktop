package hosttools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

// SignedIn says whether this machine holds a sign-in to the Portal.
func (m *Manager) SignedIn() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sess.Token != ""
}

// PostUsage sends the Portal a report of what Spark used (the Portal's
// DESKTOP_CONTRACT.md, section 14). With member it goes with the sign-in
// when there is one; otherwise, and when there is none, it goes without,
// for the installation alone.
func (m *Manager) PostUsage(ctx context.Context, report any, member bool) error {
	m.mu.Lock()
	s := session{Portal: m.portal}
	if member && m.sess.Token != "" {
		s = m.sess
	}
	m.mu.Unlock()
	if s.Portal == "" {
		return errors.New("no EFP Portal address is set")
	}
	data, err := json.Marshal(report)
	if err != nil {
		return err
	}
	ask, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	req, err := portalRequest(ask, s, http.MethodPost, "/api/desktop/usage", bytes.NewReader(data))
	if err != nil {
		return err
	}
	err = call(m.client(), req, nil)
	if s.Token != "" && (errors.Is(err, ErrSignedOut) || errors.Is(err, ErrTooOld)) {
		_ = m.Refresh(ctx) // the same answer there, which is where the app takes note of it
	}
	return err
}
