package desktop

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"engineering-flow-platform-spark/internal/clipboard"
	"engineering-flow-platform-spark/internal/platform"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// What the member takes out of a conversation to this computer, from the
// panel beside it and from a picture shown: a copy of a file of the project
// folder saved where they say, the file itself or its path on the clipboard,
// and what the page drew (a diagram, a page or a picture of a reply) saved as
// a file. Text and pictures the page puts on the clipboard itself, and hands
// to Go only where its engine does not let it.

// maxTaken is the most the page hands over to be saved. A file of the project
// folder is never handed over: it is copied here, whatever its size.
const maxTaken = 64 << 20

// takenKinds are the files the page may hand over to be saved: what it draws
// and what a reply wrote out, never a program or a script.
var takenKinds = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".bmp": true, ".svg": true,
	".html": true, ".md": true, ".txt": true, ".csv": true, ".mmd": true,
}

// savedIn is the folder of the last file saved in this run: the next dialog
// starts there. The first one starts in the Downloads folder.
var savedIn struct {
	sync.Mutex
	folder string
}

// saveWhere asks the member where to save a file, with name as the
// suggestion; "" when they cancel. A test answers in its place.
var saveWhere = askWhere

// copyFiles and copyPicture put files and a picture on the clipboard. A test
// takes their place: the clipboard is the member's.
var (
	copyFiles   = clipboard.CopyFiles
	copyPicture = clipboard.CopyPNG
)

func askWhere(ctx context.Context, name string) (string, error) {
	if folder := smokeSave(); folder != "" {
		return filepath.Join(folder, name), nil
	}
	savedIn.Lock()
	folder := savedIn.folder
	savedIn.Unlock()
	if folder == "" {
		folder = downloadsFolder()
	}
	opts := runtime.SaveDialogOptions{DefaultFilename: name}
	if st, err := os.Stat(folder); err == nil && st.IsDir() {
		opts.DefaultDirectory = folder
	}
	// On Windows the dialog adds the extension of the kind picked to a name typed without one.
	if ext := filepath.Ext(name); ext != "" && platform.IsWindows(platform.Name()) {
		opts.Filters = []runtime.FileFilter{
			{DisplayName: strings.ToUpper(ext[1:]) + " (*" + ext + ")", Pattern: "*" + ext},
			{DisplayName: "*.*", Pattern: "*.*"},
		}
	}
	to, err := runtime.SaveFileDialog(ctx, opts)
	if err != nil || to == "" {
		return "", err
	}
	savedIn.Lock()
	savedIn.folder = filepath.Dir(to)
	savedIn.Unlock()
	return to, nil
}

// takenFile is a file of the project folder the member takes: where it is on
// this computer, and what it is.
func (a *App) takenFile(agent, guest string) (string, os.FileInfo, error) {
	full, st, err := a.previewTarget(agent, guest)
	if err != nil {
		return "", nil, err
	}
	if !st.Mode().IsRegular() {
		return "", nil, errors.New("that is a folder: show it in the file manager and take it from there")
	}
	return full, st, nil
}

// SaveFileCopy asks where to save a copy of a file of the project folder and
// copies it there. It returns where the copy is, "" when the member cancelled.
func (a *App) SaveFileCopy(agent, guest string) (string, error) {
	full, _, err := a.takenFile(agent, guest)
	if err != nil {
		return "", err
	}
	return saveCopy(a.ctx, full)
}

// saveCopy asks, in the window ctx is of, where to save a copy of a file of
// this computer, and copies it there.
func saveCopy(ctx context.Context, full string) (string, error) {
	in, err := os.Open(full)
	if err != nil {
		return "", err
	}
	defer in.Close()
	st, err := in.Stat()
	if err != nil {
		return "", err
	}
	if !st.Mode().IsRegular() {
		return "", errors.New("that is a folder: show it in the file manager and take it from there")
	}
	to, err := saveWhere(ctx, safeName(filepath.Base(full)))
	if err != nil || to == "" {
		return "", err
	}
	// Onto itself there is nothing to save, and Windows would not let the copy take its place.
	if there, err := os.Stat(to); err == nil && os.SameFile(st, there) {
		return "", errors.New("that is the file itself: pick another folder or another name")
	}
	if err := writeFile(to, in, st.ModTime()); err != nil {
		return "", err
	}
	return to, nil
}

// SaveData asks where to save what the page made (a picture it drew, a page
// or a picture a reply wrote out), given in base64, and writes it there. It
// returns where the file is, "" when the member cancelled.
func (a *App) SaveData(name, data string) (string, error) {
	return saveData(a.ctx, name, data)
}

