package desktop

// The Mobile tab: a device of BrowserStack's or of this computer, the app on
// it, the Appium Inspector beside the conversation to use it through, and
// what mobile-auto makes of that: recordings, the test scripts compiled from
// them, and replays. The recordings, scripts and replays go into the
// assistant's project, under mobile/, where the assistant finds them.
//
// The work is done by mobile-auto's recording core, which Spark runs as the
// BrowserStack connector's tool (internal/mobilehost); the phones of this
// computer need the member's own Appium, which Spark runs too
// (internal/localdevices).

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	wails "github.com/wailsapp/wails/v2/pkg/runtime"

	"engineering-flow-platform-spark/internal/attach"

	"engineering-flow-platform-spark/internal/localdevices"
	"engineering-flow-platform-spark/internal/mobilehost"
)

// mobileHost is the recording core and the Inspector's server, once the
// Mobile tab or the frame policy asked for them.
type mobileHost struct {
	core   *mobilehost.Core
	server *mobilehost.Server

	mu     sync.Mutex
	picked map[string]bool // the builds the member picked in this run, on this computer
	// appium is where the core was told Appium answers, when it was started:
	// it reads its configuration once.
	appium string
}

// mobile is the Mobile tab's host. Its server starts with the app, since the
// page's frame policy names its address.
func (a *App) mobile() *mobileHost {
	a.mobileMu.Lock()
	defer a.mobileMu.Unlock()
	if a.mobileHost != nil {
		return a.mobileHost
	}
	h := &mobileHost{picked: map[string]bool{}}
	h.core = &mobilehost.Core{
		Start: func(args, env []string, setup func(*exec.Cmd) error) (mobilehost.Process, error) {
			m := a.toolbox()
			dir := filepath.Join(m.DataDir, "tools", "state", "mobile")
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return nil, err
			}
			env = append(env, "MOBILE_AUTO_ARTIFACTS_DIR="+filepath.Join(dir, "artifacts"))
			told := ""
			if m.Appium != nil {
				told = m.Appium.URL() // what the configuration written for this start says
			}
			h.mu.Lock()
			h.appium = told
			h.mu.Unlock()
			b, err := m.StartBackground("mobile-auto", args, dir, env, setup)
			if err != nil {
				return nil, err
			}
			return b, nil
		},
	}
	h.core.Dir = filepath.Join(a.main.Dir(), "tools", "state", "mobile")
	h.server = &mobilehost.Server{Core: h.core, Lang: func() string {
		if lang := a.main.Settings().Language; lang != "" {
			return lang
		}
		return "en"
	}}
	_ = h.server.Start()
	a.mobileHost = h
	return h
}

// stopMobile ends the recording core: the mode, or the app, ends.
func (a *App) stopMobile() {
	a.mobileMu.Lock()
	h := a.mobileHost
	a.mobileMu.Unlock()
	if h != nil {
		h.core.Stop()
	}
}

// MobileStatus is what the Mobile tab shows before anything starts.
type MobileStatus struct {
	// Connector is the BrowserStack connector's state (hosttools' Conn*), or
	// "signed_out" without a sign-in, or "none" when the Portal lists none.
	Connector    string `json:"connector"`
	Account      bool   `json:"account"`      // a BrowserStack account in its settings
	LocalDevices bool   `json:"localDevices"` // the phones of this computer switched on in its settings
	Inspector    bool   `json:"inspector"`    // this build holds the Appium Inspector
	OS           string `json:"os"`           // windows, darwin
}

// MobileStatus says whether the Mobile tab can start.
func (a *App) MobileStatus() MobileStatus {
	m := a.toolbox()
	st := MobileStatus{Connector: "none", Inspector: mobilehost.HasInspector(), OS: runtime.GOOS}
	status := m.Status()
	if !status.SignedIn {
		st.Connector = "signed_out"
		return st
	}
	for _, c := range status.Connectors {
		for _, t := range c.Tools {
			if t.Name == "mobile-auto" {
				st.Connector = c.State
			}
		}
	}
	st.Account, st.LocalDevices = m.MobileSettings()
	return st
}

// mobileCommands are the recording core's commands the Mobile tab calls.
var mobileCommands = map[string]time.Duration{
	"devices.list": time.Minute, "apps.list": time.Minute, "apps.upload": 30 * time.Minute,
	"session.start": 3 * time.Minute, "session.status": time.Minute, "session.extend": time.Minute, "session.finish": 2 * time.Minute,
	"segment.done": time.Minute, "segment.replay": time.Minute, "recording.replay": 3 * time.Minute,
	"replay.status": time.Minute, "replay.stop": time.Minute, "script.compile": 3 * time.Minute, "recordings.list": time.Minute,
	"job.wait": 2 * time.Minute, "job.get": time.Minute, "job.stop": time.Minute,
}

