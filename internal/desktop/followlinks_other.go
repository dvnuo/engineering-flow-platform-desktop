//go:build !windows

package desktop

import "path/filepath"

// followLinks is path with every link on the way to it followed.
func followLinks(path string) (string, error) {
	return filepath.EvalSymlinks(path)
}