func saveData(ctx context.Context, name, data string) (string, error) {
	name = safeName(name)
	if ext := strings.ToLower(filepath.Ext(name)); !takenKinds[ext] {
		return "", fmt.Errorf("Spark does not save a %q file from the page", ext)
	}
	if len(data) > base64.StdEncoding.EncodedLen(maxTaken) {
		return "", fmt.Errorf("that is larger than %d MB", maxTaken>>20)
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return "", errors.New("what was to be saved did not arrive whole")
	}
	to, err := saveWhere(ctx, name)
	if err != nil || to == "" {
		return "", err
	}
	if err := writeFile(to, bytes.NewReader(raw), time.Time{}); err != nil {
		return "", err
	}
	return to, nil
}

// writeFile writes a file whole: beside where it goes first, then under its
// name, so that a copy that fails halfway leaves what was there. written is
// when the content was written, kept as the file's own time; zero for now.
func writeFile(to string, from io.Reader, written time.Time) error {
	if there, err := os.Stat(to); err == nil && there.IsDir() {
		return fmt.Errorf("%s is a folder", to)
	}
	tmp, err := os.CreateTemp(filepath.Dir(to), ".spark-save-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // nothing is left under this name once the file has its own
	if _, err := io.Copy(tmp, from); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	_ = os.Chmod(tmp.Name(), 0o644)
	if !written.IsZero() {
		_ = os.Chtimes(tmp.Name(), time.Now(), written)
	}
	return os.Rename(tmp.Name(), to)
}

// safeName is a file's name as the save dialog suggests it: the name alone,
// without what no system allows in one.
func safeName(name string) string {
	name = path.Base(strings.ReplaceAll(name, `\`, "/"))
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return -1
		}
		return r
	}, name)
	if runes := []rune(name); len(runes) > 120 {
		// What follows the last dot of a long name is kept when it is an
		// extension, and cut with the rest when it is most of the name.
		ext := []rune(filepath.Ext(name))
		if len(ext) > 16 {
			ext = nil
		}
		name = string(runes[:120-len(ext)]) + string(ext)
	}
	name = strings.TrimRight(strings.TrimLeft(name, " "), " .") // Windows takes no name that ends in a dot or a space
	if name == "" {
		return "file"
	}
	return name
}

// CopyFile puts a file of the project folder on the clipboard, as the file
// manager copies one: a paste into a folder, a mail or a chat puts a copy of
// it there.
func (a *App) CopyFile(agent, guest string) error {
	full, _, err := a.takenFile(agent, guest)
	if err != nil {
		return err
	}
	return copyFiles([]string{full})
}

// CopyText puts text on the clipboard. The page does so itself where its
// engine lets it; this is for where it does not.
func (a *App) CopyText(text string) error {
	if len(text) > maxTaken {
		return fmt.Errorf("the text is larger than %d MB: save a copy instead", maxTaken>>20)
	}
	if a.ctx == nil {
		return errors.New("the window is not there yet")
	}
	return runtime.ClipboardSetText(a.ctx, text)
}

// CopyPicture puts a PNG picture the page drew, given in base64, on the
// clipboard. The page does so itself where its engine lets it; this is for
// where it does not.
func (a *App) CopyPicture(data string) error {
	if len(data) > base64.StdEncoding.EncodedLen(maxTaken) {
		return fmt.Errorf("the picture is larger than %d MB: save a copy instead", maxTaken>>20)
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return errors.New("the picture did not arrive whole")
	}
	return copyPicture(raw)
}

// LocalPath is where a file or a folder of the project folder is on this
// computer, for the member to paste into another program.
func (a *App) LocalPath(agent, guest string) (string, error) {
	full, _, err := a.previewTarget(agent, guest)
	return full, err
}

// PictureData returns a picture of the project folder as a data: address, an
// SVG picture too. The page draws it onto a canvas to put it on the clipboard
// as a PNG; it never puts the markup into the page.
func (a *App) PictureData(agent, guest string) (string, error) {
	full, st, err := a.takenFile(agent, guest)
	if err != nil {
		return "", err
	}
	if st.Size() > maxImage {
		return "", fmt.Errorf("the picture is larger than %d MB: save a copy instead", maxImage>>20)
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return "", err
	}
	kind := imageType(data)
	if kind == "" {
		switch sniffed := http.DetectContentType(data); {
		case strings.EqualFold(filepath.Ext(full), ".svg") && bytes.Contains(data, []byte("<svg")):
			kind = "image/svg+xml"
		case sniffed == "image/x-icon" || sniffed == "image/vnd.microsoft.icon":
			kind = sniffed
		}
	}
	if kind == "" {
		return "", errors.New("that is not a picture that can be copied")
	}
	return "data:" + kind + ";base64," + base64.StdEncoding.EncodeToString(data), nil
}
