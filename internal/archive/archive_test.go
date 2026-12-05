package archive

import (
	"archive/zip"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
)

type entry struct {
	name string
	mode fs.FileMode
	data string
}

func pack(t *testing.T, entries ...entry) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "packed.zip")
	out, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	w := zip.NewWriter(out)
	for _, e := range entries {
		header := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		header.SetMode(e.mode)
		f, err := w.CreateHeader(header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(e.data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	return file
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestUnzipWritesTheFilesAndKeepsWhatMayBeRun(t *testing.T) {
	file := pack(t,
		entry{"aws/", fs.ModeDir | 0o755, ""},
		entry{"aws/aws", 0o755, "\xcf\xfa\xed\xfe program"},
		entry{"aws/lib/data.txt", 0o644, "data"},
		entry{"aws/skipped.txt", 0o644, "no"},
	)
	dir := t.TempDir()
	written, err := Unzip(file, dir, Limits{Entries: 10, Bytes: 1 << 20}, func(name string) bool { return name == "aws/skipped.txt" })
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(written)
	if strings.Join(written, " ") != "aws/aws aws/lib/data.txt" {
		t.Fatalf("written: %v", written)
	}
	if read(t, filepath.Join(dir, "aws", "lib", "data.txt")) != "data" {
		t.Error("the file's bytes are not the archive's")
	}
	if _, err := os.Stat(filepath.Join(dir, "aws", "skipped.txt")); err == nil {
		t.Error("an entry that was to be left out was unpacked")
	}
	if runtime.GOOS != "windows" {
		program, _ := os.Stat(filepath.Join(dir, "aws", "aws"))
		data, _ := os.Stat(filepath.Join(dir, "aws", "lib", "data.txt"))
		if program.Mode().Perm() != 0o755 || data.Mode().Perm() != 0o644 {
			t.Errorf("the program is %v and the data %v", program.Mode().Perm(), data.Mode().Perm())
		}
	}
}

func TestUnzipWritesNothingOutsideItsFolder(t *testing.T) {
	for _, name := range []string{"../escaped.txt", "a/../../escaped.txt", "/escaped.txt", "c:escaped.txt"} {
		dir := filepath.Join(t.TempDir(), "into")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		_, err := Unzip(pack(t, entry{name, 0o644, "x"}), dir, Limits{}, nil)
		if err == nil || !strings.Contains(err.Error(), "outside its own folder") {
			t.Errorf("%q: %v", name, err)
		}
		if found, _ := filepath.Glob(filepath.Join(filepath.Dir(dir), "escaped.txt")); len(found) > 0 {
			t.Errorf("%q was written outside the folder", name)
		}
	}
}

func TestUnzipKeepsToItsLimits(t *testing.T) {
	file := pack(t, entry{"a", 0o644, strings.Repeat("a", 600)}, entry{"b", 0o644, strings.Repeat("b", 600)})
	if _, err := Unzip(file, t.TempDir(), Limits{Entries: 1}, nil); err == nil || !strings.Contains(err.Error(), "too many files") {
		t.Errorf("more entries than allowed: %v", err)
	}
	if _, err := Unzip(file, t.TempDir(), Limits{Bytes: 1000}, nil); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Errorf("more bytes than allowed: %v", err)
	}
	if _, err := Unzip(filepath.Join(t.TempDir(), "missing.zip"), t.TempDir(), Limits{}, nil); err == nil {
		t.Error("a file that is not there was unpacked")
	}
}

// links says whether this system lets the test make a link; Windows asks for
// a privilege most accounts lack.
func links(t *testing.T) bool {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "to"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	return os.Symlink("to", filepath.Join(dir, "from")) == nil
}

func TestUnzipKeepsLinksInsideTheFolderAndRefusesTheOthers(t *testing.T) {
	if runtime.GOOS == "windows" {
		// An archive for Windows holds no link, and one that does is unpacked without it.
		dir := t.TempDir()
		file := pack(t, entry{"lib/real", 0o644, "real"}, entry{"lib/link", fs.ModeSymlink | 0o777, "real"})
		if _, err := Unzip(file, dir, Limits{}, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Lstat(filepath.Join(dir, "lib", "link")); err == nil {
			t.Error("a link was made on Windows")
		}
		return
	}
	dir := t.TempDir()
	file := pack(t,
		entry{"app/Versions/A/lib", 0o644, "the library"},
		entry{"app/Versions/Current", fs.ModeSymlink | 0o777, "A"},
		entry{"app/lib", fs.ModeSymlink | 0o777, "Versions/Current/lib"},
	)
	if _, err := Unzip(file, dir, Limits{}, nil); err != nil {
		t.Fatal(err)
	}
	if read(t, filepath.Join(dir, "app", "lib")) != "the library" {
		t.Error("the link does not lead to the file")
	}
	keep := entry{"app/x/y/keep", 0o644, "x"}
	up := entry{"app/x/y/d", fs.ModeSymlink | 0o777, "../../.."} // the folder itself: allowed
	for _, bad := range []entry{
		{"out", fs.ModeSymlink | 0o777, "../../etc/passwd"},
		{"app/out", fs.ModeSymlink | 0o777, "../.."},
		{"abs", fs.ModeSymlink | 0o777, "/etc/passwd"},
		// In the folder as it is written, but through the link d it ends above it.
		{"app/x/y/chain", fs.ModeSymlink | 0o777, "d/../.."},
	} {
		_, err := Unzip(pack(t, keep, up, bad), t.TempDir(), Limits{}, nil)
		if err == nil || !strings.Contains(err.Error(), "leads out of its own folder") {
			t.Errorf("%s -> %s: %v", bad.name, bad.data, err)
		}
	}
}

func TestZipFolderPacksAnAppThatUnzipGivesBack(t *testing.T) {
	root := t.TempDir()
	app := filepath.Join(root, "EFP Desktop.app")
	files := map[string]string{
		"Contents/Info.plist":              "<plist/>",
		"Contents/MacOS/efp-desktop":       "\xcf\xfa\xed\xfe the program",
		"Contents/Resources/iconfile.icns": "icns",
		"Contents/Resources/run.sh":        "#!/bin/sh\n",
	}
	for name, data := range files {
		path := filepath.Join(app, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	linked := links(t)
	if linked {
		if err := os.Symlink("MacOS/efp-desktop", filepath.Join(app, "Contents", "program")); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(root, "app.zip")
	if err := ZipFolder(app, file); err != nil {
		t.Fatal(err)
	}

	reader, err := zip.OpenReader(file)
	if err != nil {
		t.Fatal(err)
	}
	modes := map[string]fs.FileMode{}
	for _, f := range reader.File {
		modes[f.Name] = f.Mode()
	}
	reader.Close()
	if modes["EFP Desktop.app/Contents/MacOS/efp-desktop"].Perm() != 0o755 || modes["EFP Desktop.app/Contents/Resources/run.sh"].Perm() != 0o755 {
		t.Errorf("a program is not recorded as one that may be run: %v", modes)
	}
	if modes["EFP Desktop.app/Contents/Info.plist"].Perm() != 0o644 || !modes["EFP Desktop.app/Contents/"].IsDir() {
		t.Errorf("modes: %v", modes)
	}

	into := t.TempDir()
	if _, err := Unzip(file, into, Limits{}, nil); err != nil {
		t.Fatal(err)
	}
	for name, data := range files {
		if read(t, filepath.Join(into, "EFP Desktop.app", filepath.FromSlash(name))) != data {
			t.Errorf("%s came back changed", name)
		}
	}
	if linked && runtime.GOOS != "windows" {
		if to, err := os.Readlink(filepath.Join(into, "EFP Desktop.app", "Contents", "program")); err != nil || to != "MacOS/efp-desktop" {
			t.Errorf("the link came back as %q: %v", to, err)
		}
	}
}

func TestZipFolderRefusesALinkThatLeadsOut(t *testing.T) {
	if !links(t) {
		t.Skip("this account may not make links")
	}
	root := t.TempDir()
	app := filepath.Join(root, "X.app")
	if err := os.MkdirAll(app, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "outside"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../outside", filepath.Join(app, "link")); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "x.zip")
	if err := ZipFolder(app, file); err == nil || !strings.Contains(err.Error(), "leads out of") {
		t.Errorf("a link out of the folder was packed: %v", err)
	}
	if _, err := os.Stat(file); err == nil {
		t.Error("the archive that could not be made was left behind")
	}
}
