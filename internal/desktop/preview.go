package desktop

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"engineering-flow-platform-spark/internal/platform"
	"engineering-flow-platform-spark/internal/sheet"
)

// The preview panel beside a conversation shows a file of the project folder
// (a page, a PDF, a workbook, a document, a picture, text) or a page a reply
// wrote out. Pages, PDFs, pictures and videos are served to its frame by the
// apps' loopback server (internal/apps, preview.go); what the panel draws
// itself (text, a table, a document) is read here and handed to it.

// Preview is what the panel shows.
type Preview struct {
	ID       string        `json:"id,omitempty"` // a served preview, ended with PreviewEnd
	Kind     string        `json:"kind"`         // page, pdf, image, video, audio, markdown, text, csv, sheet, docx, diagram, other
	Name     string        `json:"name"`
	Path     string        `json:"path,omitempty"` // in the sandbox, /workspace/...
	Size     int64         `json:"size"`
	Stamp    string        `json:"stamp,omitempty"` // which version of the file this is
	URL      string        `json:"url,omitempty"`
	Text     string        `json:"text,omitempty"`
	Language string        `json:"language,omitempty"` // what text is written in, by its extension
	Data     string        `json:"data,omitempty"`     // a document's bytes, base64
	Sheets   []sheet.Sheet `json:"sheets,omitempty"`
	More     bool          `json:"more,omitempty"`     // only the start is shown
	Openable bool          `json:"openable,omitempty"` // the computer's own app can open it
}

// How much of a file the panel is given.
const (
	maxPreviewText  = 2 << 20
	maxPreviewTable = 16 << 20
	maxPreviewDoc   = 32 << 20
)

var sheetLimits = sheet.Limits{Rows: 5000, Cols: 200, Sheets: 40, Cells: 500_000}

// The kinds the panel shows, by extension. Anything else is text when it reads
// as text, and otherwise only named.
var previewKinds = map[string]string{
	".html": "page", ".htm": "page",
	".pdf": "pdf",
	".png": "image", ".jpg": "image", ".jpeg": "image", ".gif": "image", ".webp": "image", ".bmp": "image", ".svg": "image", ".ico": "image",
	".mp4": "video", ".webm": "video", ".mov": "video",
	".mp3": "audio", ".wav": "audio", ".ogg": "audio",
	".md": "markdown", ".markdown": "markdown",
	".csv": "csv", ".tsv": "csv",
	".xlsx": "sheet", ".xlsm": "sheet",
	".docx": "docx",
	".mmd":  "diagram", ".mermaid": "diagram",
	// Known to be no text, and shown by their own apps.
	".pptx": "other", ".ppt": "other", ".xls": "other", ".doc": "other", ".zip": "other", ".exe": "other", ".dll": "other",
}

// openable are the files the computer's own app may open from the panel:
// documents and media. Never a program, a script or a shortcut, which would
// run what an assistant wrote outside its sandbox, nor a document that can
// carry macros, nor a page or an SVG picture, whose scripts the browser would
// run with the network the panel keeps from them.
var openable = map[string]bool{
	".pdf": true, ".docx": true, ".xlsx": true, ".pptx": true, ".csv": true, ".tsv": true, ".txt": true, ".md": true,
	".json": true, ".xml": true, ".log": true,
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".bmp": true,
	".mp4": true, ".webm": true, ".mov": true, ".mp3": true, ".wav": true, ".ogg": true,
}

var errNotPreviewable = errors.New("only a file in the project folder can be shown")

// previewTarget is where a file the panel is asked for is on this computer.
func (a *App) previewTarget(agent, guest string) (string, os.FileInfo, error) {
	info, ok := a.data().Agent(agent)
	if !ok {
		return "", nil, fmt.Errorf("no assistant named %q", agent)
	}
	full, ok := projectPath(info.Workspace, strings.TrimSuffix(guest, "/"))
	if !ok {
		return "", nil, errNotPreviewable
	}
	st, err := os.Stat(full)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil, fmt.Errorf("%s is not in the project folder (any more)", guest)
	}
	if err != nil {
		return "", nil, err
	}
	return full, st, nil
}

