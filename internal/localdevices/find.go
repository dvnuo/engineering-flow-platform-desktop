package localdevices

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"engineering-flow-platform-spark/internal/devices"
)

// ErrNoAppium is the answer on a computer without Appium.
var ErrNoAppium = errors.New("Appium is not on this computer. Install it with npm install -g appium, then appium driver install uiautomator2 (and xcuitest on a Mac)")

// errNoNode is the answer when Appium is there but Node.js, which runs it, is not.
var errNoNode = errors.New("Node.js, which runs Appium, was not found. Install Node.js and try again")

// Program is how to run the member's Appium. npm puts a script of its own in
// front of Appium, a .cmd file on Windows, which cannot be started without a
// console window; so Spark runs Node.js with Appium's own script instead.
type Program struct {
	Path string   // node, or the program itself when it is not a script
	Args []string // what comes before Appium's arguments: its script
	Node string   // Node.js, when it was found
}

// Command is Appium with these arguments.
func (p Program) Command(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, p.Path, append(append([]string{}, p.Args...), args...)...)
	hide(cmd)
	return cmd
}

// FindAppium finds the member's Appium: on the PATH, or where npm puts global
// packages. A program started from the Finder on a Mac does not get the PATH
// of a shell, hence the usual folders.
func FindAppium() (Program, error) {
	var places []string
	if p, err := exec.LookPath("appium"); err == nil {
		places = append(places, p)
	}
	home, _ := os.UserHomeDir()
	switch runtime.GOOS {
	case "windows":
		if dir := os.Getenv("APPDATA"); dir != "" {
			places = append(places, filepath.Join(dir, "npm", "appium.cmd"))
		}
	case "darwin":
		places = append(places, "/opt/homebrew/bin/appium", "/usr/local/bin/appium",
			filepath.Join(home, ".npm-global", "bin", "appium"), filepath.Join(home, ".volta", "bin", "appium"))
	default:
		places = append(places, "/usr/local/bin/appium", "/usr/bin/appium", filepath.Join(home, ".npm-global", "bin", "appium"))
	}
	var problem error = ErrNoAppium
	for _, place := range places {
		p, err := programAt(place)
		if err == nil {
			return p, nil
		}
		if errors.Is(err, errNoNode) {
			problem = err
		}
	}
	return Program{}, problem
}

// programAt is the Appium that a file found on the way names.
func programAt(place string) (Program, error) {
	info, err := os.Stat(place)
	if err != nil || info.IsDir() {
		return Program{}, ErrNoAppium
	}
	script := appiumScript(place)
	node := findNode(filepath.Dir(place))
	if script != "" {
		if node == "" {
			return Program{}, errNoNode
		}
		return Program{Path: node, Args: []string{script}, Node: node}, nil
	}
	if ext := strings.ToLower(filepath.Ext(place)); ext == ".cmd" || ext == ".bat" || ext == ".ps1" {
		return Program{}, ErrNoAppium // a script of npm's whose package is not beside it
	}
	return Program{Path: place, Node: node}, nil
}

// appiumScript is Appium's own script for a program npm made: beside a
// Windows .cmd in node_modules\appium, or where a link in a bin folder leads.
func appiumScript(place string) string {
	candidates := []string{filepath.Join(filepath.Dir(place), "node_modules", "appium")}
	if real, err := filepath.EvalSymlinks(place); err == nil {
		for d := filepath.Dir(real); d != filepath.Dir(d); d = filepath.Dir(d) {
			candidates = append(candidates, d)
			if filepath.Base(d) == "node_modules" {
				break
			}
		}
	}
	// A bin folder beside lib/node_modules (a Unix prefix).
	candidates = append(candidates, filepath.Join(filepath.Dir(filepath.Dir(place)), "lib", "node_modules", "appium"))
	for _, d := range candidates {
		if s := binOf(d); s != "" {
			return s
		}
	}
	return ""
}

// binOf is the script that Appium's package.json in dir names as its program.
func binOf(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return ""
	}
	var pkg struct {
		Name string          `json:"name"`
		Bin  json.RawMessage `json:"bin"`
	}
	if json.Unmarshal(data, &pkg) != nil || pkg.Name != "appium" {
		return ""
	}
	var rel string
	var one string
	var many map[string]string
	switch {
	case json.Unmarshal(pkg.Bin, &one) == nil && one != "":
		rel = one
	case json.Unmarshal(pkg.Bin, &many) == nil && many["appium"] != "":
		rel = many["appium"]
	default:
		rel = "index.js"
	}
	script := filepath.Join(dir, filepath.FromSlash(rel))
	if info, err := os.Stat(script); err == nil && !info.IsDir() {
		return script
	}
	return ""
}

