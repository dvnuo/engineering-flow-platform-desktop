//go:build windows

package hosttools

import (
	"os/exec"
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

// start runs cmd without a console window, in a job that ends with it. With
// leaveChildren, what the tool starts is not in the job and keeps running
// after it (mobile-auto's helpers); stopping the tool then ends the tool alone.
func start(cmd *exec.Cmd, leaveChildren bool) (*process, error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p := &process{cmd: cmd}
	// Without a job the tool still runs; stopping it then ends only the tool itself.
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return p, nil
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = jobLimits(leaveChildren)
	_, _ = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)))
	handle, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err != nil {
		_ = windows.CloseHandle(job)
		return p, nil
	}
	defer windows.CloseHandle(handle)
	if err := windows.AssignProcessToJobObject(job, handle); err != nil {
		_ = windows.CloseHandle(job)
		return p, nil
	}
	p.job = job
	return p, nil
}

// jobLimits are the limits of a tool's job.
func jobLimits(leaveChildren bool) uint32 {
	limits := uint32(windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE)
	if leaveChildren {
		limits |= windows.JOB_OBJECT_LIMIT_SILENT_BREAKAWAY_OK
	}
	return limits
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
