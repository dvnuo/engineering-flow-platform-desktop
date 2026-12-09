//go:build windows

package nativewin

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// The dot the icon in the notification area carries while something waits
// for the member (tray_windows.go): drawn onto a copy of the icon's own
// picture, at its lower right, red inside a white ring that keeps it apart
// from whatever the icon shows there.

// iconInfo is ICONINFO.
type iconInfo struct {
	icon     int32 // 1 for an icon, 0 for a cursor
	xHotspot uint32
	yHotspot uint32
	mask     windows.Handle
	color    windows.Handle
}

// bitmapHeader is BITMAP.
type bitmapHeader struct {
	kind       int32
	width      int32
	height     int32
	widthBytes int32
	planes     uint16
	bitsPixel  uint16
	bits       uintptr
}

const (
	dotRed   = 0xFFE0443A // the colour inside, as a pixel: alpha, red, green, blue
	dotWhite = 0xFFFFFFFF
)

// dottedIcon is a copy of icon with the dot on it, for the caller to destroy;
// 0 when one cannot be made: an icon in black and white, or one that keeps
// what shows of it in a mask and not in its picture.
func dottedIcon(icon windows.Handle) windows.Handle {
	pixels, width, height, info, ok := iconPixels(icon)
	if !ok {
		return 0
	}
	defer procDeleteObject.Call(uintptr(info.mask))
	defer procDeleteObject.Call(uintptr(info.color))
	seen := false
	for _, p := range pixels {
		if p>>24 != 0 {
			seen = true
			break
		}
	}
	if !seen {
		return 0
	}
	drawDot(pixels, width, height)
	dc, _, _ := procCreateCompatibleDC.Call(0)
	if dc == 0 {
		return 0
	}
	defer procDeleteDC.Call(dc)
	head := pixelFormat(width, height)
	if n, _, _ := setDIBits.Call(dc, uintptr(info.color), 0, uintptr(height), uintptr(unsafe.Pointer(&pixels[0])),
		uintptr(unsafe.Pointer(&head)), dibRGBColors); int(n) != height {
		return 0
	}
	info.icon = 1
	made, _, _ := createIconFrom.Call(uintptr(unsafe.Pointer(&info)))
	return windows.Handle(made)
}

// iconPixels reads an icon's picture, a pixel a word (alpha, red, green,
// blue), the top row first, with the icon's two bitmaps for the caller to
// delete. Not ok for an icon with no picture in colour.
func iconPixels(icon windows.Handle) (pixels []uint32, width, height int, info iconInfo, ok bool) {
	if r, _, _ := getIconInfo.Call(uintptr(icon), uintptr(unsafe.Pointer(&info))); r == 0 {
		return nil, 0, 0, info, false
	}
	drop := func() {
		_, _, _ = procDeleteObject.Call(uintptr(info.mask))
		_, _, _ = procDeleteObject.Call(uintptr(info.color))
	}
	var bm bitmapHeader
	if info.color == 0 {
		drop()
		return nil, 0, 0, info, false
	}
	if n, _, _ := getObject.Call(uintptr(info.color), unsafe.Sizeof(bm), uintptr(unsafe.Pointer(&bm))); n == 0 || bm.width <= 0 || bm.height <= 0 || bm.width > 256 || bm.height > 256 {
		drop()
		return nil, 0, 0, info, false
	}
	width, height = int(bm.width), int(bm.height)
	dc, _, _ := procCreateCompatibleDC.Call(0)
	if dc == 0 {
		drop()
		return nil, 0, 0, info, false
	}
	defer procDeleteDC.Call(dc)
	pixels = make([]uint32, width*height)
	head := pixelFormat(width, height)
	if n, _, _ := getDIBits.Call(dc, uintptr(info.color), 0, uintptr(height), uintptr(unsafe.Pointer(&pixels[0])),
		uintptr(unsafe.Pointer(&head)), dibRGBColors); int(n) != height {
		drop()
		return nil, 0, 0, info, false
	}
	return pixels, width, height, info, true
}

// pixelFormat asks for, or gives, 32 bits a pixel with the top row first.
func pixelFormat(width, height int) bitmapInfo {
	return bitmapInfo{size: bitmapInfoHdrSize, width: int32(width), height: -int32(height), planes: 1, bitCount: 32, compression: biRGB}
}

// drawDot draws the dot into a picture of width by height: a quarter of the
// picture across with its ring, in the lower right corner. Its edges are
// smoothed by how much of each pixel they cover.
func drawDot(pixels []uint32, width, height int) {
	size := float64(width)
	if height < width {
		size = float64(height)
	}
	outer := size / 4 // the ring's edge, from the centre
	inner := outer - size/16
	if size/16 < 1 {
		inner = outer - 1
	}
	cx, cy := float64(width)-outer, float64(height)-outer
	const steps = 4 // samples across a pixel, each way
	for y := int(cy - outer); y < height; y++ {
		for x := int(cx - outer); x < width; x++ {
			if x < 0 || y < 0 {
				continue
			}
			var red, white int
			for sy := 0; sy < steps; sy++ {
				for sx := 0; sx < steps; sx++ {
					dx := float64(x) + (float64(sx)+0.5)/steps - cx
					dy := float64(y) + (float64(sy)+0.5)/steps - cy
					switch d := dx*dx + dy*dy; {
					case d <= inner*inner:
						red++
					case d <= outer*outer:
						white++
					}
				}
			}
			if red+white == 0 {
				continue
			}
			at := &pixels[y*width+x]
			*at = mixPixel(mixPixel(*at, dotWhite, red+white, steps*steps), dotRed, red, red+white)
		}
	}
}

// mixPixel is under with part of whole of it covered by over, channel by
// channel, alpha among them.
func mixPixel(under, over uint32, part, whole int) uint32 {
	if part <= 0 {
		return under
	}
	var out uint32
	for shift := uint(0); shift < 32; shift += 8 {
		u, o := int(under>>shift&0xFF), int(over>>shift&0xFF)
		out |= uint32((o*part+u*(whole-part)+whole/2)/whole) << shift
	}
	return out
}
