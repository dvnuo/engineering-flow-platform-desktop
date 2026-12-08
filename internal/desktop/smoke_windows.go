//go:build smoke && windows

package desktop

import (
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"

	"engineering-flow-platform-spark/internal/nativewin"
)

var (
	user32Smoke             = windows.NewLazySystemDLL("user32.dll")
	procClientToScreenSmoke = user32Smoke.NewProc("ClientToScreen")
	procWindowFromPointSm   = user32Smoke.NewProc("WindowFromPoint")
	procGetParentSmoke      = user32Smoke.NewProc("GetParent")
	procGetClassNameSmoke   = user32Smoke.NewProc("GetClassNameW")
	procGetAncestorSmoke    = user32Smoke.NewProc("GetAncestor")
)

// WindowAt says whose window is under the point x, y of the main window's
// page (CSS pixels; scale is the page's devicePixelRatio): "page" when it is
// the browser's page or a window inside it, "spark" when it is another of
// Spark's main window, "other" when another program's window lies over Spark
// there, with the class of the window found. The pointer is not moved.
func (s *Smoke) WindowAt(x, y, scale float64) string {
	main := nativewin.Handle()
	if main == 0 {
		return "error: Spark's window is not open"
	}
	pt := struct{ X, Y int32 }{int32(x * scale), int32(y * scale)}
	procClientToScreenSmoke.Call(main, uintptr(unsafe.Pointer(&pt)))
	// WindowFromPoint takes the POINT by value: x in the low half, y in the high.
	hit, _, _ := procWindowFromPointSm.Call(uintptr(uint32(pt.X)) | uintptr(uint32(pt.Y))<<32)
	if hit == 0 {
		return "none"
	}
	first := smokeClass(hit)
	// WebView2's windows belong to its own processes: the top-level window
	// they lie in says whose they are.
	const gaRoot = 2
	if root, _, _ := procGetAncestorSmoke.Call(hit, gaRoot); root != main {
		return "other " + first + " in " + smokeClass(root)
	}
	for w := hit; w != 0; w, _, _ = procGetParentSmoke.Call(w) {
		if smokeClass(w) == "SparkBrowserHost" {
			return "page " + first
		}
	}
	return fmt.Sprintf("spark %s", first)
}

// ClickTray clicks Spark's icon in the notification area as the member
// does: the icon's message, left button up, to the window that hears it
// (internal/nativewin, tray_windows.go). It says whether there was an icon.
func (s *Smoke) ClickTray() bool {
	const wmTrayIcon, wmLButtonUp = 0x8000 + 1, 0x0202
	class, _ := windows.UTF16PtrFromString("SparkTray")
	find := user32Smoke.NewProc("FindWindowExW")
	// This process's own: another Spark on the computer has one too.
	for hwnd := uintptr(0); ; {
		hwnd, _, _ = find.Call(0, hwnd, uintptr(unsafe.Pointer(class)), 0)
		if hwnd == 0 {
			return false
		}
		var pid uint32
		if _, err := windows.GetWindowThreadProcessId(windows.HWND(hwnd), &pid); err != nil || pid != uint32(os.Getpid()) {
			continue
		}
		r, _, _ := user32Smoke.NewProc("PostMessageW").Call(hwnd, wmTrayIcon, 0, wmLButtonUp)
		return r != 0
	}
}

func smokeClass(w uintptr) string {
	var buf [128]uint16
	n, _, _ := procGetClassNameSmoke.Call(w, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return windows.UTF16ToString(buf[:n])
}
