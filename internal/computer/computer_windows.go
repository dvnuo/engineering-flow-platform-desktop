//go:build windows

package computer

import (
	"runtime"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"engineering-flow-platform-spark/internal/schedule"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	wtsapi32 = windows.NewLazySystemDLL("wtsapi32.dll")

	getLastInputInfo           = user32.NewProc("GetLastInputInfo")
	getTickCount               = kernel32.NewProc("GetTickCount")
	wtsQuerySessionInformation = wtsapi32.NewProc("WTSQuerySessionInformationW")
	powerCreateRequest         = kernel32.NewProc("PowerCreateRequest")
	powerSetRequest            = kernel32.NewProc("PowerSetRequest")
	powerClearRequest          = kernel32.NewProc("PowerClearRequest")
)

// lastInputInfo is LASTINPUTINFO.
type lastInputInfo struct {
	size uint32
	time uint32 // GetTickCount when the session last had input
}

// wtsInfoEx is the start of WTSINFOEXW at level 1: the level, then (aligned
// to 8 for the LARGE_INTEGER fields further on) WTSINFOEX_LEVEL1_W.
type wtsInfoEx struct {
	level        uint32
	_            uint32
	sessionID    uint32
	sessionState uint32 // WTS_CONNECTSTATE_CLASS
	sessionFlags int32
}

const (
	wtsCurrentSession = 0xFFFFFFFF
	wtsSessionInfoEx  = 25 // WTS_INFO_CLASS
	wtsActive         = 0  // WTSActive
	wtsStateLock      = 0  // WTS_SESSIONSTATE_LOCK (Windows 7 swapped it with UNLOCK; Spark needs Windows 10)
)

func presence() schedule.Presence {
	p := schedule.Presence{}
	info := lastInputInfo{size: uint32(unsafe.Sizeof(lastInputInfo{}))}
	if ok, _, _ := getLastInputInfo.Call(uintptr(unsafe.Pointer(&info))); ok == 0 {
		return p
	}
	now, _, _ := getTickCount.Call()
	// Both count milliseconds since the start in 32 bits: the difference
	// is right across the wrap after 49 days.
	p.Idle = time.Duration(uint32(now)-info.time) * time.Millisecond
	locked, ok := sessionLocked()
	if !ok {
		return p
	}
	p.Known, p.Locked = true, locked
	return p
}

// sessionLocked says whether this session's screen is locked, or the session
// is not on a screen (a remote one that was left).
func sessionLocked() (locked, ok bool) {
	if wtsQuerySessionInformation.Find() != nil {
		return false, false
	}
	var info *wtsInfoEx // Windows allocates it
	var size uint32
	r, _, _ := wtsQuerySessionInformation.Call(0, wtsCurrentSession, wtsSessionInfoEx,
		uintptr(unsafe.Pointer(&info)), uintptr(unsafe.Pointer(&size)))
	if r == 0 || info == nil {
		return false, false
	}
	defer windows.WTSFreeMemory(uintptr(unsafe.Pointer(info)))
	if uintptr(size) < unsafe.Sizeof(wtsInfoEx{}) || info.level != 1 {
		return false, false
	}
	return info.sessionFlags == wtsStateLock || info.sessionState != wtsActive, true
}

// reasonContext is REASON_CONTEXT with a simple string.
type reasonContext struct {
	version uint32
	flags   uint32
	reason  *uint16
}

const (
	powerRequestContextVersion      = 0
	powerRequestContextSimpleString = 0x1
	powerRequestSystemRequired      = 1 // POWER_REQUEST_TYPE
)

// keepAwake holds a power request, which is not tied to a thread as
// SetThreadExecutionState is, so any goroutine may make and end it.
func keepAwake(reason string) func() {
	text, err := windows.UTF16PtrFromString(reason)
	if err != nil || powerCreateRequest.Find() != nil {
		return func() {}
	}
	ctx := reasonContext{version: powerRequestContextVersion, flags: powerRequestContextSimpleString, reason: text}
	h, _, _ := powerCreateRequest.Call(uintptr(unsafe.Pointer(&ctx)))
	if h == 0 || windows.Handle(h) == windows.InvalidHandle {
		return func() {}
	}
	if ok, _, _ := powerSetRequest.Call(h, powerRequestSystemRequired); ok == 0 {
		_ = windows.CloseHandle(windows.Handle(h))
		return func() {}
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			_, _, _ = powerClearRequest.Call(h, powerRequestSystemRequired)
			_ = windows.CloseHandle(windows.Handle(h))
			runtime.KeepAlive(text) // the reason stays readable for as long as the request lives
		})
	}
}
