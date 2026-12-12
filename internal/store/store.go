// Package store keeps the app's own data on this machine: settings, the list
// of agents it manages, and a copy of each conversation so history can be read
// while a sandbox is stopped and survives the sandbox being deleted.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"engineering-flow-platform-spark/internal/schedule"
)

// Settings are the few things the user can change.
type Settings struct {
	LorPath       string `json:"lorPath"`       // absolute path of lor (lor.exe on Windows)
	Demo          bool   `json:"demo"`          // run against the built-in stand-in instead of Lorica
	Language      string `json:"language"`      // en, zh-Hans or zh-Hant-HK; empty follows the system
	Theme         string `json:"theme"`         // light or dark; empty follows the system
	PortalURL     string `json:"portalUrl"`     // the EFP Portal to take connector settings from; empty for the build's own
	NoBrowser     bool   `json:"noBrowser"`     // assistants may not use the browser beside their conversation
	NoPhones      bool   `json:"noPhones"`      // assistants may not reach the phones plugged into this computer (efp phone)
	StartAtSignIn bool   `json:"startAtSignIn"` // Spark starts in the background when the member signs in to the computer
	OnClose       string `json:"onClose"`       // what closing the window does on Windows: CloseAsk, CloseBackground or CloseQuit
}

// What closing Spark's window does on Windows (Settings.OnClose). A Mac keeps
// its own way: the red button hides Spark, and Quit ends it.
const (
	CloseAsk        = ""           // the member is asked each time
	CloseBackground = "background" // Spark goes on in the notification area
	CloseQuit       = "quit"       // Spark ends
)

// Where an agent's instructions and skills come from.
const (
	KitNone   = ""       // it has none beyond what the sandbox and the project hold
	KitFolder = "folder" // a folder on this computer
	KitType   = "type"   // an assistant type of the EFP Portal
)

// KitChoice says where an agent's instructions and skills come from.
type KitChoice struct {
	Kind     string `json:"kind"`
	Folder   string `json:"folder,omitempty"`   // KitFolder: the folder
	TypeID   string `json:"typeId,omitempty"`   // KitType: the assistant type
	TypeName string `json:"typeName,omitempty"` // its name when it was chosen, to show while signed out
}

// Agent is a sandbox this app manages.
type Agent struct {
	Name      string `json:"name"`      // the sandbox name
	Workspace string `json:"workspace"` // host folder the sandbox sees as /workspace
	Model     string `json:"model"`     // provider/model the user picked; empty for the platform default
	// Title is what the member calls the agent, shown in place of its name;
	// empty when it is shown by its name. The name stays what the sandbox and
	// everything kept of the agent know it by.
	Title string `json:"title,omitempty"`
	// Titles are the display names it had before, the latest first, at most
	// five: a model told one of them is told what the agent is called now.
	Titles []string `json:"titles,omitempty"`
	// Effort is the thinking level the user picked (an OpenCode variant name
	// such as high); empty for the model's default.
	Effort string `json:"effort,omitempty"`
	// McpOff names the MCP servers the user switched off for this agent.
	McpOff []string `json:"mcpOff,omitempty"`
	// Kit is where its instructions and skills come from.
	Kit KitChoice `json:"kit"`
	// Main marks the member's main assistant: the one they talk to in one
	// conversation, which hands work to the others (errand.go). At most one
	// agent has it.
	Main bool `json:"main,omitempty"`
	// MainSession is the main assistant's one conversation; empty until its
	// first message.
	MainSession string `json:"mainSession,omitempty"`
	// MainRuled is the conversation Spark gave the main assistant's rules,
	// from which they are taken again when it is that no longer.
	MainRuled string `json:"mainRuled,omitempty"`
	// Stopped says the member stopped its sandbox with Spark's Stop, and
	// nothing has started it since. An errand left under way does not start
	// it again when Spark starts.
	Stopped bool `json:"stopped,omitempty"`
}

// Store reads and writes JSON files under one folder.
type Store struct {
	dir string
	mu  sync.Mutex
}

// Open uses dir, creating it when missing.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return &Store{dir: dir}, nil
}

