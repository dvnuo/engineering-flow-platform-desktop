package hosttools

// mobile-auto, the BrowserStack connector's tool, drives real Android and iOS
// devices in BrowserStack's cloud, and the member's own phones, emulators and
// simulators on this computer (localdevices.go): it uploads a build, starts a
// device, observes the screen, taps and types, and records and replays tests.
// Four things set it apart from the connectors' other tools.
//
// It outlives its own commands. A device it holds for the agent is kept alive
// by a helper it starts in the background, and a private network by
// BrowserStack Local, the tunnel it starts too; both keep running after the
// command that started them has answered. On Windows a tool's job ends
// everything the tool started (proc_windows.go), so mobile-auto runs in a job
// the connector keeps instead (holder), and its configuration and state stay
// on this PC between runs, in the connector's state folder. The helpers are
// stopped and the folder goes when the settings change, the connector is
// switched off, or the member signs out (applyLocked).
//
// Those helpers read the configuration after the command has ended, so it
// cannot be a file of one run, and they cannot read the credentials from the
// environment of a command that is gone. So mobile-auto gets a file of its own
// with the credentials in it, readable by the member alone, in the state
// folder; the connector's file keeps the references.
//
// It types into the device what the environment holds: --text-env names a
// variable whose value it types without printing it, which a screenshot then
// shows. So it runs with a few of this PC's variables that say where things
// are, not the member's whole environment, and with no credential of a
// connector in it; the one exception is the connectors' proxy's user name and
// password, which mobile-auto reads from nowhere else (proxy.go). --text-env
// itself is refused: the test secrets it is for are not given to this PC.
//
// It reads and writes files by name, many of them (--file, --out, --dir,
// --plan, --matrix, ...). So, as for gh and inspect-image, every argument but
// the text of a text option must stay in the project folder, and its own
// artifacts go to a folder in it too.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

const mobileAutoTool = "mobile-auto"

// mobileAutoArtifacts is where, in the app's folder in the project, mobile-auto
// keeps the artifacts it collects (MOBILE_AUTO_ARTIFACTS_DIR).
var mobileAutoArtifacts = filepath.Join("mobile-auto", "artifacts")

// mobileAutoText are mobile-auto's options whose value is text, not a file:
// what to type, find or name, identifiers, durations and addresses. Every
// other argument is read as a path (mobileAutoOutside).
var mobileAutoText = map[string]bool{}

func init() {
	for _, name := range strings.Fields(`
		accessibility-id app app-id app-url appium-using appium-value build build-id case classification
		container-ref contains custom-id deadline device direction duration edge equals fallback find-timeout
		form-factor format from-ref from-url hold-for id id-prefix issue kind label language launch-alert-wait
		link local-identifier manufacturer min-os-version mode name nearby-text network note os-version owner
		package parent-text platform poll-interval profile project project-id reason ref resource-id role
		run-id run-label scenario secret-mode session-id status strategy tag target-text text tier timeout
		title to-ref tracking ttl until-gone until-visible url var video-timeout viewport wait-gone
		wait-timeout wait-visible within-text`) {
		mobileAutoText["--"+name] = true
	}
}

// mobileAutoRefused says why mobile-auto is not run with these arguments, or "" when it is.
func mobileAutoRefused(args []string) string {
	var words []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		name, _, valued := strings.Cut(arg, "=")
		switch {
		case name == "--config":
			return "mobile-auto --config is not run by Spark: mobile-auto reads the settings of the BrowserStack connector, which Spark gives it"
		case name == "--text-env":
			return "mobile-auto --text-env is not run by Spark: test secrets are not given to this PC. Pass the text with --text, or pipe it in with --text-stdin"
		case mobileAutoText[name]:
			if !valued {
				i++ // the option's text is no command
			}
		case !strings.HasPrefix(arg, "-"):
			words = append(words, strings.ToLower(arg))
		}
	}
	// Any word, not only the first: the value of an option that is not text
	// is among the words too, and can come before the command.
	for i, word := range words {
		if internalCommand.MatchString(word) {
			return "mobile-auto " + word + " is not run by Spark: mobile-auto starts it itself"
		}
		if word != "auth" {
			continue
		}
		for _, next := range words[i+1:] {
			if next == "login" || next == "logout" {
				return "mobile-auto auth " + next + " is not run by Spark: the BrowserStack account is the BrowserStack connector's on the EFP Portal"
			}
		}
	}
	return ""
}

