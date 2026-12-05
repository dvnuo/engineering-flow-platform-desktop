// Package platform names the kind of computer a build of the app runs on, the
// way the EFP Portal does, and says what differs between them in the names of
// files and of addresses.
//
// A platform is named as Go names it, <os>-<arch>. The app ships for two:
// Windows (windows-amd64) and a Mac with Apple silicon (darwin-arm64). The
// Portal keeps a set of files for each. Windows was the only platform at
// first, so a Windows app still asks the Portal without naming one, and its
// files have the names they always had.
package platform

import (
	"net/url"
	"runtime"
	"strings"
)

const (
	Windows = "windows-amd64"
	Mac     = "darwin-arm64"
)

// Name is the platform of this build.
func Name() string { return runtime.GOOS + "-" + runtime.GOARCH }

// IsWindows says whether a platform is Windows. An empty name is: a release
// or a request that names no platform is from before there was another.
func IsWindows(name string) bool { return name == "" || strings.HasPrefix(name, "windows-") }

// IsMac says whether a platform is a Mac.
func IsMac(name string) bool { return strings.HasPrefix(name, "darwin-") }

// Query is what an address on the Portal carries for a platform, without the
// question mark: nothing for Windows, whose addresses are what they were.
func Query(name string) string {
	if IsWindows(name) {
		return ""
	}
	return "platform=" + url.QueryEscape(name)
}

// WithQuery adds Query to a path on the Portal.
func WithQuery(path, name string) string {
	query := Query(name)
	if query == "" {
		return path
	}
	if strings.Contains(path, "?") {
		return path + "&" + query
	}
	return path + "?" + query
}

// Executable is the file name of a program: <program>.exe on Windows, and
// the bare name anywhere else.
func Executable(program, name string) string {
	if IsWindows(name) {
		return program + ".exe"
	}
	return program
}

// AppFile is the file a release of the app itself is for a platform: the
// program for Windows, and a zip of the app (EFP Desktop.app) for a Mac.
func AppFile(name string) string {
	if IsWindows(name) {
		return "efp-desktop.exe"
	}
	return "efp-desktop-" + name + ".zip"
}

// StatementFile is the file a build writes about AppFile, next to it.
func StatementFile(name string) string {
	if IsWindows(name) {
		return "efp-desktop.release.json"
	}
	return "efp-desktop-" + name + ".release.json"
}
