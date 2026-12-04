// Package selfupdate keeps the app itself current. It asks the EFP Portal
// which build is on offer, takes it only when the key this build was made
// with signed it and its version is greater than this build's, and puts it in
// the place of the running program.
//
// The Portal is where builds are fetched from, and it is not trusted for
// them: the signature is made by the app's own build, with a key the Portal
// never holds. Whoever can change the Portal's files can offer an older build
// again, which is refused for not being newer, and nothing else.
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
)

// StatementName is the file a build writes about itself, next to the program.
const StatementName = "efp-desktop.release.json"

// Release is one build of the app as its own build describes it. The
// statement file holds the first four fields; the Portal adds the other two.
type Release struct {
	Version   string `json:"version"`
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

// message is what a signature is made over. It names what it is for, so that
// a signature made for anything else with the same key is not one of these.
func message(version, sum string) []byte {
	return []byte("EFP Desktop release\n" + version + "\n" + strings.ToLower(sum) + "\n")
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

// Sign states that the program with this checksum is this version.
func Sign(private, version, sum string) (string, error) {
	key, err := privateKey(private)
	if err != nil {
		return "", err
	}
	if !Valid(version) {
		return "", errors.New("the version is not two to four numbers with dots")
	}
	if !validSum(sum) {
		return "", errors.New("the checksum is not a SHA-256")
	}
	return base64.StdEncoding.EncodeToString(ed25519.Sign(key, message(version, sum))), nil
}

// ErrNotSigned says a release is not one the holder of the key made.
var ErrNotSigned = errors.New("the build on offer was not signed for this app")

// Verify checks a release against the public half of the key.
func (r Release) Verify(public string) error {
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(public))
	if err != nil || len(key) != ed25519.PublicKeySize {
		return errors.New("this app was built with a key that cannot be read")
	}
	signature, err := base64.StdEncoding.DecodeString(r.Signature)
	if err != nil || len(signature) != ed25519.SignatureSize || !Valid(r.Version) || !validSum(r.SHA256) {
		return ErrNotSigned
	}
	if !ed25519.Verify(ed25519.PublicKey(key), message(r.Version, r.SHA256), signature) {
		return ErrNotSigned
	}
	return nil
}
