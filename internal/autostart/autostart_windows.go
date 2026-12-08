package autostart

import (
	"errors"
	"path/filepath"

	"golang.org/x/sys/windows/registry"
)

const supported = true

// The member's own Run key: what Windows starts when they sign in.
const (
	runKey    = `Software\Microsoft\Windows\CurrentVersion\Run`
	valueName = "Spark"
)

func add(program string) error {
	if real, err := filepath.EvalSymlinks(program); err == nil {
		program = real
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue(valueName, `"`+program+`" `+Flag)
}

func remove() error {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer k.Close()
	if err := k.DeleteValue(valueName); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	return nil
}
