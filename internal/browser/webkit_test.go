package browser

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

// fakeWebkit is a Mac's page as webkit.go sees it: it answers each script
// with what answers says, and keeps what it was asked.
type fakeWebkit struct {
	answers []string // in turn; the last one stays
	scripts []string
	mice    []string
	full    []bool
	size    [2]float64
	png     []byte
	err     error
}

func (f *fakeWebkit) script(_ context.Context, body string) (string, error) {
	f.scripts = append(f.scripts, body)
	if f.err != nil {
		return "", f.err
	}
	if len(f.answers) == 0 {
		return `{}`, nil
	}
	a := f.answers[0]
	if len(f.answers) > 1 {
		f.answers = f.answers[1:]
	}
	return a, nil
}

func (f *fakeWebkit) mouse(_ context.Context, kind int, x, y float64) error {
	f.mice = append(f.mice, []string{"move", "down", "up"}[kind]+" "+number(x)+","+number(y))
	return nil
}

func (f *fakeWebkit) picture(_ context.Context, full bool, width, height float64) ([]byte, error) {
	f.full = append(f.full, full)
	f.size = [2]float64{width, height}
	return f.png, nil
}

// expressionOf is the expression a script of scriptBody evaluates.
func expressionOf(body string) string {
	_, after, _ := strings.Cut(body, "await (")
	expr, _, _ := strings.Cut(after, "\n) });")
	return expr
}

func TestTheMacsWorldIsOneForEveryDocument(t *testing.T) {
	d := &devtools{wk: &fakeWebkit{}}
	raw, err := d.call(context.Background(), "Page.getFrameTree", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	var tree struct {
		FrameTree struct {
			Frame struct {
				ID       string `json:"id"`
				LoaderID string `json:"loaderId"`
			} `json:"frame"`
		} `json:"frameTree"`
	}
	if err := json.Unmarshal(raw, &tree); err != nil || tree.FrameTree.Frame.ID == "" || tree.FrameTree.Frame.LoaderID == "" {
		t.Fatalf("frame tree %s, %v", raw, err)
	}
	raw, err = d.call(context.Background(), "Page.createIsolatedWorld", map[string]any{"frameId": "main", "worldName": "spark"})
	if err != nil {
		t.Fatal(err)
	}
	var made struct {
		ID int64 `json:"executionContextId"`
	}
	if err := json.Unmarshal(raw, &made); err != nil || made.ID == 0 {
		t.Fatalf("world %s, %v", raw, err)
	}
}

func TestTheMacEvaluatesInSparksWorld(t *testing.T) {
	f := &fakeWebkit{answers: []string{`{"value":{"line":"button \"Send\""}}`}}
	d := &devtools{wk: f}
	raw, err := d.call(context.Background(), "Runtime.evaluate", map[string]any{"expression": "__spark.point('#send')", "contextId": 1, "returnByValue": true, "awaitPromise": true})
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		Exception *json.RawMessage `json:"exceptionDetails"`
	}
	if err := json.Unmarshal(raw, &got); err != nil || got.Exception != nil || string(got.Result.Value) != `{"line":"button \"Send\""}` {
		t.Fatalf("evaluate gave %s, %v", raw, err)
	}
	body := f.scripts[0]
	if expressionOf(body) != "__spark.point('#send')" {
		t.Fatalf("the script evaluates %q", expressionOf(body))
	}
	// The helper and the keys go in when the document does not have them.
	if !strings.Contains(body, "if (!globalThis.__spark) {\n"+helperJS) || !strings.Contains(body, "if (!globalThis.__sparkKeys) {\n"+webkitJS) {
		t.Fatal("the helper or the keys are not in the script")
	}

	// The helper itself is not run twice: it goes in with every script.
	if _, err := d.call(context.Background(), "Runtime.evaluate", map[string]any{"expression": helperJS}); err != nil {
		t.Fatal(err)
	}
	if expressionOf(f.scripts[1]) != "undefined" {
		t.Fatalf("the helper was evaluated as %q", clipText(expressionOf(f.scripts[1]), 80))
	}

	// undefined is no value.
	f.answers = []string{`{}`}
	raw, _ = d.call(context.Background(), "Runtime.evaluate", map[string]any{"expression": "void 0"})
	if string(raw) != `{"result":{}}` {
		t.Fatalf("undefined gave %s", raw)
	}
}

