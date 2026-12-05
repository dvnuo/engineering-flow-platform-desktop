package selfupdate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
	programPath = "/api/desktop/release/efp-desktop.exe"
	pagePath    = "/desktop/devices"

	maxProgram = 1 << 30 // a build larger than this is not a build
)

// Why a build cannot put a newer one in its own place; the member then
// fetches it from the Portal by hand.
const (
	BlockedUnsigned = "unsigned" // built without a key: it has nothing to check a release against
	BlockedFolder   = "folder"   // the program's folder cannot be written to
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
	// Key is the public half of the key this build takes releases from. A
	// build without one installs nothing by itself.
	Key     string
	Program string        // the running program
	Portal  func() string // the EFP Portal's address; empty when none is set
	HTTP    *http.Client
	Emit    func(State) // something the UI shows changed
	Quit    func()      // ends this build once the new one was started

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
	found, err := ask(ctx, u.client(), portal)
	if err != nil {
		// What was known before stays: one unanswered question changes nothing.
		return u.change(func(s *State) { s.Phase, s.Error = "", err.Error() }), err
	}

	next := State{Page: portal + pagePath, Checked: time.Now().Unix()}
	var offer *Release
	if found != nil {
		next.Required = Newer(found.Minimum, u.Version)
		if Newer(found.Version, u.Version) {
			switch {
			case found.Size <= 0 || found.Size > maxProgram:
				err = errors.New("the build on offer has a size that cannot be right, and was left alone")
			case u.Key == "":
				// Nothing to check it against: the member is told, and fetches it.
				next.Available, next.Size, next.Blocked = found.Version, found.Size, BlockedUnsigned
			default:
				if err = found.Verify(u.Key); err != nil {
					break
				}
				next.Available, next.Size = found.Version, found.Size
				if writable(filepath.Dir(u.Program)) {
					offer = found
				} else {
					next.Blocked = BlockedFolder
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

// ask fetches the Portal's word on the build it offers; nil when it offers none.
func ask(ctx context.Context, client *http.Client, portal string) (*Release, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, portal+releasePath, nil)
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
		case BlockedUnsigned:
			return errors.New("this build of EFP Desktop cannot update itself. Get the new one from the EFP Portal")
		case BlockedFolder:
			return errors.New("EFP Desktop cannot write to its own folder. Get the new build from the EFP Portal and put it there")
		}
		return errors.New("there is no newer build of EFP Desktop to install")
	}
	fresh, old := beside(u.Program)
	if err := u.install(ctx, *offer, portal, fresh, old); err != nil {
		_ = os.Remove(fresh)
		u.change(func(s *State) { s.Phase, s.Progress, s.Error = "", 0, err.Error() })
		return err
	}
	return nil
}

func (u *Updater) install(ctx context.Context, r Release, portal, fresh, old string) error {
	u.change(func(s *State) { s.Phase, s.Progress, s.Error = PhaseDownloading, 0, "" })
	if err := u.download(ctx, r, portal, fresh); err != nil {
		return err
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

// onPortal resolves where the Portal says the program is. An address that is
// not on the Portal itself is refused.
func onPortal(portal, target string) (string, error) {
	base, err := url.Parse(portal)
	if err != nil || base.Host == "" {
		return "", errors.New("no EFP Portal address is set")
	}
	if target == "" {
		target = programPath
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
// one that was signed: the size and the SHA-256 checksum.
func (u *Updater) download(ctx context.Context, r Release, portal, file string) error {
	address, err := onPortal(portal, r.URL)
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
		return errors.New("the download is not the build that was signed, and it was thrown away")
	}
	if runtime.GOOS == "windows" && !isWindowsProgram(file) {
		return errors.New("the download is not a Windows program, and it was thrown away")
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

// swap puts the new build where the running program is. Windows lets a
// running program be renamed, though not overwritten or removed: it is moved
// aside, and the new build that starts next removes it (Tidy).
func swap(program, fresh, old string) error {
	_ = os.Remove(old)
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
	_ = os.Remove(fresh)
	for range 30 {
		if err := os.Remove(old); err == nil || errors.Is(err, os.ErrNotExist) {
			return
		}
		time.Sleep(2 * time.Second)
	}
}
