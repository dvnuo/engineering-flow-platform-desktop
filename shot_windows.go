//go:build windows

package main

import (
	"errors"
	"fmt"
	"image"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32Shot                 = windows.NewLazySystemDLL("user32.dll")
	gdi32Shot                  = windows.NewLazySystemDLL("gdi32.dll")
	procPrintWindow            = user32Shot.NewProc("PrintWindow")
	procGetClientRect          = user32Shot.NewProc("GetClientRect")
	procIsIconic               = user32Shot.NewProc("IsIconic")
	procGetDC                  = user32Shot.NewProc("GetDC")
	procReleaseDC              = user32Shot.NewProc("ReleaseDC")
	procCreateCompatibleDC     = gdi32Shot.NewProc("CreateCompatibleDC")
	procCreateCompatibleBitmap = gdi32Shot.NewProc("CreateCompatibleBitmap")
	procSelectObject           = gdi32Shot.NewProc("SelectObject")
	procDeleteObject           = gdi32Shot.NewProc("DeleteObject")
	procDeleteDC               = gdi32Shot.NewProc("DeleteDC")
	procGetDIBits              = gdi32Shot.NewProc("GetDIBits")
)

// bitmapInfo is BITMAPINFO with its header and no colour table.
type bitmapInfo struct {
	size          uint32
	width         int32
	height        int32
	planes        uint16
	bitCount      uint16
	compression   uint32
	sizeImage     uint32
	xPelsPerMeter int32
	yPelsPerMeter int32
	clrUsed       uint32
	clrImportant  uint32
	colors        [1]uint32
}

const (
	printClientOnly   = 0x1 // PW_CLIENTONLY
	printFullContent  = 0x2 // PW_RENDERFULLCONTENT: what the web view draws too
	dibRGBColors      = 0   // DIB_RGB_COLORS
	biRGB             = 0   // BI_RGB
	bitmapInfoHdrSize = 40
)

// captureWindow takes a picture of what Spark's window shows, its inside
// alone, as Windows draws it: whatever lies over the window is not in it.
func captureWindow() (*image.RGBA, error) {
	h := ownWindow()
	if h == 0 {
		return nil, errors.New("Spark's window was not found")
	}
	if minimized, _, _ := procIsIconic.Call(uintptr(h)); minimized != 0 {
		return nil, errors.New("Spark's window is minimized: the member has to bring it back for a picture")
	}
	var rect struct{ left, top, right, bottom int32 }
	if ok, _, err := procGetClientRect.Call(uintptr(h), uintptr(unsafe.Pointer(&rect))); ok == 0 {
		return nil, fmt.Errorf("the size of Spark's window could not be read: %v", err)
	}
	w, ht := rect.right-rect.left, rect.bottom-rect.top
	if w <= 0 || ht <= 0 {
		return nil, errors.New("Spark's window has no size")
	}
	screen, _, _ := procGetDC.Call(0)
	if screen == 0 {
		return nil, errors.New("the screen could not be drawn on")
	}
	defer procReleaseDC.Call(0, screen)
	mem, _, _ := procCreateCompatibleDC.Call(screen)
	if mem == 0 {
		return nil, errors.New("the screen could not be drawn on")
	}
	defer procDeleteDC.Call(mem)
	bitmap, _, _ := procCreateCompatibleBitmap.Call(screen, uintptr(w), uintptr(ht))
	if bitmap == 0 {
		return nil, errors.New("there is no room for the picture")
	}
	defer procDeleteObject.Call(bitmap)
	old, _, _ := procSelectObject.Call(mem, bitmap)
	drawn, _, drawErr := procPrintWindow.Call(uintptr(h), mem, printClientOnly|printFullContent)
	procSelectObject.Call(mem, old) // GetDIBits reads a bitmap no device holds
	if drawn == 0 {
		return nil, fmt.Errorf("Spark's window could not be drawn: %v", drawErr)
	}
	info := bitmapInfo{size: bitmapInfoHdrSize, width: w, height: -ht, planes: 1, bitCount: 32, compression: biRGB}
	pixels := make([]byte, int(w)*int(ht)*4)
	lines, _, _ := procGetDIBits.Call(mem, bitmap, 0, uintptr(ht), uintptr(unsafe.Pointer(&pixels[0])), uintptr(unsafe.Pointer(&info)), dibRGBColors)
	if int32(lines) != ht {
		return nil, errors.New("the picture could not be read")
	}
	img := image.NewRGBA(image.Rect(0, 0, int(w), int(ht)))
	for i := 0; i < len(pixels); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = pixels[i+2], pixels[i+1], pixels[i], 0xff
	}
	return img, nil
}
