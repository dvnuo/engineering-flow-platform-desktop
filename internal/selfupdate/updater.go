package selfupdate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"engineering-flow-platform-desktop/internal/archive"
	"engineering-flow-platform-desktop/internal/platform"
)

const (
	// SelfCheckFlag makes the app say its version and end before it opens
	// anything. A build that was just downloaded is asked this before it
	// replaces the running one: a program this PC refuses to run, or one that
	// is not the version its release says, never gets that far.
	SelfCheckFlag = "--self-check"
	// afterUpdate is how the new build is started by the one it replaced,
	// with that one's process id: only one copy of the app runs at a time, so
	// the new one waits for the old one to be gone.
	afterUpdate = "--after-update="

	releasePath = "/api/desktop/release"
	pagePath    = "/desktop/download" // the page with the builds, which needs no sign-in

	maxProgram = 1 << 30 // a build larger than this is not a build
	// What a Mac build may hold once unpacked.
	maxAppFiles = 20000
	maxAppBytes = 2 << 30
)

// Why a build cannot put a newer one in its own place; the member then
// fetches it from the Portal by hand.
const (
	BlockedFolder = "folder" // the program's folder cannot be written to
	// BlockedPlain: the Portal is reached without HTTPS. The build is taken
	// as the Portal describes it, so the connection to it must be one nobody
	// on the way can change.
	BlockedPlain = "http"
)

// What the updater is doing, as the UI shows it.
const (
	PhaseChecking    = "checking"
	PhaseDownloading = "downloading"
	PhaseInstalling  = "installing"
	PhaseRestarting  = "restarting"
)

// State is everything the UI shows about the app's own version.
type State struct {
	Version   string  `json:"version"`   // this build
	Available string  `json:"available"` // a newer build on offer; empty when there is none
	Size      int64   `json:"size"`      // what installing it downloads, in bytes
	Required  bool    `json:"required"`  // the Portal no longer answers this build
	Blocked   string  `json:"blocked"`   // why this build cannot install it by itself; empty when it can
	Page      string  `json:"page"`      // where the member gets a build by hand
	Phase     string  `json:"phase"`
	Progress  float64 `json:"progress"` // 0 to 1 while downloading
	Error     string  `json:"error"`    // why the last check or install failed
	Checked   int64   `json:"checked"`  // when the Portal last answered, in Unix seconds
}

// Entry looks at how the app was started, first thing. It reports true when
// the app was only asked its version and has answered. When the app was
// started by the build it replaces, Entry returns once that build has ended.
func Entry(args []string, version string, out io.Writer) bool {
	for _, arg := range args {
		if arg == SelfCheckFlag {
			fmt.Fprintln(out, version)
			return true
		}
	}
	for _, arg := range args {
		if pid, ok := strings.CutPrefix(arg, afterUpdate); ok {
			if n, err := strconv.Atoi(pid); err == nil && n > 0 {
				waitForExit(n, time.Minute)
			}
		}
	}
	return false
}

// Updater checks for a newer build and installs it.
type Updater struct {
	Version string // this build
	Program string // the running program
	// Platform is what this build runs on, as the Portal names it
	// (internal/platform). Empty: this computer's.
	Platform string
	Portal   func() string // the EFP Portal's address; empty when none is set
	HTTP     *http.Client
	Emit     func(State) // something the UI shows changed
	Quit     func()      // ends this build once the new one was started

	// Probe asks a program which version it is, and Start starts the new
	// build. The tests replace them; left empty, the program is run.
	Probe func(ctx context.Context, program string) (string, error)
	Start func(program string, args ...string) error

	run    sync.Mutex // one check or install at a time
	mu     sync.Mutex
	state  State
	offer  *Release // the newer build, when this build may install it
	portal string   // the Portal the offer came from
}

func (u *Updater) client() *http.Client {
	if u.HTTP != nil {
		return u.HTTP
	}
	return http.DefaultClient
}

func (u *Updater) runsOn() string {
	if u.Platform != "" {
		return u.Platform
	}
	return platform.Name()
}