// mobileRefusal is an answer of Spark's own, in the core's form.
func mobileRefusal(code, message string) mobilehost.Answer {
	return mobilehost.Answer{Error: &mobilehost.Problem{Code: code, Message: message}}
}

// MobileRun runs a command of the recording core for an assistant's Mobile
// tab. A build to install is a file of the assistant's project, or one the
// member picked; a session on a phone of this computer has Appium started
// first.
func (a *App) MobileRun(agent, command string, params map[string]any, wait int) (mobilehost.Answer, error) {
	limit, ok := mobileCommands[command]
	if !ok {
		return mobileRefusal("not_allowed", "the Mobile tab does not run "+command), nil
	}
	if params == nil {
		params = map[string]any{}
	}
	h := a.mobile()
	// A build installed from this computer: BrowserStack's are named by its
	// own address (bs://...) or id instead.
	build := ""
	switch {
	case command == "apps.upload":
		build = "path"
	case command == "session.start" && localSession(params):
		build = "app"
	}
	if given, _ := params[build].(string); build != "" && given != "" {
		full, err := a.mobileBuild(agent, given)
		if err != nil {
			return mobileRefusal("not_allowed", err.Error()), nil
		}
		params[build] = full
	}
	if command == "session.start" && localSession(params) {
		m := a.toolbox()
		if m.Appium == nil {
			return mobileRefusal("appium", "Spark runs no Appium in this mode"), nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		url, err := m.Appium.Ensure(ctx)
		cancel()
		if err != nil {
			return mobileRefusal("appium", "Spark could not start Appium for the phones of this computer: "+err.Error()), nil
		}
		// Appium had to move to another port (another program took its own):
		// the core read the old one when it started, so it starts again and
		// reads the new one.
		h.mu.Lock()
		moved := h.appium != "" && h.appium != url
		h.mu.Unlock()
		if moved {
			h.core.Stop()
		}
	}
	if (command == "session.start" || command == "session.status" || command == "segment.done") && a.toolbox().Appium != nil {
		a.toolbox().Appium.Touch()
	}
	name := "mobile." + command
	if strings.HasPrefix(command, "job.") {
		name = command
	}
	if wait > 110 {
		wait = 110
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit+time.Duration(wait)*time.Second)
	defer cancel()
	return h.core.Run(ctx, name, params, wait)
}

// localSession says whether session.start is for a device of this computer.
func localSession(params map[string]any) bool {
	provider, _ := params["provider"].(string)
	device, _ := params["device"].(string)
	return provider == "local" || strings.HasPrefix(device, "local:")
}

// mobileBuild is where a build to install is on this computer: a file of the
// assistant's project (/workspace/...), or one the member picked in this run.
func (a *App) mobileBuild(agent, given string) (string, error) {
	h := a.mobile()
	h.mu.Lock()
	picked := h.picked[given]
	h.mu.Unlock()
	if picked {
		return given, nil
	}
	info, ok := a.data().Agent(agent)
	if !ok {
		return "", fmt.Errorf("no assistant named %q", agent)
	}
	if strings.HasPrefix(given, "/workspace/") {
		if full, ok := projectPath(info.Workspace, given); ok {
			return full, nil
		}
	}
	return "", fmt.Errorf("%s is not a build in the project folder: pick it with Choose a build", given)
}

// MobilePickBuild asks the member for a build of the app on this computer. A
// phone of this computer installs an .apk, or an .ipa for an iPhone or a
// zipped .app for a simulator; BrowserStack takes the builds mobile-auto
// uploads: .apk, .aab and .xapk for Android, .ipa for iOS.
func (a *App) MobilePickBuild(platform, provider string) (string, error) {
	path := smokePick()
	if path == "" {
		filters := []wails.FileFilter{{DisplayName: "Android (*.apk)", Pattern: "*.apk"}}
		switch {
		case platform == "ios" && provider == "local":
			filters = []wails.FileFilter{{DisplayName: "iOS (*.ipa, *.zip, *.app)", Pattern: "*.ipa;*.zip;*.app"}}
		case platform == "ios":
			filters = []wails.FileFilter{{DisplayName: "iOS (*.ipa)", Pattern: "*.ipa"}}
		case provider != "local":
			filters = []wails.FileFilter{{DisplayName: "Android (*.apk, *.aab, *.xapk)", Pattern: "*.apk;*.aab;*.xapk"}}
		}
		var err error
		path, err = wails.OpenFileDialog(a.ctx, wails.OpenDialogOptions{Title: "Spark", Filters: filters})
		if err != nil || path == "" {
			return "", err
		}
	}
	h := a.mobile()
	h.mu.Lock()
	h.picked[path] = true
	h.mu.Unlock()
	return path, nil
}

// MobileInspector is the Inspector attached to a recording's session, "" when
// this build has none.
func (a *App) MobileInspector(recording, session string) string {
	return a.mobile().server.InspectorURL(recording, session)
}

// ---- the files in the project ---------------------------------------------------

// mobileFolders are the folders of mobile/ the Mobile tab writes.
var mobileFolders = map[string]bool{"recordings": true, "segments": true, "scripts": true, "replays": true, "scenarios": true}

var mobilePart = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)

