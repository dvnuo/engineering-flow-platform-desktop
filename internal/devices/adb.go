package devices

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ADB reaches phones through the member's adb.
//
// adb keeps a server of its own running in the background (port 5037), which
// every Android tool on the computer shares: Android Studio, scrcpy, this.
// Spark starts it the way any of them does and leaves it running, as they do;
// it is not run in a job that would end it with the command (hosttools), since
// another tool may be using it.
type ADB struct {
	// Path is adb's program; when it is empty, it is looked for each time
	// (Find), so adb installed while Spark runs is found.
	Path string

	mu      sync.Mutex
	started map[string]time.Time // per adb program: zero once its server started, else when starting it failed
}

// endMark ends the output of a command run on the phone: its absence means
// the command did not run there, and adb's error says why.
const endMark = "__spark_end__"

// Find is the path of the member's adb: on the PATH, in the Android SDK the
// environment names, in the SDK's usual folder, or where Homebrew puts it. A
// program started from the Finder on a Mac does not get the PATH of a shell,
// hence the usual folders.
func Find() (string, error) {
	if p, err := exec.LookPath("adb"); err == nil {
		return p, nil
	}
	name := "adb"
	if runtime.GOOS == "windows" {
		name = "adb.exe"
	}
	var places []string
	for _, v := range []string{"ANDROID_HOME", "ANDROID_SDK_ROOT"} {
		if dir := os.Getenv(v); dir != "" {
			places = append(places, filepath.Join(dir, "platform-tools", name))
		}
	}
	home, _ := os.UserHomeDir()
	switch runtime.GOOS {
	case "windows":
		if dir := os.Getenv("LOCALAPPDATA"); dir != "" {
			places = append(places, filepath.Join(dir, "Android", "Sdk", "platform-tools", name))
		}
	case "darwin":
		places = append(places, filepath.Join(home, "Library", "Android", "sdk", "platform-tools", name),
			"/opt/homebrew/bin/adb", "/usr/local/bin/adb")
	default:
		places = append(places, filepath.Join(home, "Android", "Sdk", "platform-tools", name), "/usr/bin/adb")
	}
	for _, p := range places {
		if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() {
			return p, nil
		}
	}
	return "", ErrNoADB
}

func (a *ADB) program() (string, error) {
	if a.Path != "" {
		return a.Path, nil
	}
	return Find()
}

// startServer starts adb's server once, with nothing of Spark's for it to
// hold: a server started by a command whose output Spark reads would keep that
// output open, and the command would seem never to end. A start that failed
// is not tried again for a minute, so a computer where it cannot start (its
// port taken) does not wait for it before every command.
func (a *ADB) startServer(ctx context.Context, program string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.started == nil {
		a.started = map[string]time.Time{}
	}
	if at, ok := a.started[program]; ok && (at.IsZero() || time.Since(at) < time.Minute) {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, "start-server")
	hide(cmd)
	if cmd.Run() == nil {
		a.started[program] = time.Time{}
	} else {
		a.started[program] = time.Now()
	}
}

// capped keeps the first max bytes written to it.
type capped struct {
	buf bytes.Buffer
	max int
}

func (c *capped) Write(p []byte) (int, error) {
	if room := c.max - c.buf.Len(); room > 0 {
		c.buf.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}

// run runs adb with args, its output going to out (kept in memory when nil),
// and says what went wrong in words for the member.
func (a *ADB) run(ctx context.Context, timeout time.Duration, out io.Writer, args ...string) (string, error) {
	program, err := a.program()
	if err != nil {
		return "", err
	}
	a.startServer(ctx, program)
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, args...)
	hide(cmd)
	kept := &capped{max: 8 << 20}
	if out == nil {
		cmd.Stdout = kept
	} else {
		cmd.Stdout = out
	}
	errOut := &capped{max: 64 << 10}
	cmd.Stderr = errOut
	cmd.WaitDelay = 2 * time.Second
	err = cmd.Run()
	if ctx.Err() != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "", fmt.Errorf("adb did not answer within %s", timeout)
	}
	if err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		return "", adbProblem(errOut.buf.String(), err)
	}
	return kept.buf.String(), nil
}

// adbProblem is adb's complaint in the member's words.
func adbProblem(said string, err error) error {
	lower := strings.ToLower(said)
	switch {
	case strings.Contains(lower, "unauthorized"):
		return errors.New("the phone has not allowed this computer yet: unlock it and allow USB debugging when it asks")
	case strings.Contains(lower, "offline"):
		return errors.New("the phone is offline: unplug it and plug it in again")
	case strings.Contains(lower, "not found"), strings.Contains(lower, "no devices"):
		return ErrNoPhone
	}
	line := strings.TrimSpace(strings.SplitN(strings.TrimSpace(said), "\n", 2)[0])
	if line == "" {
		line = err.Error()
	}
	return fmt.Errorf("adb: %s", line)
}

// quote is s as one word of the phone's shell.
func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// Phones lists the phones adb sees.
func (a *ADB) Phones(ctx context.Context) ([]Phone, error) {
	out, err := a.run(ctx, 20*time.Second, nil, "devices", "-l")
	if err != nil {
		return nil, err
	}
	return parsePhones(out), nil
}

