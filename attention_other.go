//go:build !windows

package main

// attention does nothing here yet: a Mac would bounce the Dock icon, which
// needs code this build cannot try.
func attention() {}

// windowHandle is 0: a Mac's browser finds the window Wails made itself
// (internal/browser, view_darwin.go).
func windowHandle() uintptr { return 0 }

// allowForeground needs nothing here: a Mac brings a window forward when asked.
func allowForeground(int) {}
