package selfupdate

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"engineering-flow-platform-desktop/internal/fakeportal"
	"engineering-flow-platform-desktop/internal/platform"
)

// The test program doubles as the app in TestARunningProgramReplacesItself.
func TestMain(m *testing.M) {
	if os.Getenv(actEnv) == "1" {
		os.Exit(actAsApp())
	}
	os.Exit(m.Run())
}

func sumOf(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func TestAReleaseIsWhatTheKeySigned(t *testing.T) {
	private, public, err := NewKey()
	if err != nil {
		t.Fatal(err)
	}
	if again, err := PublicOf(private); err != nil || again != public {
		t.Fatalf("PublicOf = %q, %v; want %q", again, err, public)
	}
	sum := sumOf([]byte("MZ a build"))
	signature, err := Sign(private, "", "0.6.0", sum)
	if err != nil {
		t.Fatal(err)
	}
	good := Release{Version: "0.6.0", Size: 10, SHA256: sum, Signature: signature}
	if err := good.Verify(public, ""); err != nil {
		t.Fatalf("the signed release was refused: %v", err)
	}
	// The checksum may come in capitals; it is the same checksum.
	capitals := good
	capitals.SHA256 = strings.ToUpper(sum)
	if err := capitals.Verify(public, ""); err != nil {
		t.Fatalf("the same checksum in capitals was refused: %v", err)
	}

	_, another, _ := NewKey()
	changed := map[string]func(*Release){
		"another version":   func(r *Release) { r.Version = "0.7.0" },
		"the same, shorter": func(r *Release) { r.Version = "0.6" },
		"another program":   func(r *Release) { r.SHA256 = sumOf([]byte("MZ another build")) },
		"no signature":      func(r *Release) { r.Signature = "" },
		"not a signature":   func(r *Release) { r.Signature = "bm90IGEgc2lnbmF0dXJl" },
		"not a version":     func(r *Release) { r.Version = "newest" },
		"not a checksum":    func(r *Release) { r.SHA256 = "abc" },
	}
	for name, change := range changed {
		r := good
		change(&r)
		if err := r.Verify(public, ""); !errors.Is(err, ErrNotSigned) {
			t.Errorf("%s: Verify = %v, want ErrNotSigned", name, err)
		}
	}
	if err := good.Verify(another, ""); !errors.Is(err, ErrNotSigned) {
		t.Errorf("another key: Verify = %v, want ErrNotSigned", err)
	}
	if err := good.Verify("not a key", ""); err == nil || errors.Is(err, ErrNotSigned) {
		t.Errorf("a key that cannot be read: Verify = %v", err)
	}
	for _, bad := range [][3]string{{"not a key", "0.6.0", sum}, {private, "six", sum}, {private, "0.6.0", "abc"}, {public + "A", "0.6.0", sum}} {
		if _, err := Sign(bad[0], "", bad[1], bad[2]); err == nil {
			t.Errorf("Sign(%q, %q, …) made a signature", bad[0], bad[1])
		}
	}
}

func TestVersionsCompareAsNumbers(t *testing.T) {
	for _, pair := range [][2]string{{"0.10.0", "0.9.9"}, {"1.0", "0.99.99.99"}, {"0.5.1", "0.5"}, {"0.5.0.1", "0.5.0"}, {"2.0.0", "1.999999"}} {
		if !Newer(pair[0], pair[1]) || Newer(pair[1], pair[0]) {
			t.Errorf("%s should be newer than %s, and not the other way round", pair[0], pair[1])
		}
	}
	for _, pair := range [][2]string{{"0.5", "0.5.0"}, {"0.5.0", "0.5.0.0"}, {"", "0.1"}, {"0.1", ""}, {"v0.6", "0.5"}, {"0.6-beta", "0.5"}, {"6", "0.5"}, {"1.2.3.4.5", "0.5"}, {"0.1234567", "0.1"}} {
		if Newer(pair[0], pair[1]) {
			t.Errorf("%q must not count as newer than %q", pair[0], pair[1])
		}
	}
}

// bench is an app in a folder of its own, a Portal, and the key the app was built with.
type bench struct {
	t       *testing.T
	portal  *fakeportal.Server
	private string
	public  string
	program string
	updater *Updater
	started [][]string
	quit    int
	states  []State
}

const installed = "MZ the build that is running, 0.5.0"

func newBench(t *testing.T) *bench {
	t.Helper()
	private, public, err := NewKey()
	if err != nil {
		t.Fatal(err)
	}
	b := &bench{t: t, portal: fakeportal.New(), private: private, public: public}
	server := httptest.NewServer(b.portal)
	t.Cleanup(server.Close)
	b.program = filepath.Join(t.TempDir(), "efp-desktop.exe")
	if err := os.WriteFile(b.program, []byte(installed), 0o755); err != nil {
		t.Fatal(err)
	}
	b.updater = &Updater{
		// Windows, whatever system the test runs on: the bench's program is one file.
		Version: "0.5.0", Key: public, Program: b.program, Platform: platform.Windows,
		Portal: func() string { return server.URL },
		Emit:   func(s State) { b.states = append(b.states, s) },
		Quit:   func() { b.quit++ },
		Probe: func(_ context.Context, program string) (string, error) {
			data, err := os.ReadFile(program)
			if err != nil {
				return "", err
			}
			return string(data[strings.LastIndex(string(data), " ")+1:]), nil
		},
		Start: func(program string, args ...string) error {
			b.started = append(b.started, append([]string{program}, args...))
			return nil
		},
	}
	return b
}

// offer puts a build on the Portal, signed with the bench's key.
func (b *bench) offer(version string) []byte {
	b.t.Helper()
	program := []byte("MZ a newer build, " + version)
	signature, err := Sign(b.private, "", version, sumOf(program))
	if err != nil {
		b.t.Fatal(err)
	}
	b.portal.Offer(program, version, signature)
	return program
}

func (b *bench) check() (State, error) {
	b.t.Helper()
	return b.updater.Check(context.Background())
}

// unchanged fails unless the running program is still the one that was installed.
func (b *bench) unchanged() {
	b.t.Helper()
	if data, _ := os.ReadFile(b.program); string(data) != installed {
		b.t.Fatalf("the running program was replaced: %q", data)
	}
	fresh, old := beside(b.program)
	for _, left := range []string{fresh, old} {
		if _, err := os.Stat(left); err == nil {
			b.t.Fatalf("%s was left behind", filepath.Base(left))
		}
	}
	if len(b.started) != 0 || b.quit != 0 {
		b.t.Fatalf("the app was restarted: %v, quit %d", b.started, b.quit)
	}
}

func TestOnlyANewerSignedBuildIsOnOffer(t *testing.T) {
	b := newBench(t)

	st, err := b.check()
	if err != nil || st.Available != "" || st.Version != "0.5.0" || st.Checked == 0 || st.Error != "" {
		t.Fatalf("a Portal without a build: %+v, %v", st, err)
	}
	if !strings.HasSuffix(st.Page, "/desktop/download") {
		t.Fatalf("the page to get a build by hand: %q", st.Page)
	}

	program := b.offer("0.6.0")
	st, err = b.check()
	if err != nil || st.Available != "0.6.0" || st.Size != int64(len(program)) || st.Blocked != "" || st.Required {
		t.Fatalf("a newer signed build: %+v, %v", st, err)
	}

	// The same version again, or an older one, however well signed: an app is never taken back.
	for _, version := range []string{"0.5.0", "0.5", "0.4.9", "0.4.0"} {
		b.offer(version)
		if st, err := b.check(); err != nil || st.Available != "" {
			t.Fatalf("%s offered to 0.5.0: %+v, %v", version, st, err)
		}
		if err := b.updater.Install(context.Background()); err == nil {
			t.Fatalf("%s was installed over 0.5.0", version)
		}
	}
	b.unchanged()

	// A newer build that another key signed is not for this app.
	stranger, _, _ := NewKey()
	other := []byte("MZ somebody else's build, 0.9.0")
	signature, _ := Sign(stranger, "", "0.9.0", sumOf(other))
	b.portal.Offer(other, "0.9.0", signature)
	st, err = b.check()
	if !errors.Is(err, ErrNotSigned) || st.Available != "" || st.Error == "" {
		t.Fatalf("a build signed with another key: %+v, %v", st, err)
	}
	if err := b.updater.Install(context.Background()); !errors.Is(err, ErrNotSigned) {
		t.Fatalf("installing it: %v", err)
	}
	// A signature that was made for one version does not carry another.
	real := b.offer("0.6.0")
	signature, _ = Sign(b.private, "", "0.6.0", sumOf(real))
	b.portal.Offer(real, "0.8.0", signature)
	if st, err := b.check(); !errors.Is(err, ErrNotSigned) || st.Available != "" {
		t.Fatalf("0.6.0's signature on 0.8.0: %+v, %v", st, err)
	}
	b.unchanged()

	b.portal.Withdraw()
	if st, err := b.check(); err != nil || st.Available != "" || st.Error != "" {
		t.Fatalf("after the build was withdrawn: %+v, %v", st, err)
	}
}

func TestABuildThatCannotReplaceItselfSaysWhy(t *testing.T) {
	b := newBench(t)
	b.offer("0.6.0")

	b.updater.Key = "" // built without a key
	st, err := b.check()
	if err != nil || st.Available != "0.6.0" || st.Blocked != BlockedUnsigned {
		t.Fatalf("a build without a key: %+v, %v", st, err)
	}
	if err := b.updater.Install(context.Background()); err == nil {
		t.Fatal("a build without a key installed something")
	}
	b.unchanged()
	if b.portal.Downloads["efp-desktop"] != 0 {
		t.Fatal("a build without a key downloaded the program")
	}

	b.updater.Key = b.public
	b.updater.Program = filepath.Join(filepath.Dir(b.program), "no such folder", "efp-desktop.exe")
	st, err = b.check()
	if err != nil || st.Available != "0.6.0" || st.Blocked != BlockedFolder {
		t.Fatalf("a folder that cannot be written to: %+v, %v", st, err)
	}
	if err := b.updater.Install(context.Background()); err == nil {
		t.Fatal("installed into a folder that cannot be written to")
	}
	b.updater.Program = b.program
	b.unchanged()
}

func TestThePortalSaysWhenABuildIsTooOld(t *testing.T) {
	b := newBench(t)
	b.offer("0.6.0")
	for minimum, required := range map[string]bool{"": false, "0.5.0": false, "0.5": false, "0.4": false, "0.5.1": true, "0.6.0": true, "1.0": true, "newest": false} {
		b.portal.Minimum = minimum
		if st, err := b.check(); err != nil || st.Required != required || st.Available != "0.6.0" {
			t.Fatalf("minimum %q: %+v, %v", minimum, st, err)
		}
	}
	// Too old and nothing newer on offer: still said, so that the member is told.
	b.portal.Minimum = "0.7.0"
	b.offer("0.5.0")
	if st, err := b.check(); err != nil || !st.Required || st.Available != "" {
		t.Fatalf("too old with nothing newer: %+v, %v", st, err)
	}
}

func TestWithoutAPortalNothingIsAsked(t *testing.T) {
	b := newBench(t)
	b.offer("0.6.0")
	if st, _ := b.check(); st.Available != "0.6.0" {
		t.Fatalf("%+v", st)
	}
	b.updater.Portal = func() string { return "" }
	st, err := b.check()
	if err != nil || st.Available != "" || st.Page != "" || st.Version != "0.5.0" {
		t.Fatalf("with no Portal set: %+v, %v", st, err)
	}
	if err := b.updater.Install(context.Background()); err == nil {
		t.Fatal("installed without a Portal")
	}
	// A Portal that does not answer leaves what was known, and says so.
	b.updater.Portal = func() string { return "http://127.0.0.1:1" }
	if st, err := b.check(); err == nil || st.Error == "" || st.Phase != "" {
		t.Fatalf("a Portal that cannot be reached: %+v, %v", st, err)
	}
	b.unchanged()
}

func TestInstallPutsTheNewBuildInPlaceAndStartsIt(t *testing.T) {
	b := newBench(t)
	program := b.offer("0.6.0")
	if err := b.updater.Install(context.Background()); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(b.program); !bytes.Equal(data, program) {
		t.Fatalf("the program in place is %q", data)
	}
	fresh, old := beside(b.program)
	if filepath.Base(fresh) != "efp-desktop.new.exe" || filepath.Base(old) != "efp-desktop.old.exe" {
		t.Fatalf("the files beside the program: %s, %s", fresh, old)
	}
	if data, _ := os.ReadFile(old); string(data) != installed {
		t.Fatalf("the build that was replaced was not kept aside: %q", data)
	}
	if _, err := os.Stat(fresh); err == nil {
		t.Fatal("the download was left behind")
	}
	want := []string{b.program, "--after-update=" + strconv.Itoa(os.Getpid())}
	if len(b.started) != 1 || strings.Join(b.started[0], " ") != strings.Join(want, " ") {
		t.Fatalf("started %v, want %v", b.started, want)
	}
	if b.quit != 1 {
		t.Fatalf("the old build was asked to end %d times", b.quit)
	}
	if b.portal.Downloads["efp-desktop"] != 1 {
		t.Fatalf("downloaded %d times", b.portal.Downloads["efp-desktop"])
	}
	// The UI saw it happen: the download with its progress, then the restart.
	var phases []string
	for _, s := range b.states {
		if len(phases) == 0 || phases[len(phases)-1] != s.Phase {
			phases = append(phases, s.Phase)
		}
	}
	if got := strings.Join(phases, ","); got != "checking,,downloading,installing,restarting" {
		t.Fatalf("phases: %s", got)
	}
	if last := b.states[len(b.states)-1]; last.Progress != 1 || last.Error != "" {
		t.Fatalf("the last state: %+v", last)
	}

	// The new build, once it runs, removes what the update left.
	b.updater.Tidy()
	if _, err := os.Stat(old); err == nil {
		t.Fatal("the replaced build was not removed")
	}
}

func TestADownloadThatIsNotTheSignedBuildIsThrownAway(t *testing.T) {
	b := newBench(t)
	program := b.offer("0.6.0")

	other := bytes.Clone(program)
	other[3] ^= 0xff // the same size, another file
	for name, served := range map[string][]byte{"changed": other, "longer": append(bytes.Clone(program), 'x'), "shorter": program[:len(program)-1], "empty": {}} {
		b.portal.Swap(served)
		err := b.updater.Install(context.Background())
		if err == nil {
			t.Fatalf("%s: installed", name)
		}
		b.unchanged()
		if st := b.updater.State(); st.Phase != "" || st.Error != err.Error() || st.Available != "0.6.0" {
			t.Fatalf("%s: the state after a refused download: %+v", name, st)
		}
	}
}

func TestABuildThatDoesNotAnswerForItsVersionIsLeftOut(t *testing.T) {
	b := newBench(t)
	b.offer("0.6.0")
	probe := b.updater.Probe

	b.updater.Probe = func(context.Context, string) (string, error) { return "", errors.New("this PC refuses to run it") }
	if err := b.updater.Install(context.Background()); err == nil || !strings.Contains(err.Error(), "refuses to run it") {
		t.Fatalf("a build that does not run: %v", err)
	}
	b.unchanged()

	for _, said := range []string{"0.5.0", "0.7.0", "", "EFP Desktop"} {
		b.updater.Probe = func(context.Context, string) (string, error) { return said, nil }
		if err := b.updater.Install(context.Background()); err == nil {
			t.Fatalf("a build that says it is %q was installed as 0.6.0", said)
		}
		b.unchanged()
	}

	// When the new build cannot be started, the old one is back in its place.
	b.updater.Probe = probe
	b.updater.Start = func(string, ...string) error { return errors.New("no") }
	if err := b.updater.Install(context.Background()); err == nil {
		t.Fatal("no error when the new build could not be started")
	}
	b.unchanged()
}

func TestAnAddressOffThePortalIsRefused(t *testing.T) {
	for target, want := range map[string]string{
		"":                                     "https://portal.example/efp/api/desktop/release/efp-desktop.exe",
		"/api/desktop/release/efp-desktop.exe": "https://portal.example/efp/api/desktop/release/efp-desktop.exe",
		"https://portal.example/elsewhere.exe": "https://portal.example/elsewhere.exe",
		"https://other.example/efp.exe":        "",
		"http://portal.example/efp.exe":        "",
		"//other.example/efp.exe":              "",
	} {
		got, err := onPortal("https://portal.example/efp", target, "")
		if (err != nil) != (want == "") || got != want {
			t.Errorf("onPortal(%q) = %q, %v; want %q", target, got, err, want)
		}
	}
}

func TestEntryAnswersForTheVersionAndWaitsForTheOldBuild(t *testing.T) {
	var out bytes.Buffer
	if !Entry([]string{SelfCheckFlag}, "0.6.0", &out) || out.String() != "0.6.0\n" {
		t.Fatalf("asked its version, the app said %q", out.String())
	}
	out.Reset()
	if Entry(nil, "0.6.0", &out) || Entry([]string{"--after-update=nobody"}, "0.6.0", &out) || out.Len() != 0 {
		t.Fatalf("a plain start was taken for a question: %q", out.String())
	}

	// A build that was started by the one it replaces goes on only once that one has ended.
	sleeper := exec.Command(os.Args[0])
	sleeper.Env = append(os.Environ(), actEnv+"=1", actSleep+"=700ms")
	if err := sleeper.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan time.Time, 1)
	go func() {
		_ = sleeper.Wait()
		ended <- time.Now()
	}()
	if Entry([]string{afterUpdate + strconv.Itoa(sleeper.Process.Pid)}, "0.6.0", &out) {
		t.Fatal("a start after an update was taken for a question")
	}
	returned := time.Now()
	select {
	case at := <-ended:
		if returned.Before(at.Add(-200 * time.Millisecond)) {
			t.Fatalf("Entry returned %v before the old build ended", at.Sub(returned))
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Entry returned while the old build was still running")
	}
}

// --- the test program as the app ---

const (
	actEnv    = "SELFUPDATE_TEST_ACT_AS_APP"
	actSleep  = "SELFUPDATE_TEST_SLEEP"
	actPortal = "SELFUPDATE_TEST_PORTAL"
	actKey    = "SELFUPDATE_TEST_KEY"
	actReport = "SELFUPDATE_TEST_REPORT"
	stamp     = "\nversion="
)

// stamped is a copy of a program that knows which version it is: the version
// is written after its end, where a program is not looked at when it runs.
func stamped(program []byte, version string) []byte {
	return append(bytes.Clone(program), []byte(stamp+version+"\n")...)
}

func stampOf(file string) string {
	data, err := os.ReadFile(file)
	if err != nil {
		return ""
	}
	tail := data[max(0, len(data)-64):]
	at := bytes.LastIndex(tail, []byte(stamp))
	if at < 0 {
		return ""
	}
	return strings.TrimSpace(string(tail[at+len(stamp):]))
}

// actAsApp is the app's life as far as updates go: asked its version it
// answers; started by hand it installs what the Portal offers and ends;
// started after an update it tidies up.
func actAsApp() int {
	if pause, err := time.ParseDuration(os.Getenv(actSleep)); err == nil {
		time.Sleep(pause)
		return 0
	}
	self, err := os.Executable()
	if err != nil {
		return 3
	}
	version := stampOf(self)
	if Entry(os.Args[1:], version, os.Stdout) {
		return 0
	}
	note := func(line string) {
		if f, err := os.OpenFile(os.Getenv(actReport), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
			_, _ = f.WriteString(line + "\n")
			_ = f.Close()
		}
	}
	note(fmt.Sprintf("running %s %d", version, os.Getpid()))
	u := &Updater{Version: version, Key: os.Getenv(actKey), Program: self, Portal: func() string { return os.Getenv(actPortal) }}
	if len(os.Args) > 1 && strings.HasPrefix(os.Args[1], afterUpdate) {
		u.Tidy()
		note("tidied")
		return 0
	}
	quit := make(chan struct{})
	u.Quit = func() { close(quit) }
	if err := u.Install(context.Background()); err != nil {
		note("failed: " + err.Error())
		return 1
	}
	<-quit
	note("replaced")
	time.Sleep(300 * time.Millisecond) // an app takes a moment to close its window
	return 0
}

// The whole of it with real programs: a running program downloads a newer
// build of itself, asks it for its version, takes its place, starts it, and
// the new one waits for the old one and removes what was left.
func TestARunningProgramReplacesItself(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	program := filepath.Join(dir, "efp-desktop"+filepath.Ext(self))
	if err := os.WriteFile(program, stamped(body, "0.5.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	newer := stamped(body, "0.6.0")
	private, public, _ := NewKey()
	signature, err := Sign(private, "", "0.6.0", sumOf(newer))
	if err != nil {
		t.Fatal(err)
	}
	portal := fakeportal.New()
	portal.Offer(newer, "0.6.0", signature)
	server := httptest.NewServer(portal)
	defer server.Close()

	report := filepath.Join(dir, "report.txt")
	app := exec.Command(program)
	app.Env = append(os.Environ(), actEnv+"=1", actPortal+"="+server.URL, actKey+"="+public, actReport+"="+report)
	if out, err := app.CombinedOutput(); err != nil {
		said, _ := os.ReadFile(report)
		t.Fatalf("the old build ended with %v\n%s\n%s", err, out, said)
	}

	var lines []string
	for end := time.Now().Add(90 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		data, _ := os.ReadFile(report)
		lines = strings.Fields(strings.ReplaceAll(strings.TrimSpace(string(data)), "\n", " | "))
		if strings.HasSuffix(strings.TrimSpace(string(data)), "tidied") {
			break
		}
	}
	// running 0.5.0 <pid> | replaced | running 0.6.0 <pid> | tidied
	if len(lines) != 11 || lines[1] != "0.5.0" || lines[4] != "replaced" || lines[7] != "0.6.0" || lines[10] != "tidied" {
		t.Fatalf("the report: %v", lines)
	}
	if lines[2] == lines[8] {
		t.Fatalf("the new build is the old process: %v", lines)
	}
	if pid, err := strconv.Atoi(lines[8]); err == nil {
		waitForExit(pid, 20*time.Second) // so that its folder can be removed
	}
	if got, _ := os.ReadFile(program); !bytes.Equal(got, newer) {
		t.Fatalf("the program in place is not the new build (%d bytes, version %q)", len(got), stampOf(program))
	}
	left, _ := os.ReadDir(dir)
	var names []string
	for _, entry := range left {
		names = append(names, entry.Name())
	}
	if len(names) != 2 {
		t.Fatalf("left in the folder: %v", names)
	}
	if portal.Downloads["efp-desktop"] != 1 {
		t.Fatalf("downloaded %d times", portal.Downloads["efp-desktop"])
	}
}
