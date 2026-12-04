//go:build !windows

package mocklor

// onConsole is always true off Windows, where lor calls go through pipes.
func onConsole() bool { return true }
