//go:build !windows

package selfupdate

import (
	"os"
	"os/exec"
	"syscall"
	"time"
)

// waitForExit returns when the process has ended, or when the time is up.
func waitForExit(pid int, limit time.Duration) {
	process, err := os.FindProcess(pid)
	if err != nil {
		return
	}
	for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if process.Signal(syscall.Signal(0)) != nil {
			return
		}
	}
}

func quiet(*exec.Cmd) {}
