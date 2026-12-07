//go:build !windows && !darwin

package computer

func keepAwake(string) func() { return func() {} }
