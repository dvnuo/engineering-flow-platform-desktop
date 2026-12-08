package devices

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// HDC reaches HarmonyOS phones through the member's hdc, the HarmonyOS device
// connector that comes with DevEco Studio. Like adb, it keeps a server of its
// own running in the background, which Spark starts as any tool does and
// leaves running.
//
// A HarmonyOS phone keeps its pictures and recordings in its media library,
// not as files of their own: Spark reaches them the two ways the platform
// documents (the mediatool page of the HarmonyOS docs).
//   - Since API 21, the library shows as folders, an album each, under
//     /mnt/data/<user>/media_fuse/Photo: the screenshot and recording albums
//     are listed, copied with hdc file recv and removed with rm, which the
//     library follows.
//   - Before, mediatool lists the library's storage
//     (/storage/media/local/files/Photo/<n>/IMG_<time>_<n>.jpg, with no
//     album or name of the gallery's), and copies a file out of it: every
//     picture and recording is listed, the camera's too, and nothing is
//     removed from here, since mediatool removes by an ID the listing does not
//     give.
type HDC struct {
	// Path is hdc's program; when it is empty, it is looked for each time
	// (FindHDC), so hdc installed while Spark runs is found.
	Path string

	mu      sync.Mutex
	started map[string]time.Time // per hdc program: zero once its server started, else when starting it failed
	albums  map[string]string    // per phone: where its library shows as folders, "" when it does not
}

// The media library's storage, as mediatool names it, and the phone's own
// folder Spark uses on the way out.
const (
	harmonyStorage = "/storage/media/local/files/Photo"
	harmonyTmp     = "/data/local/tmp"
	harmonyNewest  = 500 // the newest files listed from the storage, where the camera's are listed too
)

var (
	harmonyAlbumRoot   = regexp.MustCompile(`^/mnt/data/\d{1,6}/media_fuse/Photo$`)
	harmonyStorageFile = regexp.MustCompile(`^` + harmonyStorage + `/\d{1,4}/[A-Za-z0-9_.\-]{1,128}$`)
	harmonyShotAlbum   = regexp.MustCompile(`(?i)screen ?shots?|screen ?record|screen ?capture|截屏|截图|截圖|屏幕录制|螢幕錄製|录屏|錄屏`)
	harmonyStorageTime = regexp.MustCompile(`^(?:IMG|VID)_(\d{9,11})_`)
	harmonyFolder      = regexp.MustCompile(`^\d{1,4}$`)
	harmonyNameTime    = regexp.MustCompile(`(20\d\d)[-_.]?(\d\d)[-_.]?(\d\d)[-_T ]?(\d\d)[-_.:]?(\d\d)[-_.:]?(\d\d)`)
	hongKong           = time.FixedZone("HKT", 8*3600)
)

// FindHDC is the path of the member's hdc: on the PATH, in the SDK the
// environment names, or where DevEco Studio puts it.
func FindHDC() (string, error) {
	if p, err := exec.LookPath("hdc"); err == nil {
		return p, nil
	}
	name := "hdc"
	if runtime.GOOS == "windows" {
		name = "hdc.exe"
	}
	var places []string
	for _, v := range []string{"DEVECO_SDK_HOME", "HOS_SDK_HOME", "OHOS_SDK_HOME"} {
		if dir := os.Getenv(v); dir != "" {
			for _, sub := range []string{"default/openharmony/toolchains", "openharmony/toolchains", "toolchains"} {
				places = append(places, filepath.Join(dir, filepath.FromSlash(sub), name))
			}
		}
	}
	switch runtime.GOOS {
	case "windows":
		for _, v := range []string{"ProgramFiles", "LOCALAPPDATA"} {
			if dir := os.Getenv(v); dir != "" {
				places = append(places, filepath.Join(dir, "Huawei", "DevEco Studio", "sdk", "default", "openharmony", "toolchains", name))
			}
		}
	case "darwin":
		places = append(places, "/Applications/DevEco-Studio.app/Contents/sdk/default/openharmony/toolchains/hdc")
	}
	for _, p := range places {
		if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() {
			return p, nil
		}
	}
	return "", ErrNoHDC
}

func (h *HDC) program() (string, error) {
	if h.Path != "" {
		return h.Path, nil
	}
	return FindHDC()
}

