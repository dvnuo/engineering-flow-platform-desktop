//go:build windows

package hosttools

import (
	"os"
	"os/exec"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// process is a started tool together with everything it starts in turn: some
// tools are launchers (kubectl asks aws for a token), and stopping one has to
// stop them all.
type process struct {
	cmd *exec.Cmd
	job windows.Handle
}

// dupFile is a second handle to f's file or pipe, which stays open when f is
// closed.
func dupFile(f *os.File) (*os.File, error) {
	var dup windows.Handle
	self := windows.CurrentProcess()
	if err := windows.DuplicateHandle(self, windows.Handle(f.Fd()), self, &dup, 0, false, windows.DUPLICATE_SAME_ACCESS); err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(dup), f.Name()), nil
}

// start runs cmd without a console window, in a job that ends with it. With
// a holder, the tool runs in the holder's job instead (mobile-auto): what it
// starts stays in that job and keeps running after it, until the holder ends;
// stopping the tool then ends the tool alone.
func start(cmd *exec.Cmd, hold *holder) (*process, error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p := &process{cmd: cmd}
	handle, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err != nil {
		// Without a job the tool still runs; stopping it then ends only the tool itself.
		return p, nil
	}
	defer windows.CloseHandle(handle)
	if hold != nil {
		hold.take(handle)
		return p, nil
	}
	job, err := newJob()
	if err != nil {
		return p, nil
	}
	if err := windows.AssignProcessToJobObject(job, handle); err != nil {
		_ = windows.CloseHandle(job)
		return p, nil
	}
	p.job = job
	return p, nil
}

// newJob is a job that ends everything in it once it is let go of.
func newJob() (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, err
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	_, _ = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)))
	return job, nil
}

// holder keeps what a connector's tool leaves running for the agent
// (mobile-auto's helpers) in a job of its own, which outlives the tool's
// commands, until the connector's settings change, it is switched off, or the
// member signs out (end). It ends with the app too: the job goes with it.
type holder struct {
	mu  sync.Mutex
	job windows.Handle
}

// take puts a started tool, and so what it starts, in the holder's job.
func (h *holder) take(process windows.Handle) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.job == 0 {
		job, err := newJob()
		if err != nil {
			return
		}
		h.job = job
	}
	_ = windows.AssignProcessToJobObject(h.job, process)
}

// end stops everything the holder keeps.
func (h *holder) end() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.job != 0 {
		_ = windows.TerminateJobObject(h.job, 1)
		_ = windows.CloseHandle(h.job)
		h.job = 0
	}
}

// kill ends the tool and what it started.
func (p *process) kill() {
	if p.job != 0 {
		_ = windows.TerminateJobObject(p.job, 1)
	}
	_ = p.cmd.Process.Kill()
}

// release lets go of the job; anything of it still running ends with it.
func (p *process) release() {
	if p.job != 0 {
		_ = windows.CloseHandle(p.job)
		p.job = 0
	}
}
