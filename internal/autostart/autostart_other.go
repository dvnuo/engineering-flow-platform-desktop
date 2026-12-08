//go:build !windows && !darwin

package autostart

import "errors"

const supported = false

func add(string) error { return errors.New("Spark cannot start at sign-in on this computer") }

func remove() error { return nil }
