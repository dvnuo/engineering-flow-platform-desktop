//go:build windows

package desktop

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// downloadsFolder is the member's Downloads folder, wherever they keep it; ""
// when it cannot be found.
func downloadsFolder() string {
	if folder, err := windows.KnownFolderPath(windows.FOLDERID_Downloads, 0); err == nil && folder != "" {
		return folder
	}
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, "Downloads")
	}
	return ""
}
