//go:build !windows && !darwin

package hosttools

// The app ships for Windows and for a Mac. Elsewhere, which is where it is
// developed and tested, the file's own permissions are the protection.
func seal(data []byte) ([]byte, error) { return data, nil }

func unseal(data []byte) ([]byte, error) { return data, nil }
