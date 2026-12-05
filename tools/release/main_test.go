package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"engineering-flow-platform-desktop/internal/fakegithub"
	"engineering-flow-platform-desktop/internal/platform"
	"engineering-flow-platform-desktop/internal/selfupdate"
	"engineering-flow-platform-desktop/internal/version"
)

func TestAKeyABuildAndItsStatement(t *testing.T) {
	dir := t.TempDir()
	keyFile := filepath.Join(dir, "update.key")
	var out bytes.Buffer
	if err := run([]string{"keygen", keyFile}, &out); err != nil {
		t.Fatal(err)
	}
	private, err := os.ReadFile(keyFile)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	public := lines[len(lines)-1]
	if strings.Contains(out.String(), strings.TrimSpace(string(private))) {
		t.Fatal("keygen printed the private half of the key")
	}
	if again, err := selfupdate.PublicOf(string(private)); err != nil || again != public {
		t.Fatalf("the printed public half %q is not the key's (%q, %v)", public, again, err)
	}
	// A key that exists is never written over.
	if err := run([]string{"keygen", keyFile}, &out); err == nil {
		t.Fatal("keygen wrote over a key")
	}

	program := filepath.Join(dir, "efp-desktop.exe")
	if err := os.WriteFile(program, []byte("MZ a build of the app"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv(privateEnv, "")
	t.Setenv(publicEnv, "")
	if err := run([]string{"sign", program}, &out); err == nil {
		t.Fatal("signed without a key")
	}
	t.Setenv(privateEnv, string(private))
	out.Reset()
	if err := run([]string{"sign", program}, &out); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), strings.TrimSpace(string(private))) {
		t.Fatal("sign printed the private half of the key")
	}
	data, err := os.ReadFile(filepath.Join(dir, selfupdate.StatementName))
	if err != nil {
		t.Fatal(err)
	}
	var release selfupdate.Release
	if err := json.Unmarshal(data, &release); err != nil {
		t.Fatal(err)
	}
	if release.Version != version.Number || release.Size != int64(len("MZ a build of the app")) {
		t.Fatalf("the statement: %+v", release)
	}
	if err := release.Verify(public, ""); err != nil {
		t.Fatalf("the statement does not hold for the public half: %v", err)
	}
	// What the Portal reads: these four fields, and nothing it would have to guess at.
	var fields map[string]any
	_ = json.Unmarshal(data, &fields)
	if len(fields) != 4 || fields["version"] == nil || fields["size"] == nil || fields["sha256"] == nil || fields["signature"] == nil {
		t.Fatalf("the statement's fields: %v", fields)
	}

	t.Setenv(publicEnv, public)
	if err := run([]string{"verify", program}, &out); err != nil {
		t.Fatalf("verify refused the build it signed: %v", err)
	}
	if err := run([]string{"sign", program}, &out); err != nil {
		t.Fatalf("sign refused its own public half: %v", err)
	}

	// The app would be built to refuse this release: caught here, not on every PC.
	_, another, _ := selfupdate.NewKey()
	t.Setenv(publicEnv, another)
	if err := run([]string{"sign", program}, &out); err == nil {
		t.Fatal("signed for an app that was built with another key")
	}
	if err := run([]string{"verify", program}, &out); err == nil {
		t.Fatal("verify took a build another key signed")
	}

	// A program that changed after it was signed is not the one in the statement.
	t.Setenv(publicEnv, public)
	if err := os.WriteFile(program, []byte("MZ a build of the app, changed"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"verify", program}, &out); err == nil {
		t.Fatal("verify took a program that changed after it was signed")
	}
	if err := os.WriteFile(program, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"sign", program}, &out); err == nil {
		t.Fatal("signed something that is not a Windows program")
	}
	if err := run([]string{"publish"}, &out); err == nil {
		t.Fatal("an unknown command was accepted")
	}
}

