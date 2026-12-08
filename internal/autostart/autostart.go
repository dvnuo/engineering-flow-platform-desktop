// Package autostart starts Spark when the member signs in to the computer, so
// that schedules run without their opening it: on Windows a value under the
// member's Run key, on a Mac a LaunchAgent of the member's. Either starts
// Spark with Flag, which goes straight to the background.
package autostart

import "os"

// Flag is what Spark is started with at sign-in.
const Flag = "--background"

// Supported says whether this computer can start Spark at sign-in.
func Supported() bool { return supported }

// Set starts Spark at sign-in from where it is now, or no longer.
func Set(on bool) error {
	if !on {
		return remove()
	}
	program, err := os.Executable()
	if err != nil {
		return err
	}
	return add(program)
}

// Started says whether this run of Spark was started at sign-in.
func Started(args []string) bool {
	for _, arg := range args {
		if arg == Flag {
			return true
		}
	}
	return false
}
