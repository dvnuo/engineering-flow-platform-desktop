// Command release describes a build of EFP Desktop, so that installed apps
// can check the download they update to, and publishes it.
//
//	go run ./tools/release pack <app>          pack a Mac's app into the zip that is downloaded
//	go run ./tools/release describe [build]    state which version a build is, its size and SHA-256
//	go run ./tools/release publish [build]     attach the build and its statement to a GitHub release
//
// A build is what `wails build` made: for Windows the program,
// build/bin/efp-desktop.exe, which is also the default; for a Mac the app,
// "build/bin/EFP Desktop.app". The app is a folder, so describe first packs it
// into efp-desktop-darwin-arm64.zip beside it, and that zip is what is
// described, published and downloaded. describe and publish take the app or
// the zip; given the zip, describe describes it as it is. pack does the
// packing alone, for a build that is kept without a statement.
//
// describe writes the statement next to the build: efp-desktop.release.json
// for Windows, efp-desktop-darwin-arm64.release.json for a Mac. It holds the
// version (internal/version, the same source the build was made from), the
// file's size and SHA-256 and, for a Mac, the platform: a build is an update
// for the kind of computer it was made for. The file and its statement go to
// the EFP Portal together, by way of a GitHub release. The Portal offers the
// build as its statement describes it, and an installed app takes it when
// the version is greater than its own and the download is the file described.
//
// publish attaches the two files to the release v<version> of the app's
// repository, which it makes when it is not there yet; an EFP Portal's
// administrator pulls them from there. Each platform's build is published by
// its own run, from its own agent, into the same release. The token comes
// from GITHUB_TOKEN, never from the command line, and needs write access to
// the repository's contents. Files that are published already are left as
// they are, and publish says so: a build becomes a release only when the
// version (internal/version) was raised. The build must have been described
// from this source. The repository is DESKTOP_RELEASE_REPOSITORY
// (owner/name), the commit a new tag points at is GIT_COMMIT, and
// GITHUB_API_URL names a GitHub other than github.com.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"engineering-flow-platform-desktop/internal/archive"
	"engineering-flow-platform-desktop/internal/ghrelease"
	"engineering-flow-platform-desktop/internal/platform"
	"engineering-flow-platform-desktop/internal/selfupdate"
	"engineering-flow-platform-desktop/internal/version"
)

const (
	builtAt = "build/bin/efp-desktop.exe"

	tokenEnv  = "GITHUB_TOKEN"
	repoEnv   = "DESKTOP_RELEASE_REPOSITORY"
	commitEnv = "GIT_COMMIT"
	apiEnv    = "GITHUB_API_URL"
	// Where the app's releases are published unless the build says otherwise.
	repository = "dvnuo/engineering-flow-platform-desktop"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "release:", err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New("say what to do: pack <app>, describe [build] or publish [build]")
	}
	given := builtAt
	if len(args) > 1 {
		given = args[1]
	}
	switch args[0] {
	case "pack":
		if len(args) != 2 || !strings.HasSuffix(filepath.Base(args[1]), ".app") {
			return errors.New("pack needs a Mac's app, such as \"build/bin/EFP Desktop.app\"")
		}
		b, err := buildOf(args[1], true)
		if err != nil {
			return err
		}
		size, _, err := measure(b)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "Packed EFP Desktop %s for %s into %s (%d bytes).\n", version.Number, b.platformName(), b.file, size)
		return nil
	case "describe":
		return describe(given, out)
	case "publish":
		return publish(given, out)
	}
	return fmt.Errorf("%q is not something this tool does", args[0])
}

// build is what a release holds for one platform.
type build struct {
	on        string // the platform; empty for Windows
	file      string // what is described, published and downloaded: the program, or the zip of a Mac's app
	statement string
}

func (b build) platformName() string {
	if b.on == "" {
		return platform.Windows
	}
	return b.on
}

var macZip = regexp.MustCompile(`^efp-desktop-(darwin-[a-z0-9]+)\.zip$`)

// buildOf says what a path names: a Windows program, a Mac app, or the zip a
// Mac app was packed into. The app itself is packed only when pack says so,
// which is what describe does; otherwise the zip beside it is taken.
func buildOf(path string, pack bool) (build, error) {
	dir, base := filepath.Dir(path), filepath.Base(path)
	if found := macZip.FindStringSubmatch(base); found != nil {
		return build{on: found[1], file: path, statement: filepath.Join(dir, platform.StatementFile(found[1]))}, nil
	}
	if !strings.HasSuffix(base, ".app") {
		return build{file: path, statement: filepath.Join(dir, platform.StatementFile(""))}, nil
	}
	on, err := platformOfApp(path)
	if err != nil {
		return build{}, err
	}
	b := build{on: on, file: filepath.Join(dir, platform.AppFile(on)), statement: filepath.Join(dir, platform.StatementFile(on))}
	if pack {
		if err := archive.ZipFolder(path, b.file); err != nil {
			return build{}, err
		}
	}
	return b, nil
}

