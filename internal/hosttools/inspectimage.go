package hosttools

// inspect-image, the Image analysis connector's tool, has AI Platform's vision
// model read one image: a screenshot, a photo, a diagram. Two things set it
// apart from the connectors' other tools.
//
// It signs in to AI Platform itself. It trades the account in its
// configuration for a short-lived token, keeps the token in a file
// (ai_platform.auth.token_file) and rewrites its configuration file each time
// it gets one. The connector's file is read-only (applyLocked), so each run
// gets a copy of its own, made for it and removed after it. The token lives in
// the connector's state folder, under a name made from the settings, and the
// folder goes when the settings change: a token is never used with an account
// it was not made for.
//
// It reads and writes files by name: the image, a prompt file, --out, and a
// whole other configuration with --config. The image goes to AI Platform, so a
// path out of the project folder would send a file of this PC the sandbox
// cannot see, and --out could write anywhere. So its files must be in the
// project folder, and --config is not run.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const inspectImageTool = "inspect-image"

// inspectImageText are inspect-image's options whose value is text, not a file.
var inspectImageText = map[string]bool{
	"--prompt": true, "--model": true, "--reasoning": true, "--preset": true, "--timeout": true, "--format": true,
}

// inspectImageRefused says why inspect-image is not run with these arguments, or "" when it is.
func inspectImageRefused(args []string) string {
	var words []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		name, _, valued := strings.Cut(arg, "=")
		switch {
		case name == "--config":
			return "inspect-image --config is not run by Spark: inspect-image reads the settings of the Image analysis connector, which Spark gives it"
		case inspectImageText[name]:
			if !valued {
				i++ // the option's text is no command
			}
		case !strings.HasPrefix(arg, "-"):
			words = append(words, strings.ToLower(arg))
		}
	}
	// Any later word: the value of an option such as --provider can come
	// between auth and login, and is a word here too.
	if len(words) >= 2 && words[0] == "auth" {
		for _, word := range words[1:] {
			if word == "login" || word == "logout" {
				return "inspect-image auth " + word + " is not run by Spark: the sign-in to AI Platform is the Image analysis connector's on the EFP Portal"
			}
		}
	}
	return ""
}

// inspectImageOutside names the first argument of inspect-image that would
// have it read or write a file outside the project folder, or "" when there is
// none (filesOutside).
func inspectImageOutside(args []string, dir, workspace string) string {
	return filesOutside(args, inspectImageText, dir, workspace)
}

// filesOutside names the first argument of a tool that would have it read or
// write a file outside the project folder, or "" when there is none. Every
// argument but the text of a text option is read as a path, as for gh
// (pathOutside). A path that passes through a link in the project folder
// counts as outside, wherever the link leads: the sandbox can make links there.
func filesOutside(args []string, text map[string]bool, dir, workspace string) string {
	var files []string
	for i := 0; i < len(args); i++ {
		name, _, valued := strings.Cut(args[i], "=")
		if text[name] {
			if !valued {
				i++
			}
			continue
		}
		files = append(files, args[i])
	}
	if arg := pathOutside(files, dir, []string{workspace}); arg != "" {
		return arg
	}
	for _, arg := range files {
		for _, c := range argPaths(arg) {
			if c != "" && throughLink(ghPlace(c, dir), workspace) {
				return arg
			}
		}
	}
	return ""
}

// throughLink says whether path, which is in folder, gets there through a
// link below folder: a symbolic link, or on Windows a junction, which Go does
// not count as one. The part of path that does not exist yet is no link.
func throughLink(path, folder string) bool {
	rel, err := filepath.Rel(folder, path)
	if err != nil {
		return true
	}
	at := folder
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if part == "" || part == "." {
			continue
		}
		at = filepath.Join(at, part)
		info, err := os.Lstat(at)
		if err != nil {
			return false
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return true
		}
		// A junction; a file OneDrive keeps in the cloud is irregular too, and no link.
		if info.Mode()&os.ModeIrregular != 0 {
			if _, err := os.Readlink(at); err == nil {
				return true
			}
		}
	}
	return false
}

// inspectImageRuns is the folder, in the app's own, that holds a folder for
// each run of inspect-image while it runs; it is emptied when the app starts.
func (m *Manager) inspectImageRuns() string { return m.dir(inspectImageTool) }

// stateDir is where a connector's tools keep what they wrote down between
// runs: inspect-image's AI Platform token, mobile-auto's configuration and
// state. It goes with the settings it was made with (applyLocked).
func (m *Manager) stateDir(id string) string { return m.dir("state", id) }

// inspectImageLocked gives a launch of inspect-image a configuration file of
// its own for this run, and the clean-up that removes it once it has run.
func (m *Manager) inspectImageLocked(c Connector, launch *Launch) error {
	var config map[string]any
	if err := json.Unmarshal(c.Config, &config); err != nil || config == nil {
		return fmt.Errorf("the EFP Portal's settings for %s could not be read", c.Title)
	}
	platform, _ := config["ai_platform"].(map[string]any)
	auth, _ := platform["auth"].(map[string]any)
	if auth == nil {
		return fmt.Errorf("the EFP Portal's settings for %s hold no AI Platform account", c.Title)
	}
	if !safeName(c.ID) {
		return errors.New("the EFP Portal named the connector oddly")
	}
	// Named after the settings it is made with: a run that was still going
	// when they changed cannot leave its token where the new settings look.
	made := sha256.Sum256(c.Config)
	auth["token_file"] = filepath.Join(m.stateDir(c.ID), "ai_platform_token-"+hex.EncodeToString(made[:8]))
	if err := os.MkdirAll(m.inspectImageRuns(), 0o700); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(m.inspectImageRuns(), "run-")
	if err != nil {
		return err
	}
	// The GitHub Copilot sign-in, which it does not use here, is not the
	// member's own either: the default would be read from their home folder.
	config["copilot"] = map[string]any{"auth": map[string]any{"copilot_token_file": filepath.Join(dir, "copilot_token")}}
	data, err := json.MarshalIndent(config, "", "  ") // JSON, which inspect-image's YAML reader takes as it is
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, "config.yaml"), data, 0o600)
	}
	if err != nil {
		_ = os.RemoveAll(dir)
		return err
	}
	launch.Env = append(withoutVars(launch.Env, "EFP_CONFIG"), "EFP_CONFIG="+filepath.Join(dir, "config.yaml"))
	launch.Cleanup = func() { _ = os.RemoveAll(dir) }
	return nil
}