// mobileRel is a path under mobile/ in the project, checked: /workspace/mobile/... or mobile/...
func mobileRel(rel string) ([]string, error) {
	rel = strings.TrimPrefix(strings.TrimPrefix(rel, "/workspace"), "/")
	parts := strings.Split(rel, "/")
	if len(parts) < 3 || len(parts) > 7 || parts[0] != "mobile" || !mobileFolders[parts[1]] {
		return nil, fmt.Errorf("%s is not a file of the Mobile tab", rel)
	}
	for _, p := range parts[1:] {
		if !mobilePart.MatchString(p) || strings.Contains(p, "..") {
			return nil, fmt.Errorf("%s is not a file of the Mobile tab", rel)
		}
	}
	return parts, nil
}

// MobileWrite writes a file of the Mobile tab into an assistant's project and
// returns its path in the sandbox. encoding is "base64" for bytes, else text.
func (a *App) MobileWrite(agent, rel, data, encoding string) (string, error) {
	info, ok := a.data().Agent(agent)
	if !ok {
		return "", fmt.Errorf("no assistant named %q", agent)
	}
	parts, err := mobileRel(rel)
	if err != nil {
		return "", err
	}
	content := []byte(data)
	if encoding == "base64" {
		if content, err = base64.StdEncoding.DecodeString(data); err != nil {
			return "", errors.New("the file's bytes could not be read")
		}
	}
	if len(content) > 256<<20 {
		return "", errors.New("the file is larger than 256 MB")
	}
	dir := filepath.Join(append([]string{info.Workspace}, parts[:len(parts)-1]...)...)
	if err := attach.MakeDir(info.Workspace, dir); err != nil {
		return "", err
	}
	full := filepath.Join(dir, parts[len(parts)-1])
	tmp, err := os.CreateTemp(dir, ".spark-*")
	if err != nil {
		return "", err
	}
	_, werr := tmp.Write(content)
	cerr := tmp.Close()
	if werr == nil && cerr == nil {
		// CreateTemp makes it the member's alone; the project's files are read
		// by the sandbox too.
		werr = os.Chmod(tmp.Name(), 0o644)
	}
	if werr != nil || cerr != nil {
		_ = os.Remove(tmp.Name())
		return "", errors.Join(werr, cerr)
	}
	// A rename replaces a link the sandbox may have put there, not what it leads to.
	if err := os.Rename(tmp.Name(), full); err != nil {
		_ = os.Remove(tmp.Name())
		return "", err
	}
	return "/workspace/" + strings.Join(parts, "/"), nil
}

// MobileRead reads a text file of the Mobile tab from an assistant's project.
func (a *App) MobileRead(agent, rel string) (string, error) {
	info, ok := a.data().Agent(agent)
	if !ok {
		return "", fmt.Errorf("no assistant named %q", agent)
	}
	parts, err := mobileRel(rel)
	if err != nil {
		return "", err
	}
	full, ok := projectPath(info.Workspace, "/workspace/"+strings.Join(parts, "/"))
	if !ok {
		return "", fmt.Errorf("%s is not in the project folder", rel)
	}
	st, err := os.Stat(full)
	if err != nil {
		return "", err
	}
	if st.Size() > 64<<20 {
		return "", errors.New("the file is larger than 64 MB")
	}
	data, err := os.ReadFile(full)
	return string(data), err
}

// MobileItem is a recording, a script or a replay in the project.
type MobileItem struct {
	Kind     string `json:"kind"` // recording, script, replay
	Name     string `json:"name"`
	Path     string `json:"path"` // in the sandbox
	Platform string `json:"platform,omitempty"`
	Status   string `json:"status,omitempty"` // a replay's: passed, failed, ...
	Grade    string `json:"grade,omitempty"`  // a script's, from its compiler's report
	Modified int64  `json:"modified"`         // Unix milliseconds
}

