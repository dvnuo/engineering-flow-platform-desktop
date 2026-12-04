//go:build !windows

package hosttools

import "syscall"

// alive says whether a process is still running.
func alive(pid int) bool { return syscall.Kill(pid, 0) == nil }
