package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"engineering-flow-platform-desktop/internal/fakegithub"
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
	if err := release.Verify(public); err != nil {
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
