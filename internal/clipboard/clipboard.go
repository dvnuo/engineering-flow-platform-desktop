// Package clipboard puts on the system's clipboard what the page itself
// cannot: files, as the file manager copies them, to be pasted into a folder,
// a mail or a chat, and a picture where the page's engine does not let the
// page put one there. Text the page puts there itself.
package clipboard

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"unicode/utf16"
)

// maxPixels is the largest picture put on the clipboard: Windows keeps one
// there as plain pixels, four bytes each.
const maxPixels = 40 << 20

// decodePNG reads a PNG picture that is not too large for the clipboard.
func decodePNG(data []byte) (image.Image, error) {
	about, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, errors.New("that is not a PNG picture")
	}
	if about.Width <= 0 || about.Height <= 0 || about.Width*about.Height > maxPixels {
		return nil, fmt.Errorf("a picture of %d by %d is too large for the clipboard: save a copy instead", about.Width, about.Height)
	}
	picture, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, errors.New("that PNG picture cannot be read")
	}
	return picture, nil
}

// pixelsOf is a picture as Windows keeps one on the clipboard (a
// BITMAPINFOHEADER, then the rows from the bottom one up, each pixel blue,
// green, red and a fourth byte). What is see-through is put on white: most
// programs that read this form know no see-through, and the ones that read
// the fourth byte as how solid a pixel is are told that each is.
func pixelsOf(picture image.Image) []byte {
	const header = 40
	box := picture.Bounds()
	width, height := box.Dx(), box.Dy()
	out := make([]byte, header+width*height*4)
	binary.LittleEndian.PutUint32(out[0:], header)
	binary.LittleEndian.PutUint32(out[4:], uint32(width))
	binary.LittleEndian.PutUint32(out[8:], uint32(height)) // above zero: bottom row first
	binary.LittleEndian.PutUint16(out[12:], 1)             // planes
	binary.LittleEndian.PutUint16(out[14:], 32)            // bits a pixel
	binary.LittleEndian.PutUint32(out[20:], uint32(width*height*4))
	onWhite := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(onWhite, onWhite.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(onWhite, onWhite.Bounds(), picture, box.Min, draw.Over)
	at := header
	for y := height - 1; y >= 0; y-- {
		row := onWhite.Pix[y*onWhite.Stride : y*onWhite.Stride+width*4]
		for x := 0; x < len(row); x += 4 {
			out[at+0], out[at+1], out[at+2], out[at+3] = row[x+2], row[x+1], row[x], 0xFF
			at += 4
		}
	}
	return out
}

// dropList is the list of files as Windows keeps it on the clipboard (a
// DROPFILES header, then each path in UTF-16 with a zero after it, and one
// more zero at the end). It is here, not in the Windows file, so that every
// system's tests read it.
func dropList(paths []string) []byte {
	const header = 20
	out := make([]byte, header, header+len(paths)*128)
	binary.LittleEndian.PutUint32(out[0:], header) // where the paths start
	binary.LittleEndian.PutUint32(out[16:], 1)     // they are wide characters
	for _, path := range paths {
		for _, unit := range utf16.Encode([]rune(path)) {
			out = binary.LittleEndian.AppendUint16(out, unit)
		}
		out = append(out, 0, 0)
	}
	return append(out, 0, 0)
}
