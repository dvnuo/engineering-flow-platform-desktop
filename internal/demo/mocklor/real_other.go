//go:build !linux && !darwin && !windows

package mocklor

import "os/exec"

// apart has nothing to do where a program has no terminal to wait on.
func apart(*exec.Cmd) error { return nil }