func TestPublishAttachesASignedBuildToTheReleaseOfItsVersion(t *testing.T) {
	const token = "a-token-that-must-not-be-printed"
	github, stop := fakegithub.Start(token)
	defer stop()
	dir := t.TempDir()
	program := filepath.Join(dir, "efp-desktop.exe")
	write := func(content string) {
		t.Helper()
		if err := os.WriteFile(program, []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	private, public, err := selfupdate.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	_, another, err := selfupdate.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(privateEnv, private)
	t.Setenv(publicEnv, public)
	t.Setenv(apiEnv, github.APIURL)
	t.Setenv(repoEnv, "acme/desktop")
	t.Setenv(commitEnv, "abc123")
	t.Setenv(tokenEnv, "")
	var out bytes.Buffer
	publish := func() error { out.Reset(); return run([]string{"publish", program}, &out) }
	sign := func() {
		t.Helper()
		if err := run([]string{"sign", program}, &out); err != nil {
			t.Fatal(err)
		}
	}
	tag := "v" + version.Number

	write("MZ a build")
	if err := publish(); err == nil || !strings.Contains(err.Error(), tokenEnv) {
		t.Fatalf("published without a token: %v", err)
	}
	t.Setenv(tokenEnv, token)
	if err := publish(); err == nil {
		t.Fatal("published a build that was never signed")
	}
	sign()
	if err := publish(); err != nil {
		t.Fatal(err)
	}
	commit, title, files, ok := github.Published("acme/desktop", tag)
	if !ok || commit != "abc123" || title != "EFP Desktop "+version.Number {
		t.Fatalf("the release: %v at %q as %q", ok, commit, title)
	}
	statement, _ := os.ReadFile(filepath.Join(dir, selfupdate.StatementName))
	if string(files["efp-desktop.exe"]) != "MZ a build" || !bytes.Equal(files[selfupdate.StatementName], statement) || len(files) != 2 {
		t.Fatalf("the release holds %d files, the program %q", len(files), files["efp-desktop.exe"])
	}
	if strings.Contains(out.String(), token) {
		t.Fatal("publish printed the token")
	}

	// A later build of a version that is out does not replace it.
	write("MZ a later build of the same version")
	sign()
	if err := publish(); err != nil {
		t.Fatal(err)
	}
	if _, _, files, _ := github.Published("acme/desktop", tag); string(files["efp-desktop.exe"]) != "MZ a build" {
		t.Fatal("a published version was replaced")
	}
	if !strings.Contains(out.String(), "raise the version") {
		t.Fatalf("publish does not say why nothing went out: %s", out.String())
	}

	// What does not belong together does not go out at all.
	calls := len(github.Calls())
	write("MZ changed after it was signed")
	if err := publish(); err == nil || !strings.Contains(err.Error(), "does not describe") {
		t.Fatalf("published a program its statement does not describe: %v", err)
	}
	sign()
	t.Setenv(publicEnv, another)
	if err := publish(); err == nil {
		t.Fatal("published a build the app's own key did not sign")
	}
	t.Setenv(publicEnv, public)
	renamed := filepath.Join(dir, "efp-desktop-smoke.exe")
	if err := os.Rename(program, renamed); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"publish", renamed}, &out); err == nil || !strings.Contains(err.Error(), "not named") {
		t.Fatalf("published under a name the Portal does not look for: %v", err)
	}
	if after := len(github.Calls()); after != calls {
		t.Fatalf("GitHub was asked %d more times", after-calls)
	}
}

// machO starts a program for a Mac: 64-bit, for the chip given.
func machO(chip string) string {
	kinds := map[string]string{"arm64": "\x0c\x00\x00\x01", "amd64": "\x07\x00\x00\x01"}
	return "\xcf\xfa\xed\xfe" + kinds[chip] + " the rest of the program"
}

