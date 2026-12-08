// Package apps runs Spark apps: pages from the EFP Portal that run inside
// Spark on the member's own computer, in a frame of their own, and reach
// past their pages only by asking Spark (docs/APPS.md).
//
// What it keeps, under <DataDir>\apps:
//
//	bundles\<app>\<sha256>.zip  the app's files as the Portal gave them, checked
//	grants.json                 what the member allowed each app, and the folders they picked
//	data\<app>\storage.json     what the app keeps for itself (spark.storage)
//	data\<app>\work\            the app's own folder, where its tools run
//
// An app's files are never unpacked: they are served straight from the zip.
package apps

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// The most a bundle may hold once opened: what the Portal allows, with room.
const (
	maxFiles     = 1000
	maxUnpacked  = 24 << 20
	maxStorage   = 5 << 20 // what one app keeps for itself
	maxKeyLength = 200
)

var (
	idPattern  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
	shaPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// Store is what Spark keeps of its apps on this computer.
type Store struct {
	dir string
	mu  sync.Mutex // grants.json and every storage.json
}

// NewStore keeps its files under dir (<DataDir>\apps).
func NewStore(dir string) *Store { return &Store{dir: dir} }

// ValidID says whether an id can name an app's folders.
func ValidID(id string) bool { return idPattern.MatchString(id) }

func (s *Store) bundlePath(id, sum string) string {
	return filepath.Join(s.dir, "bundles", id, sum+".zip")
}

// DataDir is the app's own folder of what it keeps.
func (s *Store) DataDir(id string) string { return filepath.Join(s.dir, "data", id) }

// WorkDir is the app's own folder its tools run in.
func (s *Store) WorkDir(id string) string { return filepath.Join(s.dir, "data", id, "work") }

// Installed reads the app's bundle as it was kept, checked again against its
// digest; false when it is not there (or no longer what it was).
func (s *Store) Installed(id, sum string) ([]byte, bool) {
	if !ValidID(id) || !shaPattern.MatchString(sum) {
		return nil, false
	}
	data, err := os.ReadFile(s.bundlePath(id, sum))
	if err != nil {
		return nil, false
	}
	got := sha256.Sum256(data)
	if hex.EncodeToString(got[:]) != sum {
		_ = os.Remove(s.bundlePath(id, sum))
		return nil, false
	}
	return data, true
}

// Install keeps a bundle the Portal gave (its digest already checked) and
// drops the app's earlier ones.
func (s *Store) Install(id, sum string, data []byte) error {
	if !ValidID(id) || !shaPattern.MatchString(sum) {
		return errors.New("that is not an app's bundle")
	}
	if _, err := Open(data); err != nil {
		return err
	}
	dest := s.bundlePath(id, sum)
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		return err
	}
	part := dest + ".part"
	if err := os.WriteFile(part, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(part, dest); err != nil {
		_ = os.Remove(part)
		return err
	}
	entries, _ := os.ReadDir(filepath.Dir(dest))
	for _, e := range entries {
		if e.Name() != filepath.Base(dest) {
			_ = os.RemoveAll(filepath.Join(filepath.Dir(dest), e.Name()))
		}
	}
	return nil
}

// Prune drops the bundles of every app the Portal no longer lists. What the
// apps kept for themselves stays: an app shared again finds it.
func (s *Store) Prune(listed map[string]bool) {
	entries, _ := os.ReadDir(filepath.Join(s.dir, "bundles"))
	for _, e := range entries {
		if !listed[e.Name()] {
			_ = os.RemoveAll(filepath.Join(s.dir, "bundles", e.Name()))
		}
	}
}

// Open reads a bundle as the files of an app: a zip of at most maxFiles
// files and maxUnpacked bytes, every name a plain relative path.
func Open(data []byte) (*zip.Reader, error) {
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, errors.New("the app's files are not a zip archive")
	}
	if len(reader.File) > maxFiles {
		return nil, errors.New("the app holds too many files")
	}
	var total uint64
	for _, f := range reader.File {
		total += f.UncompressedSize64
		name := f.Name
		if strings.HasSuffix(name, "/") {
			continue
		}
		if !validName(name) {
			return nil, fmt.Errorf("the app's files name %q, which is not a plain path", name)
		}
	}
	if total > maxUnpacked {
		return nil, errors.New("the app's files are too large")
	}
	return reader, nil
}

