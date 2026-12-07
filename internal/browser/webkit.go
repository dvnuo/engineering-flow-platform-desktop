package browser

// What the commands ask of a page through the DevTools protocol (commands.go),
// done with WebKit on a Mac, whose WKWebView has no such protocol
// (view_darwin.go). This part is plain Go, built and tested on every system;
// the calls into WebKit are in webkit_darwin.go.
//
// Spark's scripts run in a content world of its own in the page
// (WKContentWorld "spark"), where the page's scripts never see them, as in the
// isolated world on Windows. The helper (helper.js) and the keys (webkit.js)
// go into that world with each script when the page's current document does
// not have them yet.
//
// What the assistant does reaches the page alone, never Spark's own page,
// its menus or another program:
//
//   - A click is a mouse event handed to the page's own view (its mouseDown:
//     and mouseUp:), not posted to the window or to the system: it does not
//     move the member's pointer, and macOS asks no permission for it. The page
//     sees a trusted click, as from the member's hand. A click made by a
//     script (isTrusted false) is ignored by many pages, does not open what
//     opens on mouse down, and may not open a link in the same way.
//   - A key is pressed by a script in Spark's world (webkit.js), not handed to
//     the view: WebKit sends a key the page does not take back to the app
//     ([NSApp sendEvent:]), where it reaches whatever has the focus in Spark's
//     own page (Enter would send the member's half-written message) and the
//     menu's shortcuts (Command+Q quits). The page hears the key as made by a
//     script, and what a browser does with it, when the page did not prevent
//     it, is done by the script as a browser does: Enter submits a field's
//     form, Tab moves the focus, the arrows move the caret or scroll.
//   - Text goes in through the page's own editing (execCommand insertText),
//     which fires the input events a page listens to as typing does, and
//     never through the member's input method (a Chinese one would take the
//     letters for its own).
//   - The mouse wheel is a script that scrolls what scrolls under the point.

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
)

//go:embed webkit.js
var webkitJS string

// webkit is what a Mac's page gives the commands.
type webkit interface {
	// script runs body, the body of an async function, in Spark's content
	// world of the page's main frame, and returns the string it returns.
	script(ctx context.Context, body string) (string, error)
	// mouse hands the page's view a mouse event at x, y of its view, in CSS pixels.
	mouse(ctx context.Context, kind int, x, y float64) error
	// picture is a PNG of what shows of the page, or of all of it (full) up
	// to width × height CSS pixels from its top.
	picture(ctx context.Context, full bool, width, height float64) ([]byte, error)
}

// The mouse events a page's view is handed.
const (
	mouseMove = iota
	mouseDown
	mouseUp
)

// devtools carries out the DevTools methods commands.go calls, with WebKit.
type devtools struct {
	wk webkit
}

// errSecretSaid is what webkit.js throws for a field Spark never types into.
const errSecretSaid = "spark:secret"