// appOf returns the Mac app a program is the program of, the folder
// <name>.app with the program at Contents/MacOS in it. It is empty for any
// other program, which is then what an update replaces.
func appOf(program string) string {
	macOS := filepath.Dir(program)
	contents := filepath.Dir(macOS)
	app := filepath.Dir(contents)
	if filepath.Base(macOS) == "MacOS" && filepath.Base(contents) == "Contents" && strings.HasSuffix(app, ".app") {
		return app
	}
	return ""
}

// place is what an update replaces: the app on a Mac, the program elsewhere.
func (u *Updater) place() string {
	if app := appOf(u.Program); app != "" {
		return app
	}
	return u.Program
}

// State is what is known now.
func (u *Updater) State() State {
	u.mu.Lock()
	defer u.mu.Unlock()
	st := u.state
	st.Version = u.Version
	return st
}

// change edits the state and tells the UI.
func (u *Updater) change(edit func(*State)) State {
	u.mu.Lock()
	edit(&u.state)
	u.mu.Unlock()
	st := u.State()
	if u.Emit != nil {
		u.Emit(st)
	}
	return st
}

// Check asks the Portal which build is on offer.
func (u *Updater) Check(ctx context.Context) (State, error) {
	u.run.Lock()
	defer u.run.Unlock()
	return u.check(ctx)
}

func (u *Updater) check(ctx context.Context) (State, error) {
	portal := ""
	if u.Portal != nil {
		portal = strings.TrimRight(u.Portal(), "/")
	}
	if portal == "" {
		u.mu.Lock()
		u.offer, u.portal = nil, ""
		u.mu.Unlock()
		return u.change(func(s *State) { *s = State{} }), nil
	}
	u.change(func(s *State) { s.Phase = PhaseChecking })
	found, err := ask(ctx, u.client(), portal, u.runsOn())
	if err != nil {
		// What was known before stays: one unanswered question changes nothing.
		return u.change(func(s *State) { s.Phase, s.Error = "", err.Error() }), err
	}

	next := State{Page: portal + pagePath, Checked: time.Now().Unix()}
	var offer *Release
	if found != nil {
		next.Required = Newer(found.Minimum, u.Version)
		if Newer(found.Version, u.Version) {
			if err = found.usableOn(u.runsOn()); err == nil {
				next.Available, next.Size = found.Version, found.Size
				switch {
				case !secure(portal):
					next.Blocked = BlockedPlain
				case !writable(filepath.Dir(u.place())):
					next.Blocked = BlockedFolder
				default:
					offer = found
				}
			}
		}
	}
	if err != nil {
		next.Error = err.Error()
	}
	u.mu.Lock()
	u.offer, u.portal = offer, portal
	u.mu.Unlock()
	return u.change(func(s *State) { *s = next }), err
}

// ask fetches the Portal's word on the build it offers for a platform; nil
// when it offers none.
func ask(ctx context.Context, client *http.Client, portal, on string) (*Release, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, portal+platform.WithQuery(releasePath, on), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("the EFP Portal cannot be reached: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the EFP Portal answered %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return nil, fmt.Errorf("the EFP Portal cannot be reached: %w", err)
	}
	var found Release
	if err := json.Unmarshal(data, &found); err != nil {
		return nil, errors.New("the EFP Portal's answer about the app's builds could not be read")
	}
	return &found, nil
}

// Install fetches the newer build, puts it in this build's place, starts it
// and ends this one. It returns once the new build was started, or with the
// reason nothing changed.
func (u *Updater) Install(ctx context.Context) error {
	u.run.Lock()
	defer u.run.Unlock()
	// Asked again: the offer may be another one than the one that was shown.
	if _, err := u.check(ctx); err != nil {
		return err
	}
	u.mu.Lock()
	offer, portal, blocked := u.offer, u.portal, u.state.Blocked
	u.mu.Unlock()
	if offer == nil {
		switch blocked {
		case BlockedFolder:
			return errors.New("EFP Desktop cannot write to its own folder. Get the new build from the EFP Portal and put it there")
		case BlockedPlain:
			return errors.New("the EFP Portal is reached without HTTPS, so EFP Desktop does not update itself from it. Get the new build from the EFP Portal")
		}
		return errors.New("there is no newer build of EFP Desktop to install")
	}
	var err error
	if app := appOf(u.Program); app != "" {
		err = u.installApp(ctx, *offer, portal, app)
	} else {
		fresh, old := beside(u.Program)
		if err = u.install(ctx, *offer, portal, fresh, old); err != nil {
			_ = os.Remove(fresh)
		}
	}
	if err != nil {
		u.change(func(s *State) { s.Phase, s.Progress, s.Error = "", 0, err.Error() })
		return err
	}
	return nil
}

