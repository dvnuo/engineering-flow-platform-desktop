package desktop

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// What tools/mac/release.sh tells the releaser when DESKTOP_MAIN_MODEL is
// not set is what the app does then, and what the Windows build is to be
// given to match it: the setting left unset. "none" is a value of the same
// setting, the platform's default (noMainModel); a note that has the
// Windows build "name none" gives the two builds of one release two models.
func TestTheMacReleaseHasTheWindowsBuildLeaveTheModelUnset(t *testing.T) {
	mac, err := os.ReadFile(filepath.Join("..", "..", "tools", "mac", "release.sh"))
	if err != nil {
		t.Fatal(err)
	}
	found := regexp.MustCompile(`(?s)\nmodel="\$\(printf '%s' "\$\{DESKTOP_MAIN_MODEL:-\}".*?\nelse\n  note "([^"]*)"\nfi\n`).FindSubmatch(mac)
	if found == nil {
		t.Fatal("release.sh says nothing when DESKTOP_MAIN_MODEL is not set")
	}
	note := string(found[1])
	const named = "GPT-6.1 Sol"
	if !strings.EqualFold(strings.ReplaceAll(named, " ", "-"), DefaultMainModel) {
		t.Fatalf("the app names %q by itself, and this test %q", DefaultMainModel, named)
	}
	if !strings.Contains(note, named) {
		t.Errorf("the note does not say the app names %s: %q", named, note)
	}
	if !strings.Contains(note, "Windows build must leave it unset") {
		t.Errorf("the note does not say the Windows build leaves the setting unset: %q", note)
	}
	if regexp.MustCompile(`(?i)\bnames? none\b`).MatchString(note) {
		t.Errorf("the note has the Windows build name none, which is the platform's default: %q", note)
	}
}