// MobileLibrary lists what the Mobile tab made in an assistant's project, the
// newest first.
func (a *App) MobileLibrary(agent string) ([]MobileItem, error) {
	info, ok := a.data().Agent(agent)
	if !ok {
		return nil, fmt.Errorf("no assistant named %q", agent)
	}
	root := filepath.Join(info.Workspace, "mobile")
	items := []MobileItem{}
	list := func(dir string, each func(e fs.DirEntry, full string)) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, e := range entries {
			if len(items) >= 500 {
				return
			}
			each(e, filepath.Join(dir, e.Name()))
		}
	}
	modified := func(full string) int64 {
		if st, err := os.Stat(full); err == nil {
			return st.ModTime().UnixMilli()
		}
		return 0
	}
	list(filepath.Join(root, "recordings"), func(e fs.DirEntry, full string) {
		if name, ok := strings.CutSuffix(e.Name(), ".wdlog.json"); ok && e.Type().IsRegular() {
			items = append(items, MobileItem{Kind: "recording", Name: name, Path: "/workspace/mobile/recordings/" + e.Name(), Modified: modified(full)})
		}
	})
	for _, platform := range []string{"android", "ios"} {
		dir := filepath.Join(root, "scripts", platform)
		list(dir, func(e fs.DirEntry, full string) {
			name, ok := strings.CutSuffix(e.Name(), ".yaml")
			if !ok || !e.Type().IsRegular() {
				return
			}
			item := MobileItem{Kind: "script", Name: name, Platform: platform, Path: "/workspace/mobile/scripts/" + platform + "/" + e.Name(), Modified: modified(full)}
			var report struct {
				Grade string `json:"grade"`
			}
			if data, err := readSmall(filepath.Join(dir, name+".report.json")); err == nil && json.Unmarshal(data, &report) == nil {
				item.Grade = report.Grade
			}
			items = append(items, item)
		})
	}
	list(filepath.Join(root, "replays"), func(e fs.DirEntry, full string) {
		if !e.IsDir() {
			return
		}
		data, err := readSmall(filepath.Join(full, "report.json"))
		if err != nil {
			return
		}
		var report struct {
			Status   string `json:"status"`
			Segments []struct {
				Name string `json:"name"`
			} `json:"segments"`
		}
		_ = json.Unmarshal(data, &report)
		var names []string
		for _, s := range report.Segments {
			names = append(names, s.Name)
		}
		items = append(items, MobileItem{Kind: "replay", Name: strings.Join(names, ", "), Path: "/workspace/mobile/replays/" + e.Name() + "/report.json",
			Status: report.Status, Modified: modified(filepath.Join(full, "report.json"))})
	})
	sort.SliceStable(items, func(i, j int) bool { return items[i].Modified > items[j].Modified })
	return items, nil
}

// readSmall reads a file of at most 4 MB.
func readSmall(path string) ([]byte, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if st.Size() > 4<<20 {
		return nil, errors.New("too large")
	}
	return os.ReadFile(path)
}

// ---- the phones of this computer ------------------------------------------------

// appium is the member's Appium as this mode's toolbox runs it.
func (a *App) appium() (*localdevices.Appium, error) {
	if m := a.toolbox(); m.Appium != nil {
		return m.Appium, nil
	}
	return nil, errors.New("Spark runs no Appium in this mode")
}

// LocalDevicesCheck looks at what a phone of this computer needs.
func (a *App) LocalDevicesCheck() (localdevices.Report, error) {
	ap, err := a.appium()
	if err != nil {
		return localdevices.Report{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	return localdevices.Check(ctx, ap), nil
}

// AppiumDoctor runs Appium's own check of a driver's needs (uiautomator2, xcuitest).
func (a *App) AppiumDoctor(driver string) (string, error) {
	ap, err := a.appium()
	if err != nil {
		return "", err
	}
	return localdevices.Doctor(context.Background(), ap, driver)
}

// AppiumStart starts the member's Appium now.
func (a *App) AppiumStart() (localdevices.Status, error) {
	ap, err := a.appium()
	if err != nil {
		return localdevices.Status{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	_, err = ap.Ensure(ctx)
	return ap.Status(), err
}

// AppiumStop stops it.
func (a *App) AppiumStop() localdevices.Status {
	ap, err := a.appium()
	if err != nil {
		return localdevices.Status{State: "stopped"}
	}
	ap.Stop()
	return ap.Status()
}

// newAppium is the Appium a toolbox runs: the member's own, or in the demo a
// stand-in, this same program answering as one.
func (a *App) newAppium(dataDir string, demo bool) *localdevices.Appium {
	ap := &localdevices.Appium{LogDir: filepath.Join(dataDir, "logs")}
	if demo {
		self, _ := os.Executable()
		ap.Find = func() (localdevices.Program, error) {
			return localdevices.Program{Path: self, Args: []string{mockAppiumArg}}, nil
		}
	}
	return ap
}

// mockAppiumArg makes this executable answer as Appium, in the demo mode.
// Not a variable: Appium is started without Spark's own (EFP_...).
const mockAppiumArg = "--spark-demo-appium"
