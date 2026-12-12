package mocklor

import (
	"os/exec"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The dedicated mocklor process runs just one server. Put it in a job
// before starting the command so even a fast launcher passes membership on
// to its children. Only mocklor holds the handle. Windows closes it when
// mocklor exits or is killed, ending the whole server tree.
func apart(*exec.Cmd) error {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return err
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		_ = windows.CloseHandle(job)
		return err
	}
	if err := windows.AssignProcessToJobObject(job, windows.CurrentProcess()); err != nil {
		_ = windows.CloseHandle(job)
		return err
	}
	return nil // Keep the handle for the lifetime of this worker.
}
