//go:build !windows && !darwin

package clipboard

import "errors"

// CopyFiles is for Windows and a Mac.
func CopyFiles([]string) error {
	return errors.New("a file is not put on the clipboard on this system: show it in its folder instead")
}

// CopyPNG is for Windows and a Mac.
func CopyPNG([]byte) error {
	return errors.New("a picture is not put on the clipboard on this system: save a copy instead")
}

// Says is for a test of the built app, which runs on Windows.
func Says() string { return "not read on this system" }
