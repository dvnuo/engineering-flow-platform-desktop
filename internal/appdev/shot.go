package appdev

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"math"
	"time"

	"engineering-flow-platform-spark/internal/hosttools"
	"engineering-flow-platform-spark/internal/nativewin"
)

// Box is where the app's frame is on Spark's window, in the page's pixels.
type Box struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
	Scale  float64 `json:"scale"` // the window's pixels per page pixel
}

// Picture takes a picture of the window and keeps the part box covers, as PNG.
func Picture(box Box) ([]byte, image.Rectangle, error) {
	shot, err := nativewin.Capture()
	if err != nil {
		return nil, image.Rectangle{}, err
	}
	scale := box.Scale
	if scale <= 0 || math.IsNaN(scale) || scale > 8 {
		scale = 1
	}
	part := image.Rect(
		int(math.Round(box.X*scale)), int(math.Round(box.Y*scale)),
		int(math.Round((box.X+box.Width)*scale)), int(math.Round((box.Y+box.Height)*scale)),
	).Intersect(shot.Bounds())
	if part.Empty() {
		return nil, part, errors.New("the app is not on Spark's window")
	}
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, shot.SubImage(part)); err != nil {
		return nil, part, err
	}
	return buf.Bytes(), part, nil
}

// shot is efp app shot: a picture of the app as the page shows it, saved in
// the project.
func (t *Trial) shot(ctx context.Context, agent string, c hosttools.BuiltinCall, words []string) (string, error) {
	answer, err := t.ask(ctx, agent, "box", nil, 10*time.Second)
	if err != nil {
		return "", err
	}
	var box Box
	if err := json.Unmarshal(answer, &box); err != nil {
		return "", err
	}
	data, part, err := Picture(box)
	if err != nil {
		return "", err
	}
	name := ""
	if len(words) == 1 {
		name = words[0]
	}
	path, err := c.SaveShot(name, "app-", data)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s (%d×%d pixels). Read the file to look at it; a GitHub Copilot model sees no pictures, so on one run inspect-image on it instead.", path, part.Dx(), part.Dy()), nil
}
