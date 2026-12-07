package apps

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestTheHelperGoesFirstIntoAPage(t *testing.T) {
	const tag = `<script src="H"></script>`
	for _, c := range []struct{ name, page, want string }{
		{"a head", "<!doctype html><html><head><title>x</title></head></html>", "<!doctype html><html><head>" + tag + "<title>x</title></head></html>"},
		{"a head with attributes", `<HTML><Head lang="en"><script src="a.js"></script>`, `<HTML><Head lang="en">` + tag + `<script src="a.js"></script>`},
		{"a header is no head", "<html lang=en><header>h</header><head></head>", "<html lang=en><header>h</header><head>" + tag + "</head>"},
		{"a header and no head", "<html><body><header>h</header>", "<html>" + tag + "<body><header>h</header>"},
		{"a doctype alone", "<!DOCTYPE html>\n<p>hi</p>", "<!DOCTYPE html>" + tag + "\n<p>hi</p>"},
		{"a byte-order mark first", "\ufeff  <!doctype html><p>hi</p>", "\ufeff  <!doctype html>" + tag + "<p>hi</p>"},
		{"no tags", "<p>hi</p>", tag + "<p>hi</p>"},
		{"nothing", "", tag},
	} {
		if got := string(withHelper([]byte(c.page), "H")); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
	// What would be read as HTML is written as text.
	if got := string(withHelper([]byte("<head>"), `x"><b>`)); got != `<head><script src="x&#34;&gt;&lt;b&gt;"></script>` {
		t.Fatalf("escaped: %q", got)
	}
}

func TestOnlyAnAppBeingTriedGetsTheHelper(t *testing.T) {
	server := newServer(t)
	files, _ := Open(zipOf(t, map[string]string{"index.html": "<html><head></head><p>hi</p></html>", "app.js": "<head>", "notes.txt": "<head>"}))
	plain := server.Open("app-1", "Hello", "Alice", files, "index.html", nil)
	tried := server.OpenDev("dev-1", "Hello", "Alice", files, "index.html", nil)

	if _, body := get(t, server.URL(plain), nil); strings.Contains(body, "dev.js") {
		t.Fatalf("a published app got the helper: %s", body)
	}
	if resp, _ := get(t, server.FramePrefix()+plain.ID+"/_spark/dev.js", nil); resp.StatusCode != 404 {
		t.Fatalf("the helper was served to a published app: %d", resp.StatusCode)
	}

	want := `<html><head><script src="` + server.FramePrefix() + tried.ID + `/_spark/dev.js"></script></head>`
	if resp, body := get(t, server.URL(tried), nil); resp.StatusCode != 200 || !strings.HasPrefix(body, want) {
		t.Fatalf("the tried page: %d %s", resp.StatusCode, body)
	}
	for _, name := range []string{"app.js", "notes.txt"} {
		if _, body := get(t, server.FramePrefix()+tried.ID+"/"+name, nil); body != "<head>" {
			t.Fatalf("%s was changed: %q", name, body)
		}
	}
	resp, body := get(t, server.FramePrefix()+tried.ID+"/_spark/dev.js", nil)
	if resp.StatusCode != 200 || !strings.Contains(body, "sparkDev") || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/javascript") {
		t.Fatalf("the helper: %d %v", resp.StatusCode, resp.Header)
	}
}

// makeLink makes at a link to target: a junction on Windows, which needs no
// right of its own, a symbolic link elsewhere.
func makeLink(t *testing.T, target, at string, dir bool) bool {
	t.Helper()
	if runtime.GOOS == "windows" {
		if !dir {
			return os.Symlink(target, at) == nil
		}
		return exec.Command("cmd", "/c", "mklink", "/J", at, target).Run() == nil
	}
	if err := os.Symlink(target, at); err != nil {
		t.Fatal(err)
	}
	return true
}

func TestAFolderIsReadAsPublishingWouldSendIt(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) {
		t.Helper()
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("index.html", "one")
	write("js/app.js", "code")
	write(".env", "SECRET=1")
	write(".git/config", "x")
	write("js/.hidden.js", "x")
	files := FolderFS(dir)

	if data, err := fs.ReadFile(files, "index.html"); err != nil || string(data) != "one" {
		t.Fatalf("index.html: %q %v", data, err)
	}
	write("index.html", "two")
	if data, _ := fs.ReadFile(files, "index.html"); string(data) != "two" {
		t.Fatal("a change on disk was not read")
	}
	if f, err := files.Open("js/app.js"); err != nil {
		t.Fatal(err)
	} else {
		f.Close()
	}
	if entries, err := fs.ReadDir(files, "."); err != nil || len(entries) == 0 {
		t.Fatalf("the folder: %v %v", entries, err)
	}
	for _, name := range []string{".env", ".git/config", "js/.hidden.js", "../x", "/abs", "js/../index.html"} {
		if _, err := fs.ReadFile(files, name); err == nil {
			t.Errorf("%s was read", name)
		}
		if _, err := files.Open(name); err == nil {
			t.Errorf("%s was opened", name)
		}
	}

	// Links, out of the folder or inside it, are not followed.
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	made := 0
	if makeLink(t, outside, filepath.Join(dir, "out"), true) {
		made++
		if data, err := fs.ReadFile(files, "out/secret.txt"); err == nil {
			t.Errorf("read through a link out of the folder: %q", data)
		}
	}
	if makeLink(t, filepath.Join(dir, "js"), filepath.Join(dir, "in"), true) {
		made++
		if _, err := fs.ReadFile(files, "in/app.js"); err == nil {
			t.Error("read through a link inside the folder")
		}
	}
	if makeLink(t, filepath.Join(outside, "secret.txt"), filepath.Join(dir, "secret.txt"), false) {
		made++
		if _, err := fs.ReadFile(files, "secret.txt"); err == nil {
			t.Error("read through a file link")
		}
	}
	if made == 0 {
		t.Skip("no link could be made here")
	}

	// A folder that is gone answers as one.
	gone := FolderFS(filepath.Join(dir, "nothing"))
	if _, err := fs.ReadFile(gone, "index.html"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a folder that is gone: %v", err)
	}
}
