//go:build !windows

package main

import (
	"errors"
	"image"
)

// captureWindow would take a picture of Spark's window. A Mac needs the
// member's leave to record the screen and code this build cannot try.
func captureWindow() (*image.RGBA, error) {
	return nil, errors.New("pictures of the app are not available on this system yet; efp app page shows it as text")
}
