package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"golang.org/x/sys/unix"
)

// A README and a link out of the project that change places again and again
// while the roster is made: what is quoted is the README, or nothing.
func TestAREADMEThatALinkTakesThePlaceOfIsNotReadThrough(t *testing.T) {
	a, _, hand := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	// A made-up token, put together here so that no file holds one whole.
	writeFiles(t, outside, map[string]string{"credentials": "ghp_" + strings.Repeat("a", 36) + "\n"})
	writeFiles(t, hand, map[string]string{"README.md": "# Billing\n\nInvoices.\n"})
	readme := filepath.Join(hand, "README.md")
	if err := os.Symlink(filepath.Join(outside, "credentials"), readme+".swap"); err != nil {
		t.Fatal(err)
	}
	if err := unix.Renameat2(unix.AT_FDCWD, readme, unix.AT_FDCWD, readme+".swap", unix.RENAME_EXCHANGE); err != nil {
		t.Skip("this system does not exchange two names:", err)
	}
	var stop atomic.Bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		for !stop.Load() {
			_ = unix.Renameat2(unix.AT_FDCWD, readme, unix.AT_FDCWD, readme+".swap", unix.RENAME_EXCHANGE)
		}
	}()
	quoted := 0
	for range 2000 {
		switch about := projectAbout(hand); about {
		case "Billing: Invoices.":
			quoted++
		case "":
		default:
			stop.Store(true)
			<-done
			t.Fatalf("the roster quotes %q", about)
		}
	}
	stop.Store(true)
	<-done
	t.Logf("the README was quoted %d times of 2000", quoted)
	if list := a.roster("lead"); strings.Contains(list, "ghp_") {
		t.Fatalf("efp assistant list quotes:\n%s", list)
	}
}
