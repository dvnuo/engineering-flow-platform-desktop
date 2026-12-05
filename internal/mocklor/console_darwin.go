//go:build darwin

package mocklor

import (
	"os"

	"golang.org/x/sys/unix"
)

// onConsole reports whether standard output is a terminal, real or pseudo.
func onConsole() bool {
	_, err := unix.IoctlGetTermios(int(os.Stdout.Fd()), unix.TIOCGETA)
	return err == nil
}
