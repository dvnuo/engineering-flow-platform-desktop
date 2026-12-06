package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	"github.com/wailsapp/wails/v2/pkg/runtime"

	"engineering-flow-platform-spark/internal/platform"
)

// Window is what the page of a window of one conversation calls: the same
// page as the main window's, bound to this in place of the App. It runs the
// dialogs, which belong to this window, itself, and asks everything else of
// the main window's process over its bridge (bridge.go).
type Window struct {
	ctx  context.Context
	spec windowSpec
	http *http.Client
}

// runWindow runs a window of one conversation, from the spec its process was
// started with, until it is closed or the main window ends.
func runWindow(raw string) int {
	var spec windowSpec
	if err := json.Unmarshal([]byte(raw), &spec); err != nil || spec.Bridge == "" || spec.ID == "" {
		fmt.Fprintln(os.Stderr, "Spark: a window started without what it shows")
		return 2
	}
	w := &Window{spec: spec, http: &http.Client{}}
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
func (w *Window) Opened() WindowTarget { return w.spec.Target }

// Shows tells the main window's process that this window went on to another
// conversation: the main window leaves that one to this window.
func (w *Window) Shows(agent, session string) error {
	body, _ := json.Marshal(map[string]any{"id": w.spec.ID, "target": WindowTarget{Agent: agent, Session: session}})
	req, err := http.NewRequestWithContext(w.ctx, http.MethodPost, w.spec.Bridge+"/shows", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+w.spec.Secret)
	req.Header.Set("Content-Type", "application/json")
	res, err := w.http.Do(req)
	if err != nil {
		return errMainGone
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		return fmt.Errorf("the main window did not take the change: %s", res.Status)
	}
	return nil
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
		attention()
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
		return w.forward("AttachPaths", []json.RawMessage{args[0], paths})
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
		return w.forward("AttachPaths", []json.RawMessage{args[0], paths})
	}
	return w.forward(method, args)
}

// errMainGone is what a call meets once the main window has closed.
var errMainGone = errors.New("the main window of Spark has closed")

func (w *Window) forward(method string, args []json.RawMessage) (json.RawMessage, error) {
	if args == nil {
		args = []json.RawMessage{}
	}
	body, _ := json.Marshal(bridgeCall{Method: method, Args: args})
	req, err := http.NewRequestWithContext(w.ctx, http.MethodPost, w.spec.Bridge+"/call", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+w.spec.Secret)
	req.Header.Set("Content-Type", "application/json")
	res, err := w.http.Do(req)
	if err != nil {
		return nil, errMainGone
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		text, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		return nil, fmt.Errorf("the main window refused %s: %s", method, strings.TrimSpace(string(text)))
	}
	var out bridgeAnswer
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("the main window's answer to %s could not be read: %w", method, err)
	}
	if out.Error != "" {
		return nil, errors.New(out.Error)
	}
	return out.Result, nil
}

// listen passes what the main window's page is told on to this window's
// page, and closes this window when the main window ends.
func (w *Window) listen() {
	defer runtime.Quit(w.ctx)
	req, err := http.NewRequestWithContext(w.ctx, http.MethodGet, w.spec.Bridge+"/events?id="+w.spec.ID, nil)
	if err != nil {
		return
	}
	req.Header.Set("Authorization", "Bearer "+w.spec.Secret)
	res, err := w.http.Do(req)
	if err != nil {
		return
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return
	}
	readEvents(res.Body, func(name string, data []byte) bool {
		switch name {
		case evWindowQuit:
			return false
		case evWindowShow:
			runtime.WindowUnminimise(w.ctx)
			runtime.WindowShow(w.ctx)
		default:
			runtime.EventsEmit(w.ctx, name, json.RawMessage(data))
		}
		return true
	})
}

// readEvents reads server-sent events until the stream ends or handle says
// to stop.
func readEvents(r io.Reader, handle func(name string, data []byte) bool) {
	lines := bufio.NewReader(r)
	var name string
	var data []byte
	for {
		line, err := lines.ReadString('\n')
		line = strings.TrimRight(line, "\r\n")
		switch {
		case strings.HasPrefix(line, "event: "):
			name = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			data = append(data, strings.TrimPrefix(line, "data: ")...)
		case line == "" && name != "":
			if !handle(name, data) {
				return
			}
			name, data = "", nil
		}
		if err != nil {
			return
		}
	}
}
