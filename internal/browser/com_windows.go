//go:build windows

package browser

// The little of COM the browser needs: calling a method of an object by its
// place in the object's table, and objects of Spark's own that the engine
// calls back. The engine's interfaces are those of WebView2.h; the places of
// their methods are counted from IUnknown's three.

import (
	"errors"
	"fmt"
	"log"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// comCall calls the method at slot of obj with args after obj itself.
//
//go:uintptrescapes
func comCall(obj unsafe.Pointer, slot int, args ...uintptr) uintptr {
	table := *(*unsafe.Pointer)(obj)
	fn := *(*uintptr)(unsafe.Add(table, uintptr(slot)*unsafe.Sizeof(uintptr(0))))
	all := make([]uintptr, 0, len(args)+1)
	all = append(all, uintptr(obj))
	all = append(all, args...)
	r, _, _ := syscall.SyscallN(fn, all...)
	return r
}

func failed(r uintptr) error {
	if int32(r) < 0 {
		return fmt.Errorf("the browser engine answered 0x%08x", uint32(r))
	}
	return nil
}

func addRef(obj unsafe.Pointer)  { comCall(obj, 1) }
func release(obj unsafe.Pointer) { comCall(obj, 2) }

// queryInterface asks obj for another of its interfaces.
func queryInterface(obj unsafe.Pointer, iid *windows.GUID) (unsafe.Pointer, error) {
	var out unsafe.Pointer
	if err := failed(comCall(obj, 0, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out)))); err != nil {
		return nil, err
	}
	if out == nil {
		return nil, errors.New("the browser engine has no such interface")
	}
	return out, nil
}

// ptrOf is an address the engine gave, as a pointer.
func ptrOf(p uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&p))
}

// utf16At is the text at an address the engine gave.
func utf16At(p uintptr) string {
	if p == 0 {
		return ""
	}
	return windows.UTF16PtrToString((*uint16)(ptrOf(p)))
}

// getString calls a method that hands back text the engine allocated.
func getString(obj unsafe.Pointer, slot int) (string, error) {
	var p *uint16
	if err := failed(comCall(obj, slot, uintptr(unsafe.Pointer(&p)))); err != nil {
		return "", err
	}
	if p == nil {
		return "", nil
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(p))
	return windows.UTF16PtrToString(p), nil
}

func getBool(obj unsafe.Pointer, slot int) bool {
	var b int32
	if failed(comCall(obj, slot, uintptr(unsafe.Pointer(&b)))) != nil {
		return false
	}
	return b != 0
}

func getInt(obj unsafe.Pointer, slot int) int {
	var n int32
	if failed(comCall(obj, slot, uintptr(unsafe.Pointer(&n)))) != nil {
		return -1
	}
	return int(n)
}

func getPointer(obj unsafe.Pointer, slot int) (unsafe.Pointer, error) {
	var out unsafe.Pointer
	if err := failed(comCall(obj, slot, uintptr(unsafe.Pointer(&out)))); err != nil {
		return nil, err
	}
	if out == nil {
		return nil, errors.New("the browser engine gave nothing")
	}
	return out, nil
}

func putString(obj unsafe.Pointer, slot int, s string) error {
	p, err := windows.UTF16PtrFromString(s)
	if err != nil {
		return err
	}
	return failed(comCall(obj, slot, uintptr(unsafe.Pointer(p))))
}

func putBool(obj unsafe.Pointer, slot int, b bool) error {
	v := uintptr(0)
	if b {
		v = 1
	}
	return failed(comCall(obj, slot, v))
}

// ---- objects of Spark's own the engine calls ----

// handler is an object of Spark's own the engine calls back: a completion
// handler or an event handler of WebView2. All of them have one method past
// IUnknown's, Invoke, which takes two values; fn gets them.
type handler struct {
	table *handlerTable // first: what makes it a COM object
	refs  int32
	fn    func(a, b uintptr)
}

type handlerTable struct{ queryInterface, addRef, release, invoke uintptr }

var (
	handlerOnce  sync.Once
	theTable     *handlerTable
	handlersMu   sync.Mutex
	liveHandlers = map[uintptr]*handler{} // kept from the collector while the engine holds them
)

func handlerVtable() *handlerTable {
	handlerOnce.Do(func() {
		theTable = &handlerTable{
			queryInterface: windows.NewCallback(handlerQueryInterface),
			addRef:         windows.NewCallback(handlerAddRef),
			release:        windows.NewCallback(handlerRelease),
			invoke:         windows.NewCallback(handlerInvoke),
		}
	})
	return theTable
}

// newHandler makes a handler with one reference, Spark's: drop it with done
// once the engine has it.
func newHandler(fn func(a, b uintptr)) *handler {
	h := &handler{table: handlerVtable(), refs: 1, fn: fn}
	handlersMu.Lock()
	liveHandlers[uintptr(unsafe.Pointer(h))] = h
	handlersMu.Unlock()
	return h
}

func (h *handler) ptr() uintptr { return uintptr(unsafe.Pointer(h)) }

func (h *handler) done() { handlerRelease(h.ptr()) }

func handlerOf(this uintptr) *handler {
	handlersMu.Lock()
	defer handlersMu.Unlock()
	return liveHandlers[this]
}

func handlerQueryInterface(this, _ uintptr, out uintptr) uintptr {
	if out == 0 {
		return uintptr(0x80004003) // E_POINTER
	}
	*(*uintptr)(ptrOf(out)) = this
	handlerAddRef(this)
	return 0
}

func handlerAddRef(this uintptr) uintptr {
	if h := handlerOf(this); h != nil {
		return uintptr(atomic.AddInt32(&h.refs, 1))
	}
	return 0
}

func handlerRelease(this uintptr) uintptr {
	h := handlerOf(this)
	if h == nil {
		return 0
	}
	n := atomic.AddInt32(&h.refs, -1)
	if n <= 0 {
		handlersMu.Lock()
		delete(liveHandlers, this)
		handlersMu.Unlock()
	}
	return uintptr(max(n, 0))
}

func handlerInvoke(this, a, b uintptr) uintptr {
	h := handlerOf(this)
	if h == nil {
		return 0
	}
	// A panic here would end Spark: the engine called from its own thread.
	defer func() {
		if r := recover(); r != nil {
			log.Printf("browser: a call from the engine failed: %v\n%s", r, debug.Stack())
		}
	}()
	h.fn(a, b)
	return 0
}
