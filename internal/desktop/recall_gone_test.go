package desktop

import (
	"strings"
	"testing"
)

// A conversation the server does not have is said to be so, without the
// server's own answer and without "try again": a second try finds nothing
// either. An assistant that is not connected yet may be on the next try.
func TestRecallOfAConversationTheServerDoesNotHaveSaysSoAndNoMore(t *testing.T) {
	a, _, _ := mainApp(t)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	h := connected(t, a, "lead")
	agent, _ := a.data().Agent("lead")
	agent.MainSession = "ses_notontheserver"
	if err := a.data().PutAgent(agent); err != nil {
		t.Fatal(err)
	}
	_, err := a.recallCommand("lead", []string{"Lisbon"})
	if err == nil || !strings.Contains(err.Error(), "cannot be looked up") ||
		strings.Contains(err.Error(), "try again") || strings.Contains(err.Error(), "404") || strings.Contains(err.Error(), "NotFound") {
		t.Errorf("a conversation the server does not have: %v", err)
	}
	h.Disconnect()
	if _, err := a.recallCommand("lead", []string{"Lisbon"}); err == nil || !strings.Contains(err.Error(), "try again in a moment") {
		t.Errorf("an assistant that is not connected: %v", err)
	}
}
