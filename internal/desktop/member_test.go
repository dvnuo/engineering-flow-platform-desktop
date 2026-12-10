package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"engineering-flow-platform-spark/internal/chat"
	"engineering-flow-platform-spark/internal/hosttools"
)

// Every assistant is told who the member is, by the name and the account
// name the Portal gave at the sign-in, and no longer once the sign-in ended.
func TestEveryAssistantIsToldWhoTheMemberIs(t *testing.T) {
	a, lead, hand := mainApp(t)
	note := func(folder string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(folder, chat.FolderName, hosttools.ToolsFile))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}

	// Not signed in to a Portal: nobody is named.
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	h := connected(t, a, "lead")
	if got := note(lead); strings.Contains(got, "# The member\n") {
		t.Fatalf("with no sign-in the main assistant is told of a member:\n%s", got)
	}
	h.Disconnect()
	a.mu.Lock()
	delete(a.hubs, "lead")
	a.mu.Unlock()

	// Signed in (the stand-in Portal names the talks' member): both are told.
	withPortal(t, a)
	leadHub, handHub := connected(t, a, "lead"), connected(t, a, "hand")
	for name, folder := range map[string]string{"lead": lead, "hand": hand} {
		got := note(folder)
		for _, want := range []string{"# The member\n", "- name: " + talkMember, "- username: " + talkUsername, `assignee = "` + talkUsername + `"`, "`currentUser()`"} {
			if !strings.Contains(got, want) {
				t.Errorf("%s is not told %q:\n%s", name, want, got)
			}
		}
	}
	// In the main assistant's note the member comes after the tools and
	// before its own part, which ends with the other assistants.
	got := note(lead)
	tools, member, own, others := strings.Index(got, "# Tools that run on"), strings.Index(got, "# The member\n"),
		strings.Index(got, "You are the member's main assistant"), strings.LastIndex(got, "- `hand`")
	if !(tools >= 0 && tools < member && member < own && own < others) {
		t.Fatalf("the order of the main assistant's note: tools %d, member %d, its own part %d, the others %d:\n%s", tools, member, own, others, got)
	}
	if strings.Contains(note(hand), "main assistant") {
		t.Fatalf("another assistant is told the main assistant's part:\n%s", note(hand))
	}

	// The sign-in ends: the next note names nobody.
	a.toolbox().SignOut()
	leadHub.RefreshTools()
	handHub.RefreshTools()
	for name, folder := range map[string]string{"lead": lead, "hand": hand} {
		if got := note(folder); strings.Contains(got, "# The member\n") || strings.Contains(got, talkMember) {
			t.Errorf("signed out, %s is still told of the member:\n%s", name, got)
		}
	}
}