// startServer starts hdc's server once, as ADB.startServer does adb's.
func (h *HDC) startServer(ctx context.Context, program string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.started == nil {
		h.started = map[string]time.Time{}
	}
	if at, ok := h.started[program]; ok && (at.IsZero() || time.Since(at) < time.Minute) {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, "start")
	hide(cmd)
	if cmd.Run() == nil {
		h.started[program] = time.Time{}
	} else {
		h.started[program] = time.Now()
	}
}

// run runs hdc with args and says what went wrong in words for the member.
// hdc tells of a failure in what it prints, "[Fail]…", and often ends well
// all the same.
func (h *HDC) run(ctx context.Context, timeout time.Duration, args ...string) (string, error) {
	program, err := h.program()
	if err != nil {
		return "", err
	}
	h.startServer(ctx, program)
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, args...)
	hide(cmd)
	kept := &capped{max: 8 << 20}
	cmd.Stdout = kept
	errOut := &capped{max: 64 << 10}
	cmd.Stderr = errOut
	cmd.WaitDelay = 2 * time.Second
	err = cmd.Run()
	if ctx.Err() != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "", fmt.Errorf("hdc did not answer within %s", timeout)
	}
	out := strings.ReplaceAll(kept.buf.String(), "\r\n", "\n")
	if err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		return "", hdcProblem(errOut.buf.String()+"\n"+out, err)
	}
	if strings.HasPrefix(strings.TrimSpace(out), "[Fail]") {
		return "", hdcProblem(out, errors.New("failed"))
	}
	return out, nil
}

// hdcProblem is hdc's complaint in the member's words.
func hdcProblem(said string, err error) error {
	lower := strings.ToLower(said)
	switch {
	case strings.Contains(lower, "unauthorized"):
		return errors.New("the phone has not allowed this computer yet: unlock it and allow USB debugging when it asks")
	case strings.Contains(lower, "offline"):
		return errors.New("the phone is offline: unplug it and plug it in again")
	case strings.Contains(lower, "not found"), strings.Contains(lower, "connect-key"), strings.Contains(lower, "[empty]"):
		return ErrNoPhone
	}
	line := ""
	for _, l := range strings.Split(strings.TrimSpace(said), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			line = l
			break
		}
	}
	if line == "" {
		line = err.Error()
	}
	return fmt.Errorf("hdc: %s", line)
}

// shell runs a script on the phone; its output must end with endMark, which
// tells that it ran there.
func (h *HDC) shell(ctx context.Context, timeout time.Duration, serial, script string) (string, error) {
	if !ValidSerial(serial) {
		return "", ErrNoPhone
	}
	out, err := h.run(ctx, timeout, "-t", serial, "shell", script+"; echo "+endMark)
	if err != nil {
		return "", err
	}
	if !strings.Contains(out, endMark) {
		return "", hdcProblem(out, errors.New("the phone's shell did not run the command"))
	}
	return out, nil
}

// Phones lists the HarmonyOS phones hdc sees.
func (h *HDC) Phones(ctx context.Context) ([]Phone, error) {
	out, err := h.run(ctx, 20*time.Second, "list", "targets", "-v")
	if err != nil {
		if errors.Is(err, ErrNoPhone) {
			return []Phone{}, nil
		}
		return nil, err
	}
	phones := parseTargets(out)
	for i := range phones {
		p := &phones[i]
		if p.State != "device" {
			continue
		}
		if model, albums, err := h.describe(ctx, p.Serial); err == nil {
			if model != "" {
				p.Model = model
			}
			p.CanRemove = albums != ""
		}
	}
	return phones, nil
}

// parseTargets reads `hdc list targets -v`: a line a phone, its key, how it
// is connected, its state and more, or "[Empty]".
func parseTargets(out string) []Phone {
	phones := []Phone{}
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 || !ValidSerial(fields[0]) {
			continue
		}
		state := strings.ToLower(fields[2])
		if state == "connected" {
			state = "device"
		}
		phones = append(phones, Phone{Serial: fields[0], Model: fields[0], State: state, Platform: Harmony, CanScreenshot: true})
	}
	return phones
}

