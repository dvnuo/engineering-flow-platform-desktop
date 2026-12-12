package mocklor

import (
	"os/exec"
	"syscall"
)

// apart starts the server in a session of its own, as in a sandbox: started
// from a terminal's foreground it may wait on that terminal and never answer.
// It is ended when the lor command that started it is.
func apart(cmd *exec.Cmd) error {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Pdeathsig: syscall.SIGKILL}
	return nil
}
