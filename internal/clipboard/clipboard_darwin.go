//go:build darwin

package clipboard

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// CopyFiles puts a file on the clipboard as the Finder does. The system's
// own script runner does it, with the path as an argument, so nothing in a
// file's name is read as script. One file: a script's clipboard takes one.
func CopyFiles(paths []string) error {
	if len(paths) == 0 {
		return errors.New("no file to copy")
	}
	out, err := exec.Command("/usr/bin/osascript",
		"-e", "on run argv",
		"-e", "set the clipboard to (POSIX file (item 1 of argv))",
		"-e", "end run",
		paths[0],
	).CombinedOutput()
	if err != nil {
		return fmt.Errorf("the file could not be put on the clipboard: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

// CopyPNG puts a PNG picture on the clipboard, through a file the system's
// script runner reads as a picture: a script is given no bytes.
func CopyPNG(data []byte) error {
	if _, err := decodePNG(data); err != nil {
		return err
	}
	file, err := os.CreateTemp("", "spark-picture-*.png")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err := file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	out, err := exec.Command("/usr/bin/osascript",
		"-e", `use framework "AppKit"`,
		"-e", "on run argv",
		"-e", "set board to current application's NSPasteboard's generalPasteboard()",
		"-e", "set picture to current application's NSImage's alloc()'s initWithContentsOfFile:(item 1 of argv)",
		"-e", `if picture is missing value then error "not a picture"`,
		"-e", "board's clearContents()",
		"-e", "board's writeObjects:{picture}",
		"-e", "end run",
		file.Name(),
	).CombinedOutput()
	if err != nil {
		return fmt.Errorf("the picture could not be put on the clipboard: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

// Says is for a test of the built app, which runs on Windows.
func Says() string { return "not read on a Mac" }