// describe asks a phone its name, and where its library shows as folders
// ("" when it does not, before API 21), which it remembers.
func (h *HDC) describe(ctx context.Context, serial string) (model, albums string, err error) {
	out, err := h.shell(ctx, 20*time.Second, serial,
		`param get const.product.name 2>/dev/null; echo __spark_mid__; param get const.product.model 2>/dev/null; echo __spark_mid__; `+
			`for d in /mnt/data/*/media_fuse/Photo; do [ -d "$d" ] && echo "$d" && break; done 2>/dev/null`)
	if err != nil {
		return "", "", err
	}
	parts := strings.Split(strings.SplitN(out, endMark, 2)[0], "__spark_mid__")
	clean := func(i int) string {
		if i >= len(parts) {
			return ""
		}
		v := strings.TrimSpace(parts[i])
		if strings.Contains(strings.ToLower(v), "fail") || strings.Contains(v, "\n") || strings.Contains(strings.ToLower(v), "error") {
			return ""
		}
		return v
	}
	model = clean(0)
	if model == "" {
		model = clean(1)
	}
	if dir := clean(2); harmonyAlbumRoot.MatchString(dir) {
		albums = dir
	}
	h.mu.Lock()
	if h.albums == nil {
		h.albums = map[string]string{}
	}
	h.albums[serial] = albums
	h.mu.Unlock()
	return model, albums, nil
}

// albumRoot is where a phone's library shows as folders, "" when it does not.
func (h *HDC) albumRoot(ctx context.Context, serial string) (string, error) {
	h.mu.Lock()
	dir, ok := h.albums[serial]
	h.mu.Unlock()
	if ok {
		return dir, nil
	}
	_, dir, err := h.describe(ctx, serial)
	return dir, err
}

// Media lists a phone's screenshots and recordings, the newest first.
func (h *HDC) Media(ctx context.Context, serial string) ([]Media, error) {
	root, err := h.albumRoot(ctx, serial)
	if err != nil {
		return nil, err
	}
	if root != "" {
		return h.albumMedia(ctx, serial, root)
	}
	return h.storageMedia(ctx, serial)
}

// albumMedia lists the screenshot and recording albums.
func (h *HDC) albumMedia(ctx context.Context, serial, root string) ([]Media, error) {
	out, err := h.shell(ctx, time.Minute, serial, `for d in `+quote(root)+`/*; do [ -d "$d" ] && echo "#$d"; done 2>/dev/null`)
	if err != nil {
		return nil, err
	}
	var albums []string
	for _, line := range strings.Split(out, "\n") {
		if dir, ok := strings.CutPrefix(strings.TrimSpace(line), "#"); ok && path.Dir(dir) == root && harmonyShotAlbum.MatchString(path.Base(dir)) {
			albums = append(albums, dir)
		}
	}
	if len(albums) == 0 {
		return []Media{}, nil
	}
	var b strings.Builder
	b.WriteString("for d in")
	for _, a := range albums {
		b.WriteString(" " + quote(a))
	}
	b.WriteString(`; do for f in "$d"/*; do [ -f "$f" ] && stat -c '%Y %s %n' "$f"; done; done 2>/dev/null`)
	out, err = h.shell(ctx, time.Minute, serial, b.String())
	if err != nil {
		return nil, err
	}
	return parseAlbumMedia(out, albums), nil
}

// parseAlbumMedia reads "seconds size path" lines of files in the albums. A
// library's folders may give no time (1970): the time in the file's name, in
// Hong Kong time, is taken then.
func parseAlbumMedia(out string, albums []string) []Media {
	list := []Media{}
	for _, line := range strings.Split(out, "\n") {
		parts := strings.SplitN(strings.TrimRight(line, "\r"), " ", 3)
		if len(parts) != 3 {
			continue
		}
		secs, err1 := strconv.ParseInt(parts[0], 10, 64)
		size, err2 := strconv.ParseInt(parts[1], 10, 64)
		file := parts[2]
		if err1 != nil || err2 != nil || !inAlbums(file, albums) {
			continue
		}
		name := path.Base(file)
		at := time.Unix(secs, 0).UTC()
		if secs < 946684800 { // before 2000: the library gave none
			at = nameTime(name)
		}
		list = append(list, Media{Path: file, Name: name, Size: size, Modified: at, Kind: KindOf(name)})
	}
	newestFirst(list)
	return list
}

// inAlbums says whether a file is directly in one of the albums.
func inAlbums(file string, albums []string) bool {
	if strings.ContainsAny(file, "\x00\n\r") || strings.Contains(file, "/../") {
		return false
	}
	dir, name := path.Split(file)
	if name == "" || name == "." || name == ".." || KindOf(name) == "" {
		return false
	}
	dir = strings.TrimSuffix(dir, "/")
	for _, a := range albums {
		if dir == a {
			return true
		}
	}
	return false
}

