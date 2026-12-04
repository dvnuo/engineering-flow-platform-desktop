//go:build windows

package mocklor

import (
	"os"

	"golang.org/x/sys/windows"
)

// onConsole reports whether standard output is a console, real or pseudo.
func onConsole() bool {
	var mode uint32
	return windows.GetConsoleMode(windows.Handle(os.Stdout.Fd()), &mode) == nil
}