// macApp writes an app as `wails build` leaves it.
func macApp(t *testing.T, dir, program string) string {
	t.Helper()
	app := filepath.Join(dir, "EFP Desktop.app")
	files := map[string]string{"Contents/Info.plist": "<plist/>", "Contents/Resources/iconfile.icns": "icns"}
	if program != "" {
		files["Contents/MacOS/efp-desktop"] = program
	}
	for name, data := range files {
		path := filepath.Join(app, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return app
}

func TestAMacAppIsPackedAndSignedForAMac(t *testing.T) {
	dir := t.TempDir()
	app := macApp(t, dir, machO("arm64"))
	private, public, err := selfupdate.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(privateEnv, private)
	t.Setenv(publicEnv, public)
	var out bytes.Buffer
	if err := run([]string{"sign", app}, &out); err != nil {
		t.Fatal(err)
	}
	packed := filepath.Join(dir, "efp-desktop-darwin-arm64.zip")
	stated := filepath.Join(dir, "efp-desktop-darwin-arm64.release.json")
	if !strings.Contains(out.String(), "for darwin-arm64") || strings.Contains(out.String(), private) {
		t.Fatalf("sign said: %s", out.String())
	}

	// The zip holds the app as one folder, its program marked as one that may be run.
	reader, err := zip.OpenReader(packed)
	if err != nil {
		t.Fatal(err)
	}
	modes := map[string]os.FileMode{}
	for _, f := range reader.File {
		modes[f.Name] = f.Mode().Perm()
	}
	reader.Close()
	if modes["EFP Desktop.app/Contents/MacOS/efp-desktop"] != 0o755 || modes["EFP Desktop.app/Contents/Info.plist"] != 0o644 || len(modes) != 7 {
		t.Fatalf("the zip holds %v", modes)
	}

	data, err := os.ReadFile(stated)
	if err != nil {
		t.Fatal(err)
	}
	var release selfupdate.Release
	if err := json.Unmarshal(data, &release); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(packed)
	if release.Version != version.Number || release.Platform != platform.Mac || release.Size != info.Size() {
		t.Fatalf("the statement: %+v", release)
	}
	var fields map[string]any
	_ = json.Unmarshal(data, &fields)
	if len(fields) != 5 || fields["platform"] != "darwin-arm64" {
		t.Fatalf("the statement's fields: %v", fields)
	}
	// It is a release for a Mac, and for nothing else.
	if err := release.Verify(public, platform.Mac); err != nil {
		t.Fatalf("a Mac would refuse it: %v", err)
	}
	if err := release.Verify(public, platform.Windows); !errors.Is(err, selfupdate.ErrNotSigned) {
		t.Fatalf("Windows would take a Mac's release: %v", err)
	}

	// verify takes the app or the zip.
	for _, given := range []string{app, packed} {
		if err := run([]string{"verify", given}, &out); err != nil {
			t.Fatalf("verify %s: %v", filepath.Base(given), err)
		}
	}
	// The statement of one kind of Mac beside the zip of another.
	other := filepath.Join(dir, "efp-desktop-darwin-amd64.zip")
	copyFile(t, packed, other)
	copyFile(t, stated, filepath.Join(dir, "efp-desktop-darwin-amd64.release.json"))
	if err := run([]string{"verify", other}, &out); err == nil || !strings.Contains(err.Error(), `is for "darwin-arm64"`) {
		t.Fatalf("a statement for another kind of Mac: %v", err)
	}
	// A zip that changed after it was signed.
	if err := os.WriteFile(packed, []byte("PK\x03\x04 something else"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"verify", packed}, &out); err == nil || !strings.Contains(err.Error(), "does not describe") {
		t.Fatalf("a zip that changed: %v", err)
	}
	if err := os.WriteFile(packed, []byte("MZ a Windows program under the zip's name"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"sign", packed}, &out); err == nil || !strings.Contains(err.Error(), "is not a zip of the app") {
		t.Fatalf("signed a Mac build that is not a zip: %v", err)
	}

	// pack makes the zip alone, the one sign would make, and signs nothing.
	alone := t.TempDir()
	out.Reset()
	if err := run([]string{"pack", macApp(t, alone, machO("arm64"))}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "for darwin-arm64 into") {
		t.Fatalf("pack said: %s", out.String())
	}
	if _, err := os.Stat(filepath.Join(alone, "efp-desktop-darwin-arm64.release.json")); err == nil {
		t.Fatal("pack wrote a statement")
	}
	// The zip is then signed as it is.
	before, _ := os.ReadFile(filepath.Join(alone, "efp-desktop-darwin-arm64.zip"))
	if err := run([]string{"sign", filepath.Join(alone, "efp-desktop-darwin-arm64.zip")}, &out); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(filepath.Join(alone, "efp-desktop-darwin-arm64.zip"))
	if len(before) == 0 || !bytes.Equal(before, after) {
		t.Fatal("signing the zip changed it")
	}
	if err := run([]string{"verify", filepath.Join(alone, "efp-desktop-darwin-arm64.zip")}, &out); err != nil {
		t.Fatal(err)
	}
	for _, not := range []string{filepath.Join(alone, "efp-desktop-darwin-arm64.zip"), filepath.Join(alone, "efp-desktop.exe")} {
		if err := run([]string{"pack", not}, &out); err == nil || !strings.Contains(err.Error(), "pack needs a Mac's app") {
			t.Errorf("pack %s: %v", filepath.Base(not), err)
		}
	}

	// An app for an Intel Mac says so in its files' names; one without a program is no app.
	intel := t.TempDir()
	if err := run([]string{"sign", macApp(t, intel, machO("amd64"))}, &out); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(intel, "efp-desktop-darwin-amd64.release.json")); err != nil {
		t.Fatalf("an Intel build's statement: %v", err)
	}
	for name, program := range map[string]string{"no program": "", "a Windows program": "MZ not for a Mac", "a program for every chip": "\xca\xfe\xba\xbe\x00\x00\x00\x02"} {
		empty := t.TempDir()
		want := "no program for one kind of Mac"
		if program == "" {
			want = "is not a Mac app"
		}
		if err := run([]string{"sign", macApp(t, empty, program)}, &out); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", name, err)
		}
		if found, _ := filepath.Glob(filepath.Join(empty, "efp-desktop-*")); len(found) != 0 {
			t.Errorf("%s: left %v", name, found)
		}
	}
}

