package hosttools

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"engineering-flow-platform-desktop/internal/archive"
	"engineering-flow-platform-desktop/internal/platform"
)

// Tool is one program the Portal offers for download.
type Tool struct {
	Name   string `json:"name"`
	About  string `json:"about"`  // one line for the agent
	Hidden bool   `json:"hidden"` // a helper of another tool: the agent does not get it as a command
	Config bool   `json:"config"` // reads the connector's settings and credentials
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	// Archive is empty for a file that is the program itself, "zip" for an
	// archive that holds it among other files.
	Archive string `json:"archive"`
	Entry   string `json:"entry"` // the program inside an archive; empty to look for the tool's own name (program)
	URL     string `json:"url"`   // where to fetch it, on the Portal
}

// Downloads that would not be a tool: a wrong address or a broken manifest
// must not fill the disk.
const (
	maxDownload = 1 << 30 // one tool as downloaded
	maxUnpacked = 3 << 30 // one archive unpacked
	maxEntries  = 50000
)

const installedMark = ".installed" // written last: the folder is whole

// program is the file name of a tool's program on this computer: <name>.exe
// on Windows, <name> on a Mac.
func program(name string) string { return platform.Executable(name, platform.Name()) }

// version names the folder of one build of a tool: tools are told apart by
// what they contain, so a rebuilt tool is a new folder and an unchanged one is
// never fetched twice.
func (t Tool) version() string {
	sum := strings.ToLower(t.SHA256)
	if len(sum) > 16 {
		sum = sum[:16]
	}
	return sum
}

func validSum(sum string) bool {
	if len(sum) != 64 {
		return false
	}
	_, err := hex.DecodeString(sum)
	return err == nil
}

// installedPath returns the program of a tool when this build of it is on disk.
func installedPath(root string, t Tool) (string, bool) {
	dir := filepath.Join(root, t.Name, t.version())
	if _, err := os.Stat(filepath.Join(dir, installedMark)); err != nil {
		return "", false
	}
	data, err := os.ReadFile(filepath.Join(dir, installedMark))
	if err != nil {
		return "", false
	}
	path := filepath.Join(dir, filepath.FromSlash(strings.TrimSpace(string(data))))
	if info, err := os.Stat(path); err != nil || info.IsDir() {
		return "", false
	}
	return path, true
}

// anyInstalled returns a build of the tool that is on disk when the current
// one is not: a tool that is being replaced keeps working until its
// replacement has arrived.
func anyInstalled(root string, t Tool) (string, bool) {
	entries, err := os.ReadDir(filepath.Join(root, t.Name))
	if err != nil {
		return "", false
	}
	sort.Slice(entries, func(i, j int) bool { // newest first
		a, _ := entries[i].Info()
		b, _ := entries[j].Info()
		return a != nil && b != nil && a.ModTime().After(b.ModTime())
	})
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".part") {
			continue // still arriving
		}
		other := t
		other.SHA256 = e.Name()
		if path, ok := installedPath(root, other); ok {
			return path, true
		}
	}
	return "", false
}

