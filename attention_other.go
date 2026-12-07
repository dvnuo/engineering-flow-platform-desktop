//go:build !windows

package main

// attention does nothing here yet: a Mac would bounce the Dock icon, which
// needs code this build cannot try.
func attention() {}

// windowHandle is 0: the browser beside a conversation is Windows' alone so far.
func windowHandle() uintptr { return 0 }

// allowForeground needs nothing here: a Mac brings a window forward when asked.
func allowForeground(int) {}
