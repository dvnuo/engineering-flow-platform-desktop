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

// Compare the exact request with the old name lookup. A backslash in the
// last component can be a separator on Windows or part of a name on Unix.
func TestEntryNameAndExitStatus(t *testing.T) {
	sh := findSh()
	if sh == "" {
		t.Skip("the sandbox command needs sh")
	}
	const fixture = `
original=$(command basename "$0")
if [ "$original" != efp ]; then printf '%s\0' "$original" > expected; fi
for arg in "$@"; do printf '%s\0' "$arg"; done >> expected
basename() { echo basename >> helpers; command basename "$@"; }
cat() {
  if [ "$1" = "$req/exit" ]; then echo cat >> helpers; fi
  command cat "$@"
}
mv() {
  command mv "$@" || return 1
  command cat "$req/argv"
  printf '%s' "$STATUS" > "$req/exit"
}
sleep() {
  if [ -s "$req/exit" ]; then exit 99; fi
  printf 5 > "$req/exit"
}
`
	for _, tc := range []struct {
		name, path, status string
		want               int
		noHelpers          bool
	}{
		{"entry", "/project with spaces/bin/efp", "0", 0, true},
		{"alias", "C:/project with spaces/bin/probe", "17", 17, true},
		{"backslashes", `C:\project with spaces\bin\probe`, "42", 42, false},
		{"relative backslash", `bin\probe`, "0", 0, false},
		{"empty then ready", "efp", "", 5, false},
		{"newline", "efp", "3\n", 3, false},
		{"multiple lines", "efp", "0\n7", -1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			cmd := exec.Command(sh, "-c", fixture+entryScript, tc.path, "tool", "two words", `a\b`)
			cmd.Dir = root
			cmd.Env = append(os.Environ(), "STATUS="+tc.status, "EFP_DESKTOP_HOME=./home with spaces")
			got, err := cmd.Output()
			if err != nil {
				if _, ok := err.(*exec.ExitError); !ok {
					t.Fatal(err)
				}
			}
			code := cmd.ProcessState.ExitCode()
			if tc.want >= 0 && code != tc.want || tc.want < 0 && (code <= 0 || code == 99) {
				t.Fatalf("exit %d for %q", code, tc.status)
			}
			if want, err := os.ReadFile(filepath.Join(root, "expected")); err != nil || !bytes.Equal(got, want) {
				t.Fatalf("request %q, want %q (%v)", got, want, err)
			}
			if calls, err := os.ReadFile(filepath.Join(root, "helpers")); tc.noHelpers && !os.IsNotExist(err) {
				t.Errorf("unnecessary helper calls: %s (%v)", calls, err)
			}
		})
	}
}