// parsePhones reads `adb devices -l`.
func parsePhones(out string) []Phone {
	phones := []Phone{}
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || !ValidSerial(fields[0]) || strings.HasPrefix(line, "List of") {
			continue
		}
		p := Phone{Serial: fields[0], State: fields[1], Platform: Android, CanScreenshot: true, CanRemove: true}
		if p.State == "no" && len(fields) > 2 { // "no permissions (...)" on Linux
			p.State = "no permissions"
		}
		for _, f := range fields[2:] {
			if model, ok := strings.CutPrefix(f, "model:"); ok {
				p.Model = strings.ReplaceAll(model, "_", " ")
			}
		}
		if p.Model == "" {
			p.Model = p.Serial
		}
		phones = append(phones, p)
	}
	return phones
}

// mediaScript lists the files of the media folders, one "seconds size path"
// line each, then endMark.
func mediaScript() string {
	var b strings.Builder
	b.WriteString("for d in")
	for _, f := range MediaFolders {
		b.WriteString(" " + quote(f))
	}
	b.WriteString(`; do for f in "$d"/*; do [ -f "$f" ] && stat -c '%Y %s %n' "$f"; done; done 2>/dev/null; echo ` + endMark)
	return b.String()
}

// Media lists a phone's screenshots and recordings, the newest first.
func (a *ADB) Media(ctx context.Context, serial string) ([]Media, error) {
	if !ValidSerial(serial) {
		return nil, ErrNoPhone
	}
	out, err := a.run(ctx, time.Minute, nil, "-s", serial, "shell", mediaScript())
	if err != nil {
		return nil, err
	}
	if !strings.Contains(out, endMark) {
		return nil, errors.New("the phone did not list its files: its shell is not one adb can use")
	}
	return parseMedia(out), nil
}

// parseMedia reads what mediaScript printed. A folder named in two spellings
// can be one folder (a phone's storage ignores case), so a file seen twice is
// kept once.
func parseMedia(out string) []Media {
	list := []Media{}
	seen := map[string]bool{}
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
		parts := strings.SplitN(line, " ", 3)
		if len(parts) != 3 {
			continue
		}
		secs, err1 := strconv.ParseInt(parts[0], 10, 64)
		size, err2 := strconv.ParseInt(parts[1], 10, 64)
		file := parts[2]
		if err1 != nil || err2 != nil || !inFolders(file) {
			continue
		}
		key := strings.ToLower(file) + "|" + parts[0] + "|" + parts[1]
		if seen[key] {
			continue
		}
		seen[key] = true
		name := path.Base(file)
		list = append(list, Media{Path: file, Name: name, Size: size, Modified: time.Unix(secs, 0).UTC(), Kind: KindOf(name)})
	}
	newestFirst(list)
	return list
}

// Copy writes the bytes of a screenshot or recording.
func (a *ADB) Copy(ctx context.Context, serial, file string, to io.Writer) error {
	if !ValidSerial(serial) {
		return ErrNoPhone
	}
	if !inFolders(file) {
		return ErrNotMedia
	}
	_, err := a.run(ctx, 30*time.Minute, to, "-s", serial, "exec-out", "cat "+quote(file))
	return err
}

// Remove deletes screenshots and recordings, and tells the phone's gallery.
func (a *ADB) Remove(ctx context.Context, serial string, files []string) error {
	if !ValidSerial(serial) {
		return ErrNoPhone
	}
	for _, f := range files {
		if !inFolders(f) {
			return ErrNotMedia
		}
	}
	for len(files) > 0 {
		var words strings.Builder
		n := 0
		for n < len(files) && words.Len() < 1500 {
			words.WriteString(" " + quote(files[n]))
			n++
		}
		out, err := a.run(ctx, 2*time.Minute, nil, "-s", serial, "shell", removeScript(words.String()))
		if err != nil {
			return err
		}
		if !strings.Contains(out, endMark) {
			return errors.New("the phone did not remove the files")
		}
		files = files[n:]
	}
	return nil
}

// removeScript removes the files (quoted words, each after a space), then
// endMark. From Android 11 on, a file removed through /sdcard leaves the
// gallery's list as it goes; an older phone is told of each one, which takes
// it a moment per file.
func removeScript(words string) string {
	return "rm -f" + words + "; " +
		`if [ "$(getprop ro.build.version.sdk)" -lt 30 ] 2>/dev/null; then for f in` + words +
		`; do am broadcast -a android.intent.action.MEDIA_SCANNER_SCAN_FILE -d "file://$f" >/dev/null 2>&1; done; fi; echo ` + endMark
}

// Screenshot writes a PNG of what the phone shows now.
func (a *ADB) Screenshot(ctx context.Context, serial string, to io.Writer) error {
	if !ValidSerial(serial) {
		return ErrNoPhone
	}
	_, err := a.run(ctx, time.Minute, to, "-s", serial, "exec-out", "screencap -p")
	return err
}
