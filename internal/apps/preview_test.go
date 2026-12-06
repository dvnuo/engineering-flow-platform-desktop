package apps

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestAPreviewServesItsFolderOnly(t *testing.T) {
	server := newServer(t)
	root := t.TempDir()
	for name, body := range map[string]string{
		"output/report.html":  `<link rel="stylesheet" href="style.css"><p>report</p>`,
		"output/style.css":    "p{color:red}",
		"output/deck.pdf":     "%PDF-1.4",
		"output/chart.svg":    `<svg xmlns="http://www.w3.org/2000/svg"/>`,
		"output/two words.md": "# hi",
	} {
		file := filepath.Join(root, filepath.FromSlash(name))
		_ = os.MkdirAll(filepath.Dir(file), 0o755)
		if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	outside := t.TempDir()
	_ = os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("secret"), 0o644)

	id, page := server.OpenPreview(root, "output/report.html")
	base := strings.TrimSuffix(page, "output/report.html")

	// The page runs sandboxed, and may load from its own folder only.
	resp, body := get(t, page, nil)
	csp := resp.Header.Get("Content-Security-Policy")
	if resp.StatusCode != 200 || !strings.Contains(body, "report") || !strings.HasPrefix(csp, "sandbox allow-scripts;") ||
		!strings.Contains(csp, "connect-src "+base) || !strings.Contains(csp, "frame-src 'none'") {
		t.Fatalf("the page: %d %q %q", resp.StatusCode, body, csp)
	}
	if resp, body := get(t, base+"output/style.css", map[string]string{"Origin": "null"}); resp.StatusCode != 200 || body != "p{color:red}" {
		t.Fatalf("its style sheet: %d", resp.StatusCode)
	}
	// A PDF is drawn by the browser's own viewer: no sandbox, which would stop it.
	if resp, _ := get(t, base+"output/deck.pdf", map[string]string{"Origin": "chrome-extension://viewer"}); resp.StatusCode != 200 ||
		resp.Header.Get("Content-Security-Policy") != "" || resp.Header.Get("Content-Type") != "application/pdf" {
		t.Fatalf("the PDF: %d %v", resp.StatusCode, resp.Header)
	}
	// Anything else is shown, never run.
	if resp, _ := get(t, base+"output/chart.svg", nil); resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Security-Policy"), "sandbox;") {
		t.Fatalf("the picture: %d %v", resp.StatusCode, resp.Header)
	}
	if resp, body := get(t, base+"output/two%20words.md", nil); resp.StatusCode != 200 || body != "# hi" {
		t.Fatalf("a name with a space: %d", resp.StatusCode)
	}

	for name, url := range map[string]string{
		"a way up":          base + "../secret.txt",
		"an escaped way up": base + "output/..%2F..%2Fsecret.txt",
		"a folder":          base + "output",
		"a missing file":    base + "output/none.html",
	} {
		if resp, _ := get(t, url, nil); resp.StatusCode == 200 {
			t.Errorf("%s was answered", name)
		}
	}
	if resp, _ := get(t, page, map[string]string{"Origin": "https://evil.example"}); resp.StatusCode == 200 {
		t.Error("a web page read a preview")
	}

	// A link in the folder that leads out of it is not followed.
	link := filepath.Join(root, "output", "out")
	var made error
	if runtime.GOOS == "windows" {
		made = exec.Command("cmd", "/c", "mklink", "/J", link, outside).Run()
	} else {
		made = os.Symlink(outside, link)
	}
	if made == nil {
		if resp, _ := get(t, base+"output/out/secret.txt", nil); resp.StatusCode == 200 {
			t.Error("a link out of the folder was followed")
		}
	}

	server.EndPreview(id)
	if resp, _ := get(t, page, nil); resp.StatusCode != 404 {
		t.Error("an ended preview is still served")
	}
}

func TestAPageOfAReplyIsServedSandboxed(t *testing.T) {
	server := newServer(t)
	id, url, err := server.OpenPage("page.html", []byte("<script>1</script>"))
	if err != nil {
		t.Fatal(err)
	}
	resp, body := get(t, url, nil)
	if resp.StatusCode != 200 || body != "<script>1</script>" || !strings.HasPrefix(resp.Header.Get("Content-Security-Policy"), "sandbox allow-scripts;") {
		t.Fatalf("the page: %d %v", resp.StatusCode, resp.Header)
	}
	if resp, _ := get(t, strings.TrimSuffix(url, "page.html")+"other.html", nil); resp.StatusCode != 404 {
		t.Error("a held page answered for another name")
	}
	if _, _, err := server.OpenPage("page.html", make([]byte, maxPreviewPage+1)); err == nil {
		t.Error("a page over the limit was held")
	}
	server.EndPreview(id)
	if resp, _ := get(t, url, nil); resp.StatusCode != 404 {
		t.Error("an ended page is still served")
	}
	// The oldest goes when too many are open.
	first, firstURL, _ := server.OpenPage("page.html", []byte("first"))
	for i := 0; i < maxPreviews; i++ {
		_, _, _ = server.OpenPage("page.html", []byte("more"))
	}
	if resp, _ := get(t, firstURL, nil); resp.StatusCode != 404 {
		t.Errorf("the oldest page %s is still served", first)
	}
}
