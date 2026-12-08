package devices

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"strings"
	"testing"
	"time"
)

// With fakeHDCEnv set the test binary answers as hdc does: "H1" is a phone
// whose library shows as folders (API 21 and on), "H2" an older one reached
// through mediatool, "H3" one that has not allowed this computer.
const fakeHDCEnv = "DEVICES_TEST_HDC"

const fakeAlbums = "/mnt/data/100/media_fuse/Photo"

func fakeHDC(args []string) int {
	if log := os.Getenv(fakeHDCEnv + "_LOG"); log != "" {
		f, _ := os.OpenFile(log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		fmt.Fprintln(f, strings.Join(args, " | "))
		f.Close()
	}
	if len(args) == 1 && args[0] == "start" {
		return 0
	}
	if strings.Join(args, " ") == "list targets -v" {
		fmt.Print("H1\t\tUSB\tConnected\tlocalhost\thdc\r\nH2\t\tUSB\tConnected\tlocalhost\thdc\nH3\t\tUSB\tUnauthorized\tlocalhost\thdc\n")
		return 0
	}
	if len(args) < 3 || args[0] != "-t" {
		fmt.Println("[Fail]usage")
		return 0
	}
	switch args[1] {
	case "H1", "H2":
	case "H3":
		fmt.Println("[Fail]ExecuteCommand: device Unauthorized")
		return 0
	default:
		fmt.Println("[Fail][E001005] Device not found or connected")
		return 0
	}
	phone := args[1]
	if args[2] == "file" && len(args) == 6 && args[3] == "recv" {
		data := []byte("bytes of " + args[4])
		if strings.HasSuffix(args[4], ".jpeg") {
			var buf bytes.Buffer
			_ = jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 4, 4)), nil)
			data = buf.Bytes()
		}
		_ = os.WriteFile(args[5], data, 0o600)
		fmt.Printf("FileTransfer finish, Size:%d, File count = 1, time:1ms rate:1kB/s\n", len(data))
		return 0
	}
	if args[2] != "shell" || len(args) != 4 {
		fmt.Println("[Fail]what?")
		return 0
	}
	script := args[3]
	switch {
	case strings.Contains(script, "param get const.product.name"):
		if phone == "H1" {
			fmt.Print("HUAWEI Mate 70\n__spark_mid__\nPLR-AL00\n__spark_mid__\n" + fakeAlbums + "\n")
		} else {
			fmt.Print("\n__spark_mid__\nALN-AL00\n__spark_mid__\n")
		}
	case strings.Contains(script, "/*; do [ -d"):
		fmt.Print("#" + fakeAlbums + "/Camera\n#" + fakeAlbums + "/Screenshots\n#" + fakeAlbums + "/屏幕录制\n")
	case strings.Contains(script, "stat -c"):
		fmt.Print("0 2048 " + fakeAlbums + "/Screenshots/Screenshot_20261208_101530.png\r\n" +
			"1765160000 4096 " + fakeAlbums + "/屏幕录制/rec 1.mp4\n" +
			"1765160000 5 " + fakeAlbums + "/Camera/IMG_1.jpg\n")
	case strings.HasPrefix(script, "mediatool ls -l /storage/media/local/files/Photo 2>&1"):
		fmt.Print("drwxrwx--x 2 user_data_rw user_data_rw 3440 2025-05-29 05:45 16\ndrwxrwx--x 2 user_data_rw user_data_rw 0 2025-05-29 05:45 1\n")
	case strings.HasPrefix(script, "for d in 1 16;"):
		fmt.Print("#1\n-rw-rw---- 1 user_data_rw user_data_rw 6107 2025-05-28 20:34 IMG_1748435794_000.jpg\n" +
			"#16\n-rw-rw---- 1 user_data_rw user_data_rw 13078 2025-05-29 02:41 IMG_1748457806_080.jpeg\n" +
			"-rw-rw---- 1 user_data_rw user_data_rw 99 2025-05-29 02:41 notes.txt\n")
	case strings.HasPrefix(script, "mediatool recv"), strings.HasPrefix(script, "rm -f"):
	case strings.HasPrefix(script, "snapshot_display"):
		fmt.Print("success: snapshot display 0, write to /data/local/tmp/x.jpeg as jpeg\n")
	default:
		fmt.Println("sh: what?")
		return 0
	}
	fmt.Println(endMark)
	return 0
}

func fakeH(t *testing.T) (*HDC, string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	log := t.TempDir() + "/hdc.log"
	t.Setenv(fakeHDCEnv, "1")
	t.Setenv(fakeHDCEnv+"_LOG", log)
	return &HDC{Path: self}, log
}

func TestHarmonyPhones(t *testing.T) {
	h, _ := fakeH(t)
	phones, err := h.Phones(context.Background())
	if err != nil || len(phones) != 3 {
		t.Fatalf("%+v %v", phones, err)
	}
	want := []Phone{
		{Serial: "H1", Model: "HUAWEI Mate 70", State: "device", Platform: Harmony, CanScreenshot: true, CanRemove: true},
		{Serial: "H2", Model: "ALN-AL00", State: "device", Platform: Harmony, CanScreenshot: true},
		{Serial: "H3", Model: "H3", State: "unauthorized", Platform: Harmony, CanScreenshot: true},
	}
	for i := range want {
		if phones[i] != want[i] {
			t.Errorf("phone %d: %+v, want %+v", i, phones[i], want[i])
		}
	}
}

