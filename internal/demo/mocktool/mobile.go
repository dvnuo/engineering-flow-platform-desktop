package mocktool

// The demo mode's stand-ins for the Mobile tab: mobile-auto's recording core
// (`mobile-auto record serve`), with one made-up phone of this computer and
// one of BrowserStack's, a WebDriver session the Inspector can attach to (a
// drawn screen, a page source), recordings, scripts and replays; and the
// member's Appium, which answers its status and nothing more.

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

// Appium stands in for the member's Appium.
func Appium(args []string, stdout, stderr io.Writer) int {
	words := strings.Join(args, " ")
	switch {
	case words == "--version":
		fmt.Fprintln(stdout, "3.1.0")
		return 0
	case strings.HasPrefix(words, "driver list"):
		fmt.Fprintln(stdout, `{"uiautomator2":{"version":"4.2.0","installed":true}}`)
		return 0
	case strings.HasPrefix(words, "driver doctor"):
		fmt.Fprintln(stdout, "info Doctor ### Starting doctor diagnostics for the driver (demo) ###")
		fmt.Fprintln(stdout, "info Doctor ✔ ANDROID_HOME is set to: (demo)")
		fmt.Fprintln(stdout, "info Doctor ✔ adb, emulator exist")
		fmt.Fprintln(stdout, "info Doctor ### Diagnostic completed, 0 required fixes needed, 0 optional fixes possible. ###")
		return 0
	}
	port := ""
	for i, a := range args {
		if a == "--port" && i+1 < len(args) {
			port = args[i+1]
		}
	}
	l, err := net.Listen("tcp4", "127.0.0.1:"+port)
	if err != nil {
		fmt.Fprintln(stderr, "Error: listen EADDRINUSE")
		return 1
	}
	fmt.Fprintln(stdout, "[Appium] Welcome to Appium v3.1.0 (demo)")
	mux := http.NewServeMux()
	mux.HandleFunc("/status", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"value":{"ready":true,"message":"The demo's stand-in for Appium","build":{"version":"3.1.0"}}}`)
	})
	mux.HandleFunc("/appium/sessions", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"value":[]}`) })
	_ = http.Serve(l, mux)
	return 0
}

// recordServe stands in for `mobile-auto record serve`.
func recordServe(args []string, stdout, stderr io.Writer) int {
	keyFile := ""
	for i, a := range args {
		if a == "--key-file" && i+1 < len(args) {
			keyFile = args[i+1]
		}
	}
	data, err := os.ReadFile(keyFile)
	if err != nil {
		fmt.Fprintln(stderr, "record serve: the key file could not be read")
		return 2
	}
	key := strings.TrimSpace(string(data))
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	fmt.Fprintf(stdout, `{"ok":true,"data":{"listening":%q,"pid":%d,"protocol_version":1}}`+"\n", l.Addr().String(), os.Getpid())
	core := &demoCore{recordings: map[string]*demoRecording{}}
	go func() {
		_ = http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Mobile-Auto-Key") != key {
				w.WriteHeader(http.StatusUnauthorized)
				fmt.Fprint(w, `{"ok":false,"error":{"code":"unauthorized","message":"no key"}}`)
				return
			}
			if r.Header.Get("Origin") != "" {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			switch {
			case r.URL.Path == "/ping":
				fmt.Fprint(w, `{"ok":true,"data":{"version":"0.1.0-demo","protocol_version":1}}`)
			case r.URL.Path == "/run":
				core.run(w, r)
			case strings.HasPrefix(r.URL.Path, "/wd/"):
				core.webDriver(w, r)
			default:
				http.NotFound(w, r)
			}
		}))
	}()
	// Ends when Spark closes its input.
	_, _ = io.Copy(io.Discard, bufio.NewReader(os.Stdin))
	return 0
}