// platformOfApp reads which kind of Mac an app is for from its program.
func platformOfApp(app string) (string, error) {
	folder := filepath.Join(app, "Contents", "MacOS")
	entries, err := os.ReadDir(folder)
	if err != nil {
		return "", fmt.Errorf("%s is not a Mac app: %w", app, err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		f, err := os.Open(filepath.Join(folder, entry.Name()))
		if err != nil {
			return "", err
		}
		var head [8]byte
		_, err = io.ReadFull(f, head[:])
		_ = f.Close()
		if err != nil || string(head[:4]) != "\xcf\xfa\xed\xfe" {
			continue // not a program for one kind of chip
		}
		switch binary.LittleEndian.Uint32(head[4:]) {
		case 0x0100000c:
			return "darwin-arm64", nil
		case 0x01000007:
			return "darwin-amd64", nil
		}
	}
	return "", fmt.Errorf("%s holds no program for one kind of Mac: build it with -platform darwin/arm64", app)
}

// measure reads the file of a build: its size and SHA-256.
func measure(b build) (int64, string, error) {
	f, err := os.Open(b.file)
	if err != nil {
		return 0, "", err
	}
	defer f.Close()
	want, kind := "MZ", "a Windows program"
	if b.on != "" {
		want, kind = "PK\x03\x04", "a zip of the app"
	}
	head := make([]byte, len(want))
	if _, err := io.ReadFull(f, head); err != nil || string(head) != want {
		return 0, "", fmt.Errorf("%s is not %s", b.file, kind)
	}
	sum := sha256.New()
	sum.Write(head)
	size, err := io.Copy(sum, f)
	if err != nil {
		return 0, "", err
	}
	return size + int64(len(head)), hex.EncodeToString(sum.Sum(nil)), nil
}

func describe(given string, out io.Writer) error {
	b, err := buildOf(given, true)
	if err != nil {
		return err
	}
	size, sum, err := measure(b)
	if err != nil {
		return err
	}
	release := selfupdate.Release{Version: version.Number, Platform: b.on, Size: size, SHA256: sum}
	data, err := json.MarshalIndent(release, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(b.statement, append(data, '\n'), 0o644); err != nil {
		return err
	}
	fmt.Fprintf(out, "%s is EFP Desktop %s for %s, %d bytes, sha256 %s\n", b.file, version.Number, b.platformName(), size, sum)
	fmt.Fprintf(out, "described in %s\n", b.statement)
	return nil
}

// stated reads the statement next to a build and checks that it describes
// that build.
func stated(given string) (build, selfupdate.Release, error) {
	var release selfupdate.Release
	b, err := buildOf(given, false)
	if err != nil {
		return b, release, err
	}
	data, err := os.ReadFile(b.statement)
	if err != nil {
		return b, release, err
	}
	if err := json.Unmarshal(data, &release); err != nil {
		return b, release, fmt.Errorf("%s cannot be read: %w", b.statement, err)
	}
	size, sum, err := measure(b)
	if err != nil {
		return b, release, err
	}
	if size != release.Size || !strings.EqualFold(sum, release.SHA256) {
		return b, release, fmt.Errorf("%s does not describe %s: the size or the checksum differs", b.statement, b.file)
	}
	if release.Platform != b.on && !(b.on == "" && platform.IsWindows(release.Platform)) {
		return b, release, fmt.Errorf("%s is for %q, and %s is a build for %s", b.statement, release.Platform, b.file, b.platformName())
	}
	return b, release, nil
}

func publish(given string, out io.Writer) error {
	token := strings.TrimSpace(os.Getenv(tokenEnv))
	if token == "" {
		return fmt.Errorf("%s is not set: it holds a token that may write to the repository's releases", tokenEnv)
	}
	b, release, err := stated(given)
	if err != nil {
		return err
	}
	if publishedAs := platform.AppFile(b.on); filepath.Base(b.file) != publishedAs {
		return fmt.Errorf("%s is not named %s, the name the EFP Portal looks for in a release", b.file, publishedAs)
	}
	// What goes out is this source's version: a build an earlier checkout
	// made is no release.
	if release.Version != version.Number {
		return fmt.Errorf("%s is for version %s and this source is %s: build and describe again", b.statement, release.Version, version.Number)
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
		// The notes are the first platform's to be published; each platform's
		// statement, attached beside its file, says the same of its own.
		Notes: fmt.Sprintf("EFP Desktop %s.\n\n%s (%s): %d bytes, sha256 %s", release.Version, filepath.Base(b.file), b.platformName(), release.Size, release.SHA256),
		Files: []string{b.file, b.statement},
	}, out)
	if err != nil {
		return err
	}
	if !done {
		fmt.Fprintf(out, "EFP Desktop %s for %s was published before. To publish this build, raise the version in internal/version and in wails.json.\n", release.Version, b.platformName())
	}
	return nil
}
