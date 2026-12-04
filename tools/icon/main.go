// Command icon draws build/appicon.png, the large app icon, from the same
// geometry and colours as the brand mark in brand/EFP-Mono.svg: a white tile
// with a hairline edge, and in dark ink one node that flows into two. The
// Windows icon is not drawn here: it is the brand's own file,
// brand/EFP-Mono.ico, copied to build/windows/icon.ico.
// Run it from the project root: go run ./tools/icon
package main

import (
	"image"
	"image/color"
	"image/png"
	"log"
	"math"
	"os"
)

const (
	size  = 1024
	scale = size / 256.0 // the mark is designed on a 256x256 grid
)

type point struct{ x, y float64 }

// The two branches, as in the SVG: cubic curves from the left node to each of
// the right ones, flattened into short straight pieces.
var branches = [][]point{
	curve(point{49, 128}, point{153, 128}, point{106, 71}, point{207, 71}),
	curve(point{49, 128}, point{153, 128}, point{106, 185}, point{207, 185}),
}

var nodes = []point{{49, 128}, {207, 71}, {207, 185}}

func curve(a, b, c, d point) []point {
	const pieces = 96
	pts := make([]point, 0, pieces+1)
	for i := 0; i <= pieces; i++ {
		t := float64(i) / pieces
		u := 1 - t
		pts = append(pts, point{
			u*u*u*a.x + 3*u*u*t*b.x + 3*u*t*t*c.x + t*t*t*d.x,
			u*u*u*a.y + 3*u*u*t*b.y + 3*u*t*t*c.y + t*t*t*d.y,
		})
	}
	return pts
}

// segment is the distance from p to the line segment a-b.
func segment(p, a, b point) float64 {
	abx, aby := b.x-a.x, b.y-a.y
	t := ((p.x-a.x)*abx + (p.y-a.y)*aby) / (abx*abx + aby*aby)
	t = math.Max(0, math.Min(1, t))
	return math.Hypot(p.x-(a.x+t*abx), p.y-(a.y+t*aby))
}

// mark is how far p is outside the mark; negative inside. The branches are
// 24 wide with round ends, the nodes have a radius of 23.
func mark(p point) float64 {
	d := math.Inf(1)
	for _, n := range nodes {
		d = math.Min(d, math.Hypot(p.x-n.x, p.y-n.y)-23)
	}
	for _, pts := range branches {
		for i := 1; i < len(pts); i++ {
			d = math.Min(d, segment(p, pts[i-1], pts[i])-12)
		}
	}
	return d
}

// tile is how far p is outside the rounded square; negative inside.
func tile(p point) float64 {
	const half, r = 128.0, 62.0
	qx := math.Abs(p.x-half) - (half - r)
	qy := math.Abs(p.y-half) - (half - r)
	return math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) + math.Min(math.Max(qx, qy), 0) - r
}

// cover turns a distance into how much of a pixel the shape covers.
func cover(d float64) float64 { return math.Max(0, math.Min(1, 0.5-d*scale)) }

// along is where p falls on the gradient both fills share: from the top left
// corner towards (0.39, 1) of the square.
func along(p point) float64 {
	const vx, vy = 0.39 * 256, 256.0
	return math.Max(0, math.Min(1, (p.x*vx+p.y*vy)/(vx*vx+vy*vy)))
}

func blend(a, b color.NRGBA, t float64) [3]float64 {
	return [3]float64{
		float64(a.R) + (float64(b.R)-float64(a.R))*t,
		float64(a.G) + (float64(b.G)-float64(a.G))*t,
		float64(a.B) + (float64(b.B)-float64(a.B))*t,
	}
}

func main() {
	paper := [2]color.NRGBA{{0xFF, 0xFF, 0xFF, 255}, {0xF0, 0xF0, 0xF0, 255}}
	ink := [2]color.NRGBA{{0x26, 0x26, 0x26, 255}, {0x17, 0x17, 0x17, 255}}
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			p := point{(float64(x) + 0.5) / scale, (float64(y) + 0.5) / scale}
			edge := tile(p)
			inside := cover(edge)
			if inside == 0 {
				continue
			}
			t := along(p)
			back, front := blend(paper[0], paper[1], t), blend(ink[0], ink[1], t)
			// The hairline: black at 11%, the outermost 1.2 of the tile.
			rim := 1 - 0.11*(1-cover(edge+1.2))
			back = [3]float64{back[0] * rim, back[1] * rim, back[2] * rim}
			m := cover(mark(p))
			img.SetNRGBA(x, y, color.NRGBA{
				uint8(math.Round(back[0] + (front[0]-back[0])*m)),
				uint8(math.Round(back[1] + (front[1]-back[1])*m)),
				uint8(math.Round(back[2] + (front[2]-back[2])*m)),
				uint8(math.Round(255 * inside)),
			})
		}
	}
	out, err := os.Create("build/appicon.png")
	if err != nil {
		log.Fatal(err)
	}
	defer out.Close()
	if err := png.Encode(out, img); err != nil {
		log.Fatal(err)
	}
}
