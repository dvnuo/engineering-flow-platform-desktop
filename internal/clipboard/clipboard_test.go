package clipboard

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"testing"
	"unicode/utf16"
)

func TestAPictureIsKeptAsRowsFromTheBottomOnWhite(t *testing.T) {
	// Two by two: red and see-through blue above, green and half-solid black below.
	picture := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	picture.SetNRGBA(0, 0, color.NRGBA{R: 255, A: 255})
	picture.SetNRGBA(1, 0, color.NRGBA{B: 255, A: 0})
	picture.SetNRGBA(0, 1, color.NRGBA{G: 255, A: 255})
	picture.SetNRGBA(1, 1, color.NRGBA{A: 128})
	var file bytes.Buffer
	if err := png.Encode(&file, picture); err != nil {
		t.Fatal(err)
	}
	read, err := decodePNG(file.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	pixels := pixelsOf(read)

	if size := binary.LittleEndian.Uint32(pixels[0:]); size != 40 || len(pixels) != 40+2*2*4 {
		t.Fatalf("a header of %d bytes and %d bytes in all", size, len(pixels))
	}
	if w, h := binary.LittleEndian.Uint32(pixels[4:]), binary.LittleEndian.Uint32(pixels[8:]); w != 2 || h != 2 {
		t.Errorf("%d by %d", w, h)
	}
	if planes, bits := binary.LittleEndian.Uint16(pixels[12:]), binary.LittleEndian.Uint16(pixels[14:]); planes != 1 || bits != 32 {
		t.Errorf("%d planes of %d bits", planes, bits)
	}
	// The bottom row first; each pixel blue, green, red.
	want := [][3]byte{{0, 255, 0}, {127, 127, 127}, {0, 0, 255}, {255, 255, 255}}
	for i, bgr := range want {
		got := pixels[40+4*i : 40+4*i+3]
		if solid := pixels[40+4*i+3]; solid != 0xFF {
			t.Errorf("pixel %d is %d solid, want all of it", i, solid)
		}
		for c := range bgr {
			if d := int(got[c]) - int(bgr[c]); d < -1 || d > 1 {
				t.Errorf("pixel %d is %v, want %v", i, got, bgr)
				break
			}
		}
	}

	if _, err := decodePNG([]byte("<svg/>")); err == nil {
		t.Error("what is no PNG was read as one")
	}
	// One that says it is larger than the clipboard takes is not read at all.
	huge := append([]byte(nil), file.Bytes()...)
	binary.BigEndian.PutUint32(huge[16:], 30000)
	binary.BigEndian.PutUint32(huge[20:], 30000)
	if _, err := decodePNG(huge); err == nil {
		t.Error("a picture of 30000 by 30000 was read")
	}
}

func TestTheListOfFilesIsAsWindowsKeepsIt(t *testing.T) {
	paths := []string{`C:\Users\me\project\output\report.pdf`, `D:\项目\输出\图 1.png`}
	list := dropList(paths)

	if at := binary.LittleEndian.Uint32(list[0:]); at != 20 {
		t.Fatalf("the paths start at %d, the header is 20 bytes", at)
	}
	if !bytes.Equal(list[4:16], make([]byte, 12)) {
		t.Errorf("the point and the area are %v, want zeros", list[4:16])
	}
	if wide := binary.LittleEndian.Uint32(list[16:]); wide != 1 {
		t.Errorf("wide characters: %d", wide)
	}
	// Each path in UTF-16 with a zero after it, and one more zero at the end.
	units := make([]uint16, (len(list)-20)/2)
	for i := range units {
		units[i] = binary.LittleEndian.Uint16(list[20+2*i:])
	}
	var got []string
	start := 0
	for i, unit := range units {
		if unit != 0 {
			continue
		}
		if i == start {
			if i != len(units)-1 {
				t.Fatalf("an empty path at unit %d of %d", i, len(units))
			}
			break
		}
		got = append(got, string(utf16.Decode(units[start:i])))
		start = i + 1
	}
	if len(got) != len(paths) || got[0] != paths[0] || got[1] != paths[1] {
		t.Fatalf("the list reads %q, want %q", got, paths)
	}
	if (len(list)-20)%2 != 0 || units[len(units)-1] != 0 || units[len(units)-2] != 0 {
		t.Errorf("the list does not end in two zeros: % x", list[len(list)-6:])
	}
}
