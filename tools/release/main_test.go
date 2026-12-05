package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"engineering-flow-platform-desktop/internal/fakegithub"
	"engineering-flow-platform-desktop/internal/platform"
	"engineering-flow-platform-desktop/internal/selfupdate"
	"engineering-flow-platform-desktop/internal/version"
)

func TestABuildAndItsStatement(t *testing.T) {
	dir := t.TempDir()
	program := filepath.Join(dir, "efp-desktop.exe")
	if err := os.WriteFile(program, []byte("MZ a build of the app"), 0o755); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := run([]string{"describe", program}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "is EFP Desktop "+version.Number+" for windows-amd64") {
		t.Fatalf("describe said: %s", out.String())
	}
	data, err := os.ReadFile(filepath.Join(dir, selfupdate.StatementName))
	if err != nil {
		t.Fatal(err)
	}
	var release selfupdate.Release
	if err := json.Unmarshal(data, &release); err != nil {
		t.Fatal(err)
	}
	if release.Version != version.Number || release.Size != int64(len("MZ a build of the app")) || release.SHA256 != sumOf("MZ a build of the app") {
		t.Fatalf("the statement: %+v", release)
	}
	// What the Portal reads: these three fields, and nothing it would have to guess at.
	var fields map[string]any
	_ = json.Unmarshal(data, &fields)
	if len(fields) != 3 || fields["version"] == nil || fields["size"] == nil || fields["sha256"] == nil {
		t.Fatalf("the statement's fields: %v", fields)
	}
	if _, _, err := stated(program); err != nil {
		t.Fatalf("the statement does not describe the build it was written for: %v", err)
	}

	// A program that changed after it was described is not the one in the statement.
	if err := os.WriteFile(program, []byte("MZ a build of the app, changed"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, _, err := stated(program); err == nil || !strings.Contains(err.Error(), "does not describe") {
		t.Fatalf("a program that changed after it was described: %v", err)
	}
	if err := os.WriteFile(program, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"describe", program}, &out); err == nil || !strings.Contains(err.Error(), "is not a Windows program") {
		t.Fatalf("described something that is not a Windows program: %v", err)
	}
	for _, unknown := range []string{"sign", "keygen", "verify", "anything"} {
		if err := run([]string{unknown, program}, &out); err == nil || !strings.Contains(err.Error(), "is not something this tool does") {
			t.Errorf("%s: %v", unknown, err)
		}
	}
}

func sumOf(data string) string {
	sum := sha256.Sum256([]byte(data))
	return hex.EncodeToString(sum[:])
}

func TestPublishAttachesADescribedBuildToTheReleaseOfItsVersion(t *testing.T) {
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
	t.Setenv(apiEnv, github.APIURL)
	t.Setenv(repoEnv, "acme/desktop")
	t.Setenv(commitEnv, "abc123")
	t.Setenv(tokenEnv, "")
	var out bytes.Buffer
	publish := func() error { out.Reset(); return run([]string{"publish", program}, &out) }
	describe := func() {
		t.Helper()
		if err := run([]string{"describe", program}, &out); err != nil {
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
		t.Fatal("published a build that was never described")
	}
	describe()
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
	describe()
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
	write("MZ changed after it was described")
	if err := publish(); err == nil || !strings.Contains(err.Error(), "does not describe") {
		t.Fatalf("published a program its statement does not describe: %v", err)
	}
	describe()
	// A statement an earlier checkout wrote, for another version.
	stale, _ := os.ReadFile(filepath.Join(dir, selfupdate.StatementName))
	if err := os.WriteFile(filepath.Join(dir, selfupdate.StatementName), bytes.Replace(stale, []byte(`"`+version.Number+`"`), []byte(`"0.0.1"`), 1), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := publish(); err == nil || !strings.Contains(err.Error(), "is for version 0.0.1") {
		t.Fatalf("published a build of another version: %v", err)
	}
	describe()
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

func TestAMacAppIsPackedAndDescribedForAMac(t *testing.T) {
	dir := t.TempDir()
	app := macApp(t, dir, machO("arm64"))
	var out bytes.Buffer
	if err := run([]string{"describe", app}, &out); err != nil {
		t.Fatal(err)
	}
	packed := filepath.Join(dir, "efp-desktop-darwin-arm64.zip")
	described := filepath.Join(dir, "efp-desktop-darwin-arm64.release.json")
	if !strings.Contains(out.String(), "for darwin-arm64") {
		t.Fatalf("describe said: %s", out.String())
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

	data, err := os.ReadFile(described)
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
	if len(fields) != 4 || fields["platform"] != "darwin-arm64" {
		t.Fatalf("the statement's fields: %v", fields)
	}

	// The statement is found from the app or the zip.
	for _, given := range []string{app, packed} {
		if _, _, err := stated(given); err != nil {
			t.Fatalf("stated %s: %v", filepath.Base(given), err)
		}
	}
	// The statement of one kind of Mac beside the zip of another.
	other := filepath.Join(dir, "efp-desktop-darwin-amd64.zip")
	copyFile(t, packed, other)
	copyFile(t, described, filepath.Join(dir, "efp-desktop-darwin-amd64.release.json"))
	if _, _, err := stated(other); err == nil || !strings.Contains(err.Error(), `is for "darwin-arm64"`) {
		t.Fatalf("a statement for another kind of Mac: %v", err)
	}
	// A zip that changed after it was described.
	if err := os.WriteFile(packed, []byte("PK\x03\x04 something else"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := stated(packed); err == nil || !strings.Contains(err.Error(), "does not describe") {
		t.Fatalf("a zip that changed: %v", err)
	}
	if err := os.WriteFile(packed, []byte("MZ a Windows program under the zip's name"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"describe", packed}, &out); err == nil || !strings.Contains(err.Error(), "is not a zip of the app") {
		t.Fatalf("described a Mac build that is not a zip: %v", err)
	}

	// pack makes the zip alone, the one describe would make, and writes no statement.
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
	// The zip is then described as it is.
	before, _ := os.ReadFile(filepath.Join(alone, "efp-desktop-darwin-arm64.zip"))
	if err := run([]string{"describe", filepath.Join(alone, "efp-desktop-darwin-arm64.zip")}, &out); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(filepath.Join(alone, "efp-desktop-darwin-arm64.zip"))
	if len(before) == 0 || !bytes.Equal(before, after) {
		t.Fatal("describing the zip changed it")
	}
	if _, _, err := stated(filepath.Join(alone, "efp-desktop-darwin-arm64.zip")); err != nil {
		t.Fatal(err)
	}
	for _, not := range []string{filepath.Join(alone, "efp-desktop-darwin-arm64.zip"), filepath.Join(alone, "efp-desktop.exe")} {
		if err := run([]string{"pack", not}, &out); err == nil || !strings.Contains(err.Error(), "pack needs a Mac's app") {
			t.Errorf("pack %s: %v", filepath.Base(not), err)
		}
	}

	// An app for an Intel Mac says so in its files' names; one without a program is no app.
	intel := t.TempDir()
	if err := run([]string{"describe", macApp(t, intel, machO("amd64"))}, &out); err != nil {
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
		if err := run([]string{"describe", macApp(t, empty, program)}, &out); err == nil || !strings.Contains(err.Error(), want) {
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
	for _, step := range []string{"describe", "publish"} {
		if err := run([]string{step, program}, &out); err != nil {
			t.Fatalf("%s: %v", step, err)
		}
	}
	if _, _, files, _ := github.Published("acme/desktop", tag); len(files) != 2 {
		t.Fatalf("after the Windows build the release holds %d files", len(files))
	}

	// Then the Mac agent: its two files join the release.
	mac := t.TempDir()
	app := macApp(t, mac, machO("arm64"))
	out.Reset()
	for _, step := range []string{"describe", "publish"} {
		if err := run([]string{step, app}, &out); err != nil {
			t.Fatalf("%s: %v", step, err)
		}
	}
	if strings.Contains(out.String(), token) {
		t.Fatal("the token was printed")
	}
	_, title, files, ok := github.Published("acme/desktop", tag)
	if !ok || title != "EFP Desktop "+version.Number || len(files) != 4 {
		t.Fatalf("the release %q holds %d files", title, len(files))
	}
	packed, _ := os.ReadFile(filepath.Join(mac, "efp-desktop-darwin-arm64.zip"))
	statement, _ := os.ReadFile(filepath.Join(mac, "efp-desktop-darwin-arm64.release.json"))
	if !bytes.Equal(files["efp-desktop-darwin-arm64.zip"], packed) || !bytes.Equal(files["efp-desktop-darwin-arm64.release.json"], statement) {
		t.Fatal("the Mac's files in the release are not the ones that were described")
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
