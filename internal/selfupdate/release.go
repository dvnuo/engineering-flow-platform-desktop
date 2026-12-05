// Package selfupdate keeps the app itself current. It asks the EFP Portal
// which build is on offer, takes it only when its version is greater than
// this build's and it is a build for the kind of computer this one runs on,
// and puts it in the place of the running program.
//
// The Portal is trusted for the app's builds, as it is for the connectors'
// tools: the build it describes, over the connection to it, is the one that
// is installed. The download must be exactly the file the Portal described
// (its size and SHA-256), and the new build must answer for the version it
// was offered as before it replaces the running one. A build that is not
// newer is never installed, so an app is never taken back to an older one.
//
// A Windows build is one program, and the program is what is replaced. A Mac
// build is an app, a folder (EFP Desktop.app); its release is a zip of that
// folder, and the folder is what is replaced.
package selfupdate

import (
	"encoding/hex"
	"errors"
	"regexp"
	"strconv"
	"strings"

	"engineering-flow-platform-desktop/internal/platform"
)

// StatementName is the file a Windows build's pipeline writes about it, next
// to the program. Another platform's has the platform in its name
// (platform.StatementFile).
const StatementName = "efp-desktop.release.json"

// Release is one build of the app as its build pipeline describes it
// (tools/release). The statement file holds the fields up to the checksum;
// the Portal adds the last two.
type Release struct {
	Version string `json:"version"`
	// Platform is what the build runs on (internal/platform). The statement
	// of a Windows build leaves it out, as it did before there was another.
	Platform string `json:"platform,omitempty"`
	Size     int64  `json:"size"`
	SHA256   string `json:"sha256"`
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

func validSum(sum string) bool {
	raw, err := hex.DecodeString(sum)
	return err == nil && len(raw) == 32
}

// ErrOtherPlatform says the build on offer is for another kind of computer.
var ErrOtherPlatform = errors.New("the build on offer is for another kind of computer, and it was left alone")

// errDescription says the Portal described the build on offer in a way that
// cannot be checked: a download could not be held against it.
var errDescription = errors.New("the EFP Portal's description of the build on offer cannot be right, and it was left alone")

// usableOn says why a release cannot be installed on a platform, the one the
// app that asks runs on, or nil when it can. A release that says it is for
// another platform is not one, and neither is one whose size or checksum a
// download could not be held against.
func (r Release) usableOn(on string) error {
	if r.Size <= 0 || r.Size > maxProgram || !validSum(r.SHA256) {
		return errDescription
	}
	if platform.IsWindows(on) != platform.IsWindows(r.Platform) || !platform.IsWindows(on) && r.Platform != on {
		return ErrOtherPlatform
	}
	return nil
}