func TestTheMacsErrorsReadAsOnWindows(t *testing.T) {
	f := &fakeWebkit{answers: []string{`{"error":"no such element: #nope"}`}}
	d := &devtools{wk: f}
	raw, err := d.call(context.Background(), "Runtime.evaluate", map[string]any{"expression": "__spark.point('#nope')"})
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Exception *struct {
			Text      string `json:"text"`
			Exception struct {
				Description string `json:"description"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	if err := json.Unmarshal(raw, &got); err != nil || got.Exception == nil {
		t.Fatalf("evaluate gave %s, %v", raw, err)
	}
	if msg := thrown(got.Exception.Exception.Description, got.Exception.Text); msg != "no such element: #nope" {
		t.Fatalf("the error reads %q", msg)
	}

	// A script WebKit could not run is the call's error.
	f.err = errors.New("A JavaScript exception occurred")
	if _, err := d.call(context.Background(), "Runtime.evaluate", map[string]any{"expression": "1"}); err == nil || err.Error() != f.err.Error() {
		t.Fatalf("got %v", err)
	}

	// An answer that is not the script's is said so.
	f.err, f.answers = nil, []string{"not json"}
	if _, err := d.call(context.Background(), "Runtime.evaluate", map[string]any{"expression": "1"}); err == nil || !strings.Contains(err.Error(), "could not be read") {
		t.Fatalf("got %v", err)
	}
}

func TestTheMacNeverTypesASecret(t *testing.T) {
	f := &fakeWebkit{answers: []string{`{"error":"spark:secret"}`}}
	d := &devtools{wk: f}
	if _, err := d.call(context.Background(), "Input.insertText", map[string]any{"text": "some words"}); !errors.Is(err, errSecret) {
		t.Fatalf("typing into a secret field gave %v", err)
	}
	if expressionOf(f.scripts[0]) != `__sparkKeys.insert("some words")` {
		t.Fatalf("the text went in as %q", expressionOf(f.scripts[0]))
	}
	press, _ := parseKey("Backspace")
	if _, err := d.call(context.Background(), "Input.dispatchKeyEvent", press.events()[0]); !errors.Is(err, errSecret) {
		t.Fatalf("a key in a secret field gave %v", err)
	}
	f.answers = []string{`{"error":"the focused element did not take the text"}`}
	if _, err := d.call(context.Background(), "Input.insertText", map[string]any{"text": "x"}); err == nil || errors.Is(err, errSecret) || err.Error() != "the focused element did not take the text" {
		t.Fatalf("got %v", err)
	}
}

func TestTheMacPressesAKeyOnce(t *testing.T) {
	f := &fakeWebkit{}
	d := &devtools{wk: f}
	press, err := parseKey("Control+Shift+Z")
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range press.events() {
		if _, err := d.call(context.Background(), "Input.dispatchKeyEvent", ev); err != nil {
			t.Fatal(err)
		}
	}
	if len(f.scripts) != 1 {
		t.Fatalf("a press ran %d scripts", len(f.scripts))
	}
	expr := expressionOf(f.scripts[0])
	arg, ok := strings.CutPrefix(expr, "__sparkKeys.press(")
	if !ok {
		t.Fatalf("the key went in as %q", expr)
	}
	var k struct {
		Key                    string
		KeyCode                int
		Ctrl, Alt, Shift, Meta bool
	}
	if err := json.Unmarshal([]byte(strings.TrimSuffix(arg, ")")), &k); err != nil {
		t.Fatal(err)
	}
	if k.Key != "Z" && k.Key != "z" || k.KeyCode != 90 || !k.Ctrl || !k.Shift || k.Alt || k.Meta {
		t.Fatalf("the key was %+v", k)
	}

	enter, _ := parseKey("Enter")
	f.scripts = nil
	if _, err := d.call(context.Background(), "Input.dispatchKeyEvent", enter.events()[0]); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.scripts[0], `"text":"\r"`) {
		t.Fatalf("Enter went in as %s", expressionOf(f.scripts[0]))
	}
}

func TestTheMacsMouse(t *testing.T) {
	f := &fakeWebkit{}
	d := &devtools{wk: f}
	for _, ev := range []map[string]any{
		{"type": "mouseMoved", "x": 10.5, "y": 20, "button": "none"},
		{"type": "mousePressed", "x": 10.5, "y": 20, "button": "left", "buttons": 1, "clickCount": 1},
		{"type": "mouseReleased", "x": 10.5, "y": 20, "button": "left", "buttons": 0, "clickCount": 1},
	} {
		if _, err := d.call(context.Background(), "Input.dispatchMouseEvent", ev); err != nil {
			t.Fatal(err)
		}
	}
	if got := strings.Join(f.mice, "; "); got != "move 10.5,20; down 10.5,20; up 10.5,20" {
		t.Fatalf("the mouse did %s", got)
	}
	if _, err := d.call(context.Background(), "Input.dispatchMouseEvent", map[string]any{"type": "mouseWheel", "x": 480, "y": 350, "deltaX": 0, "deltaY": -560}); err != nil {
		t.Fatal(err)
	}
	if expr := expressionOf(f.scripts[0]); expr != "__sparkKeys.wheel(480, 350, -560)" {
		t.Fatalf("the wheel went in as %q", expr)
	}
	if _, err := d.call(context.Background(), "Input.dispatchMouseEvent", map[string]any{"type": "mouseDragged"}); err == nil {
		t.Fatal("an unknown mouse event was taken")
	}
}

func TestTheMacsPictures(t *testing.T) {
	f := &fakeWebkit{png: []byte("\x89PNG\r\n"), answers: []string{`{"value":{"width":1200,"height":5400}}`}}
	d := &devtools{wk: f}
	raw, err := d.call(context.Background(), "Page.getLayoutMetrics", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	var metrics struct {
		Content struct{ Width, Height float64 } `json:"cssContentSize"`
	}
	if err := json.Unmarshal(raw, &metrics); err != nil || metrics.Content.Width != 1200 || metrics.Content.Height != 5400 {
		t.Fatalf("metrics %s, %v", raw, err)
	}

	raw, err = d.call(context.Background(), "Page.captureScreenshot", map[string]any{"format": "png", "fromSurface": true})
	if err != nil {
		t.Fatal(err)
	}
	var got struct{ Data string }
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if b, _ := base64.StdEncoding.DecodeString(got.Data); string(b) != string(f.png) {
		t.Fatalf("the picture is %q", b)
	}
	clip := map[string]any{"x": 0, "y": 0, "width": 1200, "height": 5400, "scale": 1}
	if _, err := d.call(context.Background(), "Page.captureScreenshot", map[string]any{"format": "png", "captureBeyondViewport": true, "clip": clip}); err != nil {
		t.Fatal(err)
	}
	if len(f.full) != 2 || f.full[0] || !f.full[1] || f.size != [2]float64{1200, 5400} {
		t.Fatalf("pictures: full %v, size %v", f.full, f.size)
	}
	f.png = nil
	if _, err := d.call(context.Background(), "Page.captureScreenshot", map[string]any{}); err == nil {
		t.Fatal("an empty picture was taken")
	}
}

// Every DevTools method the commands call is one a Mac carries out.
func TestTheMacCarriesOutEveryMethodTheCommandsCall(t *testing.T) {
	src, err := os.ReadFile("commands.go")
	if err != nil {
		t.Fatal(err)
	}
	methods := map[string]bool{}
	for _, m := range regexp.MustCompile(`"((?:Page|Runtime|Input|DOM|Network|Emulation|Target|Browser|Storage)\.[A-Za-z]+)"`).FindAllStringSubmatch(string(src), -1) {
		methods[m[1]] = true
	}
	if len(methods) < 8 {
		t.Fatalf("only %d methods found in commands.go", len(methods))
	}
	d := &devtools{wk: &fakeWebkit{png: []byte("png"), answers: []string{`{"value":{"width":1,"height":1}}`}}}
	params := map[string]any{"type": "mouseMoved"}
	for m := range methods {
		if _, err := d.call(context.Background(), m, params); err != nil && strings.Contains(err.Error(), "not available on a Mac") {
			t.Errorf("%s: %v", m, err)
		}
	}
	if _, err := d.call(context.Background(), "Network.enable", nil); err == nil || !strings.Contains(err.Error(), "not available on a Mac") {
		t.Fatalf("an unknown method gave %v", err)
	}
}

func TestPendingCalls(t *testing.T) {
	p := newPendingCalls()

	// The answer may come before the wait.
	id, ch := p.add()
	p.resolve(id, []byte("done"), "")
	if b, err := p.wait(context.Background(), id, ch); err != nil || string(b) != "done" {
		t.Fatalf("got %q, %v", b, err)
	}

	id, ch = p.add()
	go p.resolve(id, nil, "the page was closed")
	if _, err := p.wait(context.Background(), id, ch); err == nil || err.Error() != "the page was closed" {
		t.Fatalf("got %v", err)
	}

	// One that does not answer in time is said so, and its late answer dropped.
	id, ch = p.add()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := p.wait(ctx, id, ch); err == nil || !strings.Contains(err.Error(), "did not answer in time") {
		t.Fatalf("got %v", err)
	}
	p.resolve(id, []byte("late"), "")
	p.resolve(id, []byte("again"), "")
	p.mu.Lock()
	left := len(p.waiting)
	p.mu.Unlock()
	if left != 0 {
		t.Fatalf("%d calls are still waiting", left)
	}

	// A call given up is not said to be late.
	id, ch = p.add()
	ctx, cancel = context.WithCancel(context.Background())
	cancel()
	if _, err := p.wait(ctx, id, ch); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
}

func TestWebkitStatusReadsAsOnWindows(t *testing.T) {
	for _, c := range []struct {
		domain, code int
		want         string
	}{
		{domainURL, -1202, "certificate"},
		{domainURL, -1004, "could not be reached"},
		{domainURL, -1009, "could not be reached"},
		{domainURL, -1001, "too long"},
		{domainURL, -1005, "broken"},
		{domainURL, -1003, "host name"},
		{domainURL, -1007, "redirect"},
		{domainURL, -1013, "sign-in"},
		{domainURL, -1100, "an error happened"},
		{domainOther, 7, "an error happened"},
	} {
		if got := webError(webkitStatus(c.domain, c.code)); !strings.Contains(got, c.want) {
			t.Errorf("%d/%d reads %q", c.domain, c.code, got)
		}
	}
	for _, c := range [][2]int{{domainURL, -999}, {domainWebKit, 102}, {domainWebKit, 204}} {
		if webkitStatus(c[0], c[1]) != webErrorCanceled {
			t.Errorf("%v is not taken for a stop", c)
		}
	}
}

func TestAddressesGoToWebKitInASCII(t *testing.T) {
	u, err := Address("www.google.com/search?q=香港 天氣")
	if err == nil {
		t.Fatalf("a space was taken: %s", u)
	}
	u, err = Address("https://www.google.com/search?q=香港天氣")
	if err != nil {
		t.Fatal(err)
	}
	for in, want := range map[string]string{
		u.String():                    "https://www.google.com/search?q=%E9%A6%99%E6%B8%AF%E5%A4%A9%E6%B0%A3",
		"https://例子.测试/a%20b?x=1#top": "https://%E4%BE%8B%E5%AD%90.%E6%B5%8B%E8%AF%95/a%20b?x=1#top",
		"https://example.com/plain":   "https://example.com/plain",
		"https://a.example/x y":       "https://a.example/x%20y",
	} {
		if got := asciiAddress(in); got != want {
			t.Errorf("asciiAddress(%q) = %q, want %q", in, got, want)
		}
	}
}
