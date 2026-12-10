//go:build !windows && !darwin

package sysroots

import "context"

// read finds nothing: Spark runs on Windows and on a Mac.
func read(context.Context) [][]byte { return nil }
