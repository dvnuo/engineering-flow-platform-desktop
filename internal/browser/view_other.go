//go:build !windows && !darwin

package browser

import "context"

// Only Windows (WebView2) and a Mac (WKWebView) have a browser engine Spark uses.
func supported() bool { return false }

type noEngine struct{}

func newEngine(*Manager) engine { return noEngine{} }

func (noEngine) open(context.Context, *Tab) (view, error) { return nil, errUnsupported }

func (noEngine) shutdown() {}
