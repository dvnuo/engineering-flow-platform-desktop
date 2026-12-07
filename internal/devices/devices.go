// Package devices reaches the Android phones plugged into this computer, for
// apps that collect test evidence (docs/APPS.md, the device permission): which
// phones there are, the screenshots and screen recordings on them, their
// bytes, removing them, and a new screenshot. Nothing else of a phone is
// reached: a file is named only from the folders phones keep screenshots and
// recordings in (MediaFolders), and only once it is listed there.
//
// It runs the member's own adb, Android's platform-tools, which Spark does not
// carry: Google's licence for them does not allow handing them on.
package devices

import (
	"context"
	"errors"
	"io"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Phone is a phone adb sees.
type Phone struct {
	Serial string `json:"serial"`
	Model  string `json:"model"`
	// State is adb's: "device" when it can be used, "unauthorized" until the
	// member allows this computer on the phone, "offline" and others.
	State string `json:"state"`
}

// Media is a screenshot or a screen recording on a phone.
type Media struct {
	Path     string    `json:"path"` // on the phone
	Name     string    `json:"name"`
	Size     int64     `json:"size"`
	Modified time.Time `json:"modified"`
	Kind     string    `json:"kind"` // "picture" or "video"
}

// Bridge is how Spark reaches phones: adb, or the demo's made-up phone.
type Bridge interface {
	Phones(ctx context.Context) ([]Phone, error)
	// Media lists a phone's screenshots and recordings, the newest first.
	Media(ctx context.Context, serial string) ([]Media, error)
	// Copy writes the bytes of a file Media listed.
	Copy(ctx context.Context, serial, file string, to io.Writer) error
	// Remove deletes files Media listed.
	Remove(ctx context.Context, serial string, files []string) error
	// Screenshot writes a PNG of what the phone shows now.
	Screenshot(ctx context.Context, serial string, to io.Writer) error
}

// MediaFolders are where phones keep screenshots and screen recordings: the
// folders of Android itself and of the makers whose phones the QA teams use.
// The camera's own photos are not among them.
var MediaFolders = []string{
	"/sdcard/DCIM/Screenshots",
	"/sdcard/Pictures/Screenshots",
	"/sdcard/DCIM/ScreenRecorder",
	"/sdcard/DCIM/Screenrecorder",
	"/sdcard/DCIM/Screen recordings",
	"/sdcard/MIUI/ScreenRecorder",
	"/sdcard/Movies",
	"/sdcard/Movies/Screen recordings",
	"/sdcard/Pictures/Screenrecords",
}

// ErrNoADB is the answer on a computer without adb.
var ErrNoADB = errors.New("adb is not on this computer. Install Android's platform-tools (or Android Studio) and plug the phone in again")

// ErrNoPhone is the answer for a phone adb does not see now.
var ErrNoPhone = errors.New("that phone is not plugged in any more, or USB debugging was switched off")

// ErrNotMedia is the answer for a file that is not a screenshot or recording the phone has now.
var ErrNotMedia = errors.New("that file is not one of the phone's screenshots or recordings")

// serialPattern is what adb's serials look like, a wireless one (address:port) too.
var serialPattern = regexp.MustCompile(`^[A-Za-z0-9._:\-]{1,128}$`)

// ValidSerial says whether s can be a phone's serial.
func ValidSerial(s string) bool { return serialPattern.MatchString(s) }

// KindOf is "picture" or "video" for a file's name, or "" for anything else.
func KindOf(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".png", ".jpg", ".jpeg", ".webp", ".heic", ".gif":
		return "picture"
	case ".mp4", ".3gp", ".mkv", ".webm", ".mov":
		return "video"
	}
	return ""
}

// inFolders says whether a file is directly in one of the media folders.
func inFolders(file string) bool {
	if strings.ContainsAny(file, "\x00\n\r") || strings.Contains(file, "/../") || strings.HasSuffix(file, "/..") {
		return false
	}
	dir, name := path.Split(file)
	dir = strings.TrimSuffix(dir, "/")
	if name == "" || name == "." || name == ".." || KindOf(name) == "" {
		return false
	}
	for _, folder := range MediaFolders {
		if strings.EqualFold(dir, folder) {
			return true
		}
	}
	return false
}

// Listed is the file of a listing, or false when it is not there.
func Listed(list []Media, file string) (Media, bool) {
	for _, m := range list {
		if m.Path == file {
			return m, true
		}
	}
	return Media{}, false
}

// newestFirst sorts a listing, the newest first, and by name when the times are the same.
func newestFirst(list []Media) {
	sort.SliceStable(list, func(i, j int) bool {
		if !list[i].Modified.Equal(list[j].Modified) {
			return list[i].Modified.After(list[j].Modified)
		}
		return list[i].Path < list[j].Path
	})
}