// Dir is the folder the store keeps its files in.
func (s *Store) Dir() string { return s.dir }

// DefaultDir is the app's folder under the user's roaming profile.
func DefaultDir() string {
	base, err := os.UserConfigDir()
	if err != nil {
		base = os.TempDir()
	}
	return filepath.Join(base, "Spark")
}

func (s *Store) read(name string, into any) error {
	data, err := os.ReadFile(filepath.Join(s.dir, name))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(data, into)
}

// write replaces a file in one step so a crash cannot leave half a file.
func (s *Store) write(name string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(s.dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Settings returns the saved settings with defaults filled in.
func (s *Store) Settings() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	settings := Settings{}
	_ = s.read("settings.json", &settings)
	return settings
}

// SaveSettings stores the settings.
func (s *Store) SaveSettings(settings Settings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.write("settings.json", settings)
}

// Agents returns the managed agents in the order they were added.
func (s *Store) Agents() []Agent {
	s.mu.Lock()
	defer s.mu.Unlock()
	agents := []Agent{}
	_ = s.read("agents.json", &agents)
	return agents
}

// Agent finds one managed agent.
func (s *Store) Agent(name string) (Agent, bool) {
	for _, a := range s.Agents() {
		if a.Name == name {
			return a, true
		}
	}
	return Agent{}, false
}

// PutAgent adds an agent or replaces the one with the same name.
func (s *Store) PutAgent(agent Agent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	agents := []Agent{}
	_ = s.read("agents.json", &agents)
	for i := range agents {
		if agents[i].Name == agent.Name {
			agents[i] = agent
			return s.write("agents.json", agents)
		}
	}
	return s.write("agents.json", append(agents, agent))
}

// PutAgentChecked adds an agent as PutAgent does, unless check refuses: it
// sees every agent as stored and may change the one to be added, and the
// read, the check and the write are one step. It returns the agent as stored.
func (s *Store) PutAgentChecked(agent Agent, check func(agent *Agent, all []Agent) error) (Agent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	agents := []Agent{}
	_ = s.read("agents.json", &agents)
	if err := check(&agent, agents); err != nil {
		return agent, err
	}
	for i := range agents {
		if agents[i].Name == agent.Name {
			agents[i] = agent
			return agent, s.write("agents.json", agents)
		}
	}
	return agent, s.write("agents.json", append(agents, agent))
}

// UpdateAgent changes one managed agent in place and returns it as stored.
// The read and the write are one step, so two windows changing different
// things of the same agent at once both keep their change. ok is false when
// there is no such agent.
func (s *Store) UpdateAgent(name string, change func(*Agent)) (agent Agent, ok bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	agents := []Agent{}
	_ = s.read("agents.json", &agents)
	for i := range agents {
		if agents[i].Name == name {
			change(&agents[i])
			return agents[i], true, s.write("agents.json", agents)
		}
	}
	return Agent{}, false, nil
}

// UpdateAgentChecked changes one managed agent in place as UpdateAgent does,
// unless change refuses: it sees every agent as stored, and the read, the
// check and the write are one step. ok is false when there is no such agent.
func (s *Store) UpdateAgentChecked(name string, change func(agent *Agent, all []Agent) error) (agent Agent, ok bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	agents := []Agent{}
	_ = s.read("agents.json", &agents)
	for i := range agents {
		if agents[i].Name == name {
			changed := agents[i]
			if err := change(&changed, agents); err != nil {
				return agents[i], true, err
			}
			agents[i] = changed
			return changed, true, s.write("agents.json", agents)
		}
	}
	return Agent{}, false, nil
}

// RemoveAgent forgets an agent. Its cached conversations stay on disk.
func (s *Store) RemoveAgent(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	agents := []Agent{}
	_ = s.read("agents.json", &agents)
	kept := agents[:0]
	for _, a := range agents {
		if a.Name != name {
			kept = append(kept, a)
		}
	}
	return s.write("agents.json", kept)
}

// Schedules returns the scheduled conversations in the order they were made.
func (s *Store) Schedules() []schedule.Schedule {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.schedulesLocked()
}

func (s *Store) schedulesLocked() []schedule.Schedule {
	list := []schedule.Schedule{}
	_ = s.read("schedules.json", &list)
	return list
}

// Schedule finds one scheduled conversation.
func (s *Store) Schedule(id string) (schedule.Schedule, bool) {
	for _, one := range s.Schedules() {
		if one.ID == id {
			return one, true
		}
	}
	return schedule.Schedule{}, false
}

// PutSchedule adds a scheduled conversation or replaces the one with the same id.
func (s *Store) PutSchedule(one schedule.Schedule) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.schedulesLocked()
	for i := range list {
		if list[i].ID == one.ID {
			list[i] = one
			return s.write("schedules.json", list)
		}
	}
	return s.write("schedules.json", append(list, one))
}

