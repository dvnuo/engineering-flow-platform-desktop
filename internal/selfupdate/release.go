// Package selfupdate keeps the app itself current. It asks the EFP Portal
// which build is on offer, takes it only when the key this build was made
// with signed it and its version is greater than this build's, and puts it in
// the place of the running program.
//
// The Portal is where builds are fetched from, and it is not trusted for
// them: the signature is made by the app's own build, with a key the Portal
// never holds. Whoever can change the Portal's files can offer an older build
// again, which is refused for not being newer, and nothing else.
//
// A Windows build is one program, and the program is what is replaced. A Mac
// build is an app, a folder (EFP Desktop.app); its release is a zip of that
// folder, and the folder is what is replaced.
package selfupdate

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"regexp"
	"strconv"
	"strings"

	"engineering-flow-platform-desktop/internal/platform"
)

// StatementName is the file a Windows build writes about itself, next to the
// program. Another platform's has the platform in its name
// (platform.StatementFile).
const StatementName = "efp-desktop.release.json"

// Release is one build of the app as its own build describes it. The
// statement file holds the fields up to the signature; the Portal adds the
// last two.
type Release struct {
	Version string `json:"version"`
	// Platform is what the build runs on (internal/platform). The statement
	// of a Windows build leaves it out, as it did before there was another.
	Platform  string `json:"platform,omitempty"`
	Size      int64  `json:"size"`
	SHA256    string `json:"sha256"`
	Signature string `json:"signature"`
	// Minimum is the oldest version the Portal still answers; empty for any.
	Minimum string `json:"minimum,omitempty"`
	// URL is where the program is fetched, on the Portal.
	URL string `json:"url,omitempty"`
}

var versionForm = regexp.MustCompile(`^\d{1,6}(\.\d{1,6}){1,3}$`)

// parse reads a version: two to four numbers with dots. 0.5 and 0.5.0 are the same.
func parse(version string) ([4]int, bool) {
	var parts [4]int
	if !versionForm.MatchString(version) {
		return parts, false
	}
	for i, piece := range strings.Split(version, ".") {
		parts[i], _ = strconv.Atoi(piece)
	}
	return parts, true
}

// Valid says whether text is a version.
func Valid(text string) bool {
	_, ok := parse(text)
	return ok
}

// Newer says whether a is a version greater than b. Anything that is not a
// version is never newer, and nothing is newer than it.
func Newer(a, b string) bool {
	left, ok := parse(a)
	right, ok2 := parse(b)
	if !ok || !ok2 {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return left[i] > right[i]
		}
	}
	return false
}

var platformForm = regexp.MustCompile(`^[a-z0-9]{1,16}-[a-z0-9]{1,16}$`)

// message is what a signature is made over. It names what it is for, so that
// a signature made for anything else with the same key is not one of these.
// For Windows it is what it was when Windows was the only platform, so that
// the apps installed then still take a release. For any other platform it
// names the platform too: a build is an update for the kind of computer it
// was made for, and for no other.
func message(on, version, sum string) []byte {
	if platform.IsWindows(on) {
		return []byte("EFP Desktop release\n" + version + "\n" + strings.ToLower(sum) + "\n")
	}
	return []byte("EFP Desktop release\n" + on + "\n" + version + "\n" + strings.ToLower(sum) + "\n")
}

func validSum(sum string) bool {
	raw, err := hex.DecodeString(sum)
	return err == nil && len(raw) == 32
}

// NewKey makes a key pair, each half as base64: the private half signs
// releases and stays with the build pipeline, the public half is compiled
// into the app.
func NewKey() (private, public string, err error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	return base64.StdEncoding.EncodeToString(priv.Seed()), base64.StdEncoding.EncodeToString(pub), nil
}

func privateKey(private string) (ed25519.PrivateKey, error) {
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(private))
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, errors.New("the signing key is not one this tool made")
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

// PublicOf returns the public half of a private key.
func PublicOf(private string) (string, error) {
	key, err := privateKey(private)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(key.Public().(ed25519.PublicKey)), nil
}

// Sign states that the file with this checksum is this version of the app
// for a platform. An empty platform is Windows.
func Sign(private, on, version, sum string) (string, error) {
	key, err := privateKey(private)
	if err != nil {
		return "", err
	}
	if on != "" && !platformForm.MatchString(on) {
		return "", errors.New("the platform is not named as <os>-<arch>")
	}
	if !Valid(version) {
		return "", errors.New("the version is not two to four numbers with dots")
	}
	if !validSum(sum) {
		return "", errors.New("the checksum is not a SHA-256")
	}
	return base64.StdEncoding.EncodeToString(ed25519.Sign(key, message(on, version, sum))), nil
}

// ErrNotSigned says a release is not one the holder of the key made.
var ErrNotSigned = errors.New("the build on offer was not signed for this app")

// Verify checks a release against the public half of the key, as a release
// for the platform given: the one the app that asks runs on. A release that
// says it is for another platform, or was signed for another, is not one.
func (r Release) Verify(public, on string) error {
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(public))
	if err != nil || len(key) != ed25519.PublicKeySize {
		return errors.New("this app was built with a key that cannot be read")
	}
	signature, err := base64.StdEncoding.DecodeString(r.Signature)
	if err != nil || len(signature) != ed25519.SignatureSize || !Valid(r.Version) || !validSum(r.SHA256) {
		return ErrNotSigned
	}
	if platform.IsWindows(on) != platform.IsWindows(r.Platform) || !platform.IsWindows(on) && r.Platform != on {
		return ErrNotSigned
	}
	if !ed25519.Verify(ed25519.PublicKey(key), message(on, r.Version, r.SHA256), signature) {
		return ErrNotSigned
	}
	return nil
}