// nameTime is the time a file's name holds (Screenshot_20261208_101530…), in
// Hong Kong time, or the zero time.
func nameTime(name string) time.Time {
	m := harmonyNameTime.FindStringSubmatch(name)
	if m == nil {
		return time.Time{}
	}
	n := make([]int, 6)
	for i := range n {
		n[i], _ = strconv.Atoi(m[i+1])
	}
	t := time.Date(n[0], time.Month(n[1]), n[2], n[3], n[4], n[5], 0, hongKong)
	if t.Month() != time.Month(n[1]) || t.Day() != n[2] || n[3] > 23 || n[4] > 59 || n[5] > 59 {
		return time.Time{}
	}
	return t.UTC()
}

// storageMedia lists the library's storage through mediatool: its folders,
// then the files of each.
func (h *HDC) storageMedia(ctx context.Context, serial string) ([]Media, error) {
	out, err := h.shell(ctx, time.Minute, serial, "mediatool ls -l "+harmonyStorage+" 2>&1")
	if err != nil {
		return nil, err
	}
	var folders []string
	for _, e := range parseLongList(out) {
		if e.dir && harmonyFolder.MatchString(e.name) {
			folders = append(folders, e.name)
		}
	}
	if len(folders) == 0 {
		return []Media{}, nil
	}
	sort.Strings(folders)
	var b strings.Builder
	b.WriteString("for d in")
	for _, f := range folders {
		b.WriteString(" " + f)
	}
	b.WriteString(`; do echo "#$d"; mediatool ls -l ` + harmonyStorage + `/$d 2>&1; done`)
	out, err = h.shell(ctx, 2*time.Minute, serial, b.String())
	if err != nil {
		return nil, err
	}
	return parseStorageMedia(out), nil
}

// longEntry is a line of `ls -l` as mediatool prints it.
type longEntry struct {
	dir  bool
	size int64
	at   time.Time // to the minute, in the phone's time (Hong Kong's)
	name string
}

// parseLongList reads `ls -l` lines: mode, links, owner, group, size, day, time, name.
func parseLongList(out string) []longEntry {
	var list []longEntry
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 8 || (fields[0][0] != 'd' && fields[0][0] != '-') {
			continue
		}
		size, err := strconv.ParseInt(fields[4], 10, 64)
		if err != nil {
			continue
		}
		at, _ := time.ParseInLocation("2006-01-02 15:04", fields[5]+" "+fields[6], hongKong)
		list = append(list, longEntry{dir: fields[0][0] == 'd', size: size, at: at, name: strings.Join(fields[7:], " ")})
	}
	return list
}

// parseStorageMedia reads what storageMedia printed: "#folder", then that
// folder's `ls -l`. The time a file came into the library is in its name
// (IMG_<seconds>_<n>); the newest harmonyNewest are kept.
func parseStorageMedia(out string) []Media {
	list := []Media{}
	folder := ""
	for _, line := range strings.Split(out, "\n") {
		if f, ok := strings.CutPrefix(strings.TrimSpace(line), "#"); ok {
			folder = f
			continue
		}
		if folder == "" {
			continue
		}
		for _, e := range parseLongList(line) {
			file := harmonyStorage + "/" + folder + "/" + e.name
			if e.dir || KindOf(e.name) == "" || !harmonyStorageFile.MatchString(file) {
				continue
			}
			at := e.at.UTC()
			if m := harmonyStorageTime.FindStringSubmatch(e.name); m != nil {
				if secs, err := strconv.ParseInt(m[1], 10, 64); err == nil {
					at = time.Unix(secs, 0).UTC()
				}
			}
			list = append(list, Media{Path: file, Name: e.name, Size: e.size, Modified: at, Kind: KindOf(e.name)})
		}
	}
	newestFirst(list)
	if len(list) > harmonyNewest {
		list = list[:harmonyNewest]
	}
	return list
}

// mediaPath says whether a file can be one Media lists: directly in a
// screenshot or recording album of the library's folders, or in its storage.
func (h *HDC) mediaPath(ctx context.Context, serial, file string) (bool, error) {
	if !ValidSerial(serial) {
		return false, ErrNoPhone
	}
	if harmonyStorageFile.MatchString(file) {
		return true, nil
	}
	root, err := h.albumRoot(ctx, serial)
	if err != nil || root == "" {
		return false, err
	}
	album := path.Dir(file)
	return path.Dir(album) == root && harmonyShotAlbum.MatchString(path.Base(album)) && inAlbums(file, []string{album}), nil
}

