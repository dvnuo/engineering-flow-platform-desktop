package usage

import (
	"context"
	"os/exec"
	"time"
)

// machineID is the Mac's own id (IOPlatformUUID), as ioreg prints it.
func machineID() string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/sbin/ioreg", "-rd1", "-c", "IOPlatformExpertDevice").Output()
	if err != nil {
		return ""
	}
	return platformUUID(string(out))
}
