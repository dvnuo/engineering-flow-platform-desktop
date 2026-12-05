package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func pngBytes(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestHostPathStaysInTheProjectFolder(t *testing.T) {
	root := t.TempDir()
	cases := map[string]string{
		"/workspace/uploads/a.png":       filepath.Join(root, "uploads", "a.png"),
		"/workspace/out/../b.png":        filepath.Join(root, "b.png"),
		"/workspace/../secret.png":       "",
		"/workspace/uploads/../../x.png": "",
		"/workspace/":                    "",
		"/etc/passwd":                    "",
		"uploads/a.png":                  "",
		"":                               "",
	}
	for guest, want := range cases {
		if got := hostPath(root, guest); got != want {
			t.Errorf("hostPath(%q) = %q, want %q", guest, got, want)
		}
	}
}

func TestReadImageShowsOnlyRasterPictures(t *testing.T) {
	root := t.TempDir()
	uploads := filepath.Join(root, "uploads")
	if err := os.MkdirAll(uploads, 0o755); err != nil {
		t.Fatal(err)
	}
	picture := pngBytes(t)
	write := func(name string, data []byte) {
		if err := os.WriteFile(filepath.Join(uploads, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("shot.png", picture)
	// The name does not decide: what the content is does.
	write("shot.jpg", picture)
	write("drawing.png", []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`))
	write("notes.png", []byte("just some text"))

	data, kind, err := readImage(root, "/workspace/uploads/shot.png")
	if err != nil || kind != "image/png" || !bytes.Equal(data, picture) {
		t.Fatalf("shot.png: %q %v", kind, err)
	}
	if _, kind, err := readImage(root, "/workspace/uploads/shot.jpg"); err != nil || kind != "image/png" {
		t.Fatalf("shot.jpg: %q %v", kind, err)
	}
	for _, guest := range []string{
		"/workspace/uploads/drawing.png", "/workspace/uploads/notes.png", "/workspace/uploads/missing.png",
		"/workspace/uploads", "/workspace/../outside.png",
	} {
		if _, _, err := readImage(root, guest); err == nil {
			t.Errorf("%s was read as a picture", guest)
		}
	}
}

func TestReadImageRefusesALargePicture(t *testing.T) {
	root := t.TempDir()
	big := append(pngBytes(t), make([]byte, maxImage)...)
	if err := os.WriteFile(filepath.Join(root, "big.png"), big, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := readImage(root, "/workspace/big.png"); err == nil {
		t.Fatal("a picture over the limit was read")
	}
}
