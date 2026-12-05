//go:build !windows && !darwin

package mocklor

// onConsole is always true where lor calls go through pipes: neither Windows nor a Mac.
func onConsole() bool { return true }
