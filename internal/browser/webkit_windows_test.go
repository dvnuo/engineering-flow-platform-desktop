//go:build windows

package browser

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// A Mac's way of driving a page (webkit.go, webkit.js) cannot run on this
// computer's WebKit, as there is none; it is tried here on a real WebView2
// page instead, in an isolated world as a WKContentWorld is: the DevTools
// methods of the commands go through the Mac's translation, and only its
// three calls into WebKit (a script, a mouse event, a picture) are made with
// WebView2's own. What WebKit itself does differently is not tried.

type throughWebkitEngine struct{ engine }

func (e throughWebkitEngine) open(ctx context.Context, t *Tab) (view, error) {
	v, err := e.engine.open(ctx, t)
	if err != nil {
		return nil, err
	}
	w := &throughWebkit{view: v}
	w.dt = &devtools{wk: w}
	return w, nil
}

type throughWebkit struct {
	view
	dt *devtools

	mu     sync.Mutex
	loader string
	world  int64
}

func (w *throughWebkit) cdp(ctx context.Context, method string, params any) ([]byte, error) {
	return w.dt.call(ctx, method, params)
}

// worldID is the isolated world of the page's current document, as a
// WKContentWorld lasts as long as its document.
func (w *throughWebkit) worldID(ctx context.Context) (int64, error) {
	raw, err := w.view.cdp(ctx, "Page.getFrameTree", map[string]any{})
	if err != nil {
		return 0, err
	}
	var tree struct {
		FrameTree struct {
			Frame struct{ ID, LoaderID string } `json:"frame"`
		} `json:"frameTree"`
	}
	if err := json.Unmarshal(raw, &tree); err != nil {
		return 0, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.world != 0 && w.loader == tree.FrameTree.Frame.LoaderID {
		return w.world, nil
	}
	raw, err = w.view.cdp(ctx, "Page.createIsolatedWorld", map[string]any{"frameId": tree.FrameTree.Frame.ID, "worldName": "spark-webkit"})
	if err != nil {
		return 0, err
	}
	var made struct {
		ID int64 `json:"executionContextId"`
	}
	if err := json.Unmarshal(raw, &made); err != nil {
		return 0, err
	}
	w.loader, w.world = tree.FrameTree.Frame.LoaderID, made.ID
	return made.ID, nil
}

// script runs body as callAsyncJavaScript does: the body of an async function.
func (w *throughWebkit) script(ctx context.Context, body string) (string, error) {
	var last error
	for range 3 {
		id, err := w.worldID(ctx)
		if err != nil {
			return "", err
		}
		raw, err := w.view.cdp(ctx, "Runtime.evaluate", map[string]any{
			"expression": "(async function () {\n" + body + "\n})()", "contextId": id, "returnByValue": true, "awaitPromise": true,
		})
		if err != nil {
			last = err // the document went, with its world
			w.mu.Lock()
			w.world = 0
			w.mu.Unlock()
			continue
		}
		var got struct {
			Result struct {
				Value any `json:"value"`
			} `json:"result"`
			Exception *struct {
				Exception struct{ Description string } `json:"exception"`
			} `json:"exceptionDetails"`
		}
		if err := json.Unmarshal(raw, &got); err != nil {
			return "", err
		}
		if got.Exception != nil {
			return "", errors.New(got.Exception.Exception.Description)
		}
		s, ok := got.Result.Value.(string)
		if !ok {
			return "", errors.New("the page's answer was not text")
		}
		return s, nil
	}
	return "", last
}

func (w *throughWebkit) mouse(ctx context.Context, kind int, x, y float64) error {
	ev := map[string]any{"type": "mouseMoved", "x": x, "y": y, "button": "none"}
	switch kind {
	case mouseDown:
		ev = map[string]any{"type": "mousePressed", "x": x, "y": y, "button": "left", "buttons": 1, "clickCount": 1}
	case mouseUp:
		ev = map[string]any{"type": "mouseReleased", "x": x, "y": y, "button": "left", "clickCount": 1}
	}
	_, err := w.view.cdp(ctx, "Input.dispatchMouseEvent", ev)
	return err
}

func (w *throughWebkit) picture(ctx context.Context, full bool, width, height float64) ([]byte, error) {
	params := map[string]any{"format": "png"}
	if full {
		params["captureBeyondViewport"] = true
		params["clip"] = map[string]any{"x": 0, "y": 0, "width": width, "height": height, "scale": 1}
	}
	raw, err := w.view.cdp(ctx, "Page.captureScreenshot", params)
	if err != nil {
		return nil, err
	}
	var got struct{ Data string }
	if err := json.Unmarshal(raw, &got); err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(got.Data)
}

func TestTheMacsWayDrivesARealPage(t *testing.T) {
	h := newHarness(t)
	h.m.engine = throughWebkitEngine{h.m.engine}
	srv := testServer(t)

	eval := func(expr string, out any) {
		t.Helper()
		tab := h.m.existing("a")
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := tab.eval(ctx, tab.current(), expr, out); err != nil {
			t.Fatalf("%s: %v", expr, err)
		}
	}

	contains(t, h.must("open", srv.URL), "Opened", `"Spark test"`)
	contains(t, h.must("page"), `heading1 "Hello from the test"`, `textbox "Search"`, `(secret: the member types it)`)

	// Text goes in by the page's editing, and Enter sends the search's form.
	// Keys made by a script are not the member's hand: Chromium leaves out of
	// back a page that went on without one, so the page is clicked first.
	h.must("click", "input[name=q]")
	contains(t, h.must("type", "input[name=q]", "spark", "--enter"), "typed into", "Now at", `"Next page"`)
	contains(t, h.must("page"), "You searched spark")
	contains(t, h.must("back"), `"Spark test"`)

	// Keys edit and move as a browser's do.
	h.must("type", "input[name=q]", "sparks")
	h.must("press", "Backspace")
	var value string
	eval("document.querySelector('input[name=q]').value", &value)
	if value != "spark" {
		t.Fatalf("after Backspace the field has %q", value)
	}
	h.must("press", "Tab")
	eval("document.activeElement.textContent", &value)
	if value != "Search" {
		t.Fatalf("Tab moved the focus to %q", value)
	}

	// A click is the mouse's; sending waits for the member.
	h.must("type", "textarea", "hello")
	h.answer("no")
	h.fails("did not allow", "click", "#send")
	h.answer("once")
	contains(t, h.must("click", "#send"), "clicked", `"Sent"`)
	contains(t, h.must("page"), "Sent hello")
	h.must("back")

	// Spark never types a password: not by the command, and not by the keys.
	h.fails("password", "type", "#pw", "secret")
	eval("(document.getElementById('pw').focus(), true)", nil)
	tab := h.m.existing("a")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if _, err := tab.current().cdp(ctx, "Input.insertText", map[string]any{"text": "hunter2"}); !errors.Is(err, errSecret) {
		t.Fatalf("text into the password field: %v", err)
	}
	letter, _ := parseKey("a")
	if _, err := tab.current().cdp(ctx, "Input.dispatchKeyEvent", letter.events()[0]); !errors.Is(err, errSecret) {
		t.Fatalf("a key into the password field: %v", err)
	}
	eval("document.getElementById('pw').value", &value)
	if value != "" {
		t.Fatalf("the password field has %q", value)
	}

	// A list takes the option; an alert is answered at once, a confirm waits.
	contains(t, h.must("type", "#pick", "Two"), `= "Two"`)
	contains(t, h.must("click", "#tell"), "The page said: hi there")
	contains(t, h.must("click", "#ask"), `asks the member "Sure?"`)
	h.m.AnswerDialog("a", true, "")
	contains(t, h.must("wait", "confirmed"), "waited")

	// The wheel scrolls; pictures of the view and of all of the page.
	contains(t, h.must("scroll", "down"), "scrolled to")
	var y float64
	eval("scrollY", &y)
	if y <= 0 {
		t.Fatalf("the wheel did not scroll: %v", y)
	}
	contains(t, h.must("shot"), "browser.png")
	contains(t, h.must("shot", "--full"), "browser.png")
	h.mu.Lock()
	shots := h.shots
	h.mu.Unlock()
	if len(shots) != 2 {
		t.Fatalf("%d pictures", len(shots))
	}
	for _, shot := range shots {
		if !bytes.HasPrefix(shot, []byte("\x89PNG")) || len(shot) < 1000 {
			t.Fatalf("a picture is %d bytes", len(shot))
		}
	}

	// A new document has neither the helper nor the keys: they go in again.
	contains(t, h.must("reload"), `"Spark test"`)
	contains(t, h.must("page"), "Hello from the test")
	if !strings.Contains(h.must("type", "input[name=q]", "again"), "typed into") {
		t.Fatal("typing after a reload")
	}
	h.must("close")
}
