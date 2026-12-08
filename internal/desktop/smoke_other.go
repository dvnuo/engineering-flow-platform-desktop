//go:build smoke && !windows

package desktop

// WindowAt is only answered on Windows, where the page is a window of its own
// that can lie over the window's resize edges.
func (s *Smoke) WindowAt(x, y, scale float64) string { return "unknown" }

// ClickTray has no icon to click here.
func (s *Smoke) ClickTray() bool { return false }
