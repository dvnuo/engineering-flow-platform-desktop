//go:build windows

package browser

// A page in a window of its own on Windows: the child window the page's
// controller is in (its host) moves out of Spark's window into a top-level
// window of Spark's, on the same thread, and fills it; closing that window
// puts the host back. The controller itself stays as it was: WebView2 is told
// its window moved.

import (
	"errors"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	dwmapi                    = windows.NewLazySystemDLL("dwmapi.dll")
	procSetParent             = user32.NewProc("SetParent")
	procGetClientRect         = user32.NewProc("GetClientRect")
	procGetWindowRect         = user32.NewProc("GetWindowRect")
	procShowWindow            = user32.NewProc("ShowWindow")
	procSetWindowTextW        = user32.NewProc("SetWindowTextW")
	procFlashWindowEx         = user32.NewProc("FlashWindowEx")
	procSetForegroundWindow   = user32.NewProc("SetForegroundWindow")
	procIsIconic              = user32.NewProc("IsIconic")
	procIsZoomed              = user32.NewProc("IsZoomed")
	procMonitorFromWindow     = user32.NewProc("MonitorFromWindow")
	procGetMonitorInfoW       = user32.NewProc("GetMonitorInfoW")
	procSendMessageW          = user32.NewProc("SendMessageW")
	procGetClassLongPtrW      = user32.NewProc("GetClassLongPtrW")
	procDwmGetWindowAttribute = dwmapi.NewProc("DwmGetWindowAttribute")
	procGetDpiForWindow       = user32.NewProc("GetDpiForWindow")
	procLoadCursorW           = user32.NewProc("LoadCursorW")
	popClassOnce              sync.Once
	popClassErr               error
	popMu                     sync.Mutex
	popViews                  = map[uintptr]*winView{} // the windows of their own, by window
	errPopWindow              = errors.New("the page's window could not be made")
)

const (
	popClassName = "SparkBrowserWindow"

	wmSize           = 0x0005
	wmSetFocus       = 0x0007
	wmClose          = 0x0010
	wmGetMinMaxInfo  = 0x0024
	wmGetIcon        = 0x007F
	wmSetIcon        = 0x0080
	wmDpiChanged     = 0x02E0
	wsOverlappedWin  = 0x00CF0000
	wsExAppWindow    = 0x00040000
	swHide           = 0
	swShowNormal     = 1
	swShowNoActivate = 4
	swShow           = 5
	swRestore        = 9
	swpNoZOrder      = 0x0004
	flashAll         = 0x00000003
	flashUntilFront  = 0x0000000C
	monitorNearest   = 2
	dwmFrameBounds   = 9            // DWMWA_EXTENDED_FRAME_BOUNDS
	gclpHIcon        = ^uintptr(13) // GCLP_HICON, -14
	gclpHIconSm      = ^uintptr(33) // GCLP_HICONSM, -34
)

type winRect struct{ left, top, right, bottom int32 }

type monitorInfo struct {
	size    uint32
	monitor winRect
	work    winRect
	flags   uint32
}

type flashInfo struct {
	size    uint32
	hwnd    uintptr
	flags   uint32
	count   uint32
	timeout uint32
}

type minMaxInfo struct {
	reserved, maxSize, maxPosition, minTrack, maxTrack [2]int32
}

func registerPopClass() {
	class, _ := windows.UTF16PtrFromString(popClassName)
	instance, _, _ := procGetModuleHandleW.Call(0)
	wc := wndClassEx{wndProc: windows.NewCallback(popProc), instance: instance, className: class}
	wc.size = uint32(unsafe.Sizeof(wc))
	wc.cursor, _, _ = procLoadCursorW.Call(0, 32512) // IDC_ARROW
	wc.background = 6                                // COLOR_WINDOW + 1: white until the page draws
	if atom, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); atom == 0 && !errors.Is(err, windows.ERROR_CLASS_ALREADY_EXISTS) {
		popClassErr = errPopWindow
	}
}

func popView(hwnd uintptr) *winView {
	popMu.Lock()
	defer popMu.Unlock()
	return popViews[hwnd]
}

