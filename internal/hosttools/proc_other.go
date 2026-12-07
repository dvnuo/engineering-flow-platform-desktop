//go:build !windows

package hosttools

import (
	"os/exec"
	"sync"
	"syscall"
)

// process is a started tool together with everything it starts in turn.
type process struct{ cmd *exec.Cmd }

// start runs cmd in a process group of its own, so that it can be stopped
// whole. What it starts keeps running after it ends: the group is only
// stopped when the tool is. With a holder, the holder remembers the group, so
// that what the tool left running (mobile-auto's helpers) ends with the holder.
func start(cmd *exec.Cmd, hold *holder) (*process, error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	if hold != nil {
		hold.take(cmd.Process.Pid)
	}
	return &process{cmd: cmd}, nil
}

// holder keeps the process groups of a connector's tool that leaves helpers
// running for the agent (mobile-auto), until the connector's settings change,
// it is switched off, or the member signs out (end).
type holder struct {
	mu     sync.Mutex
	groups []int
}

// take remembers a tool's group, and forgets the groups that have ended, so
// that end does not reach a group whose number came round again.
func (h *holder) take(group int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	live := h.groups[:0]
	for _, g := range h.groups {
		if syscall.Kill(-g, 0) == nil {
			live = append(live, g)
		}
	}
	h.groups = append(live, group)
}

// end stops everything the holder keeps.
func (h *holder) end() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, g := range h.groups {
		_ = syscall.Kill(-g, syscall.SIGKILL)
	}
	h.groups = nil
}

func (p *process) kill() {
	_ = syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL)
	_ = p.cmd.Process.Kill()
}

func (p *process) release() {}