// demoRecording is a recording as the real core shows one (mobile-auto's
// recorder.Recording).
type demoRecording struct {
	ID        string         `json:"id"`
	Provider  string         `json:"provider"`
	SessionID string         `json:"session_id"`
	Platform  string         `json:"platform"`
	Device    string         `json:"device"`
	OSVersion string         `json:"os_version"`
	App       string         `json:"app"`
	Hold      *time.Time     `json:"hold_deadline,omitempty"`
	Segment   string         `json:"segment"`
	Status    string         `json:"status"`
	Progress  string         `json:"progress,omitempty"`
	Started   time.Time      `json:"started_at"`
	Summary   demoAnswer     `json:"summary"`
	Replay    map[string]any `json:"replay,omitempty"`
	actions   []map[string]any
	replayAt  time.Time
}

// view is the recording as status answers it, brought up to date.
func (rec *demoRecording) view() *demoRecording {
	if rec.Status == "starting" && time.Since(rec.Started) > 2*time.Second {
		rec.Status, rec.Progress = "active", ""
		hold := time.Now().Add(30 * time.Minute).UTC()
		rec.Hold = &hold
	}
	rec.Summary = demoAnswer{"actions": len(rec.actions), "secrets": 0}
	return rec
}

type demoCore struct {
	mu         sync.Mutex
	recordings map[string]*demoRecording
	count      int
}

type demoAnswer = map[string]any

