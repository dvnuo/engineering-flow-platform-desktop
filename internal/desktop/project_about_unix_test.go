//go:build unix

package desktop

import (
	"path/filepath"
	"strings"
	"testing"
)

// A README that is a pipe holds up neither the roster nor the main
// assistant's start, nor the README under the next name.
func TestAREADMEThatIsAPipeIsNotWaitedAt(t *testing.T) {
	a, _, hand := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	pipeAt(t, filepath.Join(hand, "README.md"))
	writeFiles(t, hand, map[string]string{"README.txt": "# Billing\n\nInvoices.\n"})
	within10s(t, "efp assistant list", func() {
		if out, errs, code := runAssistant(t, a, "lead", "", "list"); code != 0 || !strings.Contains(out, "its README begins: Billing: Invoices.") {
			t.Errorf("list: exit %d, %q, %q", code, out, errs)
		}
	})
	within10s(t, "the main assistant's start", func() { connected(t, a, "lead") })
}
