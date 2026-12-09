//go:build windows

package nativewin

import (
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The icon in the notification area, shown while Spark's window is hidden
// and Spark goes on running (internal/desktop, background.go). It lives on a thread of its own, with a hidden window
// of its own that hears the icon's clicks: Wails' window and its message
// loop are left alone.
//
// While something waits for the member the icon carries a dot and says what
// it is in place of its own words (MarkTray): a notification is gone from the
// screen in a few seconds, and the icon is what is left to see.

var (
	shell32 = windows.NewLazySystemDLL("shell32.dll")
	user32  = windows.NewLazySystemDLL("user32.dll")

	shellNotifyIcon  = shell32.NewProc("Shell_NotifyIconW")
	shDefExtractIcon = shell32.NewProc("SHDefExtractIconW")
	getModuleHandle  = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetModuleHandleW")
	registerClassEx  = user32.NewProc("RegisterClassExW")
	createWindowEx   = user32.NewProc("CreateWindowExW")
	defWindowProc    = user32.NewProc("DefWindowProcW")
	destroyWindow    = user32.NewProc("DestroyWindow")
	getMessage       = user32.NewProc("GetMessageW")
	translateMessage = user32.NewProc("TranslateMessage")
	dispatchMessage  = user32.NewProc("DispatchMessageW")
	postMessage      = user32.NewProc("PostMessageW")
	postQuitMessage  = user32.NewProc("PostQuitMessage")
	createPopupMenu  = user32.NewProc("CreatePopupMenu")
	appendMenu       = user32.NewProc("AppendMenuW")
	trackPopupMenu   = user32.NewProc("TrackPopupMenu")
	destroyMenu      = user32.NewProc("DestroyMenu")
	getCursorPos     = user32.NewProc("GetCursorPos")
	setForeground    = user32.NewProc("SetForegroundWindow")
	registerMessage  = user32.NewProc("RegisterWindowMessageW")
	loadIcon         = user32.NewProc("LoadIconW")
	destroyIcon      = user32.NewProc("DestroyIcon")
	getIconInfo      = user32.NewProc("GetIconInfo")
	createIconFrom   = user32.NewProc("CreateIconIndirect")
	getObject        = gdi32Shot.NewProc("GetObjectW")
	getDIBits        = gdi32Shot.NewProc("GetDIBits")
	setDIBits        = gdi32Shot.NewProc("SetDIBits")
	getSystemMetrics = user32.NewProc("GetSystemMetrics")
	trayClassOnce    sync.Once
	trayClassOK      bool
	trayClassName    = windows.StringToUTF16Ptr("SparkTray")
	trayTaskbarMade  uintptr  // "TaskbarCreated": Explorer started again, and its icons with it
	trayWindows      sync.Map // HWND -> *tray
	trayMu           sync.Mutex
	trayShown        *tray
)

const (
	wmNull         = 0x0000
	wmDestroy      = 0x0002
	wmContextMenu  = 0x007B
	wmCommand      = 0x0111
	wmLButtonUp    = 0x0202
	wmRButtonUp    = 0x0205
	wmApp          = 0x8000
	wmTrayIcon     = wmApp + 1 // what the icon was done with
	wmTrayEnd      = wmApp + 2 // take the icon away and end the thread
	wmTrayMark     = wmApp + 3 // the mark was put or taken away: show the icon as it is now
	nimAdd         = 0
	nimModify      = 1
	nimDelete      = 2
	nifMessage     = 0x1
	nifIcon        = 0x2
	nifTip         = 0x4
	mfString       = 0x0
	mfSeparator    = 0x800
	tpmRightButton = 0x2
	tpmNoNotify    = 0x80
	tpmReturnCmd   = 0x100
	smCxSmallIcon  = 49
	idiApplication = 32512
	trayMenuOpen   = 1
	trayMenuQuit   = 2
)

// notifyIconData is NOTIFYICONDATAW; Go lays it out as Windows does on amd64.
type notifyIconData struct {
	Size            uint32
	Wnd             windows.HWND
	ID              uint32
	Flags           uint32
	CallbackMessage uint32
	Icon            windows.Handle
	Tip             [128]uint16
	State           uint32
	StateMask       uint32
	Info            [256]uint16
	Version         uint32
	InfoTitle       [64]uint16
	InfoFlags       uint32
	GUIDItem        windows.GUID
	BalloonIcon     windows.Handle
}

// wndClassEx is WNDCLASSEXW.
type wndClassEx struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   windows.Handle
	Icon       windows.Handle
	Cursor     windows.Handle
	Background windows.Handle
	MenuName   *uint16
	ClassName  *uint16
	IconSm     windows.Handle
}

type point struct{ x, y int32 }

// winMsg is MSG.
type winMsg struct {
	hwnd    windows.HWND
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      point
	private uint32
}