// installApp is install for a Mac. The download is a zip of the app; it is
// unpacked next to the running app, asked which version it is, and put in the
// running app's place, which is a folder and moves aside whole.
func (u *Updater) installApp(ctx context.Context, r Release, portal, app string) error {
	packed, unpacked, old := besideApp(app)
	defer func() {
		_ = os.Remove(packed)
		_ = os.RemoveAll(unpacked)
	}()
	u.change(func(s *State) { s.Phase, s.Progress, s.Error = PhaseDownloading, 0, "" })
	if err := u.download(ctx, r, portal, packed); err != nil {
		return err
	}
	if !isZip(packed) {
		return errors.New("the download is not a Mac app, and it was thrown away")
	}
	u.change(func(s *State) { s.Phase, s.Progress = PhaseInstalling, 1 })
	_ = os.RemoveAll(unpacked)
	fresh, err := unpackApp(packed, unpacked)
	if err != nil {
		return fmt.Errorf("the new build could not be unpacked and was left out: %w", err)
	}
	program := programIn(fresh, filepath.Base(u.Program))
	if program == "" {
		return errors.New("the download holds no EFP Desktop, and it was thrown away")
	}
	probe := u.Probe
	if probe == nil {
		probe = askVersion
	}
	said, err := probe(ctx, program)
	if err != nil {
		return fmt.Errorf("the new build did not run on this Mac and was left out: %w", err)
	}
	if !Valid(said) || Newer(said, r.Version) || Newer(r.Version, said) {
		return fmt.Errorf("the new build says it is version %q, not %s, and was left out", said, r.Version)
	}
	if err := swap(app, fresh, old); err != nil {
		return err
	}
	u.change(func(s *State) { s.Phase = PhaseRestarting })
	start := u.Start
	if start == nil {
		start = startProgram
	}
	if err := start(filepath.Join(app, "Contents", "MacOS", filepath.Base(program)), afterUpdate+strconv.Itoa(os.Getpid())); err != nil {
		// Back to how it was: this build goes on running from its own place.
		_ = os.Rename(app, fresh)
		_ = os.Rename(old, app)
		return fmt.Errorf("the new build could not be started: %w", err)
	}
	if u.Quit != nil {
		u.Quit()
	}
	return nil
}

// programIn finds the program in a Mac app: the one with the running
// program's name or, in a build whose program is named otherwise, the one
// program there is. It is empty when there is none to tell.
func programIn(app, name string) string {
	folder := filepath.Join(app, "Contents", "MacOS")
	if info, err := os.Lstat(filepath.Join(folder, name)); err == nil && info.Mode().IsRegular() {
		return filepath.Join(folder, name)
	}
	entries, err := os.ReadDir(folder)
	if err != nil {
		return ""
	}
	found := ""
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			continue
		}
		if found != "" {
			return "" // more than one, and none of them named as this one
		}
		found = filepath.Join(folder, entry.Name())
	}
	return found
}

// besideApp names what an update keeps next to a Mac app for a moment: the
// download, the folder it is unpacked into, and the app that was replaced.
// Their names start with a dot, so the Finder does not show them.
func besideApp(app string) (packed, unpacked, old string) {
	base := filepath.Join(filepath.Dir(app), "."+strings.TrimSuffix(filepath.Base(app), ".app"))
	return base + ".new.zip", base + ".new", base + ".old.app"
}

