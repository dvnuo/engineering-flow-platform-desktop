//go:build !windows

package lorica

import "os/exec"

func hideWindow(*exec.Cmd) {}
