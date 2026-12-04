// Command release signs a build of EFP Desktop, so that installed apps take
// it as an update, and publishes it.
//
//	go run ./tools/release keygen <file>     make a key pair, once
//	go run ./tools/release sign [program]    state which version a program is, and sign that
//	go run ./tools/release verify [program]  check a program against its statement and a public key
//	go run ./tools/release publish [program] attach the program and its statement to a GitHub release
//
// keygen writes the private half of the key to <file> and prints the public
// half. The private half belongs in the build pipeline's credentials and
// nowhere else; whoever holds it can make every installed app run a program.
// The public half is compiled into the app (-X main.UpdateKey=...), which
// then takes only releases that the private half signed.
//
// sign reads the private half from the environment variable
// EFP_DESKTOP_UPDATE_KEY, never from the command line, and writes
// efp-desktop.release.json next to the program: the version (internal/version,
// the same source the program was built from), the program's size and SHA-256,
// and the signature. The program and that file go to the EFP Portal together,
// by way of a GitHub release.
// When DESKTOP_UPDATE_PUBLIC_KEY is set, as it is in the pipeline that
// compiles it into the app, sign fails unless it is the other half of the
// key it signs with: an app must not be built to refuse its own releases.
//
// verify reads the public half from DESKTOP_UPDATE_PUBLIC_KEY.
//
// publish makes the release v<version> of the app's repository and attaches
// the two files to it; an EFP Portal's administrator pulls them from there.
// The token comes from GITHUB_TOKEN, never from the command line, and needs
// write access to the repository's contents. A version that is published
// already is left as it is, and publish says so: a build becomes a release
// only when the version (internal/version) was raised. The program must be
// signed, by a key whose public half is DESKTOP_UPDATE_PUBLIC_KEY when that is
// set. The repository is DESKTOP_RELEASE_REPOSITORY (owner/name), the commit a
// new tag points at is GIT_COMMIT, and GITHUB_API_URL names a GitHub other
// than github.com.
//
// The program defaults to build/bin/efp-desktop.exe.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"engineering-flow-platform-desktop/internal/ghrelease"
	"engineering-flow-platform-desktop/internal/selfupdate"
	"engineering-flow-platform-desktop/internal/version"
)

const (
	privateEnv = "EFP_DESKTOP_UPDATE_KEY"
	publicEnv  = "DESKTOP_UPDATE_PUBLIC_KEY"
	builtAt    = "build/bin/efp-desktop.exe"

	tokenEnv  = "GITHUB_TOKEN"
	repoEnv   = "DESKTOP_RELEASE_REPOSITORY"
	commitEnv = "GIT_COMMIT"
	apiEnv    = "GITHUB_API_URL"
	// Where the app's releases are published unless the build says otherwise.
	repository = "dvnuo/engineering-flow-platform-desktop"
	// The file name the EFP Portal looks for in a release.
	publishedAs = "efp-desktop.exe"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "release:", err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New("say what to do: keygen <file>, sign [program], verify [program] or publish [program]")
	}
	program := builtAt
	if len(args) > 1 {
		program = args[1]
	}
	switch args[0] {
	case "keygen":
		if len(args) != 2 {
			return errors.New("keygen needs the file to write the private half of the key to")
		}
		return keygen(args[1], out)
	case "sign":
		return sign(program, out)
	case "verify":
		return verify(program, out)
	case "publish":
		return publish(program, out)
	}
	return fmt.Errorf("%q is not something this tool does", args[0])
}

func keygen(file string, out io.Writer) error {
	private, public, err := selfupdate.NewKey()
	if err != nil {
		return err
	}
	// Never over a key that exists: the apps that were built for it would
	// take no release from another.
	f, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(private + "\n"); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	fmt.Fprintf(out, "The private half is in %s. Put it in the pipeline's credentials, as %s for the sign step, and remove the file.\n", file, privateEnv)
	fmt.Fprintf(out, "The public half, for %s:\n%s\n", publicEnv, public)
	return nil
}

// describe reads a program: its size and SHA-256.
func describe(program string) (int64, string, error) {
	f, err := os.Open(program)
	if err != nil {
		return 0, "", err
	}
	defer f.Close()
	var head [2]byte
	if _, err := io.ReadFull(f, head[:]); err != nil || string(head[:]) != "MZ" {
		return 0, "", fmt.Errorf("%s is not a Windows program", program)
	}
	sum := sha256.New()
	sum.Write(head[:])
	size, err := io.Copy(sum, f)
	if err != nil {
		return 0, "", err
	}
	return size + int64(len(head)), hex.EncodeToString(sum.Sum(nil)), nil
}