type tray struct {
	hwnd    windows.HWND
	icon    windows.Handle
	ownIcon bool           // made for the tray, so destroyed with it
	dotted  windows.Handle // the icon with the dot, made when first marked; 0 for none (its own thread's)
	words   TrayWords
	open    func()
	quit    func()
	marked  atomic.Pointer[string] // what waits for the member, said in place of Tip; nil for nothing
}

// ShowTray puts Spark's icon in the notification area, unless it is there
// already. A click on it, or Open in its menu, calls open; Quit calls quit.
// Each is called on a goroutine of its own. It says whether the icon is shown.
func ShowTray(words TrayWords, open, quit func()) bool {
	trayMu.Lock()
	defer trayMu.Unlock()
	if trayShown != nil {
		return true
	}
	t := &tray{words: words, open: open, quit: quit}
	ready := make(chan bool, 1)
	go t.run(ready)
	if !<-ready {
		return false
	}
	trayShown = t
	return true
}

// TrayShown says the icon is in the notification area.
func TrayShown() bool {
	trayMu.Lock()
	defer trayMu.Unlock()
	return trayShown != nil
}

// MarkTray puts a dot on the icon and has it say tip in place of its own
// words: something waits for the member. "" takes the mark away. The mark
// goes with the icon: one shown anew starts without it.
func MarkTray(tip string) {
	trayMu.Lock()
	t := trayShown
	trayMu.Unlock()
	if t == nil {
		return
	}
	if tip == "" {
		t.marked.Store(nil)
	} else {
		t.marked.Store(&tip)
	}
	_, _, _ = postMessage.Call(uintptr(t.hwnd), wmTrayMark, 0, 0)
}

// TrayMark is what the icon says waits for the member; "" with no mark or
// no icon.
func TrayMark() string {
	trayMu.Lock()
	t := trayShown
	trayMu.Unlock()
	if t == nil {
		return ""
	}
	if tip := t.marked.Load(); tip != nil {
		return *tip
	}
	return ""
}

// HideTray takes the icon away, if it is shown.
func HideTray() {
	trayMu.Lock()
	t := trayShown
	trayShown = nil
	trayMu.Unlock()
	if t != nil {
		_, _, _ = postMessage.Call(uintptr(t.hwnd), wmTrayEnd, 0, 0)
	}
}

func registerTrayClass() bool {
	trayClassOnce.Do(func() {
		instance, _, _ := getModuleHandle.Call(0)
		class := wndClassEx{
			WndProc:   windows.NewCallback(trayWindowProc),
			Instance:  windows.Handle(instance),
			ClassName: trayClassName,
		}
		class.Size = uint32(unsafe.Sizeof(class))
		atom, _, _ := registerClassEx.Call(uintptr(unsafe.Pointer(&class)))
		trayClassOK = atom != 0
		made, _, _ := registerMessage.Call(uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("TaskbarCreated"))))
		trayTaskbarMade = made
	})
	return trayClassOK
}

// run makes the hidden window, adds the icon and hears its messages until
// HideTray. The window is a top-level one that is never shown, not a
// message-only one: those do not hear that Explorer started again.
func (t *tray) run(ready chan<- bool) {
	// Never unlocked: the thread ends with the goroutine, and with it what
	// its message queue still holds (a quit posted as the window went).
	runtime.LockOSThread()
	if !registerTrayClass() {
		ready <- false
		return
	}
	instance, _, _ := getModuleHandle.Call(0)
	hwnd, _, _ := createWindowEx.Call(0, uintptr(unsafe.Pointer(trayClassName)), 0, 0, 0, 0, 0, 0, 0, 0, instance, 0)
	if hwnd == 0 {
		ready <- false
		return
	}
	t.hwnd = windows.HWND(hwnd)
	trayWindows.Store(t.hwnd, t)
	defer trayWindows.Delete(t.hwnd)
	t.icon, t.ownIcon = appIcon()
	if !t.add() {
		t.remove()
		_, _, _ = destroyWindow.Call(hwnd)
		ready <- false
		return
	}
	ready <- true
	var m winMsg
	for {
		r, _, _ := getMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		_, _, _ = translateMessage.Call(uintptr(unsafe.Pointer(&m)))
		_, _, _ = dispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
}

// appIcon is the program's own icon at the size of the notification area,
// or Windows' plain one when the program has none.
func appIcon() (windows.Handle, bool) {
	if exe, err := os.Executable(); err == nil && shDefExtractIcon.Find() == nil {
		size, _, _ := getSystemMetrics.Call(smCxSmallIcon)
		var icon windows.Handle
		r, _, _ := shDefExtractIcon.Call(uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(exe))), 0, 0,
			uintptr(unsafe.Pointer(&icon)), 0, size&0xFFFF)
		if r == 0 && icon != 0 {
			return icon, true
		}
	}
	icon, _, _ := loadIcon.Call(0, idiApplication)
	return windows.Handle(icon), false
}

