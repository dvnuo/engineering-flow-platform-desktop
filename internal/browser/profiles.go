package browser

// Profiles: sets of sign-ins of the browser's own. The shared profile is the
// browser's first, which every tab opens in unless it names another: what the
// member signs in to there is signed in for every assistant. A named profile
// keeps cookies and sign-ins of its own, apart from the shared one and from
// each other, so that one site can be open with several accounts at once (an
// AWS console for each account). Profiles belong to this computer, like the
// shared one, and every assistant may open tabs in them.
//
// Each profile keeps what pages store in storage of the engine's, named by a
// UUID (a WebView2 profile on Windows, a WebKit data store on a Mac). Clearing
// a profile gives it new, empty storage at once; the old one is removed when
// the engine lets go of it, at the latest when Spark next starts.

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
)

// Profile is a named set of sign-ins, as the member sees it.
type Profile struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color"`
}

// SharedProfile is the name the assistant gives the shared profile.
const SharedProfile = "shared"

// profileColors are the colours a profile can show in, in the order new ones take them.
var profileColors = []string{"blue", "green", "orange", "purple", "red", "teal", "pink", "gray"}

// maxProfiles is how many named profiles the browser keeps.
const maxProfiles = 12

const profilesFile = "profiles.json"

type storedProfile struct {
	Profile
	Store string `json:"store"` // the engine's name for its storage: a UUID, new after each clear
}

type profileList struct {
	Profiles []storedProfile `json:"profiles"`
	// Stale are stores left behind by a profile cleared or deleted, removed
	// once the engine lets go of them.
	Stale []string `json:"stale,omitempty"`
}

// storeRemover is an engine that can remove a profile's storage once no page
// uses it; it says whether the storage is gone.
type storeRemover interface {
	removeStore(store string) bool
}

// profileList is the list as kept on disk; m.profMu is held.
func (m *Manager) profilesLocked() *profileList {
	if m.profiles != nil {
		return m.profiles
	}
	l := &profileList{}
	path := filepath.Join(m.o.Dir, profilesFile)
	if b, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(b, l); err != nil {
			// A list that cannot be read is kept aside, not written over: the
			// stores it names are still on disk.
			*l = profileList{}
			_ = os.Rename(path, path+".bad")
		}
	}
	// What a hand or an older Spark left that cannot be a profile is dropped.
	l.Profiles = slices.DeleteFunc(l.Profiles, func(p storedProfile) bool { return p.ID == "" || !isUUID(p.Store) || cleanName(p.Name) == "" })
	l.Stale = slices.DeleteFunc(l.Stale, func(s string) bool { return !isUUID(s) })
	m.profiles = l
	return l
}

