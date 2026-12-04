//go:build !smoke

package main

import "github.com/wailsapp/wails/v2/pkg/options"

// hooks adds nothing to a normal build; see smoke.go.
func hooks(*options.App) {}
