package selfupdate

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"engineering-flow-platform-desktop/internal/archive"
	"engineering-flow-platform-desktop/internal/platform"
)

// A Mac build is an app, a folder, and its release a zip of the folder. What
// the updater does with one depends on where the running program is, not on
// the system the test runs on, so these run everywhere.

func macProgram(version string) string { return "\xcf\xfa\xed\xfe a Mac build, " + version }

// writeApp makes an app whose program says which version it is.
func writeApp(t *testing.T, app, version string) {
	t.Helper()
	for name, data := range map[string]string{
		"Contents/Info.plist":              "<plist>" + version + "</plist>",
		"Contents/MacOS/efp-desktop":       macProgram(version),
		"Contents/Resources/iconfile.icns": "icns",
	} {
		path := filepath.Join(app, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

// newMacBench is the bench with the app installed as a Mac has it.
func newMacBench(t *testing.T) *bench {
	t.Helper()
	b := newBench(t)
	app := filepath.Join(t.TempDir(), "EFP Desktop.app")
	writeApp(t, app, "0.5.0")
	b.program = filepath.Join(app, "Contents", "MacOS", "efp-desktop")
	b.updater.Program = b.program
	b.updater.Platform = platform.Mac
	return b
}

// packedApp is a Mac release: a zip of an app of the given version.
func packedApp(t *testing.T, version string) []byte {
	t.Helper()
	dir := t.TempDir()
	app := filepath.Join(dir, "EFP Desktop.app")
	writeApp(t, app, version)
	file := filepath.Join(dir, platform.AppFile(platform.Mac))
	if err := archive.ZipFolder(app, file); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// offerMac puts a file on the Portal as the Mac build of a version, signed for a Mac.
func (b *bench) offerMac(version string, file []byte) {
	b.t.Helper()
	signature, err := Sign(b.private, platform.Mac, version, sumOf(file))
	if err != nil {
		b.t.Fatal(err)
	}
	b.portal.OfferFor(platform.Mac, file, version, signature)
}

// macUnchanged fails unless the running app is still the one that was installed.
func (b *bench) macUnchanged() {
	b.t.Helper()
	if data, _ := os.ReadFile(b.program); string(data) != macProgram("0.5.0") {
		b.t.Fatalf("the running app was replaced: %q", data)
	}
	packed, unpacked, old := besideApp(appOf(b.program))
	for _, left := range []string{packed, unpacked, old} {
		if _, err := os.Stat(left); err == nil {
			b.t.Fatalf("%s was left behind", filepath.Base(left))
		}
	}
	if len(b.started) != 0 || b.quit != 0 {
		b.t.Fatalf("the app was restarted: %v, quit %d", b.started, b.quit)
	}
}

func TestAReleaseIsForThePlatformItWasSignedFor(t *testing.T) {
	private, public, _ := NewKey()
	sum := sumOf([]byte("PK a Mac build"))
	forMac, err := Sign(private, platform.Mac, "0.6.0", sum)
	if err != nil {
		t.Fatal(err)
	}
	forWindows, _ := Sign(private, "", "0.6.0", sum)
	named, _ := Sign(private, platform.Windows, "0.6.0", sum)
	if forMac == forWindows || named != forWindows {
		t.Fatal("a Mac's signature must differ from Windows', and Windows' be the same whether or not it is named")
	}

	mac := Release{Version: "0.6.0", Platform: platform.Mac, Size: 14, SHA256: sum, Signature: forMac}
	if err := mac.Verify(public, platform.Mac); err != nil {
		t.Fatalf("a Mac refused its own release: %v", err)
	}
	windows := Release{Version: "0.6.0", Size: 14, SHA256: sum, Signature: forWindows}
	for _, on := range []string{"", platform.Windows} {
		said := windows
		said.Platform = on
		if err := said.Verify(public, platform.Windows); err != nil {
			t.Fatalf("Windows refused its own release (platform %q): %v", on, err)
		}
	}

	refused := map[string]struct {
		release Release
		on      string
	}{
		"a Mac's release on Windows":              {mac, platform.Windows},
		"a Windows release on a Mac":              {windows, platform.Mac},
		"a Windows signature under a Mac's name":  {Release{Version: "0.6.0", Platform: platform.Mac, SHA256: sum, Signature: forWindows}, platform.Mac},
		"a Mac's signature without the name":      {Release{Version: "0.6.0", SHA256: sum, Signature: forMac}, platform.Mac},
		"a Mac's signature under Windows' name":   {Release{Version: "0.6.0", Platform: platform.Windows, SHA256: sum, Signature: forMac}, platform.Windows},
		"another kind of Mac":                     {mac, "darwin-amd64"},
		"a release named for another kind of Mac": {Release{Version: "0.6.0", Platform: "darwin-amd64", SHA256: sum, Signature: forMac}, platform.Mac},
	}
	for name, c := range refused {
		if err := c.release.Verify(public, c.on); !errors.Is(err, ErrNotSigned) {
			t.Errorf("%s: Verify = %v, want ErrNotSigned", name, err)
		}
	}
	for _, bad := range []string{"mac", "darwin-arm64\n0.9.0", "Darwin-ARM64", "darwin_arm64"} {
		if _, err := Sign(private, bad, "0.6.0", sum); err == nil {
			t.Errorf("Sign made a signature for the platform %q", bad)
		}
	}
}

func TestAMacAsksForItsOwnBuildAndTakesNoOther(t *testing.T) {
	b := newMacBench(t)

	// The Portal offers a Windows build only: nothing for a Mac.
	b.offer("0.6.0")
	if st, err := b.check(); err != nil || st.Available != "" {
		t.Fatalf("a Windows build offered to a Mac: %+v, %v", st, err)
	}

	file := packedApp(t, "0.6.0")
	b.offerMac("0.6.0", file)
	st, err := b.check()
	if err != nil || st.Available != "0.6.0" || st.Size != int64(len(file)) || st.Blocked != "" {
		t.Fatalf("a Mac build offered to a Mac: %+v, %v", st, err)
	}

	// The same file under the signature a Windows release would carry.
	windows, _ := Sign(b.private, "", "0.6.0", sumOf(file))
	b.portal.OfferFor(platform.Mac, file, "0.6.0", windows)
	if st, err := b.check(); !errors.Is(err, ErrNotSigned) || st.Available != "" {
		t.Fatalf("a Windows signature on a Mac's build: %+v, %v", st, err)
	}
	if err := b.updater.Install(context.Background()); !errors.Is(err, ErrNotSigned) {
		t.Fatalf("installing it: %v", err)
	}
	b.macUnchanged()

	// And the other way round: a Windows app is not handed a Mac's build.
	w := newBench(t)
	mac, _ := Sign(w.private, platform.Mac, "0.6.0", sumOf(file))
	w.portal.Offer(file, "0.6.0", mac)
	if st, err := w.check(); !errors.Is(err, ErrNotSigned) || st.Available != "" {
		t.Fatalf("a Mac's signature offered to Windows: %+v, %v", st, err)
	}
	w.unchanged()
}

func TestAMacInstallReplacesTheWholeAppAndStartsIt(t *testing.T) {
	b := newMacBench(t)
	app := appOf(b.program)
	if filepath.Base(app) != "EFP Desktop.app" || b.updater.place() != app {
		t.Fatalf("the app of %s is %q", b.program, app)
	}
	b.offerMac("0.6.0", packedApp(t, "0.6.0"))
	if err := b.updater.Install(context.Background()); err != nil {
		t.Fatal(err)
	}

	if data, _ := os.ReadFile(b.program); string(data) != macProgram("0.6.0") {
		t.Fatalf("the program in place is %q", data)
	}
	if data, _ := os.ReadFile(filepath.Join(app, "Contents", "Info.plist")); string(data) != "<plist>0.6.0</plist>" {
		t.Fatalf("the rest of the app was not replaced with it: %q", data)
	}
	packed, unpacked, old := besideApp(app)
	if filepath.Base(packed) != ".EFP Desktop.new.zip" || filepath.Base(unpacked) != ".EFP Desktop.new" || filepath.Base(old) != ".EFP Desktop.old.app" {
		t.Fatalf("what is kept beside the app: %s, %s, %s", packed, unpacked, old)
	}
	if data, _ := os.ReadFile(filepath.Join(old, "Contents", "MacOS", "efp-desktop")); string(data) != macProgram("0.5.0") {
		t.Fatalf("the app that was replaced was not kept aside: %q", data)
	}
	for _, left := range []string{packed, unpacked} {
		if _, err := os.Stat(left); err == nil {
			t.Fatalf("%s was left behind", filepath.Base(left))
		}
	}
	want := []string{b.program, "--after-update=" + strconv.Itoa(os.Getpid())}
	if len(b.started) != 1 || strings.Join(b.started[0], " ") != strings.Join(want, " ") || b.quit != 1 {
		t.Fatalf("started %v (quit %d), want %v", b.started, b.quit, want)
	}
	if b.portal.Downloads["efp-desktop"] != 1 {
		t.Fatalf("the build was downloaded %d times", b.portal.Downloads["efp-desktop"])
	}

	// The build that starts next clears away the one it replaced.
	b.updater.Tidy()
	if _, err := os.Stat(old); err == nil {
		t.Fatal("the app that was replaced is still there")
	}
}

// zipOf packs loose files, for downloads that are not the app.
func zipOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, data := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.Write([]byte(data))
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestAMacDownloadThatIsNotTheAppChangesNothing(t *testing.T) {
	cases := map[string]struct {
		file []byte
		said string
	}{
		"not a zip":                     {[]byte("MZ the Windows program under the Mac's name, 0.6.0"), "not a Mac app"},
		"a zip without an app":          {zipOf(t, map[string]string{"README.txt": "no app here"}), "holds no app"},
		"two apps":                      {zipOf(t, map[string]string{"A.app/Contents/MacOS/efp-desktop": macProgram("0.6.0"), "B.app/Contents/MacOS/efp-desktop": macProgram("0.6.0")}), "more than one app"},
		"an app without the program":    {zipOf(t, map[string]string{"EFP Desktop.app/Contents/Info.plist": "<plist/>"}), "holds no EFP Desktop"},
		"a file that leaves the folder": {zipOf(t, map[string]string{"EFP Desktop.app/Contents/MacOS/efp-desktop": macProgram("0.6.0"), "../escaped.txt": "x"}), "could not be unpacked"},
		"another version than it says":  {packedApp(t, "0.7.0"), `says it is version "0.7.0", not 0.6.0`},
	}
	for name, c := range cases {
		b := newMacBench(t)
		b.offerMac("0.6.0", c.file)
		err := b.updater.Install(context.Background())
		if err == nil || !strings.Contains(err.Error(), c.said) {
			t.Errorf("%s: Install = %v, want one that says %q", name, err, c.said)
		}
		b.macUnchanged()
		if st := b.updater.State(); st.Phase != "" || st.Error == "" {
			t.Errorf("%s: the state after the failure is %+v", name, st)
		}
		if found, _ := filepath.Glob(filepath.Join(filepath.Dir(filepath.Dir(appOf(b.program))), "escaped.txt")); len(found) > 0 {
			t.Errorf("%s: a file was written outside the folder", name)
		}
	}

	// A build that this Mac will not run, and one that cannot be started.
	b := newMacBench(t)
	b.offerMac("0.6.0", packedApp(t, "0.6.0"))
	probe := b.updater.Probe
	b.updater.Probe = func(context.Context, string) (string, error) { return "", errors.New("this Mac refuses to run it") }
	if err := b.updater.Install(context.Background()); err == nil || !strings.Contains(err.Error(), "did not run on this Mac") {
		t.Fatalf("a build that does not run: %v", err)
	}
	b.macUnchanged()
	b.updater.Probe = probe
	b.updater.Start = func(string, ...string) error { return errors.New("no") }
	if err := b.updater.Install(context.Background()); err == nil || !strings.Contains(err.Error(), "could not be started") {
		t.Fatalf("a build that cannot be started: %v", err)
	}
	b.macUnchanged()
}

func TestAMacAppThatCannotBeReplacedSaysWhy(t *testing.T) {
	b := newMacBench(t)
	b.offerMac("0.6.0", packedApp(t, "0.6.0"))
	// As when the app is run from where the system put a download: nothing can be written beside it.
	b.updater.Program = filepath.Join(filepath.Dir(appOf(b.program)), "no such folder", "EFP Desktop.app", "Contents", "MacOS", "efp-desktop")
	st, err := b.check()
	if err != nil || st.Available != "0.6.0" || st.Blocked != BlockedFolder {
		t.Fatalf("an app in a folder that cannot be written to: %+v, %v", st, err)
	}
	if err := b.updater.Install(context.Background()); err == nil {
		t.Fatal("installed into a folder that cannot be written to")
	}
	b.updater.Program = b.program
	b.macUnchanged()
}

func TestOnlyAProgramInsideAnAppIsTakenForOne(t *testing.T) {
	for program, want := range map[string]string{
		"/Applications/EFP Desktop.app/Contents/MacOS/efp-desktop": "/Applications/EFP Desktop.app",
		"/Users/a/Applications/X.app/Contents/MacOS/x":             "/Users/a/Applications/X.app",
		"/usr/local/bin/efp-desktop":                               "",
		"/Applications/EFP Desktop.app/Contents/efp-desktop":       "",
		"/opt/EFP Desktop/Contents/MacOS/efp-desktop":              "",
		`C:\Programs\EFP\efp-desktop.exe`:                          "",
	} {
		if got := filepath.ToSlash(appOf(filepath.FromSlash(program))); got != want {
			t.Errorf("appOf(%q) = %q, want %q", program, got, want)
		}
	}
}

// TestAMacUpdatesFromARealPortal runs a Mac's update against the Portal's own
// code (tools/e2e/portal.py), where a release newer than 0.5.0 was pulled that
// holds a signed build for a Mac. It is skipped unless EFPD_E2E_PORTAL names
// the Portal and EFPD_E2E_UPDATE_KEY the public half of the key the release
// was signed with.
func TestAMacUpdatesFromARealPortal(t *testing.T) {
	portal, key := os.Getenv("EFPD_E2E_PORTAL"), os.Getenv("EFPD_E2E_UPDATE_KEY")
	if portal == "" || key == "" {
		t.Skip("no Portal was started for this test")
	}
	app := filepath.Join(t.TempDir(), "EFP Desktop.app")
	writeApp(t, app, "0.5.0")
	program := filepath.Join(app, "Contents", "MacOS", "efp-desktop")
	var started [][]string
	var offered string
	quit := 0
	u := &Updater{
		Version: "0.5.0", Key: key, Program: program, Platform: platform.Mac,
		Portal: func() string { return portal },
		Emit:   func(State) {},
		Quit:   func() { quit++ },
		// The new app is never opened by a test.
		Start: func(program string, args ...string) error {
			started = append(started, append([]string{program}, args...))
			return nil
		},
	}
	if runtime.GOOS != "darwin" {
		// Only a Mac can ask a Mac's program which version it is.
		u.Probe = func(context.Context, string) (string, error) { return offered, nil }
	}

	st, err := u.Check(context.Background())
	if err != nil || st.Available == "" || st.Blocked != "" || st.Size <= 0 {
		t.Fatalf("the Portal offers a Mac %+v, %v", st, err)
	}
	offered = st.Available
	t.Logf("the Portal offers a Mac %s, %d bytes", st.Available, st.Size)
	if err := u.Install(context.Background()); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(program)
	if err != nil || string(data) == macProgram("0.5.0") || !archive.Runs(program) {
		t.Fatalf("the program in place is not the one that was downloaded: %d bytes, %v", len(data), err)
	}
	if _, err := os.Stat(filepath.Join(app, "Contents", "Info.plist")); err != nil {
		t.Fatalf("the app in place is not whole: %v", err)
	}
	packed, unpacked, old := besideApp(app)
	if data, _ := os.ReadFile(filepath.Join(old, "Contents", "MacOS", "efp-desktop")); string(data) != macProgram("0.5.0") {
		t.Fatal("the app that was replaced was not kept aside")
	}
	for _, left := range []string{packed, unpacked} {
		if _, err := os.Stat(left); err == nil {
			t.Fatalf("%s was left behind", filepath.Base(left))
		}
	}
	if len(started) != 1 || started[0][0] != program || quit != 1 {
		t.Fatalf("started %v, quit %d", started, quit)
	}

	// The build in place is asked again as the version it now is: nothing newer.
	u.Version = offered
	if st, err := u.Check(context.Background()); err != nil || st.Available != "" {
		t.Fatalf("after the update the Portal still offers %+v, %v", st, err)
	}
	u.Tidy()
	if _, err := os.Stat(old); err == nil {
		t.Fatal("the app that was replaced is still there")
	}
}
