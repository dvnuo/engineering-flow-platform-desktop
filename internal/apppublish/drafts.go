package apppublish

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// Draft is an app being made on this computer: in a folder of an
// assistant's project, and, once published, in a repository of the member's
// and on the Portal. Spark keeps this in its own folder, not in the project:
// the sandbox writes the project, and must not choose where Spark pushes.
type Draft struct {
	ID      string    `json:"id"`
	Agent   string    `json:"agent"`  // the assistant whose project holds it
	Folder  string    `json:"folder"` // on this computer
	Name    string    `json:"name"`   // as it was made; its efp-app.json may say otherwise since
	Created time.Time `json:"created"`
	// Once published: the repository (owner/name) on Host, the app on the
	// Portal, and what was pushed last.
	Host      string    `json:"host,omitempty"`
	Repo      string    `json:"repo,omitempty"`
	AppID     string    `json:"appId,omitempty"`
	Commit    string    `json:"commit,omitempty"`
	Published time.Time `json:"published,omitempty"`
}

// ErrNoDraft says there is no app being made of that id.
var ErrNoDraft = errors.New("Spark has no app being made of that id")

// Drafts is the list, in a JSON file.
type Drafts struct {
	path string
	mu   sync.Mutex
}

// OpenDrafts keeps the list in that file.
func OpenDrafts(path string) *Drafts { return &Drafts{path: path} }

func (d *Drafts) load() (map[string]Draft, error) {
	all := map[string]Draft{}
	data, err := os.ReadFile(d.path)
	if errors.Is(err, os.ErrNotExist) {
		return all, nil
	}
	if err != nil {
		return nil, err
	}
	var list []Draft
	if err := json.Unmarshal(data, &list); err != nil {
		return all, nil // a damaged list starts again rather than stop Spark
	}
	for _, item := range list {
		if item.ID != "" {
			all[item.ID] = item
		}
	}
	return all, nil
}

func (d *Drafts) save(all map[string]Draft) error {
	list := make([]Draft, 0, len(all))
	for _, item := range all {
		list = append(list, item)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Created.Before(list[j].Created) })
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(d.path), 0o700); err != nil {
		return err
	}
	temp := d.path + ".new"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(temp, d.path)
}

// List is every app being made, newest first.
func (d *Drafts) List() ([]Draft, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	all, err := d.load()
	if err != nil {
		return nil, err
	}
	list := make([]Draft, 0, len(all))
	for _, item := range all {
		list = append(list, item)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Created.After(list[j].Created) })
	return list, nil
}

// Get is one app being made.
func (d *Drafts) Get(id string) (Draft, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	all, err := d.load()
	if err != nil {
		return Draft{}, err
	}
	item, ok := all[id]
	if !ok {
		return Draft{}, ErrNoDraft
	}
	return item, nil
}

// Add keeps a new one; it gets its id here.
func (d *Drafts) Add(item Draft) (Draft, error) {
	raw := make([]byte, 8)
	_, _ = rand.Read(raw)
	item.ID = hex.EncodeToString(raw)
	if item.Created.IsZero() {
		item.Created = time.Now().UTC()
	}
	return item, d.Update(item.ID, func(*Draft) {}, &item)
}

// Update changes one under the lock. With add set, it is put there first.
func (d *Drafts) Update(id string, change func(*Draft), add *Draft) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	all, err := d.load()
	if err != nil {
		return err
	}
	if add != nil {
		all[id] = *add
	}
	item, ok := all[id]
	if !ok {
		return ErrNoDraft
	}
	change(&item)
	all[id] = item
	return d.save(all)
}

// Remove forgets one; its folder stays.
func (d *Drafts) Remove(id string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	all, err := d.load()
	if err != nil {
		return err
	}
	delete(all, id)
	return d.save(all)
}