// popProc is the windows of their own's: on the window's thread.
func popProc(hwnd, msg, wparam, lparam uintptr) uintptr {
	v := popView(hwnd)
	if v != nil {
		switch msg {
		case wmSize:
			safely(v.fill)
		case wmMove:
			safely(v.parentMoved)
		case wmSetFocus:
			// The window came to the front: the keyboard goes to the page.
			if v.controller != nil && !v.closed {
				_ = failed(comCall(v.controller, ctlMoveFocus, 0)) // COREWEBVIEW2_MOVE_FOCUS_REASON_PROGRAMMATIC
			}
			return 0
		case wmClose:
			// Closing the window puts the page back in the panel.
			v.t.docked()
			return 0
		case wmGetMinMaxInfo:
			mm := (*minMaxInfo)(ptrOf(lparam))
			mm.minTrack = [2]int32{scaled(hwnd, 420), scaled(hwnd, 300)}
			return 0
		case wmDpiChanged:
			// Moved to a screen of another scale: the size Windows suggests for it.
			r := (*winRect)(ptrOf(lparam))
			procSetWindowPos.Call(hwnd, 0, uintptr(r.left), uintptr(r.top), uintptr(r.right-r.left), uintptr(r.bottom-r.top), swpNoZOrder|swpNoActivate)
			return 0
		}
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wparam, lparam)
	return r
}

// scaled is n pixels at 96 dots an inch, on the screen hwnd is on.
func scaled(hwnd uintptr, n int32) int32 {
	dpi, _, _ := procGetDpiForWindow.Call(hwnd)
	if dpi == 0 {
		return n
	}
	return int32(int64(n) * int64(dpi) / 96)
}

func workArea(hwnd uintptr) (winRect, bool) {
	mon, _, _ := procMonitorFromWindow.Call(hwnd, monitorNearest)
	if mon == 0 {
		return winRect{}, false
	}
	info := monitorInfo{}
	info.size = uint32(unsafe.Sizeof(info))
	if ok, _, _ := procGetMonitorInfoW.Call(mon, uintptr(unsafe.Pointer(&info))); ok == 0 {
		return winRect{}, false
	}
	return info.work, true
}

// fill lays the page over the whole of its window. On the window's thread.
func (v *winView) fill() {
	if v.win == 0 || v.closed || v.controller == nil {
		return
	}
	var rc winRect
	procGetClientRect.Call(v.win, uintptr(unsafe.Pointer(&rc)))
	w, h := rc.right-rc.left, rc.bottom-rc.top
	procSetWindowPos.Call(v.host, 0, 0, 0, uintptr(w), uintptr(h), swpNoZOrder|swpNoActivate|swpShowWindow)
	putBounds(v.controller, rect{w: w, h: h})
	_ = putBool(v.controller, ctlPutIsVisible, true)
	_ = failed(comCall(v.controller, ctlNotifyParentMove))
	v.placed, v.visible = rect{w: w, h: h}, true
}

func (v *winView) popOut(n int, title string, activate bool) error {
	var err error
	if e := v.ui.do(func() {
		if v.closed || v.controller == nil || v.host == 0 {
			err = errors.New("the page was closed")
			return
		}
		if v.win != 0 {
			return
		}
		v.peeking = false // it shows in its window from now on
		popClassOnce.Do(registerPopClass)
		if popClassErr != nil {
			err = popClassErr
			return
		}
		// Where it goes: most of the screen Spark is on, each new one a step
		// down and right of the one before.
		x, y, w, h := int32(120), int32(80), int32(1200), int32(820)
		if area, ok := workArea(v.parent); ok {
			aw, ah := area.right-area.left, area.bottom-area.top
			w, h = max(aw*7/10, min(aw, 900)), max(ah*8/10, min(ah, 640))
			step := scaled(v.parent, 32) * int32(n%8)
			x = area.left + (aw-w)/2 + step - scaled(v.parent, 32)*2
			y = area.top + (ah-h)/2 + step - scaled(v.parent, 32)*2
			x = min(max(x, area.left), area.right-w)
			y = min(max(y, area.top), area.bottom-h)
		}
		class, _ := windows.UTF16PtrFromString(popClassName)
		text, _ := windows.UTF16PtrFromString(title)
		instance, _, _ := procGetModuleHandleW.Call(0)
		win, _, _ := procCreateWindowExW.Call(wsExAppWindow, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(text)), wsOverlappedWin|wsClipChildren,
			uintptr(x), uintptr(y), uintptr(w), uintptr(h), 0, 0, instance, 0)
		if win == 0 {
			err = errPopWindow
			return
		}
		// Spark's icon, on the window and its button.
		for _, size := range []uintptr{1, 0} { // ICON_BIG, ICON_SMALL
			icon, _, _ := procSendMessageW.Call(v.parent, wmGetIcon, size, 0)
			if icon == 0 {
				which := gclpHIcon
				if size == 0 {
					which = gclpHIconSm
				}
				icon, _, _ = procGetClassLongPtrW.Call(v.parent, which)
			}
			if icon != 0 {
				procSendMessageW.Call(win, wmSetIcon, size, icon)
			}
		}
		popMu.Lock()
		popViews[win] = v
		popMu.Unlock()
		v.win = win
		procSetParent.Call(v.host, win)
		v.fill()
		show := uintptr(swShowNoActivate)
		if activate {
			show = swShowNormal
		}
		procShowWindow.Call(win, show)
		if activate {
			procSetForegroundWindow.Call(win)
		}
	}, 10*time.Second); e != nil {
		return e
	}
	return err
}