// PreviewFile reads a file of an agent's project folder, by its path in the
// sandbox, for the preview panel.
func (a *App) PreviewFile(agent, guest string) (Preview, error) {
	full, st, err := a.previewTarget(agent, guest)
	if err != nil {
		return Preview{}, err
	}
	if st.IsDir() {
		return Preview{}, errors.New("that is a folder: open it in the file manager")
	}
	ext := strings.ToLower(filepath.Ext(full))
	p := Preview{
		Kind: previewKinds[ext], Name: filepath.Base(full), Path: guest, Size: st.Size(),
		Stamp: fmt.Sprintf("%d-%d", st.Size(), st.ModTime().UnixNano()), Openable: openable[ext],
	}
	switch p.Kind {
	case "page", "pdf", "image", "video", "audio":
		h, err := a.appsHost()
		if err != nil {
			return Preview{}, err
		}
		info, _ := a.data().Agent(agent)
		root, err := filepath.EvalSymlinks(info.Workspace)
		if err != nil {
			root = info.Workspace
		}
		rel, err := filepath.Rel(root, full)
		if err != nil || !within(root, full) {
			return Preview{}, errNotPreviewable
		}
		p.ID, p.URL = h.server.OpenPreview(root, filepath.ToSlash(rel))
	case "markdown", "diagram":
		p.Text, p.More, err = readText(full, maxPreviewText)
	case "csv":
		p.Text, p.More, err = readText(full, maxPreviewTable)
	case "sheet":
		p.Sheets, err = sheet.Read(full, sheetLimits)
	case "docx":
		if st.Size() > maxPreviewDoc {
			return Preview{}, fmt.Errorf("the document is larger than %d MB; open it in Word", maxPreviewDoc>>20)
		}
		var data []byte
		data, err = os.ReadFile(full)
		p.Data = base64.StdEncoding.EncodeToString(data)
	case "":
		// Text, when it reads as text.
		text, more, rerr := readText(full, maxPreviewText)
		if rerr == nil && isText(text) {
			p.Kind, p.Text, p.More, p.Language = "text", text, more, strings.TrimPrefix(ext, ".")
			if p.Language == "" {
				p.Language = strings.ToLower(filepath.Base(full)) // Dockerfile, Makefile
			}
		} else {
			p.Kind = "other"
		}
	}
	if err != nil {
		return Preview{}, err
	}
	return p, nil
}

// byteOrderMark starts some text files written on Windows; it is not shown.
var byteOrderMark = string([]byte{0xEF, 0xBB, 0xBF})