// unpackApp unpacks a Mac build into dir and returns the app in it: the one
// folder at the top whose name ends in .app.
func unpackApp(packed, dir string) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	// What the Finder's own archives add beside the app is left out.
	extra := func(name string) bool { return name == "__MACOSX" || strings.HasPrefix(name, "__MACOSX/") }
	if _, err := archive.Unzip(packed, dir, archive.Limits{Entries: maxAppFiles, Bytes: maxAppBytes}, extra); err != nil {
		return "", err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	found := ""
	for _, entry := range entries {
		if entry.IsDir() && strings.HasSuffix(entry.Name(), ".app") {
			if found != "" {
				return "", errors.New("the download holds more than one app")
			}
			found = filepath.Join(dir, entry.Name())
		}
	}
	if found == "" {
		return "", errors.New("the download holds no app")
	}
	return found, nil
}

func isZip(file string) bool {
	f, err := os.Open(file)
	if err != nil {
		return false
	}
	defer f.Close()
	var head [4]byte
	_, err = io.ReadFull(f, head[:])
	return err == nil && string(head[:]) == "PK\x03\x04"
}

func (u *Updater) install(ctx context.Context, r Release, portal, fresh, old string) error {
	u.change(func(s *State) { s.Phase, s.Progress, s.Error = PhaseDownloading, 0, "" })
	if err := u.download(ctx, r, portal, fresh); err != nil {
		return err
	}
	if runtime.GOOS == "windows" && !isWindowsProgram(fresh) {
		return errors.New("the download is not a Windows program, and it was thrown away")
	}
	u.change(func(s *State) { s.Phase, s.Progress = PhaseInstalling, 1 })
	probe := u.Probe
	if probe == nil {
		probe = askVersion
	}
	said, err := probe(ctx, fresh)
	if err != nil {
		return fmt.Errorf("the new build did not run on this PC and was left out: %w", err)
	}
	if !Valid(said) || Newer(said, r.Version) || Newer(r.Version, said) {
		return fmt.Errorf("the new build says it is version %q, not %s, and was left out", said, r.Version)
	}
	if err := swap(u.Program, fresh, old); err != nil {
		return err
	}
	u.change(func(s *State) { s.Phase = PhaseRestarting })
	start := u.Start
	if start == nil {
		start = startProgram
	}
	if err := start(u.Program, afterUpdate+strconv.Itoa(os.Getpid())); err != nil {
		// Back to how it was: this build goes on running from its own place.
		_ = os.Rename(u.Program, fresh)
		_ = os.Rename(old, u.Program)
		return fmt.Errorf("the new build could not be started: %w", err)
	}
	if u.Quit != nil {
		u.Quit()
	}
	return nil
}

// onPortal resolves where the Portal says the build for a platform is. An
// address that is not on the Portal itself is refused.
func onPortal(portal, target, on string) (string, error) {
	base, err := url.Parse(portal)
	if err != nil || base.Host == "" {
		return "", errors.New("no EFP Portal address is set")
	}
	if target == "" {
		target = releasePath + "/" + platform.AppFile(on)
	}
	ref, err := url.Parse(target)
	if err != nil {
		return "", err
	}
	full := ref
	if !ref.IsAbs() && ref.Host == "" {
		full = base.JoinPath(ref.Path)
		full.RawQuery = ref.RawQuery
	}
	if full.Scheme != base.Scheme || full.Host != base.Host {
		return "", fmt.Errorf("%s is not on the EFP Portal", target)
	}
	return full.String(), nil
}

