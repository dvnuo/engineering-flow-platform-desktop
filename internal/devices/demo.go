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

// Demo is the demo mode's phones, one of each kind: a few screenshots to
// begin with, one more "taken on the phone" every little while (up to
// demoMost), every third of them the phone's home screen, as a tester takes
// one between cases; and a picture of a made-up screen when a screenshot is
// asked for (of the phones that allow one).
type Demo struct {
	Now func() time.Time // time.Now when nil

	mu     sync.Mutex
	phones map[string]*demoPhone
	made   int // pictures made so far, for their look
}

type demoPhone struct {
	Phone
	folder string
	name   func(at time.Time, n int) string
	files  []demoFile
	seeded bool
	taken  int // pictures taken on it, every third the home screen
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

// demoKinds are the demo's phones, in the order they are listed.
var demoKinds = []demoPhone{
	{
		Phone:  Phone{Serial: demoSerial, Model: "Demo phone", State: "device", Platform: Android, CanScreenshot: true, CanRemove: true},
		folder: demoFolder,
		name:   func(at time.Time, n int) string { return fmt.Sprintf("Screenshot_%s_%02d.png", at.Format("20060102-150405"), n) },
	},
	{
		Phone:  Phone{Serial: "demo-harmony", Model: "Demo HarmonyOS phone", State: "device", Platform: Harmony, CanScreenshot: true, CanRemove: true},
		folder: "/mnt/data/100/media_fuse/Photo/Screenshots",
		name:   func(at time.Time, n int) string { return fmt.Sprintf("Screenshot_%s_%02d.png", at.Format("20060102_150405"), n) },
	},
	{
		Phone:  Phone{Serial: "demo-iphone", Model: "Demo iPhone", State: "device", Platform: IPhone},
		folder: "/DCIM/100APPLE",
		name:   func(_ time.Time, n int) string { return fmt.Sprintf("IMG_%04d.PNG", 100+n) },
	},
}

func (d *Demo) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

// phoneLocked is one of the demo's phones, or nil.
func (d *Demo) phoneLocked(serial string) *demoPhone {
	if d.phones == nil {
		d.phones = map[string]*demoPhone{}
		for _, k := range demoKinds {
			p := k
			d.phones[k.Serial] = &p
		}
	}
	return d.phones[serial]
}

func (d *Demo) Phones(context.Context) ([]Phone, error) {
	list := make([]Phone, 0, len(demoKinds))
	for _, k := range demoKinds {
		list = append(list, k.Phone)
	}
	return list, nil
}

// takeLocked makes one more screenshot on the phone, taken at at: every
// third, from the first, is its home screen.
func (d *Demo) takeLocked(p *demoPhone, at time.Time) {
	d.made++
	p.taken++
	data := demoPicture(d.made)
	if p.taken%3 == 1 {
		data = demoHome(p.taken)
	}
	name := p.name(at, p.taken)
	p.files = append(p.files, demoFile{Media: Media{
		Path: p.folder + "/" + name, Name: name, Size: int64(len(data)), Modified: at.UTC().Truncate(time.Second), Kind: "picture",
	}, data: data})
	p.last = at
}

func (d *Demo) Media(_ context.Context, serial string) ([]Media, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	p := d.phoneLocked(serial)
	if p == nil {
		return nil, ErrNoPhone
	}
	now := d.now()
	if !p.seeded {
		p.seeded = true
		for i := demoFirst; i > 0; i-- {
			d.takeLocked(p, now.Add(-time.Duration(i)*time.Minute))
		}
		p.last = now
	} else if now.Sub(p.last) >= demoEvery && len(p.files) < demoMost {
		d.takeLocked(p, now)
	}
	list := make([]Media, 0, len(p.files))
	for _, f := range p.files {
		list = append(list, f.Media)
	}
	newestFirst(list)
	return list, nil
}

func (d *Demo) Copy(_ context.Context, serial, file string, to io.Writer) error {
	d.mu.Lock()
	p := d.phoneLocked(serial)
	var data []byte
	if p != nil {
		for _, f := range p.files {
			if f.Path == file {
				data = f.data
			}
		}
	}
	d.mu.Unlock()
	if p == nil {
		return ErrNoPhone
	}
	if data == nil {
		return ErrNotMedia
	}
	_, err := to.Write(data)
	return err
}

func (d *Demo) Remove(_ context.Context, serial string, files []string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	p := d.phoneLocked(serial)
	if p == nil {
		return ErrNoPhone
	}
	if !p.CanRemove {
		return ErrCannotRemove
	}
	gone := map[string]bool{}
	for _, f := range files {
		gone[f] = true
	}
	kept := p.files[:0]
	for _, f := range p.files {
		if !gone[f.Path] {
			kept = append(kept, f)
		}
	}
	p.files = kept
	p.last = d.now()
	return nil
}

func (d *Demo) Screenshot(_ context.Context, serial string, to io.Writer) error {
	d.mu.Lock()
	p := d.phoneLocked(serial)
	d.made++
	n := d.made
	d.mu.Unlock()
	if p == nil {
		return ErrNoPhone
	}
	if !p.CanScreenshot {
		return ErrCannotShoot
	}
	_, err := to.Write(demoPicture(n))
	return err
}

// demoHome is the phone's home screen, made up: a wallpaper, a clock, rows of
// app icons and a dock; n moves the clock a little, as the time does.
func demoHome(n int) []byte {
	const w, h = 540, 1170
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		c := color.RGBA{uint8(0x24 + y*0x30/h), uint8(0x3b + y*0x40/h), uint8(0x7a + y*0x50/h), 0xff}
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	fill := func(x0, y0, x1, y1 int, c color.RGBA) {
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				img.SetRGBA(x, y, c)
			}
		}
	}
	white := color.RGBA{0xff, 0xff, 0xff, 0xff}
	fill(150, 120, 150+220+(n%3)*8, 190, white)
	fill(190, 210, 350, 230, color.RGBA{0xdd, 0xe4, 0xf2, 0xff})
	icons := []color.RGBA{{0xff, 0x9f, 0x0a, 0xff}, {0x30, 0xd1, 0x58, 0xff}, {0x0a, 0x84, 0xff, 0xff}, {0xff, 0x37, 0x5f, 0xff}, {0xbf, 0x5a, 0xf2, 0xff}}
	for row := 0; row < 4; row++ {
		for col := 0; col < 4; col++ {
			x, y := 40+col*125, 330+row*150
			fill(x, y, x+86, y+86, icons[(row*4+col)%len(icons)])
			fill(x+8, y+100, x+78, y+110, color.RGBA{0xe8, 0xec, 0xf5, 0xff})
		}
	}
	fill(20, h-170, w-20, h-40, color.RGBA{0x7d, 0x92, 0xc4, 0xff})
	for col := 0; col < 4; col++ {
		x := 46 + col*125
		fill(x, h-150, x+86, h-64, icons[(col+2)%len(icons)])
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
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
