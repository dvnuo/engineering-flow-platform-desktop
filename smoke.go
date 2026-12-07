//go:build smoke

package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"engineering-flow-platform-spark/internal/chat"
	"engineering-flow-platform-spark/internal/hosttools"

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

// EfpApp runs `efp app` with args the way an assistant's sandbox runs it:
// through the request folder of the project at workspace, answered by the
// runner of that assistant's connection. It says what came of it.
func (s *Smoke) EfpApp(workspace string, args []string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	answer, err := hosttools.Call(ctx, filepath.Join(workspace, chat.FolderName), append([]string{"app"}, args...), "/workspace", nil)
	if err != nil {
		return "error: " + err.Error()
	}
	return fmt.Sprintf("exit %d\n%s%s", answer.Exit, answer.Out, answer.Err)
}

// Write puts text into a file, as an assistant writes the app it makes;
// "" when it did.
func (s *Smoke) Write(path, text string) string {
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		return err.Error()
	}
	return ""
}

func hooks(o *options.App) { hooksFrom(o, "EFP_DESKTOP_SMOKE_SCRIPT") }

// smokePick is the folder EFP_DESKTOP_SMOKE_PICK names, given in place of the
// member's pick in a folder dialog, which a script cannot answer.
func smokePick() string { return os.Getenv("EFP_DESKTOP_SMOKE_PICK") }

// windowHooks does the same for a window of one conversation, with the script
// named by EFP_DESKTOP_SMOKE_WINDOW_SCRIPT; without one, the window runs none.
func windowHooks(o *options.App) { hooksFrom(o, "EFP_DESKTOP_SMOKE_WINDOW_SCRIPT") }

func hooksFrom(o *options.App, env string) {
	script, err := os.ReadFile(os.Getenv(env))
	if err != nil {
		return
	}
	o.Bind = append(o.Bind, &Smoke{})
	o.OnDomReady = func(ctx context.Context) { runtime.WindowExecJS(ctx, string(script)) }
}
