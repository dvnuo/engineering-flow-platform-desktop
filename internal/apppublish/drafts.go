package apppublish

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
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

func (d *Drafts) load() ([]Draft, error) {
	data, err := os.ReadFile(d.path)
	if errors.Is(err, os.ErrNotExist) {
		return []Draft{}, nil
	}
	if err != nil {
		return nil, err
	}
	var list []Draft
	if err := json.Unmarshal(data, &list); err != nil || list == nil {
		return []Draft{}, nil // a damaged list starts again rather than stop Spark
	}
	// Keep the file order, still ignoring empty IDs and taking the last
	// entry for an ID if an old file has more than one.
	last := make(map[string]int, len(list))
	for i, item := range list {
		last[item.ID] = i
	}
	kept := list[:0]
	for i, item := range list {
		if item.ID != "" && last[item.ID] == i {
			kept = append(kept, item)
		}
	}
	return kept, nil
}

// The file is oldest first. When the clock gives two additions the same
// time, their positions in the file keep the order in which they were added.
func oldestFirst(list []Draft) {
	slices.SortStableFunc(list, func(a, b Draft) int { return a.Created.Compare(b.Created) })
}

func (d *Drafts) save(list []Draft) error {
	oldestFirst(list)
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
	list, err := d.load()
	if err != nil {
		return nil, err
	}
	oldestFirst(list)
	slices.Reverse(list)
	return list, nil
}

func draftIndex(list []Draft, id string) int {
	return slices.IndexFunc(list, func(item Draft) bool { return item.ID == id })
}

// Get is one app being made.
func (d *Drafts) Get(id string) (Draft, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	list, err := d.load()
	if err != nil {
		return Draft{}, err
	}
	i := draftIndex(list, id)
	if i < 0 {
		return Draft{}, ErrNoDraft
	}
	return list[i], nil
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
	list, err := d.load()
	if err != nil {
		return err
	}
	i := draftIndex(list, id)
	if i < 0 {
		if add == nil {
			return ErrNoDraft
		}
		i = len(list)
		list = append(list, *add)
	} else if add != nil {
		list[i] = *add
	}
	change(&list[i])
	return d.save(list)
}

// Remove forgets one; its folder stays.
func (d *Drafts) Remove(id string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	list, err := d.load()
	if err != nil {
		return err
	}
	list = slices.DeleteFunc(list, func(item Draft) bool { return item.ID == id })
	return d.save(list)
}
