//go:build windows

package selfupdate

import (
	"os/exec"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

// waitForExit returns when the process has ended, or when the time is up.
func waitForExit(pid int, limit time.Duration) {
	handle, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return // it has ended already
	}
	defer windows.CloseHandle(handle)
	_, _ = windows.WaitForSingleObject(handle, uint32(limit/time.Millisecond))
}

// quiet keeps a console window from flashing up for a program that is asked a question.
func quiet(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
}