// readText reads at most limit bytes of a file, cut at a whole character.
func readText(file string, limit int) (string, bool, error) {
	f, err := os.Open(file)
	if err != nil {
		return "", false, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil {
		return "", false, err
	}
	more := len(data) > limit
	if more {
		data = data[:limit]
		for len(data) > 0 && !utf8.Valid(data) {
			data = data[:len(data)-1]
		}
	}
	return strings.TrimPrefix(string(data), byteOrderMark), more, nil
}

// isText says whether what was read is text: valid UTF-8 without the NUL
// bytes a binary file holds.
func isText(s string) bool {
	head := s
	if len(head) > 8192 {
		head = head[:8192]
		for len(head) > 0 && !utf8.ValidString(head) {
			head = head[:len(head)-1]
		}
	}
	return utf8.ValidString(head) && !strings.ContainsRune(head, 0)
}

// PreviewPage serves a page or a picture a reply wrote out (an HTML or SVG
// code block) for the preview panel.
func (a *App) PreviewPage(kind, content string) (Preview, error) {
	name := map[string]string{"html": "page.html", "svg": "picture.svg"}[kind]
	if name == "" {
		return Preview{}, fmt.Errorf("a %q block cannot be shown", kind)
	}
	h, err := a.appsHost()
	if err != nil {
		return Preview{}, err
	}
	id, url, err := h.server.OpenPage(name, []byte(content))
	if err != nil {
		return Preview{}, err
	}
	shown := "page"
	if kind == "svg" {
		shown = "image"
	}
	return Preview{ID: id, Kind: shown, Name: name, Size: int64(len(content)), URL: url}, nil
}

// PreviewEnd stops serving what the panel no longer shows.
func (a *App) PreviewEnd(id string) {
	if h, err := a.appsHost(); err == nil && id != "" {
		h.server.EndPreview(id)
	}
}

// PreviewStamp says which version of a file is in the project folder now,
// for the panel to show it again when an assistant writes it anew.
func (a *App) PreviewStamp(agent, guest string) (string, error) {
	_, st, err := a.previewTarget(agent, guest)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%d-%d", st.Size(), st.ModTime().UnixNano()), nil
}

// SavePlan writes a plan Markdown file in the assistant's project folder (under
// /workspace/.opencode/plans/ when no project Markdown path is given) so edits
// made in Spark's Plan Review panel are readable by OpenCode in the sandbox.
func (a *App) SavePlan(agent, sessionID, guest, content string) (Preview, error) {
	info, ok := a.data().Agent(agent)
	if !ok {
		return Preview{}, fmt.Errorf("no assistant named %q", agent)
	}
	guest = normalizePlanGuestPath(sessionID, guest)
	full, ok := projectPath(info.Workspace, guest)
	if !ok {
		return Preview{}, errNotPreviewable
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return Preview{}, err
	}
	if strings.HasPrefix(guest, "/workspace/.opencode/plans/") {
		// Git ignores the plans folder, and only it: the rest of .opencode
		// may be the member's own configuration.
		ignore := filepath.Join(info.Workspace, ".opencode", "plans", ".gitignore")
		if _, err := os.Stat(ignore); errors.Is(err, os.ErrNotExist) {
			_ = os.WriteFile(ignore, []byte("*\n"), 0o644)
		}
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		return Preview{}, err
	}
	if strings.HasPrefix(guest, "/workspace/.opencode/plans/") {
		prunePlans(filepath.Dir(full), full)
	}
	return a.PreviewFile(agent, guest)
}

const (
	maxKeptPlans = 20
	maxPlanAge   = 7 * 24 * time.Hour
)

// prunePlans keeps Spark's own plan files in .opencode/plans/ bounded: those
// older than 7 days or beyond the 20 newest are removed, never keepPath. They
// are the files named for a conversation (ses_*.md); OpenCode's own plans
// are the member's and stay.
func prunePlans(dir, keepPath string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type item struct {
		path string
		mod  time.Time
	}
	var list []item
	cutoff := time.Now().Add(-maxPlanAge)
	for _, e := range entries {
		if e.IsDir() || !strings.HasPrefix(e.Name(), "ses_") || !strings.HasSuffix(strings.ToLower(e.Name()), ".md") {
			continue
		}
		p := filepath.Join(dir, e.Name())
		if p == keepPath {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		if info.ModTime().Before(cutoff) {
			_ = os.Remove(p)
			continue
		}
		list = append(list, item{path: p, mod: info.ModTime()})
	}
	if len(list) < maxKeptPlans {
		return
	}
	sort.Slice(list, func(i, j int) bool { return list[i].mod.After(list[j].mod) })
	for _, old := range list[maxKeptPlans-1:] {
		_ = os.Remove(old.path)
	}
}

func (a *App) removeSessionPlan(agent, sessionID string) {
	info, ok := a.data().Agent(agent)
	if !ok {
		return
	}
	// The conversation's plan file, and those of its turns (ses_<id>-<message>.md).
	guest := normalizePlanGuestPath(sessionID, "")
	if full, ok := projectPath(info.Workspace, guest); ok {
		_ = os.Remove(full)
		turns, _ := filepath.Glob(filepath.Join(filepath.Dir(full), pathBaseSafe(sessionID)+"-*.md"))
		for _, f := range turns {
			_ = os.Remove(f)
		}
		prunePlans(filepath.Dir(full), "")
	}
}

func normalizePlanGuestPath(sessionID, guest string) string {
	guest = strings.TrimSpace(filepath.ToSlash(guest))
	switch {
	case strings.Contains(guest, "/.local/share/opencode/plans/") || strings.Contains(guest, "/.opencode/plans/") || strings.HasPrefix(guest, ".opencode/plans/"):
		guest = "/workspace/.opencode/plans/" + pathBaseSafe(guest)
	case strings.HasPrefix(guest, "/workspace/") && strings.HasSuffix(strings.ToLower(guest), ".md"):
		// Keep a valid /workspace/.../*.md path as is.
	default:
		name := pathBaseSafe(sessionID)
		if name == "" {
			name = "plan"
		}
		if !strings.HasSuffix(strings.ToLower(name), ".md") {
			name += ".md"
		}
		guest = "/workspace/.opencode/plans/" + name
	}
	return guest
}

func pathBaseSafe(s string) string {
	base := filepath.Base(strings.TrimSpace(filepath.ToSlash(s)))
	var b strings.Builder
	for _, r := range base {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		}
	}
	out := strings.Trim(b.String(), ".")
	if out == "" {
		return "plan.md"
	}
	return out
}

// OpenFile opens a file of the project folder in the computer's own app for
// it, or a folder in the file manager. Only documents and media are opened.
func (a *App) OpenFile(agent, guest string) error {
	full, st, err := a.previewTarget(agent, guest)
	if err != nil {
		return err
	}
	if !st.IsDir() && !openable[strings.ToLower(filepath.Ext(full))] {
		return fmt.Errorf("%s is not opened from Spark: show it in its folder and open it from there if you trust it", filepath.Base(full))
	}
	open := append(platform.FileManager(platform.Name()), full)
	return exec.Command(open[0], open[1:]...).Start()
}

// RevealFile shows a file of the project folder in the file manager.
func (a *App) RevealFile(agent, guest string) error {
	full, _, err := a.previewTarget(agent, guest)
	if err != nil {
		return err
	}
	name := platform.Name()
	var show []string
	switch {
	case platform.IsWindows(name):
		show = []string{"explorer.exe", "/select,", full}
	case platform.IsMac(name):
		show = []string{"/usr/bin/open", "-R", full}
	default:
		show = []string{"xdg-open", filepath.Dir(full)}
	}
	return exec.Command(show[0], show[1:]...).Start()
}
