//go:build !windows

package main

// attention does nothing here yet: a Mac would bounce the Dock icon, which
// needs code this build cannot try.
func attention() {}

// allowForeground needs nothing here: a Mac brings a window forward when asked.
func allowForeground(int) {}