// install fetches one tool, checks it against the checksum the Portal gave,
// and puts it in its folder. progress is told how many bytes have arrived.
func install(ctx context.Context, client *http.Client, request func(ctx context.Context, url string) (*http.Request, error), root string, t Tool, progress func(done int64)) (string, error) {
	if !safeName(t.Name) {
		return "", fmt.Errorf("%q is not a tool name", t.Name)
	}
	if !validSum(t.SHA256) {
		return "", fmt.Errorf("%s: the Portal gave no checksum", t.Name)
	}
	if t.Size <= 0 || t.Size > maxDownload {
		return "", fmt.Errorf("%s: a size of %d bytes is not accepted", t.Name, t.Size)
	}
	if t.Archive != "" && t.Archive != "zip" {
		return "", fmt.Errorf("%s: this version of EFP Desktop cannot unpack %q", t.Name, t.Archive)
	}
	if path, ok := installedPath(root, t); ok {
		return path, nil
	}

	home := filepath.Join(root, t.Name)
	if err := os.MkdirAll(home, 0o755); err != nil {
		return "", err
	}
	// Leftovers of a download that was cut short.
	if old, _ := filepath.Glob(filepath.Join(home, "*.part")); len(old) > 0 {
		for _, path := range old {
			_ = os.RemoveAll(path)
		}
	}
	part := filepath.Join(home, t.version()+".part")
	if err := os.MkdirAll(part, 0o755); err != nil {
		return "", err
	}
	done := false
	defer func() {
		if !done {
			_ = os.RemoveAll(part)
		}
	}()

	file := filepath.Join(part, "download")
	if err := fetch(ctx, client, request, t, file, progress); err != nil {
		return "", err
	}

	entry := program(t.Name)
	if t.Archive == "zip" {
		found, err := unzip(file, part, t)
		if err != nil {
			return "", fmt.Errorf("%s: %w", t.Name, err)
		}
		entry = found
		_ = os.Remove(file)
	} else if err := os.Rename(file, filepath.Join(part, entry)); err != nil {
		return "", err
	}
	if runtime.GOOS != "windows" {
		// Windows goes by the file's name; elsewhere a program has to be marked as one.
		if err := os.Chmod(filepath.Join(part, filepath.FromSlash(entry)), 0o755); err != nil {
			return "", err
		}
	}
	if err := os.WriteFile(filepath.Join(part, installedMark), []byte(filepath.ToSlash(entry)+"\n"), 0o644); err != nil {
		return "", err
	}

	final := filepath.Join(home, t.version())
	_ = os.RemoveAll(final) // a folder without its mark: an install that was cut short
	if err := os.Rename(part, final); err != nil {
		return "", err
	}
	done = true

	// Older builds go; one that is running right now cannot be removed and
	// is left for the next time.
	if entries, err := os.ReadDir(home); err == nil {
		for _, e := range entries {
			if e.Name() != t.version() {
				_ = os.RemoveAll(filepath.Join(home, e.Name()))
			}
		}
	}
	return filepath.Join(final, filepath.FromSlash(entry)), nil
}

// fetch downloads a tool to a file and fails unless it is exactly what the
// Portal said: the size and the SHA-256 checksum.
func fetch(ctx context.Context, client *http.Client, request func(ctx context.Context, url string) (*http.Request, error), t Tool, file string, progress func(done int64)) error {
	req, err := request(ctx, t.URL)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("download %s: %w", t.Name, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s: the Portal answered %s", t.Name, resp.Status)
	}
	out, err := os.Create(file)
	if err != nil {
		return err
	}
	sum := sha256.New()
	count := &counter{report: progress}
	// One byte more than expected is read, so that a longer file is noticed.
	_, err = io.Copy(io.MultiWriter(out, sum, count), io.LimitReader(resp.Body, t.Size+1))
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("download %s: %w", t.Name, err)
	}
	if count.done != t.Size {
		return fmt.Errorf("download %s: got %d bytes, the Portal said %d", t.Name, count.done, t.Size)
	}
	if got := hex.EncodeToString(sum.Sum(nil)); !strings.EqualFold(got, t.SHA256) {
		return fmt.Errorf("download %s: the file does not match its checksum and was thrown away", t.Name)
	}
	return nil
}

type counter struct {
	done   int64
	report func(int64)
}

func (c *counter) Write(p []byte) (int, error) {
	c.done += int64(len(p))
	if c.report != nil {
		c.report(c.done)
	}
	return len(p), nil
}

// unzip unpacks an archive into dir and returns the program in it, as a path
// inside dir. Nothing is written outside dir, whatever the archive names.
func unzip(file, dir string, t Tool) (string, error) {
	written, err := archive.Unzip(file, dir, archive.Limits{Entries: maxEntries, Bytes: maxUnpacked}, func(name string) bool {
		return name == "download" || name == installedMark // the app's own two files in this folder
	})
	if err != nil {
		return "", err
	}
	// The program is the file of the tool's name that is nearest the top.
	want := program(t.Name)
	found, depth := "", 0
	for _, name := range written {
		if d := strings.Count(name, "/"); strings.EqualFold(path.Base(name), want) && (found == "" || d < depth) {
			found, depth = name, d
		}
	}
	if t.Entry != "" {
		entry := filepath.ToSlash(t.Entry)
		if !filepath.IsLocal(filepath.FromSlash(entry)) {
			return "", fmt.Errorf("the program is named outside the archive: %q", t.Entry)
		}
		found = entry
	}
	if found == "" {
		return "", fmt.Errorf("the archive holds no %s", want)
	}
	if info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(found))); err != nil || info.IsDir() {
		return "", fmt.Errorf("the archive holds no %s", found)
	}
	return found, nil
}