// Copy writes the bytes of a screenshot or recording: one of the library's
// folders is copied as it is; one of its storage is first given out by
// mediatool into the phone's own folder for Spark, and removed from there
// after.
func (h *HDC) Copy(ctx context.Context, serial, file string, to io.Writer) error {
	if ok, err := h.mediaPath(ctx, serial, file); err != nil {
		return err
	} else if !ok {
		return ErrNotMedia
	}
	if harmonyStorageFile.MatchString(file) {
		tmp := harmonyTmp + "/spark-" + strconv.FormatInt(time.Now().UnixNano(), 36) + path.Ext(file)
		if _, err := h.shell(ctx, 10*time.Minute, serial, "mediatool recv "+quote(file)+" "+quote(tmp)+" >/dev/null 2>&1"); err != nil {
			return err
		}
		defer func() { _, _ = h.shell(context.WithoutCancel(ctx), 30*time.Second, serial, "rm -f "+quote(tmp)) }()
		file = tmp
	}
	return h.receive(ctx, serial, file, to)
}

// receive copies a file of the phone through a file of this computer's,
// since hdc writes what it receives to a file.
func (h *HDC) receive(ctx context.Context, serial, file string, to io.Writer) error {
	local, err := os.CreateTemp("", "spark-hdc-*"+path.Ext(file))
	if err != nil {
		return err
	}
	name := local.Name()
	local.Close()
	defer os.Remove(name)
	if _, err := h.run(ctx, 30*time.Minute, "-t", serial, "file", "recv", file, name); err != nil {
		return err
	}
	in, err := os.Open(name)
	if err != nil {
		return err
	}
	defer in.Close()
	if info, err := in.Stat(); err == nil && info.Size() == 0 {
		return errors.New("hdc copied nothing: unlock the phone and try again")
	}
	_, err = io.Copy(to, in)
	return err
}

// Remove deletes files of the library's folders; the library follows. Those
// of its storage are removed only on the phone.
func (h *HDC) Remove(ctx context.Context, serial string, files []string) error {
	root, err := h.albumRoot(ctx, serial)
	if err != nil {
		return err
	}
	if root == "" {
		return ErrCannotRemove
	}
	for _, f := range files {
		if harmonyStorageFile.MatchString(f) {
			return ErrCannotRemove
		}
		if ok, err := h.mediaPath(ctx, serial, f); err != nil {
			return err
		} else if !ok {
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
		if _, err := h.shell(ctx, 2*time.Minute, serial, "rm -f"+words.String()); err != nil {
			return err
		}
		files = files[n:]
	}
	return nil
}

// Screenshot writes a PNG of what the phone shows now: snapshot_display
// makes a JPEG, which is turned into a PNG here; uitest's screenCap, slower,
// when the phone has no snapshot_display.
func (h *HDC) Screenshot(ctx context.Context, serial string, to io.Writer) error {
	stamp := strconv.FormatInt(time.Now().UnixNano(), 36)
	jpg := harmonyTmp + "/spark-shot-" + stamp + ".jpeg"
	out, err := h.shell(ctx, time.Minute, serial, "snapshot_display -f "+quote(jpg)+" 2>&1")
	// Whatever it said, it may have written the file: it goes.
	defer func() { _, _ = h.shell(context.WithoutCancel(ctx), 30*time.Second, serial, "rm -f "+quote(jpg)) }()
	lower := strings.ToLower(out)
	if err == nil && !strings.Contains(lower, "fail") && !strings.Contains(lower, "error") && !strings.Contains(lower, "not found") {
		var buf bytes.Buffer
		if err := h.receive(ctx, serial, jpg, &buf); err != nil {
			return err
		}
		picture, err := jpeg.Decode(&buf)
		if err != nil {
			return errors.New("the phone did not send a picture: unlock it and try again")
		}
		return png.Encode(to, picture)
	}
	pic := harmonyTmp + "/spark-shot-" + stamp + ".png"
	if _, err := h.shell(ctx, time.Minute, serial, "uitest screenCap -p "+quote(pic)+" >/dev/null 2>&1"); err != nil {
		return err
	}
	defer func() { _, _ = h.shell(context.WithoutCancel(ctx), 30*time.Second, serial, "rm -f "+quote(pic)) }()
	return h.receive(ctx, serial, pic, to)
}
