//go:build !windows

package devices

import "os/exec"

// hide is for Windows, where a console program would open a window.
func hide(*exec.Cmd) {}
