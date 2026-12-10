package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"engineering-flow-platform-spark/internal/chat"
	"engineering-flow-platform-spark/internal/hosttools"
)

// An assistant as the app sets it up, with no connector switched on and no
// kit, has the commands Spark answers itself, and its note says after them
// that the folder they are in is Spark's own (package chat tests the note of
// an assistant with no command at all, and of one with a connector and a kit).
func TestAnAssistantIsToldTheFolderIsSparks(t *testing.T) {
	a := scheduleApp(t)
	h, err := a.hub("demo")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Connect(); err != nil {
		t.Fatal(err)
	}
	agent, _ := a.data().Agent("demo")
	data, err := os.ReadFile(filepath.Join(agent.Workspace, chat.FolderName, hosttools.ToolsFile))
	if err != nil {
		t.Fatal(err)
	}
	note := string(data)
	for _, want := range []string{"- `efp app`", "- `efp schedule`", "/workspace/.spark here, is Spark's own",
		"not part of the member's project", "do not change or delete anything in it"} {
		if !strings.Contains(note, want) {
			t.Errorf("the assistant is not told %q:\n%s", want, note)
		}
	}
	if strings.Contains(note, "`jira`") {
		t.Errorf("a connector is switched on:\n%s", note)
	}
	if tools, folder := strings.Index(note, "- `efp schedule`"), strings.Index(note, "# Spark's own folder"); tools < 0 || folder < tools {
		t.Errorf("the folder is not told of after the commands:\n%s", note)
	}
}
