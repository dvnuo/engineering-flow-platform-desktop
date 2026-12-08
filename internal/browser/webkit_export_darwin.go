//go:build darwin && cgo

package browser

// What WebKit tells Spark, on the main thread (webkit_darwin.go calls these):
// the answers to Spark's calls, and what the pages say of themselves. Each
// hands it on to view_darwin.go and returns at once.

/*
#include <stdint.h>
*/
import "C"

import "unsafe"

//export sparkReply
func sparkReply(req C.uint64_t, data unsafe.Pointer, n C.int, failure *C.char) {
	var b []byte
	if data != nil && n > 0 {
		b = C.GoBytes(data, n)
	}
	why := ""
	if failure != nil {
		if why = C.GoString(failure); why == "" {
			why = "it did not work"
		}
	}
	calls.resolve(uint64(req), b, why)
}

//export sparkPageStarting
func sparkPageStarting(page C.uint64_t, address *C.char) C.int {
	if pageStarting(uint64(page), C.GoString(address)) {
		return 1
	}
	return 0
}

//export sparkPageChanged
func sparkPageChanged(page C.uint64_t, address, title *C.char, back, forward C.int) {
	pageChanged(uint64(page), C.GoString(address), C.GoString(title), back != 0, forward != 0)
}

//export sparkPageLoaded
func sparkPageLoaded(page C.uint64_t, ok, domain C.int, code C.long) {
	pageLoaded(uint64(page), ok != 0, int(domain), int(code))
}

//export sparkPageDialog
func sparkPageDialog(page C.uint64_t, kind C.int, message, def *C.char) {
	pageDialog(uint64(page), int(kind), C.GoString(message), C.GoString(def))
}

//export sparkPagePopup
func sparkPagePopup(page C.uint64_t, address *C.char) C.int {
	if pagePopup(uint64(page), C.GoString(address)) {
		return 1
	}
	return 0
}

//export sparkPageCrashed
func sparkPageCrashed(page C.uint64_t) {
	pageCrashed(uint64(page))
}

//export sparkPageDocked
func sparkPageDocked(page C.uint64_t) {
	pageDocked(uint64(page))
}

//export sparkPageNote
func sparkPageNote(page C.uint64_t, text *C.char) {
	pageNote(uint64(page), C.GoString(text))
}

// sparkDownloadStarting says where a download is written, in memory of C's
// that the caller frees; NULL cancels it.
//
//export sparkDownloadStarting
func sparkDownloadStarting(page C.uint64_t, name *C.char) *C.char {
	part := downloadStarting(uint64(page), C.GoString(name))
	if part == "" {
		return nil
	}
	return C.CString(part)
}

//export sparkDownloadEnded
func sparkDownloadEnded(page C.uint64_t, part *C.char, ok C.int, why *C.char) {
	downloadEnded(C.GoString(part), ok != 0, C.GoString(why))
}
