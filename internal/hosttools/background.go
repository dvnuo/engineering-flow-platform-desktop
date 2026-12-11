package hosttools

import (
	"os"
	"os/exec"
	"sync"
)

// Background is a connector's tool that Spark runs for itself, not for an
// agent, and keeps running: mobile-auto's recording core, which the Mobile tab
// talks to. It runs as the agents' commands do (Lookup), in the job the
// connector keeps for what its tool leaves running, so it ends when that
// connector's settings change, it is switched off, or the member signs out.
type Background struct {
	Cmd *exec.Cmd

	proc    *process
	cleanup func()
	once    sync.Once
	done    chan struct{}
	err     error
}

// StartBackground starts tool with args in dir. setup, when set, is given the
// command before it starts, to attach its input and output.
func (m *Manager) StartBackground(tool string, args []string, dir string, extraEnv []string, setup func(*exec.Cmd) error) (*Background, error) {
	launch, err := m.Lookup(tool)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(launch.Path, args...)
	cmd.Dir = dir
	cmd.Env = append(append([]string{}, launch.Env...), extraEnv...)
	if setup != nil {
		if err := setup(cmd); err != nil {
			if launch.Cleanup != nil {
				launch.Cleanup()
			}
			return nil, err
		}
	}
	// What it says on its error output ends up in what the member is told
	// when it fails: without the proxy's password (redact.go). A file (the
	// end of a pipe setup made) is left as it is: exec closes it once the
	// tool has started.
	flush := func() {}
	if _, isFile := cmd.Stderr.(*os.File); cmd.Stderr != nil && !isFile && len(launch.Hide) > 0 {
		said := newRedactor(cmd.Stderr, launch.Hide)
		cmd.Stderr, cmd.WaitDelay, flush = said, hidingWait, said.Flush
	}
	proc, err := start(cmd, launch.Hold)
	if err != nil {
		if launch.Cleanup != nil {
			launch.Cleanup()
		}
		return nil, err
	}
	b := &Background{Cmd: cmd, proc: proc, cleanup: launch.Cleanup, done: make(chan struct{})}
	go func() {
		b.err = exitOf(cmd, cmd.Wait())
		flush()
		proc.release()
		if b.cleanup != nil {
			b.cleanup()
		}
		close(b.done)
	}()
	return b, nil
}

// Done is closed once the tool has ended.
func (b *Background) Done() <-chan struct{} { return b.done }

// Err is how the tool ended, once Done is closed.
func (b *Background) Err() error {
	<-b.done
	return b.err
}

// Stop ends the tool, and what it started, at once.
func (b *Background) Stop() {
	b.once.Do(b.proc.kill)
}
