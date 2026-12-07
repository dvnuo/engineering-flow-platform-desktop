//go:build !windows

package nativewin

// Attention does nothing here yet: a Mac would bounce the Dock icon, which
// needs code this build cannot try.
func Attention() {}

// Handle is 0: a Mac's browser finds the window Wails made itself
// (internal/browser, view_darwin.go).
func Handle() uintptr { return 0 }

// AllowForeground needs nothing here: a Mac brings a window forward when asked.
func AllowForeground(int) {}
