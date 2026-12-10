package desktop

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"engineering-flow-platform-spark/internal/autostart"
	"engineering-flow-platform-spark/internal/lorica"
	"engineering-flow-platform-spark/internal/platform"
	"engineering-flow-platform-spark/internal/portalapi"
	"engineering-flow-platform-spark/internal/store"
)

// The settings, and what the page needs to know before it shows anything.

// Environment is what the UI needs to know before it shows anything.
type Environment struct {
	Version       string         `json:"version"`
	Settings      store.Settings `json:"settings"`
	LorPath       string         `json:"lorPath"` // the lor in use; empty when none was found
	LorVersion    string         `json:"lorVersion"`
	LorError      string         `json:"lorError"`
	WorkspaceRoot string         `json:"workspaceRoot"` // where new project folders go
	PortalDefault string         `json:"portalDefault"` // the Portal this build uses when the settings name none
	Browser       bool           `json:"browser"`       // this computer has the engine the browser beside a conversation needs
	SignIn        bool           `json:"signIn"`        // Spark can start itself when the member signs in to the computer
}

func (a *App) demoDir() string { return filepath.Join(a.main.Dir(), "demo") }

// data is the store for agents and history: the demo mode has its own.
func (a *App) data() *store.Store {
	if !a.main.Settings().Demo {
		return a.main
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.demo == nil {
		st, err := store.Open(a.demoDir())
		if err != nil {
			return a.main
		}
		a.demo = st
	}
	return a.demo
}

// lorPath finds lor: the configured path, or lor on PATH.
func lorPath(s store.Settings) string {
	if s.LorPath != "" {
		return s.LorPath
	}
	if found, err := exec.LookPath("lor"); err == nil {
		if abs, err := filepath.Abs(found); err == nil {
			return abs
		}
	}
	return ""
}

func (a *App) lor() *lorica.Client {
	s := a.main.Settings()
	if s.Demo {
		self, _ := os.Executable()
		return &lorica.Client{Path: self, Env: []string{mockEnv + "=1", "MOCKLOR_HOME=" + filepath.Join(a.demoDir(), "lor")}}
	}
	return &lorica.Client{Path: lorPath(s)}
}

// workspaceRoot is where project folders go: the one folder Lorica shares
// folders from with a sandbox, C:\workspace on Windows and the workspace
// folder in the member's home on a Mac. The demo mode has its own.
func (a *App) workspaceRoot() string {
	if a.main.Settings().Demo {
		return filepath.Join(a.demoDir(), "workspace")
	}
	return projectsRootOf(platform.Name())
}

// projectsRootOf is projectsRoot; a test puts a folder of its own in its place.
var projectsRootOf = projectsRoot

// projectsRoot is the folder Lorica shares project folders from on a system;
// empty when a Mac's home folder is not known, and then any folder goes.
func projectsRoot(system string) string {
	if platform.IsWindows(system) {
		return `C:\workspace`
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, "workspace")
}

// Environment reports the settings and whether lor works.
func (a *App) Environment() Environment {
	s := a.main.Settings()
	env := Environment{Version: Version, Settings: s, WorkspaceRoot: a.workspaceRoot(), Browser: browserSupported(), SignIn: autostart.Supported()}
	env.PortalDefault, _ = portalapi.Normalize(PortalURL)
	lor := a.lor()
	if lor.Path == "" {
		env.LorError = "lor was not found"
		return env
	}
	env.LorPath = lor.Path
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	version, err := lor.Version(ctx)
	if err != nil {
		env.LorError = err.Error()
	}
	env.LorVersion = version
	return env
}

// SaveSettings stores the settings. A change of lor or of the demo switch
// drops every connection, since they belong to the old lor.
func (a *App) SaveSettings(s store.Settings) (Environment, error) {
	s.LorPath = strings.TrimSpace(s.LorPath)
	if s.OnClose != store.CloseBackground && s.OnClose != store.CloseQuit {
		s.OnClose = store.CloseAsk
	}
	portal, err := portalapi.Normalize(s.PortalURL)
	if err != nil {
		return a.Environment(), err
	}
	s.PortalURL = portal
	if s.LorPath != "" {
		if info, err := os.Stat(s.LorPath); err != nil || info.IsDir() || !filepath.IsAbs(s.LorPath) {
			return a.Environment(), fmt.Errorf("%s is not a file", s.LorPath)
		}
	}
	before := a.main.Settings()
	if err := a.main.SaveSettings(s); err != nil {
		return a.Environment(), err
	}
	// Stored first: the switch and what Windows or the Mac starts agree,
	// as the switch is put back when the change cannot be made. The rest of
	// the settings still take effect.
	var signIn error
	if before.StartAtSignIn != s.StartAtSignIn {
		if err := autostart.Set(s.StartAtSignIn); err != nil {
			s.StartAtSignIn = before.StartAtSignIn
			_ = a.main.SaveSettings(s)
			signIn = fmt.Errorf("Spark could not change what starts at sign-in: %w", err)
		}
	}
	if before.Demo != s.Demo || before.LorPath != s.LorPath {
		a.shutdown(context.Background())
	} else if before.PortalURL != s.PortalURL && !s.Demo {
		a.toolbox().SetPortal(a.portalAddress()) // a sign-in belongs to one Portal: this ends it
	}
	if before.PortalURL != s.PortalURL && a.used != nil {
		a.used.Drop() // what was used is the old Portal's to know
	}
	if before.PortalURL != s.PortalURL {
		go a.checkForUpdate() // another Portal may offer another build
	}
	if before.NoBrowser != s.NoBrowser {
		a.browserSwitched(s.NoBrowser)
	}
	if before.NoPhones != s.NoPhones {
		a.phonesSwitched()
	}
	if s.Demo {
		a.seedDemo()
	}
	return a.Environment(), signIn
}

// seedDemo gives the demo mode one agent to start with.
func (a *App) seedDemo() {
	st := a.data()
	if len(st.Agents()) > 0 {
		return
	}
	workspace := filepath.Join(a.workspaceRoot(), "demo-project")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		return
	}
	readme := filepath.Join(workspace, "README.md")
	if _, err := os.Stat(readme); err != nil {
		_ = os.WriteFile(readme, []byte("# Demo project\n\nA folder for trying Spark without Lorica.\n"), 0o644)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	lor := a.lor()
	if list, err := lor.List(ctx); err == nil {
		for _, sb := range list {
			if sb.Name == "demo-project" {
				_ = st.PutAgent(store.Agent{Name: sb.Name, Workspace: workspace})
				return
			}
		}
	}
	if _, err := lor.Create(ctx, lorica.CreateOptions{Name: "demo-project", Workspace: workspace}); err == nil {
		_ = st.PutAgent(store.Agent{Name: "demo-project", Workspace: workspace})
	}
}
