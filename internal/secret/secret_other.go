//go:build !windows && !darwin

package secret

// The app ships for Windows and for a Mac. Elsewhere, which is where it is
// developed and tested, the file's own permissions are the protection.

// Seal returns data as it is.
func Seal(data []byte) ([]byte, error) { return data, nil }

// Unseal returns data as it is.
func Unseal(data []byte) ([]byte, error) { return data, nil }
