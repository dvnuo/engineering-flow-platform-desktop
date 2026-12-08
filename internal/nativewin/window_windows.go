//go:build windows

package nativewin

import (
	"os"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	flashWindowEx = windows.NewLazySystemDLL("user32.dll").NewProc("FlashWindowEx")

	ownWindowOnce sync.Once
	ownWindowFind uintptr // the callback EnumWindows calls; made once, as Windows keeps a limited number
	ownWindowMu   sync.Mutex
	ownWindowSeen windows.HWND
)

// flashInfo is FLASHWINFO.
type flashInfo struct {
	size    uint32
	hwnd    windows.HWND
	flags   uint32
	count   uint32
	timeout uint32
}

const (
	flashTray            = 0x2 // FLASHW_TRAY
	flashUntilForeground = 0xC // FLASHW_TIMERNOFG
)

// ownWindow finds this process's window: the top-level one Wails made, shown
// or hidden to the notification area (the browser's pages stay in it there).
func ownWindow() windows.HWND {
	ownWindowOnce.Do(func() {
		ownWindowFind = windows.NewCallback(func(h windows.HWND, _ uintptr) uintptr {
			var pid uint32
			if _, err := windows.GetWindowThreadProcessId(h, &pid); err != nil || pid != uint32(os.Getpid()) {
				return 1
			}
			name := make([]uint16, 64)
			if n, err := windows.GetClassName(h, &name[0], int32(len(name))); err != nil || windows.UTF16ToString(name[:n]) != "wailsWindow" {
				return 1
			}
			ownWindowSeen = h
			return 0 // found: stop
		})
	})
	ownWindowMu.Lock()
	defer ownWindowMu.Unlock()
	ownWindowSeen = 0
	_ = windows.EnumWindows(ownWindowFind, nil) // stopping early reads as an error
	return ownWindowSeen
}

// Handle is this process's window, for the browser's pages to go in; 0 when there is none.
func Handle() uintptr { return uintptr(ownWindow()) }

// Shown says the window is shown: not hidden to the notification area.
func Shown() bool {
	h := ownWindow()
	return h != 0 && windows.IsWindowVisible(h)
}

// Attention flashes the window's taskbar button until the window comes
// forward; nothing while the window is hidden, which has no button.
func Attention() {
	h := ownWindow()
	if h == 0 || !windows.IsWindowVisible(h) {
		return
	}
	info := flashInfo{hwnd: h, flags: flashTray | flashUntilForeground}
	info.size = uint32(unsafe.Sizeof(info))
	_, _, _ = flashWindowEx.Call(uintptr(unsafe.Pointer(&info)))
}

var allowSetForegroundWindow = windows.NewLazySystemDLL("user32.dll").NewProc("AllowSetForegroundWindow")

// AllowForeground lets another process of this app bring its window in front
// of this one's: Windows allows that only to the process the user is in.
func AllowForeground(pid int) {
	_, _, _ = allowSetForegroundWindow.Call(uintptr(pid))
}