// call carries out method, as a page's DevTools protocol would, and answers
// as it would.
func (d *devtools) call(ctx context.Context, method string, params any) ([]byte, error) {
	raw, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	switch method {
	case "Page.getFrameTree":
		// One world for every document: its helper goes in with each script
		// that needs it (scriptBody), so the world need never be made anew.
		return []byte(`{"frameTree":{"frame":{"id":"main","loaderId":"webkit"}}}`), nil
	case "Page.createIsolatedWorld":
		return []byte(`{"executionContextId":1}`), nil
	case "Runtime.evaluate":
		var p struct {
			Expression string `json:"expression"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, err
		}
		return d.evaluate(ctx, p.Expression)
	case "Page.getLayoutMetrics":
		var size struct{ Width, Height float64 }
		if err := d.value(ctx, "__sparkKeys.size()", &size); err != nil {
			return nil, err
		}
		return json.Marshal(map[string]any{"cssContentSize": map[string]float64{"width": size.Width, "height": size.Height}})
	case "Page.captureScreenshot":
		var p struct {
			Clip *struct{ Width, Height float64 } `json:"clip"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, err
		}
		var png []byte
		if p.Clip != nil {
			png, err = d.wk.picture(ctx, true, p.Clip.Width, p.Clip.Height)
		} else {
			png, err = d.wk.picture(ctx, false, 0, 0)
		}
		if err != nil {
			return nil, err
		}
		if len(png) == 0 {
			return nil, errors.New("the picture is empty")
		}
		return json.Marshal(map[string]string{"data": base64.StdEncoding.EncodeToString(png)})
	case "Input.dispatchMouseEvent":
		var p struct {
			Type   string  `json:"type"`
			X      float64 `json:"x"`
			Y      float64 `json:"y"`
			DeltaY float64 `json:"deltaY"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, err
		}
		kind := mouseMove
		switch p.Type {
		case "mouseMoved":
		case "mousePressed":
			kind = mouseDown
		case "mouseReleased":
			kind = mouseUp
		case "mouseWheel":
			return []byte("{}"), d.value(ctx, "__sparkKeys.wheel("+number(p.X)+", "+number(p.Y)+", "+number(p.DeltaY)+")", nil)
		default:
			return nil, fmt.Errorf("no such mouse event: %s", p.Type)
		}
		return []byte("{}"), d.wk.mouse(ctx, kind, p.X, p.Y)
	case "Input.dispatchKeyEvent":
		var p struct {
			Type      string `json:"type"`
			Key       string `json:"key"`
			Code      string `json:"code"`
			Text      string `json:"text"`
			KeyCode   int    `json:"windowsVirtualKeyCode"`
			Modifiers int    `json:"modifiers"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, err
		}
		if p.Type == "keyUp" {
			return []byte("{}"), nil // pressed and let go with its key down
		}
		k, _ := json.Marshal(map[string]any{
			"key": p.Key, "code": p.Code, "keyCode": p.KeyCode, "text": p.Text,
			"ctrl": p.Modifiers&modCtrl != 0, "alt": p.Modifiers&modAlt != 0, "shift": p.Modifiers&modShift != 0, "meta": p.Modifiers&modMeta != 0,
		})
		return []byte("{}"), d.value(ctx, "__sparkKeys.press("+string(k)+")", nil)
	case "Input.insertText":
		var p struct {
			Text string `json:"text"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, err
		}
		return []byte("{}"), d.value(ctx, "__sparkKeys.insert("+js(p.Text)+")", nil)
	}
	return nil, fmt.Errorf("%s is not available on a Mac", method)
}

// scriptAnswer is what a script of scriptBody returns.
type scriptAnswer struct {
	Value json.RawMessage `json:"value"`
	Error *string         `json:"error"`
}

// scriptBody is the body of the async function that evaluates expr in
// Spark's world, with the helper and the keys put in first when the page's
// document does not have them yet; it returns the value as JSON, or the
// error's message, so that every answer is a string WebKit passes on whole.
func scriptBody(expr string) string {
	return "if (!globalThis.__spark) {\n" + helperJS + "\n}\n" +
		"if (!globalThis.__sparkKeys) {\n" + webkitJS + "\n}\n" +
		"try {\n  return JSON.stringify({ value: await (" + expr + "\n) });\n" +
		"} catch (e) {\n  return JSON.stringify({ error: String((e && e.message) || e) });\n}\n"
}

func (d *devtools) answer(ctx context.Context, expr string) (scriptAnswer, error) {
	var got scriptAnswer
	text, err := d.wk.script(ctx, scriptBody(expr))
	if err != nil {
		return got, err
	}
	if err := json.Unmarshal([]byte(text), &got); err != nil {
		return got, fmt.Errorf("the page's answer could not be read: %w", err)
	}
	return got, nil
}

// evaluate is Runtime.evaluate: the value, or the exception as the DevTools
// protocol tells it.
func (d *devtools) evaluate(ctx context.Context, expr string) ([]byte, error) {
	if expr == helperJS {
		expr = "undefined" // the helper goes in with every script
	}
	got, err := d.answer(ctx, expr)
	if err != nil {
		return nil, err
	}
	if got.Error != nil {
		return json.Marshal(map[string]any{
			"result":           map[string]any{"type": "object", "subtype": "error"},
			"exceptionDetails": map[string]any{"text": "Uncaught", "exception": map[string]string{"description": "Error: " + *got.Error}},
		})
	}
	result := map[string]any{}
	if len(got.Value) > 0 {
		result["value"] = got.Value
	}
	return json.Marshal(map[string]any{"result": result})
}

// value runs expr in Spark's world and puts its value into out.
func (d *devtools) value(ctx context.Context, expr string, out any) error {
	got, err := d.answer(ctx, expr)
	if err != nil {
		return err
	}
	if got.Error != nil {
		if *got.Error == errSecretSaid {
			return errSecret
		}
		return errors.New(*got.Error)
	}
	if out == nil || len(got.Value) == 0 {
		return nil
	}
	return json.Unmarshal(got.Value, out)
}

// asciiAddress is address with every byte outside printable ASCII escaped
// (%XX, of its UTF-8): NSURL before macOS 14 reads no other, and Go leaves a
// query or a host as it was typed (a search in Chinese). WebKit reads the
// escaped host back to its name.
func asciiAddress(address string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(address); i++ {
		c := address[i]
		if c > ' ' && c < 0x7f {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hex[c>>4])
		b.WriteByte(hex[c&15])
	}
	return b.String()
}

func number(f float64) string {
	return strconv.FormatFloat(f, 'f', -1, 64)
}

// ---- the pages' calls waiting for an answer ----

// pendingCalls are calls into the engine waiting for their answers, which come
// back on another thread.
type pendingCalls struct {
	mu      sync.Mutex
	next    uint64
	waiting map[uint64]chan callReply
}

type callReply struct {
	data    []byte
	failure string
}

func newPendingCalls() *pendingCalls {
	return &pendingCalls{waiting: map[uint64]chan callReply{}}
}

// add is a new call: its number, and where its answer comes.
func (p *pendingCalls) add() (uint64, chan callReply) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.next++
	ch := make(chan callReply, 1)
	p.waiting[p.next] = ch
	return p.next, ch
}

// resolve is a call's answer; one nobody waits for any more is dropped.
func (p *pendingCalls) resolve(id uint64, data []byte, failure string) {
	p.mu.Lock()
	ch := p.waiting[id]
	delete(p.waiting, id)
	p.mu.Unlock()
	if ch != nil {
		ch <- callReply{data: data, failure: failure}
	}
}

// wait waits for the answer to call id.
func (p *pendingCalls) wait(ctx context.Context, id uint64, ch chan callReply) ([]byte, error) {
	select {
	case r := <-ch:
		if r.failure != "" {
			return nil, errors.New(r.failure)
		}
		return r.data, nil
	case <-ctx.Done():
		p.mu.Lock()
		delete(p.waiting, id)
		p.mu.Unlock()
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, errors.New("Spark's window did not answer in time; it may be busy, or the page waits for an answer")
		}
		return nil, ctx.Err()
	}
}

// ---- what WebKit says of a navigation ----

// The domains of WebKit's navigation errors.
const (
	domainOther = iota
	domainURL   // NSURLErrorDomain
	domainWebKit
)

// webkitStatus is a navigation error of WebKit as the status webError says
// in words (COREWEBVIEW2_WEB_ERROR_STATUS).
func webkitStatus(domain, code int) int {
	switch domain {
	case domainURL:
		switch code {
		case -999: // NSURLErrorCancelled
			return webErrorCanceled
		case -1200, -1201, -1202, -1203, -1204, -1205, -1206: // the server's certificate, or the member's
			return 1
		case -1004, -1009, -1018, -1020: // cannot connect, not connected, roaming, no data
			return 6
		case -1001: // timed out
			return 7
		case -1005: // the connection was lost
			return 9
		case -1003, -1006: // no such host, DNS failed
			return 13
		case -1007, -1010: // too many redirects, a redirect to nowhere
			return 15
		case -1012, -1013: // a sign-in the browser does not have
			return 17
		}
	case domainWebKit:
		switch code {
		case 102, 204: // interrupted by a policy (a download, or Spark refused it); a plug-in took it
			return webErrorCanceled
		}
	}
	return 0
}
