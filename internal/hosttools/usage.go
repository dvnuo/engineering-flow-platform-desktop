package hosttools

import (
	"context"

	"engineering-flow-platform-spark/internal/portalapi"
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
	s := portalapi.Session{Portal: m.portal}
	if member && m.sess.Token != "" {
		s = m.sess
	}
	m.mu.Unlock()
	c := m.portalFor(s)
	c.Ended = m.ended
	return c.PostUsage(ctx, report)
}