func copyFile(t *testing.T, from, to string) {
	t.Helper()
	data, err := os.ReadFile(from)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestEachPlatformPublishesItsOwnFilesIntoTheSameRelease(t *testing.T) {
	const token = "a-token-that-must-not-be-printed"
	github, stop := fakegithub.Start(token)
	defer stop()
	private, public, err := selfupdate.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(privateEnv, private)
	t.Setenv(publicEnv, public)
	t.Setenv(apiEnv, github.APIURL)
	t.Setenv(repoEnv, "acme/desktop")
	t.Setenv(commitEnv, "abc123")
	t.Setenv(tokenEnv, token)
	var out bytes.Buffer
	tag := "v" + version.Number

	// The Windows agent first.
	windows := t.TempDir()
	program := filepath.Join(windows, "efp-desktop.exe")
	if err := os.WriteFile(program, []byte("MZ a build"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, step := range []string{"sign", "publish"} {
		if err := run([]string{step, program}, &out); err != nil {
			t.Fatalf("%s: %v", step, err)
		}
	}
	if _, _, files, _ := github.Published("acme/desktop", tag); len(files) != 2 {
		t.Fatalf("after the Windows build the release holds %d files", len(files))
	}

	// Then the Mac agent, with the same key: its two files join the release.
	mac := t.TempDir()
	app := macApp(t, mac, machO("arm64"))
	out.Reset()
	for _, step := range []string{"sign", "publish"} {
		if err := run([]string{step, app}, &out); err != nil {
			t.Fatalf("%s: %v", step, err)
		}
	}
	if strings.Contains(out.String(), token) || strings.Contains(out.String(), private) {
		t.Fatal("a secret was printed")
	}
	_, title, files, ok := github.Published("acme/desktop", tag)
	if !ok || title != "EFP Desktop "+version.Number || len(files) != 4 {
		t.Fatalf("the release %q holds %d files", title, len(files))
	}
	packed, _ := os.ReadFile(filepath.Join(mac, "efp-desktop-darwin-arm64.zip"))
	statement, _ := os.ReadFile(filepath.Join(mac, "efp-desktop-darwin-arm64.release.json"))
	if !bytes.Equal(files["efp-desktop-darwin-arm64.zip"], packed) || !bytes.Equal(files["efp-desktop-darwin-arm64.release.json"], statement) {
		t.Fatal("the Mac's files in the release are not the ones that were signed")
	}
	if string(files["efp-desktop.exe"]) != "MZ a build" {
		t.Fatal("the Windows program in the release changed")
	}

	// Published once: a later Mac build of the same version changes nothing.
	out.Reset()
	if err := run([]string{"publish", filepath.Join(mac, "efp-desktop-darwin-arm64.zip")}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "for darwin-arm64 was published before") {
		t.Fatalf("publish does not say why nothing went out: %s", out.String())
	}
	if _, _, again, _ := github.Published("acme/desktop", tag); len(again) != 4 || !bytes.Equal(again["efp-desktop-darwin-arm64.zip"], packed) {
		t.Fatal("the release changed")
	}
}