// findNode is Node.js: on the PATH, else beside the program that was found
// (Homebrew's bin folder, or an npm prefix that holds node.exe).
func findNode(beside string) string {
	if p, err := exec.LookPath("node"); err == nil {
		return p
	}
	name := "node"
	if runtime.GOOS == "windows" {
		name = "node.exe"
	}
	places := []string{filepath.Join(beside, name)}
	switch runtime.GOOS {
	case "windows":
		if dir := os.Getenv("ProgramFiles"); dir != "" {
			places = append(places, filepath.Join(dir, "nodejs", name))
		}
	case "darwin":
		places = append(places, "/opt/homebrew/bin/node", "/usr/local/bin/node")
	default:
		places = append(places, "/usr/local/bin/node", "/usr/bin/node")
	}
	for _, p := range places {
		if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() {
			return p
		}
	}
	return ""
}

// AndroidSDK is the Android SDK the member has: the one the environment
// names, the one adb comes from, or the SDK's usual folder; "" for none.
func AndroidSDK() string {
	var places []string
	for _, v := range []string{"ANDROID_HOME", "ANDROID_SDK_ROOT"} {
		if dir := os.Getenv(v); dir != "" {
			places = append(places, dir)
		}
	}
	if adb, err := devices.Find(); err == nil {
		if tools := filepath.Dir(adb); strings.EqualFold(filepath.Base(tools), "platform-tools") {
			places = append(places, filepath.Dir(tools))
		}
	}
	home, _ := os.UserHomeDir()
	switch runtime.GOOS {
	case "windows":
		if dir := os.Getenv("LOCALAPPDATA"); dir != "" {
			places = append(places, filepath.Join(dir, "Android", "Sdk"))
		}
	case "darwin":
		places = append(places, filepath.Join(home, "Library", "Android", "sdk"))
	default:
		places = append(places, filepath.Join(home, "Android", "Sdk"))
	}
	for _, dir := range places {
		if info, err := os.Stat(filepath.Join(dir, "platform-tools")); err == nil && info.IsDir() {
			return dir
		}
	}
	return ""
}

// JavaHome is the Java the member has, which Appium's Android driver needs:
// the one JAVA_HOME names, else the one Android Studio carries, else the java
// on the PATH; "" for none.
func JavaHome() string {
	var places []string
	if dir := os.Getenv("JAVA_HOME"); dir != "" {
		places = append(places, dir)
	}
	switch runtime.GOOS {
	case "windows":
		for _, v := range []string{"ProgramFiles", "LOCALAPPDATA"} {
			if dir := os.Getenv(v); dir != "" {
				places = append(places, filepath.Join(dir, "Android", "Android Studio", "jbr"),
					filepath.Join(dir, "Programs", "Android Studio", "jbr"))
			}
		}
	case "darwin":
		places = append(places, "/Applications/Android Studio.app/Contents/jbr/Contents/Home")
		if out, err := exec.Command("/usr/libexec/java_home").Output(); err == nil {
			places = append(places, strings.TrimSpace(string(out)))
		}
	}
	if runtime.GOOS != "darwin" { // a Mac's /usr/bin/java is a stand-in that asks to install Java
		if java, err := exec.LookPath("java"); err == nil {
			if real, err := filepath.EvalSymlinks(java); err == nil {
				places = append(places, filepath.Dir(filepath.Dir(real)))
			}
		}
	}
	for _, dir := range places {
		if dir != "" && isFile(javaIn(dir)) {
			return dir
		}
	}
	return ""
}

func javaIn(home string) string {
	name := "java"
	if runtime.GOOS == "windows" {
		name = "java.exe"
	}
	return filepath.Join(home, "bin", name)
}

func isFile(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.Mode().IsRegular()
}

// environment is what Appium runs with: this computer's, without Spark's own
// settings, with the Android SDK and Java it needs when the member did not
// name them, and Node.js and adb on the PATH, since Appium's drivers start them.
func environment(node string) []string {
	var env []string
	var path string
	for _, pair := range os.Environ() {
		name, value, _ := strings.Cut(pair, "=")
		upper := strings.ToUpper(name)
		switch {
		case upper == "PATH":
			path = value
		case strings.HasPrefix(upper, "EFP_"), strings.HasPrefix(upper, "EFPD_"):
		default:
			env = append(env, pair)
		}
	}
	var front []string
	if node != "" {
		front = append(front, filepath.Dir(node))
	}
	if sdk := AndroidSDK(); sdk != "" {
		if os.Getenv("ANDROID_HOME") == "" && os.Getenv("ANDROID_SDK_ROOT") == "" {
			env = append(env, "ANDROID_HOME="+sdk)
		}
		front = append(front, filepath.Join(sdk, "platform-tools"))
	}
	if os.Getenv("JAVA_HOME") == "" {
		if home := JavaHome(); home != "" {
			env = append(env, "JAVA_HOME="+home)
		}
	}
	if path != "" {
		front = append(front, path)
	}
	return append(env, "PATH="+strings.Join(front, string(os.PathListSeparator)))
}