func TestHarmonyAlbums(t *testing.T) {
	h, log := fakeH(t)
	ctx := context.Background()
	list, err := h.Media(ctx, "H1")
	if err != nil || len(list) != 2 {
		t.Fatalf("%+v %v", list, err)
	}
	// The screenshot's time is its name's, in Hong Kong time (the library gave none).
	shot := list[0]
	if shot.Name != "Screenshot_20261208_101530.png" || !shot.Modified.Equal(time.Date(2026, 12, 8, 2, 15, 30, 0, time.UTC)) || shot.Size != 2048 || shot.Kind != "picture" {
		t.Errorf("screenshot: %+v", shot)
	}
	if list[1].Name != "rec 1.mp4" || list[1].Kind != "video" || list[1].Modified.Unix() != 1765160000 {
		t.Errorf("recording: %+v", list[1])
	}
	var buf bytes.Buffer
	if err := h.Copy(ctx, "H1", shot.Path, &buf); err != nil || buf.String() != "bytes of "+shot.Path {
		t.Fatalf("copy: %q %v", buf.String(), err)
	}
	if err := h.Copy(ctx, "H1", fakeAlbums+"/Camera/IMG_1.jpg", &buf); !errors.Is(err, ErrNotMedia) {
		t.Fatalf("a camera picture was copied: %v", err)
	}
	if err := h.Copy(ctx, "H1", fakeAlbums+"/Screenshots/../Camera/IMG_1.jpg", &buf); !errors.Is(err, ErrNotMedia) {
		t.Fatalf("a way out of the albums was copied: %v", err)
	}
	if err := h.Remove(ctx, "H1", []string{shot.Path, list[1].Path}); err != nil {
		t.Fatal(err)
	}
	logged, _ := os.ReadFile(log)
	if !strings.Contains(string(logged), "rm -f '"+shot.Path+"' '"+list[1].Path+"'") {
		t.Errorf("remove ran:\n%s", logged)
	}
	if err := h.Remove(ctx, "H1", []string{fakeAlbums + "/Camera/IMG_1.jpg"}); !errors.Is(err, ErrNotMedia) {
		t.Fatalf("a camera picture was removed: %v", err)
	}
	if _, err := h.Media(ctx, "H3"); err == nil || !strings.Contains(err.Error(), "allowed this computer") {
		t.Fatalf("unauthorized: %v", err)
	}
	if _, err := h.Media(ctx, "H9"); !errors.Is(err, ErrNoPhone) {
		t.Fatalf("gone: %v", err)
	}
}

func TestHarmonyStorage(t *testing.T) {
	h, log := fakeH(t)
	ctx := context.Background()
	list, err := h.Media(ctx, "H2")
	if err != nil || len(list) != 2 {
		t.Fatalf("%+v %v", list, err)
	}
	newest := list[0]
	if newest.Path != harmonyStorage+"/16/IMG_1748457806_080.jpeg" || newest.Modified.Unix() != 1748457806 || newest.Size != 13078 {
		t.Errorf("newest: %+v", newest)
	}
	var buf bytes.Buffer
	if err := h.Copy(ctx, "H2", list[1].Path, &buf); err != nil || !strings.HasPrefix(buf.String(), "bytes of /data/local/tmp/spark-") {
		t.Fatalf("copy: %q %v", buf.String(), err)
	}
	logged, _ := os.ReadFile(log)
	for _, want := range []string{"mediatool recv '" + list[1].Path + "' '/data/local/tmp/spark-", "rm -f '/data/local/tmp/spark-"} {
		if !strings.Contains(string(logged), want) {
			t.Errorf("no %q in:\n%s", want, logged)
		}
	}
	if err := h.Remove(ctx, "H2", []string{newest.Path}); !errors.Is(err, ErrCannotRemove) {
		t.Fatalf("removed from the storage: %v", err)
	}
	buf.Reset()
	if err := h.Screenshot(ctx, "H2", &buf); err != nil || !strings.HasPrefix(buf.String(), "\x89PNG") {
		t.Fatalf("screenshot: %d bytes %v", buf.Len(), err)
	}
}

func TestNameTime(t *testing.T) {
	for name, want := range map[string]string{
		"Screenshot_20261208_101530.png":                 "2026-12-08T02:15:30Z",
		"Screenshot_2026-12-08-10-15-30-123_com.app.jpg": "2026-12-08T02:15:30Z",
		"SVID_20261208_235959_1.mp4":                     "2026-12-08T15:59:59Z",
		"Screenshot_20261332_101530.png":                 "0001-01-01T00:00:00Z",
		"rec.mp4":                                        "0001-01-01T00:00:00Z",
	} {
		if got := nameTime(name).Format(time.RFC3339); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
}