func (c *demoCore) run(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Command string         `json:"command"`
		Params  map[string]any `json:"params"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, demoAnswer{"ok": false, "error": demoAnswer{"code": "invalid_args", "message": "not JSON"}})
		return
	}
	p := body.Params
	str := func(k string) string { s, _ := p[k].(string); return s }
	ok := func(data any) { writeJSON(w, demoAnswer{"ok": true, "data": data}) }
	fail := func(code, message string) {
		writeJSON(w, demoAnswer{"ok": false, "error": demoAnswer{"code": code, "message": message}})
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	rec := c.recordings[str("id")]
	switch body.Command {
	case "mobile.devices.list":
		platform := str("platform")
		if platform == "" {
			platform = "android"
		}
		if str("provider") == "local" {
			if platform != "android" {
				ok(demoAnswer{"devices": []any{}})
				return
			}
			ok(demoAnswer{"devices": []any{
				demoAnswer{"provider": "local", "id": "local:emulator-5554", "device": "Pixel 8 (emulator)", "os": "android", "os_version": "15", "kind": "emulator", "state": "device"},
			}})
			return
		}
		name, version := "Google Pixel 9", "15.0"
		if platform == "ios" {
			name, version = "iPhone 16", "18"
		}
		ok(demoAnswer{"devices": []any{demoAnswer{"provider": "browserstack", "device": name, "os": platform, "os_version": version, "form_factor": "phone", "tier": "public"}}})
	case "mobile.apps.list":
		ok(demoAnswer{"apps": []any{demoAnswer{"app_name": "demo-app.apk", "app_version": "1.4.2", "app_url": "bs://demo-app", "uploaded_at": "2026-12-01T09:00:00Z"}}})
	case "mobile.apps.upload":
		ok(demoAnswer{"app": demoAnswer{"app_name": baseName(str("path")), "app_url": "bs://demo-uploaded"}})
	case "mobile.session.start":
		c.count++
		id := fmt.Sprintf("rec-demo-%d", c.count)
		platform := str("platform")
		if platform == "" {
			platform = "android"
		}
		provider, device, version := "browserstack", "Google Pixel 9", "15.0"
		if platform == "ios" {
			device, version = "iPhone 16", "18"
		}
		if str("provider") == "local" || strings.HasPrefix(str("device"), "local:") {
			provider, device, version = "local", "Pixel 8 (emulator)", "15"
		}
		app := str("app")
		if app == "" {
			app = str("app_id")
		}
		segment := str("segment")
		if segment == "" {
			segment = "recording-1"
		}
		rec := &demoRecording{ID: id, Provider: provider, SessionID: "demo-session-" + id, Platform: platform, Device: device, OSVersion: version,
			App: baseName(app), Segment: segment, Status: "starting", Progress: "Starting the app on the device", Started: time.Now()}
		c.recordings[id] = rec
		ok(rec.view())
	case "mobile.session.status":
		if rec == nil {
			fail("not_found", "no such recording")
			return
		}
		ok(rec.view())
	case "mobile.session.extend":
		if rec == nil {
			fail("not_found", "no such recording")
			return
		}
		hold := time.Now().Add(30 * time.Minute).UTC()
		rec.Hold = &hold
		ok(rec.view())
	case "mobile.session.finish":
		delete(c.recordings, str("id"))
		if rec == nil {
			fail("not_found", "no such recording")
			return
		}
		rec.view().Status = "finished"
		ok(rec)
	case "mobile.recordings.list":
		list := []any{}
		for _, rec := range c.recordings {
			list = append(list, rec)
		}
		ok(demoAnswer{"recordings": list})
	case "mobile.segment.done":
		if rec == nil {
			fail("not_found", "no such recording")
			return
		}
		if len(rec.actions) == 0 {
			fail("nothing_recorded", "Nothing recorded yet: tap and type in the Inspector, then press Save recording.")
			return
		}
		name := str("segment")
		if name == "" {
			name = rec.Segment
		}
		next := str("next_segment")
		if next == "" {
			next = name + "-next"
		}
		log := demoAnswer{"format": "efp-webdriver-log/v1", "platform": rec.Platform, "segment": name, "commands": rec.actions}
		summary := demoAnswer{"actions": len(rec.actions), "secrets": 0}
		rec.actions, rec.Segment = nil, next
		ok(demoAnswer{"segment": name, "next_segment": next, "log": log, "summary": summary})
	case "mobile.script.compile":
		name := str("name")
		if name == "" {
			name = strings.TrimSuffix(str("file"), ".wdlog.json")
		}
		if name == "" {
			name = "recording"
		}
		platform := str("platform")
		if platform == "" {
			platform = "android"
		}
		script := "# compiled by the demo's stand-in for mobile-auto\nname: " + name + "\nplatform: " + platform + "\nsteps:\n  - tap: {text: Sign in}\n  - assert_visible: {text: Welcome}\n"
		ok(demoAnswer{"name": name, "platform": platform, "script": script, "report": demoAnswer{"grade": "A", "steps": 2, "warnings": []any{}}})
	case "mobile.recording.replay", "mobile.segment.replay":
		if rec == nil {
			fail("not_found", "no such recording")
			return
		}
		names := []string{str("name")}
		if segs, okk := p["segments"].([]any); okk {
			names = nil
			for _, s := range segs {
				if m, okk := s.(map[string]any); okk {
					n, _ := m["name"].(string)
					names = append(names, n)
				}
			}
		}
		rec.Replay = demoAnswer{"id": fmt.Sprintf("replay-%d", time.Now().UnixNano()), "status": "running", "progress": "step 1 of 2", "segments": names, "start": "restart"}
		rec.replayAt = time.Now()
		ok(demoAnswer{"replay": rec.Replay})
	case "mobile.replay.status":
		if rec == nil || rec.Replay == nil {
			fail("no_replay", "no replay on this recording")
			return
		}
		if rec.Replay["status"] == "running" && time.Since(rec.replayAt) > 3*time.Second {
			rec.Replay["status"] = "passed"
			delete(rec.Replay, "progress")
		}
		answer := demoAnswer{"replay": rec.Replay}
		if rec.Replay["status"] != "running" {
			var segments []any
			names, _ := rec.Replay["segments"].([]string)
			for _, n := range names {
				segments = append(segments, demoAnswer{"name": n, "kind": "recording", "status": "passed", "screenshot": "screens/" + n + ".png"})
			}
			files := demoAnswer{}
			for _, n := range names {
				files["screens/"+n+".png"] = base64.StdEncoding.EncodeToString(demoScreen())
			}
			answer["result"] = demoAnswer{"report": demoAnswer{"format": "efp-replay/v1", "status": rec.Replay["status"], "segments": segments}, "files": files}
		}
		ok(answer)
	case "mobile.replay.stop":
		if rec == nil || rec.Replay == nil {
			fail("no_replay", "no replay on this recording")
			return
		}
		if rec.Replay["status"] == "running" {
			rec.Replay["status"] = "cancelled"
			delete(rec.Replay, "progress")
		}
		ok(demoAnswer{"replay": rec.Replay})
	default:
		fail("unknown_command", "the demo does not know "+body.Command)
	}
}

// webDriver answers the Inspector as a WebDriver server for the recording's
// session, and records what acts on the device.
func (c *demoCore) webDriver(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/wd/")
	id, rest, _ := strings.Cut(rest, "/")
	c.mu.Lock()
	rec := c.recordings[id]
	c.mu.Unlock()
	value := func(v any) { writeJSON(w, demoAnswer{"value": v}) }
	if rec == nil {
		w.WriteHeader(http.StatusNotFound)
		value(demoAnswer{"error": "invalid session id", "message": "no such recording"})
		return
	}
	caps := demoAnswer{"platformName": "Android", "appium:automationName": "UiAutomator2", "appium:deviceName": rec.Device}
	switch {
	case rest == "status":
		value(demoAnswer{"ready": true, "build": demoAnswer{"version": "3.1.0"}})
	case rest == "sessions" || rest == "appium/sessions":
		value([]any{demoAnswer{"id": rec.SessionID, "capabilities": caps}})
	case rest == "session/"+rec.SessionID:
		value(caps)
	case strings.HasSuffix(rest, "/source"):
		value(`<?xml version="1.0" encoding="UTF-8"?><hierarchy rotation="0"><android.widget.FrameLayout bounds="[0,0][360,780]"><android.widget.TextView text="Demo app" bounds="[24,80][336,140]"/><android.widget.EditText text="Username" resource-id="demo:id/user" bounds="[24,260][336,320]"/><android.widget.Button text="Sign in" resource-id="demo:id/sign_in" bounds="[24,420][336,480]" clickable="true"/></android.widget.FrameLayout></hierarchy>`)
	case strings.HasSuffix(rest, "/screenshot"):
		value(base64.StdEncoding.EncodeToString(demoScreen()))
	case strings.HasSuffix(rest, "/window/rect"):
		value(demoAnswer{"x": 0, "y": 0, "width": 360, "height": 780})
	case strings.HasSuffix(rest, "/contexts"):
		value([]string{"NATIVE_APP"})
	case strings.HasSuffix(rest, "/context"):
		value("NATIVE_APP")
	case strings.HasSuffix(rest, "/orientation"):
		value("PORTRAIT")
	case strings.HasSuffix(rest, "/appium/settings"):
		value(demoAnswer{})
	case r.Method == http.MethodPost && strings.HasPrefix(rest, "session/"):
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		c.mu.Lock()
		rec.actions = append(rec.actions, demoAnswer{"method": "POST", "path": "/" + rest, "body": body, "at": time.Now().UTC().Format(time.RFC3339)})
		c.mu.Unlock()
		value(nil)
	default:
		value(nil)
	}
}

var (
	screenOnce sync.Once
	screenPNG  []byte
)

// demoScreen is a phone's screen, drawn: a title bar, a field and a button.
func demoScreen() []byte {
	screenOnce.Do(func() {
		img := image.NewRGBA(image.Rect(0, 0, 360, 780))
		fill := func(x0, y0, x1, y1 int, c color.RGBA) {
			for y := y0; y < y1; y++ {
				for x := x0; x < x1; x++ {
					img.Set(x, y, c)
				}
			}
		}
		fill(0, 0, 360, 780, color.RGBA{246, 247, 249, 255})
		fill(0, 0, 360, 56, color.RGBA{36, 41, 51, 255})
		fill(24, 260, 336, 320, color.RGBA{255, 255, 255, 255})
		fill(24, 318, 336, 320, color.RGBA{180, 186, 196, 255})
		fill(24, 420, 336, 480, color.RGBA{232, 93, 4, 255})
		var buf bytes.Buffer
		_ = png.Encode(&buf, img)
		screenPNG = buf.Bytes()
	})
	return screenPNG
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func baseName(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	return p
}
