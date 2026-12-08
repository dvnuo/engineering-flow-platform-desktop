package autostart

import (
	"bytes"
	"encoding/xml"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

const supported = true

// The LaunchAgent, named as the app is (build/darwin/Info.plist).
const label = "com.efp.spark"

func agentFile() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Library", "LaunchAgents", label+".plist"), nil
}

func add(program string) error {
	if real, err := filepath.EvalSymlinks(program); err == nil {
		program = real
	}
	// Spark.app/Contents/MacOS/Spark opens through the app, quietly; a program
	// outside an app (a build being tried) is started as it is.
	args := []string{program, Flag}
	if i := strings.Index(program, ".app/Contents/MacOS/"); i >= 0 {
		args = []string{"/usr/bin/open", "-g", "-a", program[:i+len(".app")], "--args", Flag}
	}
	var list bytes.Buffer
	for _, a := range args {
		list.WriteString("\n    <string>")
		_ = xml.EscapeText(&list, []byte(a))
		list.WriteString("</string>")
	}
	plist := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>` + label + `</string>
  <key>ProgramArguments</key>
  <array>` + list.String() + `
  </array>
  <key>RunAtLoad</key>
  <true/>
</dict>
</plist>
`
	file, err := agentFile()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	return os.WriteFile(file, []byte(plist), 0o644)
}

func remove() error {
	file, err := agentFile()
	if err != nil {
		return err
	}
	if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
