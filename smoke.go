//go:build smoke

package main

import (
	"context"
	"os"
	"sync"

	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// Smoke exists only in builds made with `-tags smoke`, which are for testing
// the built app end to end and are never shipped. The script named by
// EFP_DESKTOP_SMOKE_SCRIPT runs in the page once it has loaded, drives the
// interface as a user would, and reports through Report into the file named
// by EFP_DESKTOP_SMOKE_REPORT.
type Smoke struct{ mu sync.Mutex }

// Report appends one line to the report file.
func (s *Smoke) Report(line string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := os.OpenFile(os.Getenv("EFP_DESKTOP_SMOKE_REPORT"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString(line + "\n")
}

func hooks(o *options.App) {
	script, err := os.ReadFile(os.Getenv("EFP_DESKTOP_SMOKE_SCRIPT"))
	if err != nil {
		return
	}
	o.Bind = append(o.Bind, &Smoke{})
	o.OnDomReady = func(ctx context.Context) { runtime.WindowExecJS(ctx, string(script)) }
}
