package apppublish

import (
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"html"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

// AppsFolder is where an assistant's project keeps the apps made in it, and
// GuideFolder where Spark puts what the assistant reads to write one.
const (
	AppsFolder  = "apps"
	GuideFolder = ".spark"
)

// Guide is what Spark gives an assistant to write an app with: the guide to
// writing one (docs/APPS.md) and a whole example app.
type Guide struct {
	Text    []byte
	Example fs.FS
}

// Slug is a folder name made of an app's name: lower-case letters, digits
// and dashes; "app-" and a checksum of the name when it has none of them.
func Slug(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		case b.Len() > 0 && !dash:
			b.WriteByte('-')
			dash = true
		}
		if b.Len() >= 40 {
			break
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		// A name in Chinese, say: one of its own all the same, the same each time.
		return fmt.Sprintf("app-%08x", crc32.ChecksumIEEE([]byte(strings.TrimSpace(name))))
	}
	return slug
}

// RepoName is the repository an app of that folder is published to.
func RepoName(folder string) string { return "spark-app-" + Slug(filepath.Base(folder)) }

// Make writes a new app into the project's apps folder, in a folder of its
// own named after it (a number is added when the name is taken), with a page
// that already opens in Spark; and the guide beside it. It returns the folder.
func Make(project, name, description string, guide Guide) (string, error) {
	name, description = strings.TrimSpace(name), strings.TrimSpace(description)
	if name == "" {
		return "", errors.New("the app needs a name")
	}
	if info, err := os.Stat(project); err != nil || !info.IsDir() {
		return "", fmt.Errorf("the assistant's project folder %s is not there", project)
	}
	root := filepath.Join(project, AppsFolder)
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", err
	}
	if err := Within(project, root); err != nil {
		return "", err
	}
	slug := Slug(name)
	folder := ""
	for n := 1; n < 1000; n++ {
		candidate := filepath.Join(root, slug)
		if n > 1 {
			candidate += "-" + strconv.Itoa(n)
		}
		if err := os.Mkdir(candidate, 0o755); err == nil {
			folder = candidate
			break
		} else if !errors.Is(err, fs.ErrExist) {
			return "", err
		}
	}
	if folder == "" {
		return "", errors.New("every folder name for this app is taken")
	}
	manifest, _ := json.MarshalIndent(map[string]any{
		"name": name, "description": description, "icon": "icon.png", "type": "spark",
		"entry": "index.html", "permissions": []string{},
	}, "", "  ")
	files := map[string][]byte{
		"efp-app.json": append(manifest, '\n'),
		"index.html":   []byte(startPage(name, description)),
		"app.js":       []byte(startScript),
	}
	if guide.Example != nil {
		if icon, err := fs.ReadFile(guide.Example, "icon.png"); err == nil {
			files["icon.png"] = icon
		}
	}
	for file, data := range files {
		if err := os.WriteFile(filepath.Join(folder, file), data, 0o644); err != nil {
			return "", err
		}
	}
	if err := WriteGuide(project, guide); err != nil {
		return "", err
	}
	return folder, nil
}

// WriteGuide puts the guide and the example into the project's .spark
// folder, as this version of Spark has them.
func WriteGuide(project string, guide Guide) error {
	dir := filepath.Join(project, GuideFolder)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := Within(project, dir); err != nil {
		return err
	}
	text := "<!-- Written by Spark: how a Spark app is made. The example app it names is in .spark/example-app. -->\n\n" + string(guide.Text)
	if err := os.WriteFile(filepath.Join(dir, "spark-apps.md"), []byte(text), 0o644); err != nil {
		return err
	}
	if guide.Example == nil {
		return nil
	}
	example := filepath.Join(dir, "example-app")
	if info, err := os.Lstat(example); err == nil && info.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
		return fmt.Errorf("%s is a link, and Spark does not follow it", example)
	}
	if err := os.RemoveAll(example); err != nil {
		return err
	}
	return fs.WalkDir(guide.Example, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		target := filepath.Join(example, filepath.FromSlash(name))
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := fs.ReadFile(guide.Example, name)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}

// SandboxPath is where a folder of the project is inside the assistant's
// sandbox, which sees the project as /workspace.
func SandboxPath(project, folder string) string {
	rel, err := filepath.Rel(project, folder)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return ""
	}
	return path.Join("/workspace", filepath.ToSlash(rel))
}

func startPage(name, description string) string {
	return `<!DOCTYPE html>
<html>
<head>
  <meta charset="utf-8">
  <title>` + html.EscapeString(name) + `</title>
  <link rel="stylesheet" href="./_spark/spark-app.css">
</head>
<body>
  <!-- The page is laid out with the parts of Spark's kit (spark-app.css) and has no
       layout of its own: no height, padding or font on a control, no width in pixels.
       /workspace/.spark/spark-apps.md, "Laying out a page", shows every part. The ones
       most pages are made of:

       <section class="card stack">
         <h2>Settings</h2>
         <div class="form">                                  fields side by side, each label over its control
           <label class="field">Project key <input id="project"></label>
           <label class="field">Version <select id="version"></select> <small>A hint under it.</small></label>
           <label class="field wide">Notes <textarea id="notes" rows="3"></textarea></label>
           <label class="check"><input id="all" type="checkbox"> A tick box</label>
         </div>
         <div class="row">                                   things in a line
           <button class="primary" id="save">Save</button> <span class="muted" id="saved"></span>
         </div>
         <table>                                             rows of the same things
           <thead><tr><th>Key</th><th>Summary</th><th class="fit"></th></tr></thead>
           <tbody id="rows"></tbody>
         </table>
       </section>

       efp app check measures the layout: it must find nothing out of line before the member sees the app. -->
  <main class="page stack">
    <header>
      <h1>` + html.EscapeString(name) + `</h1>
      <p class="muted">` + html.EscapeString(description) + `</p>
    </header>
    <section class="card stack">
      <p id="hello"></p>
    </section>
  </main>
  <script src="./_spark/spark-app.js"></script>
  <script src="./app.js"></script>
</body>
</html>
`
}

const startScript = `// The app's own code. How an app is written: /workspace/.spark/spark-apps.md
(function () {
  "use strict";
  spark.ready.then(function (info) {
    document.getElementById("hello").textContent = "Spark opened " + info.app.name + ".";
  });
})();
`
