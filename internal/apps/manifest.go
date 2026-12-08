package apps

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"
)

// Manifest is what Spark reads of an app's efp-app.json when it opens one
// from a folder on this computer (developer mode). An app from the Portal
// comes with what the Portal read of it; the rules are the Portal's
// (docs/DESKTOP_CONTRACT.md of the Portal, section 11).
type Manifest struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Type        string   `json:"type"`
	Entry       string   `json:"entry"`
	Permissions []string `json:"permissions"`
	Scheduled   []Task   `json:"scheduled"`
}

// Task is work an app offers to do on a schedule, with no one watching: the
// member picks when, in Spark's Scheduled view. Spark opens the app's page
// out of sight and tells it which task to do (docs/APPS.md).
type Task struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// Limits of the tasks an app declares.
const (
	MaxTasks           = 10
	maxTaskID          = 40
	maxTaskName        = 80
	maxTaskDescription = 300
)

// DefaultEntry is the page an app opens with when its manifest names none.
const DefaultEntry = "index.html"

// ReadTasks reads only the tasks of an app's efp-app.json: what Spark takes
// from the bundle of an app from the Portal, whose list says the rest.
func ReadTasks(files fs.FS) ([]Task, error) {
	data, err := fs.ReadFile(files, "efp-app.json")
	if err != nil {
		return nil, errors.New("the app has no efp-app.json")
	}
	var m struct {
		Scheduled []Task `json:"scheduled"`
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("efp-app.json is not JSON Spark can read: %v", err)
	}
	return cleanTasks(m.Scheduled)
}

func cleanTasks(in []Task) ([]Task, error) {
	out := []Task{}
	for _, t := range in {
		t.ID = strings.TrimSpace(t.ID)
		t.Name = strings.TrimSpace(t.Name)
		t.Description = strings.TrimSpace(t.Description)
		switch {
		case !taskID(t.ID):
			return nil, fmt.Errorf(`the scheduled task %q needs an "id" of lower-case letters, digits and dashes, at most %d`, t.ID, maxTaskID)
		case t.Name == "" || len([]rune(t.Name)) > maxTaskName:
			return nil, fmt.Errorf(`the scheduled task %q needs a "name" of at most %d characters`, t.ID, maxTaskName)
		case len([]rune(t.Description)) > maxTaskDescription:
			return nil, fmt.Errorf(`the "description" of the scheduled task %q is longer than %d characters`, t.ID, maxTaskDescription)
		}
		for _, seen := range out {
			if seen.ID == t.ID {
				return nil, fmt.Errorf("the scheduled task %q is named twice", t.ID)
			}
		}
		out = append(out, t)
	}
	if len(out) > MaxTasks {
		return nil, fmt.Errorf("an app declares at most %d scheduled tasks", MaxTasks)
	}
	return out, nil
}

func taskID(id string) bool {
	if id == "" || len(id) > maxTaskID || id[0] == '-' {
		return false
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	return true
}

// ReadManifest reads and checks the efp-app.json at the top of an app's files.
func ReadManifest(files fs.FS) (Manifest, error) {
	data, err := fs.ReadFile(files, "efp-app.json")
	if err != nil {
		return Manifest{}, errors.New("the folder has no efp-app.json")
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return Manifest{}, fmt.Errorf("efp-app.json is not JSON Spark can read: %v", err)
	}
	if m.Type != "spark" {
		return Manifest{}, errors.New(`efp-app.json does not say "type": "spark"`)
	}
	if strings.TrimSpace(m.Name) == "" {
		return Manifest{}, errors.New(`efp-app.json names no "name"`)
	}
	if m.Entry == "" {
		m.Entry = DefaultEntry
	}
	m.Entry = strings.TrimPrefix(m.Entry, "./")
	lower := strings.ToLower(m.Entry)
	if !validName(m.Entry) || !(strings.HasSuffix(lower, ".html") || strings.HasSuffix(lower, ".htm")) {
		return Manifest{}, fmt.Errorf("%q is not an HTML page of the app's folder", m.Entry)
	}
	if _, err := fs.Stat(files, m.Entry); err != nil {
		return Manifest{}, fmt.Errorf("the page %s is not in the folder", m.Entry)
	}
	for _, p := range m.Permissions {
		if !isKnown(p) {
			return Manifest{}, fmt.Errorf("%q is not a permission Spark knows; it knows %s", p, strings.Join(Known(), ", "))
		}
	}
	m.Permissions = Declared(m.Permissions)
	if m.Scheduled, err = cleanTasks(m.Scheduled); err != nil {
		return Manifest{}, fmt.Errorf("efp-app.json: %v", err)
	}
	return m, nil
}

func isKnown(permission string) bool {
	for _, k := range Known() {
		if k == permission {
			return true
		}
	}
	return false
}

// Declared is what Spark takes of the permissions an app names: those it
// knows, each once, in the order it shows them.
func Declared(permissions []string) []string {
	named := map[string]bool{}
	for _, p := range permissions {
		named[p] = true
	}
	out := []string{}
	for _, k := range Known() {
		if named[k] {
			out = append(out, k)
		}
	}
	return out
}

// InForce is what an app may use now: what it names and the member allowed.
func InForce(declared, granted []string) []string {
	allowed := map[string]bool{}
	for _, g := range granted {
		allowed[g] = true
	}
	out := []string{}
	for _, d := range declared {
		if allowed[d] {
			out = append(out, d)
		}
	}
	return out
}

// MustAsk says whether the member has to be asked before the app opens: they
// never allowed it, it has another owner now, or it names something they did
// not allow.
func MustAsk(grant Grant, allowed bool, owner string, declared []string) bool {
	if !allowed || grant.Owner != owner {
		return true
	}
	return len(InForce(declared, grant.Permissions)) != len(declared)
}