// download fetches the build to a file and fails unless it is exactly the
// one the Portal described: the size and the SHA-256 checksum.
func (u *Updater) download(ctx context.Context, r Release, portal, file string) error {
	address, err := onPortal(portal, r.URL, u.runsOn())
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	resp, err := u.client().Do(req)
	if err != nil {
		return fmt.Errorf("the new build could not be downloaded: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("the new build could not be downloaded: the EFP Portal answered %s", resp.Status)
	}
	out, err := os.OpenFile(file, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	sum := sha256.New()
	shown := 0.0
	count := &counter{report: func(done int64) {
		if part := float64(done) / float64(r.Size); part-shown >= 0.01 && part <= 1 {
			shown = part
			u.change(func(s *State) { s.Progress = part })
		}
	}}
	// One byte more than expected is read, so that a longer file is noticed.
	_, err = io.Copy(io.MultiWriter(out, sum, count), io.LimitReader(resp.Body, r.Size+1))
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("the new build could not be downloaded: %w", err)
	}
	if count.done != r.Size {
		return fmt.Errorf("the download is %d bytes, the release says %d, and it was thrown away", count.done, r.Size)
	}
	if got := hex.EncodeToString(sum.Sum(nil)); !strings.EqualFold(got, r.SHA256) {
		return errors.New("the download is not the build the EFP Portal described, and it was thrown away")
	}
	return nil
}

type counter struct {
	done   int64
	report func(int64)
}

func (c *counter) Write(p []byte) (int, error) {
	c.done += int64(len(p))
	c.report(c.done)
	return len(p), nil
}

func isWindowsProgram(file string) bool {
	f, err := os.Open(file)
	if err != nil {
		return false
	}
	defer f.Close()
	var head [2]byte
	_, err = io.ReadFull(f, head[:])
	return err == nil && string(head[:]) == "MZ"
}

// beside names the two files an update keeps next to the program for a
// moment: the download, and the build that was replaced.
func beside(program string) (fresh, old string) {
	ext := filepath.Ext(program)
	base := strings.TrimSuffix(program, ext)
	return base + ".new" + ext, base + ".old" + ext
}

// secure says whether a Portal address is one a build may be installed from
// by itself: HTTPS, or this computer (the tests and the stand-ins).
func secure(portal string) bool {
	u, err := url.Parse(portal)
	if err != nil {
		return false
	}
	if u.Scheme == "https" {
		return true
	}
	if u.Scheme != "http" {
		return false
	}
	host := u.Hostname()
	ip := net.ParseIP(host)
	return host == "localhost" || ip != nil && ip.IsLoopback()
}

// writable says whether files can be made in a folder. An app that was put
// under Program Files cannot replace itself, and says so before it tries.
func writable(dir string) bool {
	f, err := os.CreateTemp(dir, ".efp-desktop-*")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	return os.Remove(name) == nil
}

// swap puts the new build where the running one is: a program, or on a Mac
// the app, a folder. Windows lets a running program be renamed, though not
// overwritten or removed: it is moved aside, and the new build that starts
// next removes it (Tidy).
func swap(program, fresh, old string) error {
	_ = os.RemoveAll(old)
	if err := os.Rename(program, old); err != nil {
		return fmt.Errorf("the running program could not be moved aside: %w", err)
	}
	if err := os.Rename(fresh, program); err != nil {
		_ = os.Rename(old, program)
		return fmt.Errorf("the new build could not be put in place: %w", err)
	}
	return nil
}

// askVersion runs a program with SelfCheckFlag and returns what it says.
func askVersion(ctx context.Context, program string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, SelfCheckFlag)
	quiet(cmd)
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func startProgram(program string, args ...string) error {
	if app := appOf(program); app != "" && runtime.GOOS == "darwin" {
		// A Mac app is started by the system, as a click on it does: a copy
		// of its own (-n), since the one being replaced is still running.
		return exec.Command("/usr/bin/open", append([]string{"-n", app, "--args"}, args...)...).Run()
	}
	cmd := exec.Command(program, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// Tidy removes what an update left next to the program: a download that was
// cut short, and the build that was replaced. That build may still be ending,
// and Windows keeps its file until it has, so it is tried for a while.
func (u *Updater) Tidy() {
	fresh, old := beside(u.Program)
	if app := appOf(u.Program); app != "" {
		var unpacked string
		fresh, unpacked, old = besideApp(app)
		_ = os.RemoveAll(unpacked)
	}
	_ = os.Remove(fresh)
	for range 30 {
		if err := os.RemoveAll(old); err == nil {
			return
		}
		time.Sleep(2 * time.Second)
	}
}