// validName is a relative slash path with no empty, . or .. part and no backslash or colon.
func validName(name string) bool {
	if name == "" || strings.ContainsAny(name, `\:`) || path.Clean(name) != name || strings.HasPrefix(name, "/") {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

// ---- grants ---------------------------------------------------------------------

// Folder is a folder the member picked for an app.
type Folder struct {
	ID   string `json:"id"`
	Path string `json:"path"`
	Name string `json:"name"`
}

// Grant is what the member allowed one app.
type Grant struct {
	Owner       string    `json:"owner"`       // who owned the app when it was allowed: another owner asks again
	Permissions []string  `json:"permissions"` // as the app named them then
	Folders     []Folder  `json:"folders"`
	At          time.Time `json:"at"`
}

func (s *Store) grantsPath() string { return filepath.Join(s.dir, "grants.json") }

func (s *Store) readGrants() map[string]Grant {
	grants := map[string]Grant{}
	data, err := os.ReadFile(s.grantsPath())
	if err == nil {
		_ = json.Unmarshal(data, &grants)
	}
	return grants
}

func (s *Store) writeGrants(grants map[string]Grant) error {
	return writeJSON(s.grantsPath(), grants)
}

// Grant is what the member allowed the app, and whether they allowed it at all.
func (s *Store) Grant(id string) (Grant, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	g, ok := s.readGrants()[id]
	return g, ok
}

// Allow records that the member allowed the app these permissions; the folders they picked stay.
func (s *Store) Allow(id, owner string, permissions []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	grants := s.readGrants()
	g := grants[id]
	g.Owner = owner
	g.Permissions = append([]string{}, permissions...)
	sort.Strings(g.Permissions)
	if g.Folders == nil {
		g.Folders = []Folder{}
	}
	g.At = time.Now().UTC()
	grants[id] = g
	return s.writeGrants(grants)
}

// Forget takes back everything the member allowed the app; it asks again next time.
func (s *Store) Forget(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	grants := s.readGrants()
	delete(grants, id)
	return s.writeGrants(grants)
}

// AddFolder remembers a folder the member picked for the app; the same folder twice is one.
func (s *Store) AddFolder(id string, folder Folder) (Folder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	grants := s.readGrants()
	g, ok := grants[id]
	if !ok {
		return Folder{}, errors.New("the member has not allowed this app anything")
	}
	for _, f := range g.Folders {
		if strings.EqualFold(filepath.Clean(f.Path), filepath.Clean(folder.Path)) {
			return f, nil
		}
	}
	g.Folders = append(g.Folders, folder)
	grants[id] = g
	return folder, s.writeGrants(grants)
}

// ---- what an app keeps for itself ---------------------------------------------------

func (s *Store) storagePath(id string) string { return filepath.Join(s.DataDir(id), "storage.json") }

func (s *Store) readStorage(id string) map[string]json.RawMessage {
	values := map[string]json.RawMessage{}
	if data, err := os.ReadFile(s.storagePath(id)); err == nil {
		_ = json.Unmarshal(data, &values)
	}
	return values
}

// StorageGet is one value the app kept, or nil.
func (s *Store) StorageGet(id, key string) json.RawMessage {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.readStorage(id)[key]
}

// StorageKeys are the names of what the app kept, in order.
func (s *Store) StorageKeys(id string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	keys := []string{}
	for k := range s.readStorage(id) {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// StorageSet keeps one value (nil drops it), within the app's room.
func (s *Store) StorageSet(id, key string, value json.RawMessage) error {
	if key == "" || len(key) > maxKeyLength {
		return fmt.Errorf("a key is 1 to %d characters", maxKeyLength)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	values := s.readStorage(id)
	if value == nil {
		delete(values, key)
	} else {
		if !json.Valid(value) {
			return errors.New("a value must be JSON")
		}
		values[key] = value
	}
	data, err := json.Marshal(values)
	if err != nil {
		return err
	}
	if len(data) > maxStorage {
		return fmt.Errorf("an app may keep at most %d MB on this computer", maxStorage>>20)
	}
	return writeBytes(s.storagePath(id), data)
}

// ---- the conversations an app started (assistant.go) ----------------------------------

// maxHandOffsKept is how many of an app's conversations Spark remembers: the
// ones it may still read.
const maxHandOffsKept = 50

type handOff struct {
	Assistant    string    `json:"assistant"`
	Conversation string    `json:"conversation"`
	At           time.Time `json:"at"`
}

func (s *Store) handOffsPath(id string) string { return filepath.Join(s.DataDir(id), "handoffs.json") }

func (s *Store) readHandOffs(id string) []handOff {
	var list []handOff
	if data, err := os.ReadFile(s.handOffsPath(id)); err == nil {
		_ = json.Unmarshal(data, &list)
	}
	return list
}

// AddHandOff remembers a conversation the app started.
func (s *Store) AddHandOff(id, assistant, conversation string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := append(s.readHandOffs(id), handOff{Assistant: assistant, Conversation: conversation, At: time.Now().UTC()})
	if len(list) > maxHandOffsKept {
		list = list[len(list)-maxHandOffsKept:]
	}
	return writeJSON(s.handOffsPath(id), list)
}

// HandedOff says whether the app started this conversation.
func (s *Store) HandedOff(id, assistant, conversation string) bool {
	if assistant == "" || conversation == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, h := range s.readHandOffs(id) {
		if h.Assistant == assistant && h.Conversation == conversation {
			return true
		}
	}
	return false
}

func writeJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return writeBytes(path, data)
}

// writeBytes replaces a file in one step so a crash cannot leave half a file.
func writeBytes(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
