package devices

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// The test binary stands in for adb: with fakeEnv set it answers the way adb
// does, from a made-up phone "P1"; "P2" is a phone that has not allowed this
// computer, and any other serial is not plugged in.
const fakeEnv = "DEVICES_TEST_ADB"

func TestMain(m *testing.M) {
	if os.Getenv(fakeEnv) != "" {
		os.Exit(fakeADB(os.Args[1:]))
	}
	if os.Getenv(fakeHDCEnv) != "" {
		os.Exit(fakeHDC(os.Args[1:]))
	}
	os.Exit(m.Run())
}

func fakeADB(args []string) int {
	if log := os.Getenv(fakeEnv + "_LOG"); log != "" {
		f, _ := os.OpenFile(log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		fmt.Fprintln(f, strings.Join(args, " | "))
		f.Close()
	}
	if len(args) == 1 && args[0] == "start-server" {
		return 0
	}
	if len(args) == 2 && args[0] == "devices" {
		fmt.Print("List of devices attached\nP1                     device usb:1-1 product:x model:Pixel_7 device:panther transport_id:1\nP2 unauthorized usb:1-2 transport_id:2\n\n")
		return 0
	}
	if len(args) < 4 || args[0] != "-s" {
		fmt.Fprintln(os.Stderr, "adb: usage")
		return 1
	}
	switch args[1] {
	case "P1":
	case "P2":
		fmt.Fprintln(os.Stderr, "adb: device unauthorized.\nThis adb server's $ADB_VENDOR_KEYS is not set")
		return 1
	default:
		fmt.Fprintf(os.Stderr, "adb: device '%s' not found\n", args[1])
		return 1
	}
	command := args[3]
	switch {
	case args[2] == "shell" && strings.Contains(command, "stat -c"):
		fmt.Print("1700000000 1234 /sdcard/DCIM/Screenshots/Screenshot_1.png\r\n" +
			"1700000100 99 /sdcard/DCIM/Screen recordings/rec 1.mp4\n" +
			"1700000200 5 /sdcard/DCIM/Screenshots/notes.txt\n" +
			"1700000050 10 /sdcard/DCIM/ScreenRecorder/a.mp4\n" +
			"1700000050 10 /sdcard/DCIM/Screenrecorder/a.mp4\n" +
			"garbage\n" + endMark + "\n")
	case args[2] == "shell" && strings.HasPrefix(command, "rm -f"):
		fmt.Println(endMark)
	case args[2] == "exec-out" && command == "screencap -p":
		os.Stdout.Write([]byte("\x89PNG\r\n\x1a\nfake"))
	case args[2] == "exec-out" && strings.HasPrefix(command, "cat "):
		fmt.Print("bytes of " + command[4:])
	default:
		fmt.Fprintln(os.Stderr, "adb: what?")
		return 1
	}
	return 0
}

func fake(t *testing.T) (*ADB, string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	log := t.TempDir() + "/adb.log"
	t.Setenv(fakeEnv, "1")
	t.Setenv(fakeEnv+"_LOG", log)
	return &ADB{Path: self}, log
}

func TestPhonesAndTheirMedia(t *testing.T) {
	a, log := fake(t)
	ctx := context.Background()
	phones, err := a.Phones(ctx)
	if err != nil || len(phones) != 2 || phones[0] != (Phone{Serial: "P1", Model: "Pixel 7", State: "device", Platform: Android, CanScreenshot: true, CanRemove: true}) ||
		phones[1] != (Phone{Serial: "P2", Model: "P2", State: "unauthorized", Platform: Android, CanScreenshot: true, CanRemove: true}) {
		t.Fatalf("%+v %v", phones, err)
	}
	list, err := a.Media(ctx, "P1")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, m := range list {
		names = append(names, m.Name+"/"+m.Kind)
	}
	// The newest first; the text file and the line that is no file are left
	// out, and the recording seen in both spellings of its folder once.
	if got := strings.Join(names, ","); got != "rec 1.mp4/video,a.mp4/video,Screenshot_1.png/picture" {
		t.Fatalf("listed %s", got)
	}
	if !list[2].Modified.Equal(time.Unix(1700000000, 0)) || list[2].Size != 1234 {
		t.Fatalf("%+v", list[2])
	}
	data, _ := os.ReadFile(log)
	if !strings.Contains(string(data), "start-server") || strings.Count(string(data), "start-server") != 1 {
		t.Fatalf("the server should be started once:\n%s", data)
	}
}

func TestCopyRemoveAndScreenshot(t *testing.T) {
	a, log := fake(t)
	ctx := context.Background()
	var buf bytes.Buffer
	if err := a.Copy(ctx, "P1", "/sdcard/DCIM/Screen recordings/it's.mp4", &buf); err != nil {
		t.Fatal(err)
	}
	if buf.String() != `bytes of '/sdcard/DCIM/Screen recordings/it'\''s.mp4'` {
		t.Fatalf("copied %q", buf.String())
	}
	if err := a.Copy(ctx, "P1", "/sdcard/DCIM/Camera/me.jpg", &buf); !errors.Is(err, ErrNotMedia) {
		t.Fatalf("a camera photo: %v", err)
	}
	if err := a.Copy(ctx, "P1", "/sdcard/DCIM/Screenshots/../../Download/x.png", &buf); !errors.Is(err, ErrNotMedia) {
		t.Fatalf("a way out of the folder: %v", err)
	}
	if err := a.Remove(ctx, "P1", []string{"/sdcard/DCIM/Screenshots/a.png", "/sdcard/Movies/b.mp4"}); err != nil {
		t.Fatal(err)
	}
	if err := a.Remove(ctx, "P1", []string{"/sdcard/Download/a.png"}); !errors.Is(err, ErrNotMedia) {
		t.Fatalf("removing what is not media: %v", err)
	}
	buf.Reset()
	if err := a.Screenshot(ctx, "P1", &buf); err != nil || !strings.HasPrefix(buf.String(), "\x89PNG") {
		t.Fatalf("%q %v", buf.String(), err)
	}
	data, _ := os.ReadFile(log)
	if !strings.Contains(string(data), "rm -f '/sdcard/DCIM/Screenshots/a.png'") || !strings.Contains(string(data), "'/sdcard/Movies/b.mp4'") {
		t.Fatalf("removed:\n%s", data)
	}
}

func TestWhatAdbSaysIsToldInWords(t *testing.T) {
	a, _ := fake(t)
	ctx := context.Background()
	if _, err := a.Media(ctx, "P2"); err == nil || !strings.Contains(err.Error(), "allow USB debugging") {
		t.Fatalf("an unauthorized phone: %v", err)
	}
	if _, err := a.Media(ctx, "P9"); !errors.Is(err, ErrNoPhone) {
		t.Fatalf("a phone not plugged in: %v", err)
	}
	if _, err := a.Media(ctx, "P1; rm -rf /"); !errors.Is(err, ErrNoPhone) {
		t.Fatalf("a serial that is no serial: %v", err)
	}
	missing := &ADB{Path: t.TempDir() + "/no-adb"}
	if _, err := missing.Phones(ctx); err == nil {
		t.Fatal("an adb that is not there answered")
	}
}

func TestFindLooksInTheUsualPlaces(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	sdk := t.TempDir()
	t.Setenv("ANDROID_HOME", sdk)
	t.Setenv("ANDROID_SDK_ROOT", "")
	t.Setenv("LOCALAPPDATA", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	if _, err := Find(); !errors.Is(err, ErrNoADB) {
		t.Fatalf("no adb anywhere: %v", err)
	}
	name := "adb"
	if os.PathSeparator == '\\' {
		name = "adb.exe"
	}
	_ = os.MkdirAll(sdk+"/platform-tools", 0o755)
	_ = os.WriteFile(sdk+"/platform-tools/"+name, []byte("x"), 0o755)
	if got, err := Find(); err != nil || !strings.HasSuffix(strings.ReplaceAll(got, `\`, "/"), "/platform-tools/"+name) {
		t.Fatalf("%q %v", got, err)
	}
}

func TestOnlyScreenshotAndRecordingFolders(t *testing.T) {
	for file, want := range map[string]bool{
		"/sdcard/DCIM/Screenshots/a.png":           true,
		"/sdcard/dcim/screenshots/a.PNG":           true,
		"/sdcard/Movies/a.mp4":                     true,
		"/sdcard/Movies/sub/a.mp4":                 false,
		"/sdcard/DCIM/Camera/a.jpg":                false,
		"/sdcard/DCIM/Screenshots/a.txt":           false,
		"/sdcard/DCIM/Screenshots/..":              false,
		"/sdcard/DCIM/Screenshots/../x.png":        false,
		"/sdcard/DCIM/Screenshots/a\nb.png":        false,
		"/sdcard/DCIM/Screen recordings/rec 1.mp4": true,
	} {
		if got := inFolders(file); got != want {
			t.Errorf("%q: %v, want %v", file, got, want)
		}
	}
}

func TestTheDemoPhone(t *testing.T) {
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	d := &Demo{Now: func() time.Time { return now }}
	ctx := context.Background()
	list, err := d.Media(ctx, "demo-phone")
	if err != nil || len(list) != demoFirst || !list[0].Modified.After(list[1].Modified) {
		t.Fatalf("%v %v", list, err)
	}
	var buf bytes.Buffer
	if err := d.Copy(ctx, "demo-phone", list[0].Path, &buf); err != nil || int64(buf.Len()) != list[0].Size || !strings.HasPrefix(buf.String(), "\x89PNG") {
		t.Fatalf("copy: %d bytes, %v", buf.Len(), err)
	}
	now = now.Add(demoEvery)
	if list, _ = d.Media(ctx, "demo-phone"); len(list) != demoFirst+1 {
		t.Fatalf("no new screenshot after a while: %d", len(list))
	}
	if err := d.Remove(ctx, "demo-phone", []string{list[0].Path}); err != nil {
		t.Fatal(err)
	}
	if list, _ = d.Media(ctx, "demo-phone"); len(list) != demoFirst {
		t.Fatalf("after removing one: %d", len(list))
	}
	if _, err := d.Media(ctx, "other"); !errors.Is(err, ErrNoPhone) {
		t.Fatal(err)
	}
}
