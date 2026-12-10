//go:build smoke

package desktop

import (
	"context"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"engineering-flow-platform-spark/internal/chat"
	"engineering-flow-platform-spark/internal/clipboard"
	"engineering-flow-platform-spark/internal/hosttools"
	"engineering-flow-platform-spark/internal/nativewin"

	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// Smoke exists only in builds made with `-tags smoke`, which are for testing
// the built app end to end and are never shipped. The script named by
// EFP_DESKTOP_SMOKE_SCRIPT runs in the page once it has loaded, drives the
// interface as a user would, and reports through Report into the file named
// by EFP_DESKTOP_SMOKE_REPORT.
type Smoke struct{}

// reporting keeps the lines of the report whole, from the page and from Go.
var reporting sync.Mutex

// scriptDone is set when the script reported DONE: the runner (run.ps1) then
// closes the window and quits Spark from its icon, and closing asks nothing.
var scriptDone atomic.Bool

// smokeClosing says that closing the window is the runner's, after the script.
func smokeClosing() bool { return scriptDone.Load() }

// Report appends one line to the report file.
func (s *Smoke) Report(line string) {
	if line == "DONE" {
		scriptDone.Store(true)
	}
	reporting.Lock()
	defer reporting.Unlock()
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

// Run runs a command of the assistant's sandbox, a tool or `efp`'s, the way
// the sandbox runs it, and says what came of it.
func (s *Smoke) Run(workspace string, argv []string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	answer, err := hosttools.Call(ctx, filepath.Join(workspace, chat.FolderName), argv, "/workspace", nil)
	if err != nil {
		return "error: " + err.Error()
	}
	return fmt.Sprintf("exit %d\n%s%s", answer.Exit, answer.Out, answer.Err)
}

// EfpBrowser runs `efp browser` with args as an assistant's sandbox runs it.
func (s *Smoke) EfpBrowser(workspace string, args []string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	answer, err := hosttools.Call(ctx, filepath.Join(workspace, chat.FolderName), append([]string{"browser"}, args...), "/workspace", nil)
	if err != nil {
		return "error: " + err.Error()
	}
	return fmt.Sprintf("exit %d\n%s%s", answer.Exit, answer.Out, answer.Err)
}

// ServePage serves a page on this computer for the browser to open, at the
// address it returns; what a form sends there is shown on the next page.
func (s *Smoke) ServePage(page string) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "error: " + err.Error()
	}
	go func() {
		_ = http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			if r.URL.Path == "/sent" {
				fmt.Fprintf(w, "<!doctype html><title>Sent</title><h1>Sent</h1><p>%s</p>", html.EscapeString(r.URL.Query().Get("body")))
				return
			}
			fmt.Fprint(w, page)
		}))
	}()
	return "http://" + l.Addr().String() + "/"
}

// Write puts text into a file, as an assistant writes the app it makes;
// "" when it did.
func (s *Smoke) Write(path, text string) string {
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		return err.Error()
	}
	return ""
}

// WebDriverPost sends a WebDriver call to the address the Mobile tab gives
// its Inspector (Spark's loopback server), as the Inspector sends a tap: a
// script cannot reach into the Inspector's frame, which is of another origin.
// It says the status and the start of the answer.
func (s *Smoke) WebDriverPost(address, body string) string {
	u, err := url.Parse(address)
	if err != nil || u.Hostname() != "127.0.0.1" {
		return "error: not an address of this computer's loopback server"
	}
	client := &http.Client{Timeout: time.Minute, Transport: &http.Transport{Proxy: nil}}
	resp, err := client.Post(address, "application/json", strings.NewReader(body))
	if err != nil {
		return "error: " + err.Error()
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
	return fmt.Sprintf("%d %s", resp.StatusCode, data)
}

// smokeNoticed puts each system notification Spark sends in the report, as
// "NOTICE title | body": a script cannot read the system's notifications.
func smokeNoticed(title, body string) {
	line := title + " | " + body
	reporting.Lock()
	noticed = append(noticed, line)
	reporting.Unlock()
	(&Smoke{}).Report("NOTICE " + line)
}

var noticed []string // the notifications sent, as "title | body" (under reporting)

// Noticed lists the notifications Spark sent so far, as "title | body".
func (s *Smoke) Noticed() []string {
	reporting.Lock()
	defer reporting.Unlock()
	return append([]string{}, noticed...)
}

// WindowShown says whether Spark's window is shown, and its icon is in the
// notification area: "window=true tray=false".
func (s *Smoke) WindowShown() string {
	return fmt.Sprintf("window=%v tray=%v", nativewin.Shown(), nativewin.TrayShown())
}

// Clipboard tells what is on the clipboard after the page or Spark copied
// something: a script cannot read it.
func (s *Smoke) Clipboard() string { return clipboard.Says() }

// FileSize is the size of a file on this computer, such as a copy Spark
// saved; -1 when it is not there.
func (s *Smoke) FileSize(path string) int64 {
	st, err := os.Stat(path)
	if err != nil {
		return -1
	}
	return st.Size()
}

// smokeSave is the folder EFP_DESKTOP_SMOKE_SAVE names: a file saved goes
// there under the name suggested, in place of the member's answer to a save
// dialog, which a script cannot give.
func smokeSave() string { return os.Getenv("EFP_DESKTOP_SMOKE_SAVE") }

// TrayMark is what Spark's icon in the notification area says waits for the
// member; "" with no mark on it.
func (s *Smoke) TrayMark() string { return nativewin.TrayMark() }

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
