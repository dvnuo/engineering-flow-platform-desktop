//go:build !windows

package hosttools

import (
	"os/exec"
	"syscall"
)

// process is a started tool together with everything it starts in turn.
type process struct{ cmd *exec.Cmd }

// start runs cmd in a process group of its own, so that it can be stopped
// whole. What it starts keeps running after it ends either way: the group is
// only stopped when the tool is, so leaveChildren changes nothing here.
func start(cmd *exec.Cmd, leaveChildren bool) (*process, error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &process{cmd: cmd}, nil
}

func (p *process) kill() {
	_ = syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL)
	_ = p.cmd.Process.Kill()
}

func (p *process) release() {}
