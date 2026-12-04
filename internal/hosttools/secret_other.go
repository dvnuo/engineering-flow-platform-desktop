//go:build !windows

package hosttools

// The app ships for Windows only. Elsewhere, which is where it is developed,
// the file's own permissions are the protection.
func seal(data []byte) ([]byte, error) { return data, nil }

func unseal(data []byte) ([]byte, error) { return data, nil }
