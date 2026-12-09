package hosttools

// The BrowserStack connector also drives the member's own phones, emulators
// and simulators on this computer, when its settings on the EFP Portal say so
// (mobile-auto's local_devices). mobile-auto reaches them through Appium, the
// member's own install, which Spark runs (localdevices.Appium): mobile-auto is
// told where it answers, and which adb Spark found, in its configuration, and
// Spark starts Appium before a command that may need it. Appium is stopped
// when no connector that is on wants it any more.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"engineering-flow-platform-spark/internal/localdevices"
)

// localDevicesOf is the local_devices part of mobile-auto's settings when it
// is switched on, else nil.
func localDevicesOf(section map[string]any) map[string]any {
	local, _ := section["local_devices"].(map[string]any)
	if on, _ := local["enabled"].(bool); !on {
		return nil
	}
	return local
}

// localDevicesLocked fills in what only this computer knows, where its
// Appium answers and its adb, and returns the part it filled; nil when the
// settings do not switch local devices on or Spark runs no Appium.
func (m *Manager) localDevicesLocked(section map[string]any) map[string]any {
	local := localDevicesOf(section)
	if local == nil || m.Appium == nil {
		return nil
	}
	local["appium_url"] = m.Appium.URL()
	if adb := localdevices.ADB(); adb != "" {
		local["adb"] = adb
	} else {
		delete(local, "adb")
	}
	return local
}

// hasLocalDevices says whether a connector's settings switch local devices on.
func (c Connector) hasLocalDevices() bool {
	if !c.hasConfig() {
		return false
	}
	var config map[string]any
	if json.Unmarshal(c.Config, &config) != nil {
		return false
	}
	section, _ := config[mobileAutoTool].(map[string]any)
	return localDevicesOf(section) != nil
}

// localDevicesWantedLocked says whether a connector that is on wants the
// phones of this computer, and so Appium.
func (m *Manager) localDevicesWantedLocked() bool {
	if m.profile == nil {
		return false
	}
	for _, c := range m.profile.Connectors {
		if m.usableLocked(c) && c.hasLocalDevices() {
			return true
		}
	}
	return false
}

// LocalDevicesOn says whether the phones of this computer are switched on, in
// the settings of a connector that is on.
func (m *Manager) LocalDevicesOn() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.localDevicesWantedLocked()
}

// MobileSettings says what the settings of mobile-auto's connector hold while
// it can run: a BrowserStack account, the phones of this computer. Both are
// false while it cannot (off, not set up, signed out).
func (m *Manager) MobileSettings() (account, local bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.profile == nil {
		return false, false
	}
	for _, c := range m.profile.Connectors {
		offers := false
		for _, t := range m.offered(c) {
			offers = offers || t.Name == mobileAutoTool
		}
		if !offers || !m.usableLocked(c) {
			continue
		}
		if section := c.mobileAutoSettings(); section != nil {
			return browserStackAccount(section), localDevicesOf(section) != nil
		}
	}
	return false, false
}

// mobileAutoSettings are the settings the connector holds for mobile-auto, or
// nil when it has none.
func (c Connector) mobileAutoSettings() map[string]any {
	if !c.hasConfig() {
		return nil
	}
	var config map[string]any
	if json.Unmarshal(c.Config, &config) != nil {
		return nil
	}
	section, _ := config[mobileAutoTool].(map[string]any)
	return section
}

// browserStackAccount says whether mobile-auto's settings name an account at
// BrowserStack.
func browserStackAccount(section map[string]any) bool {
	account, _ := section["browserstack"].(map[string]any)
	user, _ := account["username"].(string)
	return strings.TrimSpace(user) != ""
}

// appiumFor is a launch's Prepare: it starts Appium before a command that may
// reach a phone of this computer, and keeps it from being stopped for being
// idle while commands come. When Appium had to move to another port, the
// configuration mobile-auto reads is written again.
func (m *Manager) appiumFor(section, local map[string]any, filled any, path string) func(context.Context, []string) error {
	appium := m.Appium
	defaultLocal := section["default_provider"] == "local"
	written, _ := local["appium_url"].(string)
	return func(ctx context.Context, args []string) error {
		if !needsAppium(args, defaultLocal) {
			if appium.Status().State == "running" {
				appium.Touch()
			}
			return nil
		}
		url, err := appium.Ensure(ctx)
		if err != nil {
			return fmt.Errorf("Spark could not start Appium for the phones of this computer: %v", err)
		}
		if url != written {
			local["appium_url"] = url
			data, err := json.MarshalIndent(filled, "", "  ")
			if err != nil {
				return err
			}
			m.mu.Lock()
			defer m.mu.Unlock()
			return writeFile(path, data, 0o600)
		}
		return nil
	}
}

// needsAppium says whether a mobile-auto command may reach a phone of this
// computer, and so needs Appium running: one that names the local provider or
// a local device, or any but a few when local is the default. Asking for help,
// and the commands about the account, the builds and the device list, never do.
func needsAppium(args []string, defaultLocal bool) bool {
	var words []string
	provider := ""
	for i := 0; i < len(args); i++ {
		arg := args[i]
		name, value, valued := strings.Cut(arg, "=")
		switch {
		case arg == "--help" || arg == "-h":
			return false
		case name == "--provider":
			if !valued && i+1 < len(args) {
				i++
				value = args[i]
			}
			provider = strings.ToLower(value)
		case strings.HasPrefix(strings.ToLower(value), "local:") || strings.HasPrefix(strings.ToLower(arg), "local:"):
			if provider == "" {
				provider = "local"
			}
		case !strings.HasPrefix(arg, "-"):
			words = append(words, strings.ToLower(arg))
		}
	}
	if len(words) > 0 {
		switch words[0] {
		case "help", "version", "completion", "auth", "app", "device":
			return false
		case "doctor":
			return provider != "browserstack"
		}
	}
	switch provider {
	case "local":
		return true
	case "":
		return defaultLocal
	}
	return false
}
