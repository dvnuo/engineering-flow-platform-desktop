package devices

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"sync"
	"time"
)

// Demo is the demo mode's phone: a few screenshots to begin with, one more
// "taken on the phone" every little while (up to demoMost), and a picture of
// a made-up screen when a screenshot is asked for.
type Demo struct {
	Now func() time.Time // time.Now when nil

	mu     sync.Mutex
	files  []demoFile
	seeded bool
	made   int // pictures made so far, for their look
	last   time.Time
}

type demoFile struct {
	Media
	data []byte
}

const (
	demoSerial = "demo-phone"
	demoFirst  = 4
	demoMost   = 12
	demoEvery  = 20 * time.Second
	demoFolder = "/sdcard/DCIM/Screenshots"
)

func (d *Demo) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

func (d *Demo) Phones(context.Context) ([]Phone, error) {
	return []Phone{{Serial: demoSerial, Model: "Demo phone", State: "device"}}, nil
}

// takeLocked makes one more screenshot on the phone, taken at at.
func (d *Demo) takeLocked(at time.Time) {
	d.made++
	data := demoPicture(d.made)
	name := fmt.Sprintf("Screenshot_%s_%02d.png", at.Format("20060102-150405"), d.made)
	d.files = append(d.files, demoFile{Media: Media{
		Path: demoFolder + "/" + name, Name: name, Size: int64(len(data)), Modified: at.UTC().Truncate(time.Second), Kind: "picture",
	}, data: data})
	d.last = at
}

func (d *Demo) Media(_ context.Context, serial string) ([]Media, error) {
	if serial != demoSerial {
		return nil, ErrNoPhone
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	now := d.now()
	if !d.seeded {
		d.seeded = true
		for i := demoFirst; i > 0; i-- {
			d.takeLocked(now.Add(-time.Duration(i) * time.Minute))
		}
		d.last = now
	} else if now.Sub(d.last) >= demoEvery && len(d.files) < demoMost {
		d.takeLocked(now)
	}
	list := make([]Media, 0, len(d.files))
	for _, f := range d.files {
		list = append(list, f.Media)
	}
	newestFirst(list)
	return list, nil
}

func (d *Demo) Copy(_ context.Context, serial, file string, to io.Writer) error {
	if serial != demoSerial {
		return ErrNoPhone
	}
	d.mu.Lock()
	var data []byte
	for _, f := range d.files {
		if f.Path == file {
			data = f.data
		}
	}
	d.mu.Unlock()
	if data == nil {
		return ErrNotMedia
	}
	_, err := to.Write(data)
	return err
}

func (d *Demo) Remove(_ context.Context, serial string, files []string) error {
	if serial != demoSerial {
		return ErrNoPhone
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	gone := map[string]bool{}
	for _, f := range files {
		gone[f] = true
	}
	kept := d.files[:0]
	for _, f := range d.files {
		if !gone[f.Path] {
			kept = append(kept, f)
		}
	}
	d.files = kept
	d.last = d.now()
	return nil
}

func (d *Demo) Screenshot(_ context.Context, serial string, to io.Writer) error {
	if serial != demoSerial {
		return ErrNoPhone
	}
	d.mu.Lock()
	d.made++
	n := d.made
	d.mu.Unlock()
	_, err := to.Write(demoPicture(n))
	return err
}

// demoPicture is a phone's screen, made up: a status bar, a coloured header,
// n cards and a button, so that each picture looks a little different.
func demoPicture(n int) []byte {
	const w, h = 540, 1170
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	fill := func(x0, y0, x1, y1 int, c color.RGBA) {
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				img.SetRGBA(x, y, c)
			}
		}
	}
	hues := []color.RGBA{{0x2f, 0x6f, 0xeb, 0xff}, {0x1f, 0x9d, 0x74, 0xff}, {0xe0, 0x7a, 0x1f, 0xff}, {0x8e, 0x4b, 0xd6, 0xff}, {0xd6, 0x3b, 0x4b, 0xff}}
	accent := hues[(n-1)%len(hues)]
	fill(0, 0, w, h, color.RGBA{0xf7, 0xf7, 0xf8, 0xff})
	fill(0, 0, w, 44, color.RGBA{0x1d, 0x1d, 0x1f, 0xff})
	fill(0, 44, w, 180, accent)
	fill(32, 96, 32+40*((n-1)%6+3), 120, color.RGBA{0xff, 0xff, 0xff, 0xff})
	for i := 0; i < (n-1)%4+2; i++ {
		y := 220 + i*170
		fill(24, y, w-24, y+140, color.RGBA{0xff, 0xff, 0xff, 0xff})
		fill(48, y+28, 48+180+i*40, y+48, color.RGBA{0x3a, 0x3a, 0x3c, 0xff})
		fill(48, y+68, w-80, y+84, color.RGBA{0xc7, 0xc7, 0xcc, 0xff})
		fill(48, y+96, w-160, y+112, color.RGBA{0xc7, 0xc7, 0xcc, 0xff})
	}
	fill(24, h-140, w-24, h-72, accent)
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}
