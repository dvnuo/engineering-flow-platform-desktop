//go:build !windows

package attach

import "path/filepath"

// FollowLinks is path with every link on the way to it followed.
func FollowLinks(path string) (string, error) {
	return filepath.EvalSymlinks(path)
}
