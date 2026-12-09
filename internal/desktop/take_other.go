//go:build !windows

package desktop

import (
	"os"
	"path/filepath"
)

// downloadsFolder is the member's Downloads folder; "" when it cannot be found.
func downloadsFolder() string {
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, "Downloads")
	}
	return ""
}