func statementOf(program string) string {
	return filepath.Join(filepath.Dir(program), selfupdate.StatementName)
}

func sign(program string, out io.Writer) error {
	private := strings.TrimSpace(os.Getenv(privateEnv))
	if private == "" {
		return fmt.Errorf("%s is not set: it holds the private half of the key", privateEnv)
	}
	public, err := selfupdate.PublicOf(private)
	if err != nil {
		return err
	}
	if built := strings.TrimSpace(os.Getenv(publicEnv)); built != "" && built != public {
		return fmt.Errorf("%s is not the other half of the key in %s: the app built with it would refuse this release", publicEnv, privateEnv)
	}
	size, sum, err := describe(program)
	if err != nil {
		return err
	}
	signature, err := selfupdate.Sign(private, version.Number, sum)
	if err != nil {
		return err
	}
	release := selfupdate.Release{Version: version.Number, Size: size, SHA256: sum, Signature: signature}
	if err := release.Verify(public); err != nil {
		return err
	}
	data, err := json.MarshalIndent(release, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(statementOf(program), append(data, '\n'), 0o644); err != nil {
		return err
	}
	fmt.Fprintf(out, "%s is EFP Desktop %s, %d bytes, sha256 %s\n", program, version.Number, size, sum)
	fmt.Fprintf(out, "signed: %s\napps built with this public key take it: %s\n", statementOf(program), public)
	return nil
}

// stated reads the statement next to a program and checks that it describes
// that program.
func stated(program string) (selfupdate.Release, error) {
	var release selfupdate.Release
	data, err := os.ReadFile(statementOf(program))
	if err != nil {
		return release, err
	}
	if err := json.Unmarshal(data, &release); err != nil {
		return release, fmt.Errorf("%s cannot be read: %w", statementOf(program), err)
	}
	size, sum, err := describe(program)
	if err != nil {
		return release, err
	}
	if size != release.Size || !strings.EqualFold(sum, release.SHA256) {
		return release, fmt.Errorf("%s does not describe %s: the size or the checksum differs", statementOf(program), program)
	}
	return release, nil
}

func verify(program string, out io.Writer) error {
	public := strings.TrimSpace(os.Getenv(publicEnv))
	if public == "" {
		return fmt.Errorf("%s is not set: it holds the public half of the key", publicEnv)
	}
	release, err := stated(program)
	if err != nil {
		return err
	}
	if err := release.Verify(public); err != nil {
		return err
	}
	fmt.Fprintf(out, "%s is EFP Desktop %s as signed; apps built with this key take it when it is newer than they are\n", program, release.Version)
	return nil
}

func publish(program string, out io.Writer) error {
	token := strings.TrimSpace(os.Getenv(tokenEnv))
	if token == "" {
		return fmt.Errorf("%s is not set: it holds a token that may write to the repository's releases", tokenEnv)
	}
	if filepath.Base(program) != publishedAs {
		return fmt.Errorf("%s is not named %s, the name the EFP Portal looks for in a release", program, publishedAs)
	}
	release, err := stated(program)
	if err != nil {
		return err
	}
	// What goes out is this source's version, signed: an unsigned build,
	// or one an earlier checkout made, is no release.
	if release.Version != version.Number {
		return fmt.Errorf("%s is for version %s and this source is %s: build and sign again", statementOf(program), release.Version, version.Number)
	}
	if public := strings.TrimSpace(os.Getenv(publicEnv)); public != "" {
		if err := release.Verify(public); err != nil {
			return err
		}
	} else if release.Signature == "" {
		return selfupdate.ErrNotSigned
	}
	repo := strings.TrimSpace(os.Getenv(repoEnv))
	if repo == "" {
		repo = repository
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	client := &ghrelease.Client{API: os.Getenv(apiEnv), Token: token}
	done, err := ghrelease.Publish(ctx, client, ghrelease.Request{
		Repo:   repo,
		Tag:    "v" + release.Version,
		Commit: strings.TrimSpace(os.Getenv(commitEnv)),
		Title:  "EFP Desktop " + release.Version,
		Notes:  fmt.Sprintf("EFP Desktop %s for Windows.\n\nefp-desktop.exe: %d bytes, sha256 %s", release.Version, release.Size, release.SHA256),
		Files:  []string{program, statementOf(program)},
	}, out)
	if err != nil {
		return err
	}
	if !done {
		fmt.Fprintf(out, "EFP Desktop %s was published before. To publish this build, raise the version in internal/version and in wails.json.\n", release.Version)
	}
	return nil
}
