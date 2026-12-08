//go:build !windows

package localdevices

import (
	"os/exec"
	"syscall"
)

func hide(*exec.Cmd) {}

// process is Appium in a process group of its own, so that stopping it stops
// what it started too (Spark stops it when it quits: Stop).
type process struct{ cmd *exec.Cmd }

func startProcess(cmd *exec.Cmd) (*process, error) {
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
