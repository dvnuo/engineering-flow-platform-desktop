package desktop

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/chat"
	"engineering-flow-platform-spark/internal/hosttools"
	"engineering-flow-platform-spark/internal/store"
)

// runMainOnly runs each of the main assistant's own commands as the
// assistant as, from its project folder, as its Runner runs a request
// written there, and gives what each said on its error output and its exit
// code.
func runMainOnly(t *testing.T, a *App, as string) map[string]struct {
	errs string
	code int
} {
	t.Helper()
	agent, _ := a.data().Agent(as)
	out := map[string]struct {
		errs string
		code int
	}{}
	for _, run := range []struct {
		b    hosttools.Builtin
		args []string
	}{
		{a.assistantBuiltin(as), []string{"list"}},
		{a.memoryBuiltin(as), []string{"list"}},
		{a.recallBuiltin(as), []string{"jira"}},
		{a.connectorBuiltin(as), []string{"list"}},
	} {
		var stdout, stderr bytes.Buffer
		call := hosttools.BuiltinCall{Args: run.args, Dir: agent.Workspace, Workspace: agent.Workspace, Stdout: &stdout, Stderr: &stderr}
		code := run.b.Run(context.Background(), call)
		out[run.b.Command.Name] = struct {
			errs string
			code int
		}{stderr.String(), code}
	}
	return out
}