// UpdateSchedule changes one scheduled conversation in place, in one step
// with reading it, and returns it as stored; ok is false when there is none.
// change may say it changed nothing, and nothing is written.
func (s *Store) UpdateSchedule(id string, change func(*schedule.Schedule) bool) (one schedule.Schedule, ok bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.schedulesLocked()
	for i := range list {
		if list[i].ID == id {
			if !change(&list[i]) {
				return list[i], true, nil
			}
			return list[i], true, s.write("schedules.json", list)
		}
	}
	return schedule.Schedule{}, false, nil
}

// RemoveSchedules removes the schedules drop picks, in one step, and says
// how many went.
func (s *Store) RemoveSchedules(drop func(schedule.Schedule) bool) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.schedulesLocked()
	kept := list[:0]
	for _, one := range list {
		if !drop(one) {
			kept = append(kept, one)
		}
	}
	gone := len(list) - len(kept)
	if gone == 0 {
		return 0, nil
	}
	return gone, s.write("schedules.json", kept)
}

// RemoveSchedule forgets a scheduled conversation; the conversations of its
// runs stay with their assistant.
func (s *Store) RemoveSchedule(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.schedulesLocked()
	kept := list[:0]
	for _, one := range list {
		if one.ID != id {
			kept = append(kept, one)
		}
	}
	return s.write("schedules.json", kept)
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9_-]`)

func cachePath(agent, name string) string {
	return filepath.Join("cache", cacheName(agent), cacheName(name)+".json")
}

// cacheName is a name as a file or folder of the cache has it: what is not an
// ASCII letter, a digit, - or _ becomes _, and a name Windows keeps for a
// device, where nothing can be written, gets a ~ after it, which no other
// name has.
func cacheName(name string) string {
	name = unsafeName.ReplaceAllString(name, "_")
	if DeviceName(name) {
		name += "~"
	}
	return name
}

// DeviceName says whether Windows keeps a name for a device, in any case: no
// file or folder can be called so. CON, PRN, AUX, NUL, COM0 to COM9 and LPT0
// to LPT9.
func DeviceName(name string) bool {
	switch name = strings.ToLower(name); {
	case name == "con", name == "prn", name == "aux", name == "nul":
		return true
	case len(name) == 4 && (strings.HasPrefix(name, "com") || strings.HasPrefix(name, "lpt")):
		return name[3] >= '0' && name[3] <= '9'
	}
	return false
}

// SaveCache keeps a copy of an agent's session list ("sessions") or of one
// session's messages (the session id).
func (s *Store) SaveCache(agent, name string, value any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.write(cachePath(agent, name), value)
}

// LoadCache reads a copy saved by SaveCache; into is left alone when there is none.
func (s *Store) LoadCache(agent, name string, into any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.read(cachePath(agent, name), into)
}

// CacheStamp names the version of a copy saved by SaveCache, by its size and
// the time it was written; empty when there is none.
func (s *Store) CacheStamp(agent, name string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	info, err := os.Stat(filepath.Join(s.dir, cachePath(agent, name)))
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%d-%d", info.Size(), info.ModTime().UnixNano())
}

// DropCache removes one cached session.
func (s *Store) DropCache(agent, name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = os.Remove(filepath.Join(s.dir, cachePath(agent, name)))
}