// saveProfilesLocked writes the list; m.profMu is held.
func (m *Manager) saveProfilesLocked() error {
	b, err := json.MarshalIndent(m.profiles, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(m.o.Dir, 0o755); err != nil {
		return err
	}
	path := filepath.Join(m.o.Dir, profilesFile)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Profiles are the named profiles, in the order they were made.
func (m *Manager) Profiles() []Profile {
	m.profMu.Lock()
	defer m.profMu.Unlock()
	return m.profileViewsLocked()
}

func (m *Manager) profileViewsLocked() []Profile {
	l := m.profilesLocked()
	out := make([]Profile, 0, len(l.Profiles))
	for _, p := range l.Profiles {
		out = append(out, p.Profile)
	}
	return out
}

// told tells Spark's page the profiles as they are now.
func (m *Manager) toldProfiles() {
	if m.o.Profiles != nil {
		m.o.Profiles(m.Profiles())
	}
}

// cleanName is a profile's or a sign-in's name as kept: trimmed, with no
// control characters; "" when it is not one.
// cleanName is a name as typed, with its runs of spaces made one; "" for
// one with a control character in it.
func cleanName(name string) string {
	if strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return ""
	}
	return strings.Join(strings.Fields(name), " ")
}

func reservedProfileName(name string) bool {
	switch strings.ToLower(name) {
	case SharedProfile, "default", "共享", "共用":
		return true
	}
	return false
}

// checkProfileName says why name cannot be a profile's other than the one
// numbered except ("" for a new one).
func (m *Manager) checkProfileNameLocked(name, except string) (string, error) {
	name = cleanName(name)
	switch n := len([]rune(name)); {
	case n == 0:
		return "", errors.New("name the profile")
	case n > 40:
		return "", errors.New("a profile's name is at most 40 characters")
	}
	if reservedProfileName(name) {
		return "", fmt.Errorf("%q is the shared profile's name: name the profile otherwise", name)
	}
	for _, p := range m.profilesLocked().Profiles {
		if p.ID != except && strings.EqualFold(p.Name, name) {
			return "", fmt.Errorf("there is a profile named %q already", p.Name)
		}
	}
	return name, nil
}

func pickColor(color string, l *profileList) string {
	if slices.Contains(profileColors, color) {
		return color
	}
	return profileColors[len(l.Profiles)%len(profileColors)]
}

// AddProfile makes a named profile; color is one of the browser's colours,
// or "" for the next.
func (m *Manager) AddProfile(name, color string) (Profile, error) {
	m.profMu.Lock()
	clean, err := m.checkProfileNameLocked(name, "")
	if err != nil {
		m.profMu.Unlock()
		return Profile{}, err
	}
	l := m.profilesLocked()
	if len(l.Profiles) >= maxProfiles {
		m.profMu.Unlock()
		return Profile{}, fmt.Errorf("%d profiles are kept, as many as the browser keeps: delete one first", maxProfiles)
	}
	p := storedProfile{Profile: Profile{ID: randomID(), Name: clean, Color: pickColor(color, l)}, Store: newUUID()}
	l.Profiles = append(l.Profiles, p)
	err = m.saveProfilesLocked()
	if err != nil {
		l.Profiles = l.Profiles[:len(l.Profiles)-1]
	}
	m.profMu.Unlock()
	if err != nil {
		return Profile{}, err
	}
	m.toldProfiles()
	return p.Profile, nil
}

// SaveProfile renames a profile, or gives it another colour.
func (m *Manager) SaveProfile(id, name, color string) error {
	m.profMu.Lock()
	clean, err := m.checkProfileNameLocked(name, id)
	if err != nil {
		m.profMu.Unlock()
		return err
	}
	l := m.profilesLocked()
	i := slices.IndexFunc(l.Profiles, func(p storedProfile) bool { return p.ID == id })
	if i < 0 {
		m.profMu.Unlock()
		return errors.New("there is no such profile")
	}
	was := l.Profiles[i]
	l.Profiles[i].Name = clean
	if slices.Contains(profileColors, color) {
		l.Profiles[i].Color = color
	}
	if err = m.saveProfilesLocked(); err != nil {
		l.Profiles[i] = was
	}
	m.profMu.Unlock()
	if err != nil {
		return err
	}
	m.toldProfiles()
	m.emitAll() // the tabs in it show its new name
	return nil
}

// ClearProfile closes the profile's tabs and forgets what it kept: sign-ins,
// cookies, what pages stored. Its tabs open with nothing kept from now on.
func (m *Manager) ClearProfile(id string) error {
	if err := m.dropProfile(id, false); err != nil {
		return err
	}
	m.emitAll()
	return nil
}

// DeleteProfile closes the profile's tabs, forgets what it kept, and the profile.
func (m *Manager) DeleteProfile(id string) error {
	if err := m.dropProfile(id, true); err != nil {
		return err
	}
	m.toldProfiles()
	m.emitAll()
	return nil
}

func (m *Manager) dropProfile(id string, gone bool) error {
	if id == "" {
		return errors.New("the shared profile is cleared with the browser's data")
	}
	m.profMu.Lock()
	l := m.profilesLocked()
	i := slices.IndexFunc(l.Profiles, func(p storedProfile) bool { return p.ID == id })
	if i < 0 {
		m.profMu.Unlock()
		return errors.New("there is no such profile")
	}
	was := *l
	was.Profiles, was.Stale = slices.Clone(l.Profiles), slices.Clone(l.Stale)
	old := l.Profiles[i].Store
	if gone {
		l.Profiles = slices.Delete(l.Profiles, i, i+1)
	} else {
		l.Profiles[i].Store = newUUID()
	}
	l.Stale = append(l.Stale, old)
	if err := m.saveProfilesLocked(); err != nil {
		*l = was
		m.profMu.Unlock()
		return err
	}
	m.profMu.Unlock()
	// Its pages close first: the engine lets go of the storage after its last page.
	m.closeProfileTabs(id)
	go m.sweepStores(20)
	return nil
}

// closeProfileTabs closes every tab of every assistant open in the profile.
func (m *Manager) closeProfileTabs(id string) {
	for _, t := range m.allTabs() {
		if t.profile != id {
			continue
		}
		b := t.b
		if b.count() <= 1 {
			m.Close(b.agent)
		} else {
			b.remove(t)
		}
	}
}

// sweepStores removes the stale stores the engine lets go of, trying again a
// while for those it still holds; the rest wait for the next start.
func (m *Manager) sweepStores(tries int) {
	r, ok := m.engine.(storeRemover)
	if !ok {
		return
	}
	for try := 0; ; try++ {
		m.profMu.Lock()
		stale := slices.Clone(m.profilesLocked().Stale)
		m.profMu.Unlock()
		if len(stale) == 0 {
			return
		}
		var removed []string
		for _, s := range stale {
			if m.storeInUse(s) {
				continue
			}
			if r.removeStore(s) {
				removed = append(removed, s)
			}
		}
		if len(removed) > 0 {
			m.profMu.Lock()
			l := m.profilesLocked()
			l.Stale = slices.DeleteFunc(l.Stale, func(s string) bool { return slices.Contains(removed, s) })
			_ = m.saveProfilesLocked()
			left := len(l.Stale)
			m.profMu.Unlock()
			if left == 0 {
				return
			}
		}
		if try+1 >= tries {
			return
		}
		m.mu.Lock()
		closed := m.closed
		m.mu.Unlock()
		if closed {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// storeInUse says whether a page of a tab keeps what it stores in store.
func (m *Manager) storeInUse(store string) bool {
	for _, t := range m.allTabs() {
		if t.store == store && t.current() != nil {
			return true
		}
	}
	return false
}

// rotateStores gives every named profile new, empty storage, for the
// browser's data cleared: the old storage is stale.
func (m *Manager) rotateStores() {
	m.profMu.Lock()
	defer m.profMu.Unlock()
	l := m.profilesLocked()
	for i := range l.Profiles {
		l.Stale = append(l.Stale, l.Profiles[i].Store)
		l.Profiles[i].Store = newUUID()
	}
	_ = m.saveProfilesLocked()
}

// staleStores are the stores waiting to be removed.
func (m *Manager) staleStores() []string {
	m.profMu.Lock()
	defer m.profMu.Unlock()
	return slices.Clone(m.profilesLocked().Stale)
}

// forgetStale drops stores from the stale list: they are gone.
func (m *Manager) forgetStale(gone []string) {
	if len(gone) == 0 {
		return
	}
	m.profMu.Lock()
	defer m.profMu.Unlock()
	l := m.profilesLocked()
	l.Stale = slices.DeleteFunc(l.Stale, func(s string) bool { return slices.Contains(gone, s) })
	_ = m.saveProfilesLocked()
}

// profile is the profile numbered id: the shared one for "".
func (m *Manager) profile(id string) (storedProfile, bool) {
	if id == "" {
		return storedProfile{}, true
	}
	m.profMu.Lock()
	defer m.profMu.Unlock()
	for _, p := range m.profilesLocked().Profiles {
		if p.ID == id {
			return p, true
		}
	}
	return storedProfile{}, false
}

// profileNamed is the profile the assistant names: any name kept for the
// shared one ("shared", "default", 共享, 共用) is the shared one.
func (m *Manager) profileNamed(name string) (storedProfile, bool) {
	name = cleanName(name)
	if reservedProfileName(name) {
		return storedProfile{}, true
	}
	m.profMu.Lock()
	defer m.profMu.Unlock()
	for _, p := range m.profilesLocked().Profiles {
		if strings.EqualFold(p.Name, name) {
			return p, true
		}
	}
	return storedProfile{}, false
}

// profileLabel is how the assistant reads a profile's name.
func (m *Manager) profileLabel(id string) string {
	if id == "" {
		return SharedProfile
	}
	if p, ok := m.profile(id); ok {
		return p.Name
	}
	return "a deleted profile"
}

// ---- an app's own profiles ----
//
// An app's browser never opens the member's profiles, which keep what the
// member and the assistants signed in to: its tabs open in profiles of its
// own, with storage of their own, which go with the browser. Its first one
// answers to the shared profile's names.

// ownPrefix starts the id of a profile of an app's own.
const ownPrefix = "app-"

// profileByID is the profile numbered id for b: the member's for an
// assistant ("" for the shared one), one of the app's own for an app ("" for
// its first, made when it is not there yet).
func (b *agentBrowser) profileByID(id string) (storedProfile, bool) {
	if !IsApp(b.agent) {
		return b.m.profile(id)
	}
	if id == "" {
		p, err := b.makeProfile(SharedProfile)
		return p, err == nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, p := range b.own {
		if p.ID == id {
			return p, true
		}
	}
	return storedProfile{}, false
}

// lookupProfile is the profile name names for b, if it is there.
func (b *agentBrowser) lookupProfile(name string) (storedProfile, bool) {
	if !IsApp(b.agent) {
		return b.m.profileNamed(name)
	}
	name = ownName(name)
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, p := range b.own {
		if strings.EqualFold(p.Name, name) {
			return p, true
		}
	}
	return storedProfile{}, false
}

// makeProfile is the profile name names for b, made empty when it is not
// there: one of the member's for an assistant, one of the app's own for an app.
func (b *agentBrowser) makeProfile(name string) (storedProfile, error) {
	if p, ok := b.lookupProfile(name); ok {
		return p, nil
	}
	if !IsApp(b.agent) {
		added, err := b.m.AddProfile(name, "")
		if err != nil {
			return storedProfile{}, err
		}
		return storedProfile{Profile: added}, nil
	}
	name = ownName(name)
	switch n := len([]rune(name)); {
	case n == 0:
		return storedProfile{}, errors.New("name the profile")
	case n > 40:
		return storedProfile{}, errors.New("a profile's name is at most 40 characters")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, p := range b.own { // made meanwhile
		if strings.EqualFold(p.Name, name) {
			return p, nil
		}
	}
	switch {
	case b.gone:
		return storedProfile{}, errors.New("the browser was closed")
	case len(b.own) >= maxProfiles:
		return storedProfile{}, fmt.Errorf("%d profiles are open, as many as the browser keeps for an app", maxProfiles)
	}
	p := storedProfile{Profile: Profile{ID: ownPrefix + randomID(), Name: name, Color: "gray"}, Store: newUUID()}
	b.own = append(b.own, p)
	return p, nil
}

// ownName is a profile's name as an app's browser keeps it: the shared
// profile's names are its first one's.
func ownName(name string) string {
	name = cleanName(name)
	if name == "" || reservedProfileName(name) {
		return SharedProfile
	}
	return name
}

// profileName is how a profile numbered id of b reads.
func (b *agentBrowser) profileName(id string) string {
	if !IsApp(b.agent) {
		return b.m.profileLabel(id)
	}
	if id == "" {
		return SharedProfile
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, p := range b.own {
		if p.ID == id {
			return p.Name
		}
	}
	return "a closed profile"
}

// dropOwn forgets the profiles of an app's browser that was closed, and
// removes their storage once the engine lets go of it.
func (m *Manager) dropOwn(b *agentBrowser) {
	b.mu.Lock()
	own := b.own
	b.own = nil
	b.mu.Unlock()
	if len(own) == 0 {
		return
	}
	m.profMu.Lock()
	l := m.profilesLocked()
	for _, p := range own {
		l.Stale = append(l.Stale, p.Store)
	}
	_ = m.saveProfilesLocked()
	m.profMu.Unlock()
	go m.sweepStores(20)
}

// emitAll tells the panel of every assistant's browser again.
func (m *Manager) emitAll() {
	m.mu.Lock()
	browsers := make([]*agentBrowser, 0, len(m.browsers))
	for _, b := range m.browsers {
		browsers = append(browsers, b)
	}
	m.mu.Unlock()
	for _, b := range browsers {
		b.emit()
	}
}

func newUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = b[6]&0x0f | 0x40 // version 4
	b[8] = b[8]&0x3f | 0x80 // the variant of RFC 9562
	return fmt.Sprintf("%X-%X-%X-%X-%X", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func isUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, r := range s {
		switch i {
		case 8, 13, 18, 23:
			if r != '-' {
				return false
			}
		default:
			if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f' || r >= 'A' && r <= 'F') {
				return false
			}
		}
	}
	return true
}
