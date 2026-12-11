package hosttools

import (
	"io"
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
	// What it prints ends up in what the member is told when it fails (the
	// Mobile tab's core: its first line and its last ones): without the
	// proxy's password (redact.go).
	out, err := hiddenOutputs(cmd, launch.Hide)
	if err != nil {
		if launch.Cleanup != nil {
			launch.Cleanup()
		}
		return nil, err
	}
	proc, err := start(cmd, launch.Hold)
	if err != nil {
		out.abandon()
		if launch.Cleanup != nil {
			launch.Cleanup()
		}
		return nil, err
	}
	out.started()
	b := &Background{Cmd: cmd, proc: proc, cleanup: launch.Cleanup, done: make(chan struct{})}
	go func() {
		b.err = exitOf(cmd, cmd.Wait())
		out.flush()
		proc.release()
		if b.cleanup != nil {
			b.cleanup()
		}
		close(b.done)
	}()
	return b, nil
}

// outputs are the redactors between a tool and its outputs.
type outputs struct {
	flushes []func()   // of the redactors in front of a writer, once the tool has ended
	ends    []*os.File // the tool's ends of the pipes put between, closed here once it has started
	relays  []func()   // what passes each of those pipes on, started with the tool
	undo    []*os.File // what the relays would have closed, when the tool does not start
}

// hiddenOutputs puts a redactor between the tool and each of its outputs when
// it was handed a password (forms). A writer gets one in front of it, as a
// run's do (redacted). A file, such as the end of a pipe setup made with
// StdoutPipe or StderrPipe, which exec closes once the tool has started, gets
// a pipe of its own between: the tool writes into that, and what comes out
// goes on, redacted, into a second handle to the file, closed once the tool
// and whatever it left running have closed theirs.
func hiddenOutputs(cmd *exec.Cmd, forms []string) (*outputs, error) {
	o := &outputs{}
	if len(forms) == 0 {
		return o, nil
	}
	same := cmd.Stderr != nil && cmd.Stderr == cmd.Stdout
	for _, w := range []*io.Writer{&cmd.Stdout, &cmd.Stderr} {
		if w == &cmd.Stderr && same {
			cmd.Stderr = cmd.Stdout // one redactor, or one pipe, for both, as exec would have given them one
			break
		}
		switch to := (*w).(type) {
		case nil:
		case *os.File:
			into, err := dupFile(to)
			if err != nil {
				o.abandon()
				return nil, err
			}
			from, end, err := os.Pipe()
			if err != nil {
				_ = into.Close()
				o.abandon()
				return nil, err
			}
			*w = end
			o.ends = append(o.ends, end)
			o.undo = append(o.undo, into, from)
			o.relays = append(o.relays, func() {
				said := newRedactor(into, forms)
				_, _ = io.Copy(said, from)
				said.Flush()
				_ = from.Close()
				_ = into.Close()
			})
		default:
			said := newRedactor(to, forms)
			*w = said
			cmd.WaitDelay = hidingWait
			o.flushes = append(o.flushes, said.Flush)
		}
	}
	return o, nil
}

// started lets the relays go: the tool holds its ends now.
func (o *outputs) started() {
	for _, end := range o.ends {
		_ = end.Close()
	}
	for _, relay := range o.relays {
		go relay()
	}
}

// abandon closes everything, when the tool did not start.
func (o *outputs) abandon() {
	for _, f := range append(o.ends, o.undo...) {
		_ = f.Close()
	}
}

// flush passes on what the redactors in front of a writer held back.
func (o *outputs) flush() {
	for _, f := range o.flushes {
		f()
	}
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
