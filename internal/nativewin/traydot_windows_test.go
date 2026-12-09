//go:build windows

package nativewin

import (
	"strings"
	"testing"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

func TestTheDotIsDrawnInTheLowerRightCorner(t *testing.T) {
	for _, size := range []int{16, 20, 24, 32} {
		pixels := make([]uint32, size*size)
		for i := range pixels {
			pixels[i] = 0xFF102030
		}
		drawDot(pixels, size, size)
		at := func(x, y int) uint32 { return pixels[y*size+x] }
		centre := size - size/4
		if got := at(centre, centre); got != dotRed {
			t.Errorf("%d: the dot's middle is %08X, want %08X", size, got, uint32(dotRed))
		}
		// The ring: straight right of the middle, in the last column.
		if got := at(size-1, centre); got == 0xFF102030 || got == dotRed {
			t.Errorf("%d: no ring at the dot's right edge: %08X", size, got)
		}
		// The rest of the picture is as it was.
		for _, p := range [][2]int{{0, 0}, {size - 1, 0}, {0, size - 1}, {size/2 - 1, size/2 - 1}} {
			if got := at(p[0], p[1]); got != 0xFF102030 {
				t.Errorf("%d: the picture changed at %v: %08X", size, p, got)
			}
		}
	}
}

func TestTheDotCoversWhatWasSeeThrough(t *testing.T) {
	pixels := make([]uint32, 16*16) // nothing shows anywhere
	drawDot(pixels, 16, 16)
	if got := pixels[12*16+12]; got != dotRed {
		t.Errorf("the dot's middle is %08X", got)
	}
	if got := pixels[0]; got != 0 {
		t.Errorf("the far corner shows: %08X", got)
	}
}

// A real icon of Windows' own, dotted and read back.
func TestAnIconGetsItsDot(t *testing.T) {
	base, _, _ := loadIcon.Call(0, idiApplication)
	if base == 0 {
		t.Skip("Windows gave no icon to try")
	}
	before, width, height, info, ok := iconPixels(windows.Handle(base))
	if !ok {
		t.Skip("the icon has no picture in colour")
	}
	procDeleteObject.Call(uintptr(info.mask))
	procDeleteObject.Call(uintptr(info.color))
	dotted := dottedIcon(windows.Handle(base))
	if dotted == 0 {
		t.Fatal("no dotted icon was made")
	}
	defer destroyIcon.Call(uintptr(dotted))
	after, w, h, info, ok := iconPixels(dotted)
	if !ok || w != width || h != height {
		t.Fatalf("the dotted icon reads as %dx%d, ok %v; the icon is %dx%d", w, h, ok, width, height)
	}
	procDeleteObject.Call(uintptr(info.mask))
	procDeleteObject.Call(uintptr(info.color))
	centre := (height-height/4)*width + width - width/4
	if after[centre] != dotRed {
		t.Errorf("the dot's middle is %08X", after[centre])
	}
	if after[0] != before[0] || after[width/2] != before[width/2] {
		t.Error("the rest of the icon changed")
	}
}

func TestALongTipIsCutBetweenCharacters(t *testing.T) {
	short := "Spark – Daily summary: The reply is ready."
	if got := string(utf16.Decode(clipTip(short, 127))); got != short {
		t.Errorf("a short tip changed: %q", got)
	}
	long := clipTip(strings.Repeat("定时总结", 60), 127)
	if len(long) != 127 || long[126] != 0x2026 {
		t.Errorf("a long tip is %d units ending in %04X", len(long), long[len(long)-1])
	}
	// A character of two units right at the cut is left out whole.
	pairs := clipTip(strings.Repeat("a", 125)+"😀😀", 127)
	if got := string(utf16.Decode(pairs)); got != strings.Repeat("a", 125)+"…" {
		t.Errorf("cut inside a character: %q", got[120:])
	}
}