// internalCommand is the name of a command mobile-auto runs itself, such as
// _keepalive, the helper that keeps a device held.
var internalCommand = regexp.MustCompile(`^_[a-z][a-z0-9-]*$`)

// mobileAutoOutside names the first argument of mobile-auto that would have
// it read or write a file outside the project folder, or "" when there is
// none: every argument but the text of a text option is read as a path
// (filesOutside).
func mobileAutoOutside(args []string, dir, workspace string) string {
	return filesOutside(args, mobileAutoText, dir, workspace)
}

// mobileAutoEnvNames are the variables of this PC that mobile-auto gets: where
// the system, the member's folders and the temporary folder are, and the
// BrowserStack Local program the member installed. Nothing else of the app's
// environment is passed on (see the note at the top).
var mobileAutoEnvNames = map[string][]string{
	"windows": {
		"SystemRoot", "SystemDrive", "windir", "TEMP", "TMP", "USERPROFILE", "HOMEDRIVE", "HOMEPATH",
		"USERNAME", "USERDOMAIN", "APPDATA", "LOCALAPPDATA", "ProgramData", "ProgramFiles", "ProgramFiles(x86)",
		"ProgramW6432", "CommonProgramFiles", "CommonProgramFiles(x86)", "CommonProgramW6432", "ComSpec",
		"PATHEXT", "OS", "COMPUTERNAME", "NUMBER_OF_PROCESSORS", "PROCESSOR_ARCHITECTURE", "PUBLIC", "ALLUSERSPROFILE",
		"BROWSERSTACK_LOCAL_BINARY",
	},
	"other": {"HOME", "USER", "LOGNAME", "TMPDIR", "SHELL", "LANG", "LC_ALL", "LC_CTYPE", "BROWSERSTACK_LOCAL_BINARY"},
}

func mobileAutoHostEnv() []string {
	names := mobileAutoEnvNames["other"]
	if runtime.GOOS == "windows" {
		names = mobileAutoEnvNames["windows"]
	}
	var env []string
	for _, name := range names {
		if value, ok := os.LookupEnv(name); ok && value != "" {
			env = append(env, name+"="+value)
		}
	}
	return env
}

// mobileAutoReference is a credential's reference anywhere in the
// configuration: the whole of a value, as the Portal writes one.
var mobileAutoReference = regexp.MustCompile(`^\$\{(EFPD_[A-Z0-9_]{1,56})\}$`)

// withSecrets is value with every reference to one of secrets replaced by its value.
func withSecrets(value any, secrets map[string]string) any {
	switch v := value.(type) {
	case map[string]any:
		for key, item := range v {
			v[key] = withSecrets(item, secrets)
		}
		return v
	case []any:
		for i, item := range v {
			v[i] = withSecrets(item, secrets)
		}
		return v
	case string:
		if m := mobileAutoReference.FindStringSubmatch(strings.TrimSpace(v)); m != nil {
			if secret, ok := secrets[m[1]]; ok {
				return secret
			}
		}
	}
	return value
}

// unfilled says whether a reference to a credential is left in value.
func unfilled(value any) bool {
	switch v := value.(type) {
	case map[string]any:
		for _, item := range v {
			if unfilled(item) {
				return true
			}
		}
	case []any:
		for _, item := range v {
			if unfilled(item) {
				return true
			}
		}
	case string:
		return mobileAutoReference.MatchString(strings.TrimSpace(v))
	}
	return false
}

