//go:build !windows

package browser

import "context"

// Only Windows has a browser engine Spark uses so far; a Mac's (WKWebView) is
// still to come.
func supported() bool { return false }

type noEngine struct{}

func newEngine(*Manager) engine { return noEngine{} }

func (noEngine) open(context.Context, *Tab) (view, error) { return nil, errUnsupported }

func (noEngine) shutdown() {}
