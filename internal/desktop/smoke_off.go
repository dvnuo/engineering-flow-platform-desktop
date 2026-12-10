//go:build !smoke

package desktop

import "github.com/wailsapp/wails/v2/pkg/options"

// hooks and windowHooks add nothing to a normal build; see smoke.go.
func hooks(*options.App)       {}
func windowHooks(*options.App) {}
func smokePick() string        { return "" }
func smokeSave() string        { return "" }
func smokeNoticed(_, _ string) {}
func smokeClosing() bool       { return false }