// mobileAutoLocked gives a launch of mobile-auto its configuration, with the
// credentials in it, and its environment: a few of this PC's variables, the
// proxy, and where its state is. The configuration is written when it is not
// there yet or the settings changed, and kept for the helpers mobile-auto
// leaves running.
func (m *Manager) mobileAutoLocked(c Connector, launch *Launch) error {
	if !safeName(c.ID) {
		return errors.New("the EFP Portal named the connector oddly")
	}
	var config map[string]any
	if err := json.Unmarshal(c.Config, &config); err != nil || config == nil {
		return fmt.Errorf("the EFP Portal's settings for %s could not be read", c.Title)
	}
	if _, ok := config[mobileAutoTool].(map[string]any); !ok {
		return fmt.Errorf("the EFP Portal's settings for %s hold no BrowserStack account and no phones of this computer", c.Title)
	}
	filled := withSecrets(config, c.Secrets)
	if unfilled(filled) {
		// mobile-auto would take the reference itself for the access key.
		return fmt.Errorf("the EFP Portal's settings for %s name a credential it did not send. Sign in again", c.Title)
	}
	section, _ := filled.(map[string]any)[mobileAutoTool].(map[string]any)
	local := m.localDevicesLocked(section)
	// The connectors' proxy, where mobile-auto and BrowserStack Local read it;
	// the user name and password go into the environment (proxy.go).
	proxyCredentials := m.proxy.mobileAutoProxy(section)
	data, err := json.MarshalIndent(filled, "", "  ") // JSON, which mobile-auto's YAML reader takes as it is
	if err != nil {
		return err
	}
	state := m.stateDir(c.ID)
	if err := os.MkdirAll(state, 0o700); err != nil {
		return err
	}
	path := filepath.Join(state, mobileAutoTool+".yaml")
	if old, err := os.ReadFile(path); err != nil || string(old) != string(data) {
		if err := writeFile(path, data, 0o600); err != nil {
			return err
		}
	}
	var program []string
	for _, pair := range launch.Env {
		if name, _, _ := strings.Cut(pair, "="); strings.EqualFold(name, "PATH") {
			program = []string{pair}
		}
	}
	env := append(mobileAutoHostEnv(), program...)
	env = append(env, m.proxyEnvLocked(c.Hosts)...)
	env = append(env, proxyCredentials...)
	launch.Env = append(env,
		"EFP_CONFIG="+path,
		"MOBILE_AUTO_STATE_DIR="+filepath.Join(state, mobileAutoTool),
	)
	launch.Hold = m.holderLocked(c.ID)
	if local != nil {
		launch.Prepare = m.appiumFor(section, local, filled, path)
	}
	return nil
}

// holderLocked keeps what a connector's tool leaves running (mobile-auto's
// device keeper and BrowserStack Local).
func (m *Manager) holderLocked(id string) *holder {
	if m.helpers == nil {
		m.helpers = map[string]*holder{}
	}
	h := m.helpers[id]
	if h == nil {
		h = &holder{}
		m.helpers[id] = h
	}
	return h
}

// endHelpersLocked stops what a connector's tool left running: its settings,
// and the state the helpers read, are about to go. A device held for the
// agent is let go by BrowserStack once its idle time has passed.
func (m *Manager) endHelpersLocked(id string) {
	if h := m.helpers[id]; h != nil {
		h.end()
	}
}

// mobileAutoArtifactsEnv is where mobile-auto keeps its artifacts for a
// project, as its environment says it, or why it cannot keep them there: a
// link in the way would have it write elsewhere on this PC.
func (r *Runner) mobileAutoArtifactsEnv() (string, error) {
	dir := filepath.Join(r.Folder, mobileAutoArtifacts)
	if !within(dir, r.Workspace) || throughLink(dir, r.Workspace) {
		return "", fmt.Errorf("mobile-auto keeps its files in %s/%s, and a link there leads outside the project folder. Remove it",
			guestFolder, filepath.ToSlash(mobileAutoArtifacts))
	}
	// mobile-auto writes into folders of its own in there, which the sandbox
	// could have made first as links.
	if place := linkUnder(dir); place != "" {
		rel, _ := filepath.Rel(r.Workspace, place)
		return "", fmt.Errorf("mobile-auto keeps its files in %s/%s, and %s/%s is a link, which leads outside the project folder. Remove it",
			guestFolder, filepath.ToSlash(mobileAutoArtifacts), "/workspace", filepath.ToSlash(rel))
	}
	return "MOBILE_AUTO_ARTIFACTS_DIR=" + dir, nil
}

// linkUnder is the first link, or junction, anywhere in a folder, or "" when
// there is none or no folder.
func linkUnder(dir string) string {
	found := ""
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || path == dir {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			found = path
		} else if d.Type()&fs.ModeIrregular != 0 { // a junction; a file kept in the cloud is irregular too
			if _, err := os.Readlink(path); err == nil {
				found = path
			}
		}
		if found != "" {
			return filepath.SkipAll
		}
		return nil
	})
	return found
}