// data is the icon as it is to be shown now, marked or not. On the icon's
// own thread only: it makes the dotted icon when first needed.
func (t *tray) data() notifyIconData {
	icon, tip := t.icon, t.words.Tip
	if marked := t.marked.Load(); marked != nil {
		tip = *marked
		if t.dotted == 0 {
			t.dotted = dottedIcon(t.icon)
		}
		if t.dotted != 0 {
			icon = t.dotted // without one, the words alone say it
		}
	}
	d := notifyIconData{Wnd: t.hwnd, ID: 1, Flags: nifMessage | nifIcon | nifTip, CallbackMessage: wmTrayIcon, Icon: icon}
	d.Size = uint32(unsafe.Sizeof(d))
	copy(d.Tip[:len(d.Tip)-1], clipTip(tip, len(d.Tip)-1))
	return d
}

// clipTip is tip as Windows takes it, in at most max units: one too long
// ends in "…", cut between characters and never inside one.
func clipTip(tip string, max int) []uint16 {
	units := utf16.Encode([]rune(tip))
	if len(units) <= max {
		return units
	}
	cut := max - 1
	if units[cut] >= 0xDC00 && units[cut] <= 0xDFFF {
		cut-- // the second half of a pair: its first half goes too
	}
	return append(units[:cut:cut], 0x2026)
}

func (t *tray) add() bool {
	d := t.data()
	r, _, _ := shellNotifyIcon.Call(nimAdd, uintptr(unsafe.Pointer(&d)))
	return r != 0
}

// modify shows the icon again as it is now: marked, or as it was.
func (t *tray) modify() {
	d := t.data()
	_, _, _ = shellNotifyIcon.Call(nimModify, uintptr(unsafe.Pointer(&d)))
}

func (t *tray) remove() {
	d := notifyIconData{Wnd: t.hwnd, ID: 1}
	d.Size = uint32(unsafe.Sizeof(d))
	_, _, _ = shellNotifyIcon.Call(nimDelete, uintptr(unsafe.Pointer(&d)))
	if t.dotted != 0 {
		_, _, _ = destroyIcon.Call(uintptr(t.dotted))
		t.dotted = 0
	}
	if t.ownIcon && t.icon != 0 {
		_, _, _ = destroyIcon.Call(uintptr(t.icon))
		t.icon = 0
	}
}

// menu shows Open and Quit where the pointer is, and does what was picked.
func (t *tray) menu() {
	m, _, _ := createPopupMenu.Call()
	if m == 0 {
		return
	}
	defer destroyMenu.Call(m)
	open, _ := windows.UTF16PtrFromString(t.words.Open)
	quit, _ := windows.UTF16PtrFromString(t.words.Quit)
	_, _, _ = appendMenu.Call(m, mfString, trayMenuOpen, uintptr(unsafe.Pointer(open)))
	_, _, _ = appendMenu.Call(m, mfSeparator, 0, 0)
	_, _, _ = appendMenu.Call(m, mfString, trayMenuQuit, uintptr(unsafe.Pointer(quit)))
	var at point
	_, _, _ = getCursorPos.Call(uintptr(unsafe.Pointer(&at)))
	// The menu closes when the member clicks elsewhere only if its window is
	// in front, and the message after it lets it close at once (KB135788).
	_, _, _ = setForeground.Call(uintptr(t.hwnd))
	picked, _, _ := trackPopupMenu.Call(m, tpmRightButton|tpmReturnCmd|tpmNoNotify, uintptr(at.x), uintptr(at.y), 0, uintptr(t.hwnd), 0)
	_, _, _ = postMessage.Call(uintptr(t.hwnd), wmNull, 0, 0)
	runtime.KeepAlive(open)
	runtime.KeepAlive(quit)
	switch picked {
	case trayMenuOpen:
		go t.open()
	case trayMenuQuit:
		go t.quit()
	}
}

func trayWindowProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	var t *tray
	if v, ok := trayWindows.Load(windows.HWND(hwnd)); ok {
		t = v.(*tray)
	}
	switch {
	case msg == wmTrayIcon && t != nil:
		switch uint32(lParam) & 0xFFFF {
		case wmLButtonUp:
			go t.open()
		case wmRButtonUp, wmContextMenu:
			t.menu()
		}
		return 0
	case msg == wmCommand && t != nil:
		// A pick from the icon's menu as Windows sends one when it is not
		// returned: the smoke runner quits Spark so (tools/smoke/run.ps1).
		switch wParam & 0xFFFF {
		case trayMenuOpen:
			go t.open()
		case trayMenuQuit:
			go t.quit()
		}
		return 0
	case msg == wmTrayMark && t != nil:
		t.modify()
		return 0
	case msg == wmTrayEnd:
		if t != nil {
			t.remove()
		}
		_, _, _ = destroyWindow.Call(hwnd)
		return 0
	case msg == wmDestroy:
		_, _, _ = postQuitMessage.Call(0)
		return 0
	case trayTaskbarMade != 0 && msg == trayTaskbarMade && t != nil:
		t.add()
		return 0
	}
	r, _, _ := defWindowProc.Call(hwnd, msg, wParam, lParam)
	return r
}