// The main assistant's own commands are off while another assistant's
// project folder is its own, holds it, or lies in its .spark folder: that
// assistant's sandbox writes where the main assistant's requests are read.
// They say why, and what the member can do.
func TestTheMainAssistantsCommandsAreOffWhileAnotherFolderHoldsItsOwn(t *testing.T) {
	a, _, _ := mainApp(t)
	root := t.TempDir()
	team := filepath.Join(root, "team")
	notes := filepath.Join(team, "notes")
	writeFiles(t, notes, map[string]string{"todo.md": "x"})
	if err := os.MkdirAll(filepath.Join(notes, chat.FolderName), 0o755); err != nil {
		t.Fatal(err)
	}
	place := func(name, workspace string) {
		t.Helper()
		if _, _, err := a.data().UpdateAgent(name, func(x *store.Agent) { x.Workspace = workspace }); err != nil {
			t.Fatal(err)
		}
	}
	place("lead", notes)
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}

	// Links to folders: symbolic links, or junctions on Windows.
	alias, elsewhere := filepath.Join(root, "alias"), filepath.Join(root, "elsewhere")
	inner, host := filepath.Join(root, "inner"), filepath.Join(root, "host")
	away, swapped := filepath.Join(root, "away"), filepath.Join(team, "main")
	writeFiles(t, elsewhere, map[string]string{"todo.md": "x"})
	writeFiles(t, away, map[string]string{chat.FolderName + "/host/x": "x"})
	writeFiles(t, team, map[string]string{"shared/x": "x"})
	writeFiles(t, notes, map[string]string{chat.FolderName + "/host/x": "x"})
	links := folderLink(t, team, alias) &&
		folderLink(t, filepath.Join(team, "shared"), filepath.Join(elsewhere, chat.FolderName)) &&
		folderLink(t, notes, inner) &&
		folderLink(t, filepath.Join(notes, chat.FolderName, "host"), host) &&
		folderLink(t, away, swapped)
	if !links {
		t.Log("this computer makes no links here")
	}
	type setup struct{ lead, hand, how string }
	off := []setup{
		{notes, team, "holds yours"},
		{notes, root, "holds yours"},
		{notes, notes, "is yours too"},
		{notes, notes + string(filepath.Separator), "is yours too"},
		{notes, filepath.Join(notes, chat.FolderName), "lies in your .spark folder"},
		{notes, filepath.Join(notes, chat.FolderName, "host"), "lies in your .spark folder"},
	}
	if links {
		off = append(off,
			setup{notes, alias, "holds yours"},                        // the other's folder by a link
			setup{filepath.Join(alias, "notes"), team, "holds yours"}, // the main one's by a link
			setup{filepath.Join(alias, "notes"), filepath.Join(team, "notes"), "is yours too"},
			// The main assistant's .spark is a link into the other's folder.
			setup{elsewhere, team, "holds your .spark folder"},
			// The main one's by a link to a folder below the other's.
			setup{inner, team, "holds yours"},
			setup{filepath.Join(inner, "deeper"), team, "holds yours"},
			// The other's by a link into the main one's .spark folder.
			setup{notes, host, "lies in your .spark folder"},
			// The other's sandbox put a link to a folder out of its own in place
			// of the main one's, which Spark's list has inside the other's: what
			// the link leads to is not what the other's sandbox writes, but the
			// link is.
			setup{swapped, team, "holds yours"},
		)
	}
	for _, s := range off {
		place("lead", s.lead)
		place("hand", s.hand)
		for name, got := range runMainOnly(t, a, "lead") {
			if got.code == 0 || !strings.Contains(got.errs, "off while the project folder of the assistant \"hand\"") ||
				!strings.Contains(got.errs, s.how+": that assistant could run this command as you") ||
				!strings.Contains(got.errs, "removing “hand” in Spark's Assistants view") {
				t.Errorf("efp %s with the main assistant over %s and hand over %s: exit %d, %q", name, s.lead, s.hand, got.code, got.errs)
			}
		}
	}

	// The Assistants view shows the other assistant by its display name, so
	// that is the one to remove it by; the model is told both, each quoted as
	// a display name is quoted to a model (modelQuote).
	place("lead", notes)
	place("hand", team)
	if _, _, err := a.data().UpdateAgent("hand", func(x *store.Agent) { x.Title = "Billing “desk”" }); err != nil {
		t.Fatal(err)
	}
	for name, got := range runMainOnly(t, a, "lead") {
		if got.code == 0 || !strings.Contains(got.errs, "the assistant \"hand\" (the member calls it “Billing 'desk'”) ("+team+") holds yours") ||
			!strings.Contains(got.errs, "removing “Billing 'desk'” in Spark's Assistants view") {
			t.Errorf("efp %s with hand called Billing desk: exit %d, %q", name, got.code, got.errs)
		}
	}
	if _, _, err := a.data().UpdateAgent("hand", func(x *store.Agent) { x.Title = "" }); err != nil {
		t.Fatal(err)
	}

	// A folder inside the main assistant's, one beside it, one that only
	// begins with the same letters, and none at all (the folder Spark runs in
	// is not taken for it), leave its commands on.
	t.Chdir(root)
	for _, hand := range []string{filepath.Join(notes, "sub"), filepath.Join(team, "other"), notes + "-old", ""} {
		place("lead", notes)
		place("hand", hand)
		got := runMainOnly(t, a, "lead")
		if got["assistant"].code != 0 || got["memory"].code != 0 {
			t.Errorf("with hand over %s the main assistant's commands: %+v", hand, got)
		}
		for name, run := range got {
			if strings.Contains(run.errs, "off while") {
				t.Errorf("efp %s with hand over %s: %q", name, hand, run.errs)
			}
		}
	}

	// An assistant that is not the main one is refused as it always was.
	place("hand", team)
	for name, got := range runMainOnly(t, a, "hand") {
		if got.code == 0 || !strings.Contains(got.errs, "only the member's main assistant") || strings.Contains(got.errs, "off while") {
			t.Errorf("efp %s as hand: exit %d, %q", name, got.code, got.errs)
		}
	}

	// The commands are back once the other assistant has gone.
	if err := a.RemoveAgent("hand", false); err != nil {
		t.Fatal(err)
	}
	if got := runMainOnly(t, a, "lead"); got["assistant"].code != 0 || got["memory"].code != 0 {
		t.Errorf("with no other assistant: %+v", got)
	}
}

// From a sandbox over a folder that holds the main assistant's: a request
// written into the main assistant's .spark/host is run by its Runner, and
// refused.
func TestARequestWrittenIntoTheMainAssistantsFolderFromAboveIsRefused(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh on this machine")
	}
	a, lead, hand := mainApp(t)
	above := filepath.Dir(lead)
	if _, _, err := a.data().UpdateAgent("hand", func(x *store.Agent) { x.Workspace = above }); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	connected(t, a, "lead")
	home := filepath.Join(lead, chat.FolderName)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, sh, filepath.Join(home, hosttools.BinDir, hosttools.Entry), "memory", "list")
	cmd.Env = append(os.Environ(), "EFP_DESKTOP_HOME="+home)
	cmd.Dir = hand
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err = cmd.Run()
	if err == nil || !strings.Contains(stderr.String(), "off while the project folder of the assistant \"hand\" ("+above+") holds yours") {
		t.Fatalf("a request from above: %v, %q, %q", err, stdout.String(), stderr.String())
	}
}
