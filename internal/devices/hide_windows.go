//go:build windows

package devices

import (
	"os/exec"
	"syscall"
)

// hide runs adb without a console window: Spark is a windowed program.
func hide(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
}
