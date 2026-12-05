//go:build darwin

package hosttools

import (
	"context"
	"os/exec"
	"time"
)

// A Mac keeps the proxy of the network service in use where System Settings
// shows it (Network, Details, Proxies). An app started from the Dock or the
// Finder gets no proxy variables, and Go's own client reads only those, so
// the app asks the system: scutil prints the setting.
func readSysProxy() sysProxy {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/sbin/scutil", "--proxy").Output()
	if err != nil {
		return sysProxy{}
	}
	return parseScutil(string(out))
}

// A configuration script is not run on a Mac: it is a program from the
// network, and running one safely is the system's own doing. With only a
// script set the addresses are reached directly; a member behind one starts
// the app with HTTPS_PROXY set.
func scriptProxy(sysProxy, string) (string, bool) { return "", false }
