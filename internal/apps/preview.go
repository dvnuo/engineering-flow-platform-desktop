package apps

import (
	"bytes"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// Previews are what Spark's preview panel shows in a frame: a page, a PDF, a
// picture or a video of a project folder, or a page a reply wrote out. They
// are served from the same address as the apps' pages, under the same token,
// at /<token>/preview/<id>/, and kept to the same rules:
//
//   - a file preview serves the files of one folder (the project folder), so
//     a page there can load its own styles, scripts and pictures, and nothing
//     outside it: a link that leads out of the folder is not followed;
//   - a page runs its scripts sandboxed, with no origin, and with the apps'
//     policy, so it talks to nothing but the folder it came from: what is in
//     the project leaves the computer only as the assistant's own work does;
//   - anything else is shown, never run, but a PDF, which the browser's own
//     viewer draws and which a sandbox would stop.

// A preview's limits: what one file may weigh, and how many are open at once
// (the panel ends its own; this bounds what a page that never does leaves).
const (
	maxPreviewFile = 512 << 20
	maxPreviewPage = 8 << 20
	maxPreviews    = 64
)

type preview struct {
	id     string
	root   string // the folder a file preview serves; "" for a page held here
	page   []byte // a page held here
	name   string // the held page's name, which says its type
	opened uint64 // the order previews were opened in
}

// OpenPreview serves the files of root and returns the address of file, a
// path inside it with forward slashes.
func (s *Server) OpenPreview(root, file string) (id, address string) {
	p := &preview{id: randomID(16), root: root}
	s.keep(p)
	return p.id, s.previewBase(p.id) + escapePath(file)
}

// OpenPage serves a page held in memory under name (page.html, picture.svg).
func (s *Server) OpenPage(name string, page []byte) (id, address string, err error) {
	if len(page) > maxPreviewPage {
		return "", "", fmt.Errorf("the page is larger than %d MB", maxPreviewPage>>20)
	}
	p := &preview{id: randomID(16), page: page, name: name}
	s.keep(p)
	return p.id, s.previewBase(p.id) + escapePath(name), nil
}

// EndPreview stops serving a preview.
func (s *Server) EndPreview(id string) {
	s.mu.Lock()
	delete(s.previews, id)
	s.mu.Unlock()
}

func (s *Server) keep(p *preview) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.previews == nil {
		s.previews = map[string]*preview{}
	}
	// The oldest goes when too many are open.
	for len(s.previews) >= maxPreviews {
		var oldest *preview
		for _, q := range s.previews {
			if oldest == nil || q.opened < oldest.opened {
				oldest = q
			}
		}
		delete(s.previews, oldest.id)
	}
	s.opened++
	p.opened = s.opened
	s.previews[p.id] = p
}

func (s *Server) previewBase(id string) string {
	return s.Origin() + "/" + s.token + "/preview/" + id + "/"
}

func escapePath(file string) string {
	parts := strings.Split(file, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

// What a preview's answers may do, by what they are.
func previewPolicy(base, mime string) string {
	switch {
	case strings.HasPrefix(mime, "text/html"):
		return "sandbox allow-scripts; " + policy(base)
	case mime == "application/pdf":
		return "" // the browser's viewer: a sandbox or a policy would stop it
	}
	return "sandbox; default-src 'none'; img-src 'self' data:; media-src 'self'; style-src 'unsafe-inline'"
}

func (s *Server) servePreview(w http.ResponseWriter, r *http.Request, id, file string) {
	s.mu.Lock()
	p, ok := s.previews[id]
	s.mu.Unlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	base := s.previewBase(id)
	if p.root == "" {
		if file != p.name {
			http.NotFound(w, r)
			return
		}
		mime := mimeOf(p.name)
		w.Header().Set("Content-Security-Policy", previewPolicy(base, mime))
		w.Header().Set("Content-Type", mime)
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(p.page))
		return
	}
	if !validName(file) {
		http.NotFound(w, r)
		return
	}
	full := filepath.Join(p.root, filepath.FromSlash(file))
	if !inside(full, p.root) {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(full)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxPreviewFile {
		http.NotFound(w, r)
		return
	}
	mime := mimeOf(path.Base(file))
	if policy := previewPolicy(base, mime); policy != "" {
		w.Header().Set("Content-Security-Policy", policy)
	}
	w.Header().Set("Content-Type", mime)
	http.ServeContent(w, r, "", info.ModTime(), f)
}
