//go:build smoke && windows

package desktop

import (
	"fmt"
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
)

// WindowAt says whose window is under the point x, y of the main window's
// page (CSS pixels; scale is the page's devicePixelRatio): "page" when it is
// the browser's page or a window inside it, "spark" otherwise, with the class
// of the window found. The pointer is not moved.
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
	for w := hit; w != 0; w, _, _ = procGetParentSmoke.Call(w) {
		if smokeClass(w) == "SparkBrowserHost" {
			return "page " + first
		}
	}
	return fmt.Sprintf("spark %s", first)
}

func smokeClass(w uintptr) string {
	var buf [128]uint16
	n, _, _ := procGetClassNameSmoke.Call(w, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return windows.UTF16ToString(buf[:n])
}
