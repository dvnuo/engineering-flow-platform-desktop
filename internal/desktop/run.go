package desktop

import (
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/options/windows"

	"engineering-flow-platform-spark/internal/autostart"
	"engineering-flow-platform-spark/internal/bridge"
	"engineering-flow-platform-spark/internal/demo/mocklor"
	"engineering-flow-platform-spark/internal/demo/mocktool"
	"engineering-flow-platform-spark/internal/platform"
	"engineering-flow-platform-spark/internal/selfupdate"
)

// Build is what the program's main package hands over: what is fixed when
// the program is built.
type Build struct {
	// Page is the built page (frontend/dist).
	Page fs.FS
	// PortalURL is the Portal the pipeline named; may be empty.
	PortalURL string
	// MainModel is the model the pipeline named for a main assistant: empty
	// for the one every build names (DefaultMainModel), "none" for none.
	MainModel string
}

// assets is the built page, for the main window and a conversation's own.
var assets fs.FS

// Main runs the program and says what it ends with. The same executable is
// the main window, a window of one conversation, and in the demo mode the
// stand-in for lor and for the tools.
func Main(b Build) int {
	assets = b.Page
	PortalURL = b.PortalURL
	MainModel = namedMainModel(b.MainModel)
	// Asked which version it is, the app answers and ends: a build that was
	// just downloaded is asked before it replaces the running one. Started by
	// the build it replaces, it goes on once that one has ended, since only
	// one copy of the app runs at a time (update.go).
	if selfupdate.Entry(os.Args[1:], Version, os.Stdout) {
		return 0
	}
	// The demo mode runs this same executable in place of the tools and of lor.
	if name := os.Getenv(mockToolEnv); name != "" {
		return mocktool.Main(name, os.Args[1:], os.Stdout, os.Stderr)
	}
	if os.Getenv(mockEnv) == "1" {
		return mocklor.Main(os.Args[1:], os.Stdout, os.Stderr)
	}
	if len(os.Args) > 1 && os.Args[1] == mockAppiumArg {
		return mocktool.Appium(os.Args[2:], os.Stdout, os.Stderr)
	}
	// A window of one conversation is this same program again, started by
	// the main window (window.go, internal/bridge).
	if spec := os.Getenv(bridge.Env); spec != "" {
		_ = os.Unsetenv(bridge.Env)
		return runWindow(spec)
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
		return 1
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
			// Started again: the window comes forward, from the background too;
			// not when that start was the one at sign-in.
			OnSecondInstanceLaunch: func(second options.SecondInstanceData) {
				if !autostart.Started(second.Args) {
					app.openWindow()
				}
			},
		},
		Windows: &windows.Options{
			WebviewUserDataPath: filepath.Join(app.main.Dir(), "webview"),
			Theme:               windows.SystemDefault,
		},
		Mac: &mac.Options{TitleBar: mac.TitleBarDefault()},
	}
	if onWindows {
		// Closing asks whether Spark goes on in the notification area or
		// ends, or does what the member chose (background.go).
		opts.OnBeforeClose = app.beforeClose
	} else {
		// The red button hides Spark, as a Mac app does; the Dock icon brings
		// it back, and Quit in the Dock icon's menu ends it.
		opts.HideWindowOnClose = true
	}
	// Started at sign-in: on Windows straight to the notification area
	// (background.go); a Mac, with no such area, starts with its window in
	// the Dock.
	if autostart.Started(os.Args[1:]) {
		app.background = true
		if onWindows {
			opts.StartHidden = true
		} else {
			opts.WindowStartState = options.Minimised
		}
	}
	hooks(opts)
	if err := wails.Run(opts); err != nil {
		fmt.Fprintln(os.Stderr, "Spark:", err)
		return 1
	}
	return 0
}

// framePolicy lets Spark's own page hold frames of Spark apps and of the
// preview panel only, served by the apps' own server (internal/apps), and of
// the Mobile tab's Appium Inspector, served by a server of its own
// (internal/mobilehost).
func framePolicy(app *App) assetserver.Middleware {
	var frames []string
	if h, err := app.appsHost(); err == nil {
		frames = append(frames, h.server.Origin())
	}
	frames = append(frames, app.mobile().server.Origin())
	return framesFrom(frames...)
}

// framesFrom lets a page hold frames from those origins only, none when there
// is none: a frame cannot be led to another address, not by a link in a PDF it
// shows either.
func framesFrom(origins ...string) assetserver.Middleware {
	var named []string
	for _, o := range origins {
		if o != "" {
			named = append(named, o)
		}
	}
	origin := strings.Join(named, " ")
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
