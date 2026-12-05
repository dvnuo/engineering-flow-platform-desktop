// EFP Desktop: a window on OpenCode agents that run in Lorica sandboxes.
package main

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	"github.com/wailsapp/wails/v2/pkg/runtime"

	"engineering-flow-platform-desktop/internal/mocklor"
	"engineering-flow-platform-desktop/internal/mocktool"
	"engineering-flow-platform-desktop/internal/platform"
	"engineering-flow-platform-desktop/internal/selfupdate"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	// Asked which version it is, the app answers and ends: a build that was
	// just downloaded is asked before it replaces the running one. Started by
	// the build it replaces, it goes on once that one has ended, since only
	// one copy of the app runs at a time (update.go).
	if selfupdate.Entry(os.Args[1:], Version, os.Stdout) {
		return
	}
	// The demo mode runs this same executable in place of the tools and of lor.
	if name := os.Getenv(mockToolEnv); name != "" {
		os.Exit(mocktool.Main(name, os.Args[1:], os.Stdout, os.Stderr))
	}
	if os.Getenv(mockEnv) == "1" {
		os.Exit(mocklor.Main(os.Args[1:], os.Stdout, os.Stderr))
	}
	// A window of one conversation is this same program again, started by
	// the main window (bridge.go).
	if spec := os.Getenv(windowEnv); spec != "" {
		_ = os.Unsetenv(windowEnv)
		os.Exit(runWindow(spec))
	}

	// A Mac starts an app from the Dock with the system's own folders on its
	// PATH and no others: lor, and what the tools start, are looked for where
	// a terminal would find them.
	onWindows := platform.IsWindows(platform.Name())
	if platform.IsMac(platform.Name()) {
		home, _ := os.UserHomeDir()
		_ = os.Setenv("PATH", platform.SearchPath(os.Getenv("PATH"), home))
	}

	app, err := NewApp()
	if err != nil {
		fmt.Fprintln(os.Stderr, "EFP Desktop:", err)
		os.Exit(1)
	}
	// What shows before the page has drawn: the page's own background.
	background := &options.RGBA{R: 255, G: 255, B: 255, A: 255}
	if app.main.Settings().Theme == "dark" {
		background = &options.RGBA{R: 25, G: 25, B: 25, A: 255}
	}
	opts := &options.App{
		Title:     "EFP Desktop",
		Width:     1280,
		Height:    840,
		MinWidth:  880,
		MinHeight: 560,
		// No title bar from Windows: the page's top row is the title bar, with
		// its own minimise, maximise and close buttons (frontend, Window.tsx).
		// A Mac keeps its own title bar and its three buttons, and the page
		// draws none.
		Frameless:        onWindows,
		BackgroundColour: background,
		// Files dropped on the window are attached to the message being written:
		// the page hears of their paths (App.tsx).
		DragAndDrop: &options.DragAndDrop{EnableFileDrop: true},
		AssetServer: &assetserver.Options{Assets: assets},
		OnStartup:   app.startup,
		OnShutdown:  app.shutdown,
		Bind:        []interface{}{app},
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: "engineering-flow-platform-desktop-7c1f5a0e",
			OnSecondInstanceLaunch: func(options.SecondInstanceData) {
				if app.ctx != nil {
					runtime.WindowUnminimise(app.ctx)
					runtime.WindowShow(app.ctx)
				}
			},
		},
		Windows: &windows.Options{
			WebviewUserDataPath: filepath.Join(app.main.Dir(), "webview"),
			Theme:               windows.SystemDefault,
		},
		Mac: &mac.Options{TitleBar: mac.TitleBarDefault()},
	}
	hooks(opts)
	if err := wails.Run(opts); err != nil {
		fmt.Fprintln(os.Stderr, "EFP Desktop:", err)
		os.Exit(1)
	}
}
