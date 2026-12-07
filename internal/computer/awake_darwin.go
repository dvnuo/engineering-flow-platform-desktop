//go:build darwin

package computer

import (
	"os"
	"os/exec"
	"strconv"
	"sync"
)

// keepAwake runs caffeinate, which holds the Mac awake while it runs and
// ends by itself if Spark does.
func keepAwake(string) func() {
	cmd := exec.Command("/usr/bin/caffeinate", "-i", "-w", strconv.Itoa(os.Getpid()))
	if err := cmd.Start(); err != nil {
		return func() {}
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		})
	}
}
