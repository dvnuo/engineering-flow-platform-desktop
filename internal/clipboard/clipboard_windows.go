//go:build windows

package clipboard

import (
	"encoding/binary"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")

	openClipboard   = user32.NewProc("OpenClipboard")
	closeClipboard  = user32.NewProc("CloseClipboard")
	emptyClipboard  = user32.NewProc("EmptyClipboard")
	setData         = user32.NewProc("SetClipboardData")
	getData         = user32.NewProc("GetClipboardData")
	formatAvailable = user32.NewProc("IsClipboardFormatAvailable")
	registerFormat  = user32.NewProc("RegisterClipboardFormatW")
	globalAlloc     = kernel32.NewProc("GlobalAlloc")
	globalFree      = kernel32.NewProc("GlobalFree")
	globalLock      = kernel32.NewProc("GlobalLock")
	globalUnlock    = kernel32.NewProc("GlobalUnlock")
	globalSize      = kernel32.NewProc("GlobalSize")
	moveMemory      = kernel32.NewProc("RtlMoveMemory")
	dragQueryFile   = shell32.NewProc("DragQueryFileW")
)

const (
	formatPicture = 8      // CF_DIB
	formatText    = 13     // CF_UNICODETEXT
	formatFiles   = 15     // CF_HDROP
	movable       = 0x0002 // GMEM_MOVEABLE
	effectCopy    = 1      // DROPEFFECT_COPY
)

// open takes the clipboard for this thread. Another program may hold it for
// a moment (a clipboard manager reading what was just copied): it is tried
// again for a second.
func open() error {
	var err error
	for range 50 {
		var ok uintptr
		if ok, _, err = openClipboard.Call(0); ok != 0 {
			return nil
		}
		time.Sleep(20 * time.Millisecond)
	}
	return fmt.Errorf("the clipboard is in use by another program: %w", err)
}

// put hands the clipboard a copy of data in one format. The clipboard is open.
func put(format uintptr, data []byte) error {
	mem, _, err := globalAlloc.Call(movable, uintptr(len(data)))
	if mem == 0 {
		return fmt.Errorf("no memory for the clipboard: %w", err)
	}
	at, _, err := globalLock.Call(mem)
	if at == 0 {
		_, _, _ = globalFree.Call(mem)
		return fmt.Errorf("no memory for the clipboard: %w", err)
	}
	_, _, _ = moveMemory.Call(at, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)))
	_, _, _ = globalUnlock.Call(mem)
	// Once it is set the memory is the system's; until then it is ours to free.
	if set, _, err := setData.Call(format, mem); set == 0 {
		_, _, _ = globalFree.Call(mem)
		return fmt.Errorf("the clipboard did not take it: %w", err)
	}
	return nil
}

// CopyFiles puts files on the clipboard as the file manager does: a paste
// into a folder, a mail or a chat puts copies of them there.
func CopyFiles(paths []string) error {
	if len(paths) == 0 {
		return errors.New("no file to copy")
	}
	// The thread that opens the clipboard is the one that closes it.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := open(); err != nil {
		return err
	}
	defer closeClipboard.Call()
	if ok, _, err := emptyClipboard.Call(); ok == 0 {
		return fmt.Errorf("the clipboard could not be emptied: %w", err)
	}
	if err := put(formatFiles, dropList(paths)); err != nil {
		return err
	}
	// A paste copies them; without this some programs ask, or move them.
	name, _ := windows.UTF16PtrFromString("Preferred DropEffect")
	if effect, _, _ := registerFormat.Call(uintptr(unsafe.Pointer(name))); effect != 0 {
		_ = put(effect, binary.LittleEndian.AppendUint32(nil, effectCopy))
	}
	return nil
}

// CopyPNG puts a PNG picture on the clipboard: as pixels, which every program
// that takes a picture reads, and as the PNG itself, which the ones that know
// see-through prefer.
func CopyPNG(data []byte) error {
	picture, err := decodePNG(data)
	if err != nil {
		return err
	}
	pixels := pixelsOf(picture)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := open(); err != nil {
		return err
	}
	defer closeClipboard.Call()
	if ok, _, err := emptyClipboard.Call(); ok == 0 {
		return fmt.Errorf("the clipboard could not be emptied: %w", err)
	}
	if err := put(formatPicture, pixels); err != nil {
		return err
	}
	name, _ := windows.UTF16PtrFromString("PNG")
	if whole, _, _ := registerFormat.Call(uintptr(unsafe.Pointer(name))); whole != 0 {
		_ = put(whole, data)
	}
	return nil
}

// held reads what the clipboard has in one format; nil when it has none. The
// clipboard is open.
func held(format uintptr) []byte {
	if has, _, _ := formatAvailable.Call(format); has == 0 {
		return nil
	}
	mem, _, _ := getData.Call(format)
	if mem == 0 {
		return nil
	}
	size, _, _ := globalSize.Call(mem)
	at, _, _ := globalLock.Call(mem)
	if at == 0 || size == 0 {
		return nil
	}
	defer globalUnlock.Call(mem)
	out := make([]byte, size)
	_, _, _ = moveMemory.Call(uintptr(unsafe.Pointer(&out[0])), at, size)
	return out
}

// Says tells what is on the clipboard, for a test of the built app: the
// files, a picture's size, whether there is formatted text, and the start of
// the text; "nothing" when it has none of these.
func Says() string {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := open(); err != nil {
		return err.Error()
	}
	defer closeClipboard.Call()
	var parts []string
	if has, _, _ := formatAvailable.Call(formatFiles); has != 0 {
		if list, _, _ := getData.Call(formatFiles); list != 0 {
			count, _, _ := dragQueryFile.Call(list, 0xFFFFFFFF, 0, 0)
			var names []string
			for i := uintptr(0); i < count; i++ {
				length, _, _ := dragQueryFile.Call(list, i, 0, 0)
				name := make([]uint16, length+1)
				_, _, _ = dragQueryFile.Call(list, i, uintptr(unsafe.Pointer(&name[0])), length+1)
				names = append(names, windows.UTF16ToString(name))
			}
			parts = append(parts, "files: "+strings.Join(names, " | "))
		}
	}
	// A picture starts with its header: the size of the header, then width and height.
	if picture := held(formatPicture); len(picture) >= 12 {
		width := int32(binary.LittleEndian.Uint32(picture[4:]))
		height := int32(binary.LittleEndian.Uint32(picture[8:]))
		if height < 0 {
			height = -height
		}
		parts = append(parts, fmt.Sprintf("picture: %dx%d", width, height))
	}
	name, _ := windows.UTF16PtrFromString("HTML Format")
	if format, _, _ := registerFormat.Call(uintptr(unsafe.Pointer(name))); format != 0 {
		if has, _, _ := formatAvailable.Call(format); has != 0 {
			parts = append(parts, "formatted text")
		}
	}
	if text := held(formatText); len(text) >= 2 {
		units := make([]uint16, len(text)/2)
		for i := range units {
			units[i] = binary.LittleEndian.Uint16(text[2*i:])
		}
		said := []rune(windows.UTF16ToString(units))
		if len(said) > 300 {
			said = append(said[:300], '…')
		}
		parts = append(parts, "text: "+string(said))
	}
	if len(parts) == 0 {
		return "nothing"
	}
	return strings.Join(parts, "; ")
}
