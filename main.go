// Spark: a window on OpenCode agents that run in Lorica sandboxes.
package main

import (
	"embed"
	"fmt"
	"net/http"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	"github.com/wailsapp/wails/v2/pkg/runtime"

	"engineering-flow-platform-spark/internal/mocklor"
	"engineering-flow-platform-spark/internal/mocktool"
	"engineering-flow-platform-spark/internal/platform"
	"engineering-flow-platform-spark/internal/selfupdate"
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
		fmt.Fprintln(os.Stderr, "Spark:", err)
		os.Exit(1)
	}
	// What shows before the page has drawn: the page's own background.
	background := &options.RGBA{R: 255, G: 255, B: 255, A: 255}
	if app.main.Settings().Theme == "dark" {
		background = &options.RGBA{R: 25, G: 25, B: 25, A: 255}
	}
	opts := &options.App{
		Title:     "Spark",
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
		AssetServer: &assetserver.Options{Assets: assets, Middleware: framePolicy(app)},
		OnStartup:   app.startup,
		OnShutdown:  app.shutdown,
		Bind:        []interface{}{app},
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: "engineering-flow-platform-spark-7c1f5a0e",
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
		fmt.Fprintln(os.Stderr, "Spark:", err)
		os.Exit(1)
	}
}

// framePolicy lets Spark's own page hold frames of Spark apps and of the
// preview panel only, served by the apps' own server (internal/apps).
func framePolicy(app *App) assetserver.Middleware {
	frames := ""
	if h, err := app.appsHost(); err == nil {
		frames = h.server.Origin()
	}
	return framesFrom(frames)
}

// framesFrom lets a page hold frames from that origin only, none when it is
// empty: a frame cannot be led to another address, not by a link in a PDF it
// shows either.
func framesFrom(origin string) assetserver.Middleware {
	if origin == "" {
		origin = "'none'"
	}
	policy := "frame-src " + origin + "; frame-ancestors 'none'"
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Security-Policy", policy)
			next.ServeHTTP(w, r)
		})
	}
}
