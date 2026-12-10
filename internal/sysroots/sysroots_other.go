//go:build !windows && !darwin

package sysroots

// read finds nothing: Spark runs on Windows and on a Mac.
func read() [][]byte { return nil }