func (v *winView) dock() error {
	return v.ui.do(v.unpop, 10*time.Second)
}

// unpop puts the page back on Spark's window, hidden until it is placed, and
// closes its window. On the window's thread.
func (v *winView) unpop() {
	win := v.win
	if win == 0 {
		return
	}
	v.win = 0
	popMu.Lock()
	delete(popViews, win)
	popMu.Unlock()
	if v.host != 0 && !v.closed {
		procShowWindow.Call(v.host, swHide)
		procSetParent.Call(v.host, v.parent)
		if v.controller != nil {
			_ = putBool(v.controller, ctlPutIsVisible, false)
		}
		v.shown, v.visible = false, false // placed anew by the panel
	}
	procDestroyWindow.Call(win)
}

func (v *winView) retitle(title string, attention bool) {
	_ = v.ui.do(func() {
		if v.win == 0 {
			return
		}
		text, _ := windows.UTF16PtrFromString(title)
		procSetWindowTextW.Call(v.win, uintptr(unsafe.Pointer(text)))
		if attention {
			info := flashInfo{hwnd: v.win, flags: flashAll | flashUntilFront}
			info.size = uint32(unsafe.Sizeof(info))
			procFlashWindowEx.Call(uintptr(unsafe.Pointer(&info)))
		}
	}, 10*time.Second)
}

func (v *winView) raise() {
	_ = v.ui.do(func() {
		if v.win == 0 {
			return
		}
		if iconic, _, _ := procIsIconic.Call(v.win); iconic != 0 {
			procShowWindow.Call(v.win, swRestore)
		} else {
			procShowWindow.Call(v.win, swShow)
		}
		procSetForegroundWindow.Call(v.win)
	}, 10*time.Second)
}

func (v *winView) screen() (rect, error) {
	var out rect
	err := errors.New("the page is not in a window of its own")
	if e := v.ui.do(func() {
		if v.win == 0 {
			return
		}
		area, ok := workArea(v.win)
		if !ok {
			err = errors.New("the screen could not be read")
			return
		}
		out, err = rect{x: area.left, y: area.top, w: area.right - area.left, h: area.bottom - area.top}, nil
	}, 10*time.Second); e != nil {
		return rect{}, e
	}
	return out, err
}

// frame puts the window at r of the screen. Its visible edge goes there:
// Windows keeps an invisible border for resizing around it, which is left out.
func (v *winView) frame(r rect) error {
	return v.ui.do(func() {
		if v.win == 0 {
			return
		}
		zoomed, _, _ := procIsZoomed.Call(v.win)
		iconic, _, _ := procIsIconic.Call(v.win)
		if zoomed != 0 || iconic != 0 {
			procShowWindow.Call(v.win, swRestore)
		}
		// Twice: a window moved to a screen of another scale is resized by
		// Windows on the way (WM_DPICHANGED), and the second time it stays.
		for range 2 {
			var outer, visible winRect
			procGetWindowRect.Call(v.win, uintptr(unsafe.Pointer(&outer)))
			ml, mt, mr, mb := int32(0), int32(0), int32(0), int32(0)
			if hr, _, _ := procDwmGetWindowAttribute.Call(v.win, dwmFrameBounds, uintptr(unsafe.Pointer(&visible)), unsafe.Sizeof(visible)); hr == 0 {
				ml, mt = visible.left-outer.left, visible.top-outer.top
				mr, mb = outer.right-visible.right, outer.bottom-visible.bottom
			}
			procSetWindowPos.Call(v.win, 0, uintptr(r.x-ml), uintptr(r.y-mt), uintptr(r.w+ml+mr), uintptr(r.h+mt+mb), swpNoZOrder|swpNoActivate)
		}
		procShowWindow.Call(v.win, swShowNoActivate)
	}, 10*time.Second)
}
