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

// ShowTray shows nothing here: a Mac app that is hidden stays in the Dock.
func ShowTray(TrayWords, func(), func()) bool { return false }

// HideTray has nothing to take away here.
func HideTray() {}

// TrayShown is false here: there is no icon.
func TrayShown() bool { return false }

// Shown is not known here; the smoke builds that ask run on Windows.
func Shown() bool { return false }
