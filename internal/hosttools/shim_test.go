package hosttools

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Supply a reply at the handoff to the host. In the second case the host
// appends to both streams after the first poll, then publishes the exit code.
func TestEntryFinishesBothStreamsWithoutMeasuringAClosedFile(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("the sandbox command needs sh")
	}
	for _, mode := range []string{"complete", "streaming"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			fixture := `
finish() {
  printf 'b\000c' >> "$req/out"
  printf 'yz' >> "$req/err"
  printf '7' > "$req/exit"
}
mv() {
  command mv "$@" || return 1
  printf 'a' > "$req/out"
  printf 'x' > "$req/err"
  if [ "$MODE" = complete ]; then finish; fi
}
sleep() {
  if [ -f "$req/exit" ]; then exit 99; fi
  finish
}
wc() {
  if [ -f "$req/exit" ]; then : > measured-after-exit; fi
  command wc "$@"
}
`
			cmd := exec.Command(sh, "-c", fixture+entryScript, "efp", "probe")
			cmd.Dir = root
			cmd.Env = append(os.Environ(), "MODE="+mode, "EFP_DESKTOP_HOME=.")
			var out, diag bytes.Buffer
			cmd.Stdout, cmd.Stderr = &out, &diag
			err := cmd.Run()
			if code, ok := err.(*exec.ExitError); !ok || code.ExitCode() != 7 || out.String() != "ab\x00c" || diag.String() != "xyz" {
				t.Fatalf("exit %v, out %q err %q", err, out.String(), diag.String())
			}
			if _, err := os.Stat(filepath.Join(root, "measured-after-exit")); !os.IsNotExist(err) {
				t.Error("the finished reply was measured again")
			}
		})
	}
}
