package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	"github.com/wailsapp/wails/v2/pkg/runtime"

	"engineering-flow-platform-spark/internal/bridge"
	"engineering-flow-platform-spark/internal/nativewin"
	"engineering-flow-platform-spark/internal/platform"
)

// A conversation can be opened in a window of its own: a second process of
// this same program, joined to the main window's by internal/bridge.

// OpenWindow shows a conversation in a window of its own, or brings forward
// the window that shows it.
func (a *App) OpenWindow(agent, session string) error {
	if _, ok := a.data().Agent(agent); !ok {
		return fmt.Errorf("no assistant named %q", agent)
	}
	if session == "" {
		return errors.New("a conversation opens in a window of its own once it has begun")
	}
	b, err := a.windows()
	if err != nil {
		return err
	}
	return b.Open(bridge.Target{Agent: agent, Session: session}, a.main.Dir(), a.main.Settings().Theme)
}

// windows is the bridge of the windows, started with the first of them.
func (a *App) windows() (*bridge.Server, error) {
	a.bridgeMu.Lock()
	defer a.bridgeMu.Unlock()
	if b := a.bridge.Load(); b != nil {
		return b, nil
	}
	// The preview panel's frames come from the apps' server, as in the main window.
	frames := ""
	if h, err := a.appsHost(); err == nil {
		frames = h.server.Origin()
	}
	b, err := bridge.New(a, bridge.Options{Frames: frames, Changed: func(open bridge.Windows) { a.emit(bridge.EvWindows, open) }})
	if err != nil {
		return nil, err
	}
	a.bridge.Store(b)
	return b, nil
}

// Window is what the page of a window of one conversation calls: the same
// page as the main window's, bound to this in place of the App. It runs the
// dialogs, which belong to this window, itself, and asks everything else of
// the main window's process over its bridge.
type Window struct {
	ctx  context.Context
	main *bridge.Client
}

// runWindow runs a window of one conversation, from the spec its process was
// started with, until it is closed or the main window ends.
func runWindow(raw string) int {
	spec, err := bridge.ParseSpec(raw)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Spark:", err)
		return 2
	}
	w := &Window{main: bridge.NewClient(spec)}
	background := &options.RGBA{R: 255, G: 255, B: 255, A: 255}
	if spec.Theme == "dark" {
		background = &options.RGBA{R: 25, G: 25, B: 25, A: 255}
	}
	opts := &options.App{
		Title:            "Spark",
		Width:            960,
		Height:           780,
		MinWidth:         560,
		MinHeight:        440,
		Frameless:        platform.IsWindows(platform.Name()),
		BackgroundColour: background,
		DragAndDrop:      &options.DragAndDrop{EnableFileDrop: true},
		AssetServer:      &assetserver.Options{Assets: assets, Middleware: framesFrom(spec.Frames)},
		OnStartup:        w.startup,
		Bind:             []interface{}{w},
		Windows: &windows.Options{
			// The main window's: what the page keeps in the browser's
			// storage is the same in both.
			WebviewUserDataPath: filepath.Join(spec.Data, "webview"),
			Theme:               windows.SystemDefault,
		},
		Mac: &mac.Options{TitleBar: mac.TitleBarDefault()},
	}
	windowHooks(opts) // the end-to-end check's script, in a smoke build only
	if err := wails.Run(opts); err != nil {
		fmt.Fprintln(os.Stderr, "Spark:", err)
		return 1
	}
	return 0
}

func (w *Window) startup(ctx context.Context) {
	w.ctx = ctx
	go w.listen()
}

// Opened is the conversation this window shows.
func (w *Window) Opened() bridge.Target { return w.main.Spec().Target }

// Shows tells the main window's process that this window went on to another
// conversation: the main window leaves that one to this window.
func (w *Window) Shows(agent, session string) error {
	return w.main.Shows(w.ctx, bridge.Target{Agent: agent, Session: session})
}

// Call runs a method of the App for the page: here, when it opens a dialog
// or concerns this window alone, and otherwise in the main window's process.
func (w *Window) Call(method string, args []json.RawMessage) (json.RawMessage, error) {
	arg := func(i int, into any) error {
		if i >= len(args) {
			return fmt.Errorf("%s takes more arguments", method)
		}
		return json.Unmarshal(args[i], into)
	}
	answer := func(v any, err error) (json.RawMessage, error) {
		if err != nil {
			return nil, err
		}
		return json.Marshal(v)
	}
	switch method {
	case "Attention":
		nativewin.Attention()
		return nil, nil
	case "OpenExternal":
		var url string
		if err := arg(0, &url); err != nil {
			return nil, err
		}
		openExternal(w.ctx, url)
		return nil, nil
	case "SaveText":
		var name, text string
		if err := errors.Join(arg(0, &name), arg(1, &text)); err != nil {
			return nil, err
		}
		return answer(saveText(w.ctx, name, text))
	case "PickFolder":
		var title, start string
		if err := errors.Join(arg(0, &title), arg(1, &start)); err != nil {
			return nil, err
		}
		return answer(pickFolder(w.ctx, title, start))
	case "SaveData":
		var name, data string
		if err := errors.Join(arg(0, &name), arg(1, &data)); err != nil {
			return nil, err
		}
		return answer(saveData(w.ctx, name, data))
	case "SaveFileCopy":
		// The main window's process says where the file is (and that it is
		// one of the project folder); the dialog and the copy are this window's.
		where, err := w.main.Call(w.ctx, "LocalPath", args)
		if err != nil {
			return nil, err
		}
		var full string
		if err := json.Unmarshal(where, &full); err != nil {
			return nil, err
		}
		return answer(saveCopy(w.ctx, full))
	case "PickLor":
		return answer(pickLor(w.ctx))
	case "AttachFiles":
		var agent string
		if err := arg(0, &agent); err != nil {
			return nil, err
		}
		picked, err := pickFiles(w.ctx)
		if err != nil {
			return nil, err
		}
		paths, _ := json.Marshal(picked)
		return w.main.Call(w.ctx, "AttachPaths", []json.RawMessage{args[0], paths})
	case "AttachFolder":
		var agent, title string
		if err := errors.Join(arg(0, &agent), arg(1, &title)); err != nil {
			return nil, err
		}
		folder, err := pickFolder(w.ctx, title, "")
		if err != nil || folder == "" {
			return answer([]Attachment{}, err)
		}
		paths, _ := json.Marshal([]string{folder})
		return w.main.Call(w.ctx, "AttachPaths", []json.RawMessage{args[0], paths})
	}
	return w.main.Call(w.ctx, method, args)
}

// listen passes what the main window's page is told on to this window's
// page, and closes this window when the main window ends.
func (w *Window) listen() {
	defer runtime.Quit(w.ctx)
	w.main.Listen(w.ctx, func(name string, data []byte) {
		runtime.EventsEmit(w.ctx, name, json.RawMessage(data))
	}, func() {
		runtime.WindowUnminimise(w.ctx)
		runtime.WindowShow(w.ctx)
	})
}
