//go:build windows

package computer

import (
	"errors"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const canWake = true

var (
	powrprof = windows.NewLazySystemDLL("powrprof.dll")

	createWaitableTimerEx = kernel32.NewProc("CreateWaitableTimerExW")
	setWaitableTimer      = kernel32.NewProc("SetWaitableTimer")
	cancelWaitableTimer   = kernel32.NewProc("CancelWaitableTimer")
	setLastError          = kernel32.NewProc("SetLastError")
	powerGetActiveScheme  = powrprof.NewProc("PowerGetActiveScheme")
	powerReadACValueIndex = powrprof.NewProc("PowerReadACValueIndex")
	powerReadDCValueIndex = powrprof.NewProc("PowerReadDCValueIndex")
)

const timerAllAccess = 0x1F0003 // TIMER_ALL_ACCESS

// The power plan's "Allow wake timers", under Sleep.
var (
	sleepSubgroup  = windows.GUID{Data1: 0x238C9FA8, Data2: 0x0AAD, Data3: 0x41ED, Data4: [8]byte{0x83, 0xF4, 0x97, 0xBE, 0x24, 0x2C, 0x8F, 0x20}}
	allowWakeTimer = windows.GUID{Data1: 0xBD3B718A, Data2: 0x0680, Data3: 0x4D9D, Data4: [8]byte{0x8A, 0xB2, 0xE1, 0xD2, 0xB4, 0xAC, 0x80, 0x6D}}
)

// wakeTimer is a waitable timer set to resume the computer. It lives as long
// as Spark: closing its handle while it is waited for is undefined.
type wakeTimer struct{ h windows.Handle }

func newWakeTimer(fired func()) (*wakeTimer, error) {
	h, _, err := createWaitableTimerEx.Call(0, 0, 0, timerAllAccess)
	if h == 0 {
		return nil, err
	}
	t := &wakeTimer{h: windows.Handle(h)}
	go func() {
		for {
			event, err := windows.WaitForSingleObject(t.h, windows.INFINITE)
			if err != nil || event != windows.WAIT_OBJECT_0 {
				return
			}
			fired()
		}
	}()
	return t, nil
}

func (t *wakeTimer) set(at time.Time) error {
	if at.IsZero() {
		_, _, _ = cancelWaitableTimer.Call(uintptr(t.h))
		return nil
	}
	ft := windows.NsecToFiletime(at.UnixNano())
	due := int64(ft.HighDateTime)<<32 | int64(ft.LowDateTime) // absolute: positive, in UTC
	// The error that says the computer cannot resume is read from this
	// thread, cleared before the call.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	_, _, _ = setLastError.Call(0)
	ok, _, err := setWaitableTimer.Call(uintptr(t.h), uintptr(unsafe.Pointer(&due)), 0, 0, 0, 1)
	if ok == 0 {
		return err
	}
	if errors.Is(err, windows.ERROR_NOT_SUPPORTED) {
		return errors.New("this computer cannot be woken by a timer")
	}
	return nil
}

func allowedWakeTimers() WakeTimers {
	if powerGetActiveScheme.Find() != nil {
		return WakeTimers{}
	}
	var scheme *windows.GUID
	if r, _, _ := powerGetActiveScheme.Call(0, uintptr(unsafe.Pointer(&scheme))); r != 0 || scheme == nil {
		return WakeTimers{}
	}
	defer windows.LocalFree(windows.Handle(uintptr(unsafe.Pointer(scheme))))
	read := func(proc *windows.LazyProc) string {
		var value uint32
		r, _, _ := proc.Call(0, uintptr(unsafe.Pointer(scheme)), uintptr(unsafe.Pointer(&sleepSubgroup)),
			uintptr(unsafe.Pointer(&allowWakeTimer)), uintptr(unsafe.Pointer(&value)))
		if r != 0 {
			return ""
		}
		switch value {
		case 0:
			return "off"
		case 1:
			return "on"
		case 2:
			return "important"
		}
		return ""
	}
	return WakeTimers{Plugged: read(powerReadACValueIndex), Battery: read(powerReadDCValueIndex)}
}
