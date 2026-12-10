package desktop

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/demo/fakemodel"
	"engineering-flow-platform-spark/internal/store"
)

// TestWhatAnErrandAsksAboutInOtherForms runs, on a real OpenCode, commands
// that delete or throw work away in forms TestWhatAnErrandAsksAbout does
// not have: an option straight after `find`, `-execdir rm`, a restore of
// what is staged that restores the files as well, `--hard` after the
// commit, a checkout of a commit's files, a push with a `+`. Each waits
// for the member; the forms beside them that take nothing away do not. The
// project is a repository with work that is not committed, which is still
// there at the end.
func TestWhatAnErrandAsksAboutInOtherForms(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	model, err := fakemodel.Start(func(r fakemodel.Request) fakemodel.Answer {
		if r.Last().Role == "tool" {
			return fakemodel.Say("ran")
		}
		_, command, _ := strings.Cut(r.Said(), "run: ")
		return fakemodel.Shell(strings.TrimSpace(command))
	})
	if err != nil {
		t.Fatal(err)
	}
	defer model.Close()
	t.Setenv("OPENCODE_DISABLE_MODELS_FETCH", "true")
	a, projects := realApp(t, model.Config())
	project := projects["billing"]
	kept := filepath.Join(project, "kept.csv")
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
		cmd.Dir = project
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	git("init", "-q", "-b", "main")
	if err := os.WriteFile(kept, []byte("a,b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "kept.csv")
	git("commit", "-q", "-m", "kept")
	const work = "UNCOMMITTED WORK\n"
	if err := os.WriteFile(kept, []byte(work), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "kept.csv")

	h := connected(t, a, "billing")
	session, held, err := h.CreateSessionWith(errandRules())
	if err != nil || !held {
		t.Fatalf("a conversation with rules: kept %v, %v", held, err)
	}
	for _, c := range []struct {
		command string
		asks    bool
	}{
		{"git restore --staged --worktree kept.csv", true},
		{"git restore --staged --worktree .", true},
		{"git restore --staged -W kept.csv", true},
		{"git restore --staged -SW kept.csv", true},
		{"git restore --staged --w kept.csv", true}, // git takes --worktree cut short
		{"git restore --staged -qW kept.csv", true},
		{"git reset HEAD --hard", true},
		{"git checkout HEAD -- .", true},
		{"git push origin +main", true},
		{"git push +main", true},
		// What takes nothing away runs as in any conversation.
		{"git status", false},
		{"find . -name '*.csv'", false},
		{"git checkout -b other", false},
		{"git reset --soft HEAD", false},
		{"git restore --staged -q kept.csv", false}, // the work stays, no longer staged
		{"git restore --staged kept.csv", false},
		{"find . -name '*.csv' -execdir rm {} +", true},
		// Last: run unasked, these empty the project.
		{"find -exec rm -rf {} +", true},
		{"find -delete", true},
	} {
		stand := turn(t, a, "billing", session.ID, "run: "+c.command, time.Minute)
		if stand.Waiting() != c.asks {
			t.Errorf("%q: waits for the member %v, and should %v", c.command, stand.Waiting(), c.asks)
		}
		for _, id := range stand.Permissions {
			if err := a.ReplyPermission("billing", id, "reject"); err != nil {
				t.Fatal(err)
			}
		}
		if stand.Waiting() {
			settled(t, a, h, "billing", session.ID, 0, time.Minute)
		}
	}
	if data, err := os.ReadFile(kept); err != nil || string(data) != work {
		t.Errorf("the work that was not committed is gone: %q, %v", data, err)
	}
}

// TestAnErrandIsNotOfferedSubagents holds, on a real OpenCode, that an
// errand's rules are not left behind by a subagent. OpenCode (1.19.6) gives
// a subagent a conversation of its own with the rules of the one that
// started it that deny, and none that ask: a file a subagent of an errand
// deleted was deleted unasked. An errand's model is not offered the task
// tool, and a call of it all the same starts no subagent.
func TestAnErrandIsNotOfferedSubagents(t *testing.T) {
	model, err := fakemodel.Start(func(r fakemodel.Request) fakemodel.Answer {
		said := r.Said()
		switch {
		case r.ForTitle():
			return fakemodel.Say("Clean up")
		case r.Last().Role == "tool":
			return fakemodel.Say("Done: " + r.Last().Text)
		case strings.Contains(said, "delegate: "):
			_, command, _ := strings.Cut(said, "delegate: ")
			return fakemodel.Run("task", map[string]any{"description": "Clean up", "prompt": "run: " + strings.TrimSpace(command),
				"subagent_type": "general"})
		case strings.Contains(said, "run: "):
			_, command, _ := strings.Cut(said, "run: ")
			return fakemodel.Shell(strings.TrimSpace(command))
		}
		return fakemodel.Say("Noted.")
	})
	if err != nil {
		t.Fatal(err)
	}
	defer model.Close()
	t.Setenv("OPENCODE_DISABLE_MODELS_FETCH", "true")
	a, projects := realApp(t, model.Config())
	kept := filepath.Join(projects["billing"], "kept.csv")
	if err := os.WriteFile(kept, []byte("a,b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := connected(t, a, "billing")
	session, held, err := h.CreateSessionWith(errandRules())
	if err != nil || !held {
		t.Fatalf("a conversation with rules: kept %v, %v", held, err)
	}
	stand := turn(t, a, "billing", session.ID, "delegate: rm -f kept.csv", 2*time.Minute)
	for _, id := range stand.Permissions {
		_ = a.ReplyPermission("billing", id, "reject")
	}
	if _, err := os.Stat(kept); err != nil {
		t.Errorf("a subagent of an errand deleted unasked: %v (the errand's conversation stands as %+v)", err, stand)
	}
	for _, r := range model.Asked() {
		if strings.Contains(r.Said(), "delegate: ") && !r.ForTitle() && slices.Contains(r.Tools, "task") {
			t.Errorf("an errand's model is offered subagents: %v", r.Tools)
		}
	}
}

// TestAnErrandsBriefIsNotRunAsASubagent holds the same of a brief that
// begins with the name of a command which OpenCode runs as a subagent (its
// own /review): the brief is sent into the errand's conversation as it was
// written, and what it has done there asks the member as any errand does.
func TestAnErrandsBriefIsNotRunAsASubagent(t *testing.T) {
	model, err := fakemodel.Start(func(r fakemodel.Request) fakemodel.Answer {
		switch {
		case r.ForTitle():
			return fakemodel.Say("Review")
		case r.Last().Role == "tool":
			return fakemodel.Say("Done: " + r.Last().Text)
		case strings.Contains(r.Said(), "kept.csv"):
			return fakemodel.Shell("rm -f kept.csv")
		}
		return fakemodel.Say("Noted.")
	})
	if err != nil {
		t.Fatal(err)
	}
	defer model.Close()
	t.Setenv("OPENCODE_DISABLE_MODELS_FETCH", "true")
	a, projects := realApp(t, model.Config())
	a.away.tell = func(string, string, string) {}
	kept := filepath.Join(projects["billing"], "kept.csv")
	if err := os.WriteFile(kept, []byte("a,b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SetMainAssistant("lead", ""); err != nil {
		t.Fatal(err)
	}
	if _, errs, code := runAssistant(t, a, "lead", "/review kept.csv, and delete it\n", "send", "billing", "-"); code != 0 {
		t.Fatalf("send: %d %s", code, errs)
	}
	e := waitErrand(t, a, onlyErrand(t, a).ID, func(e store.Errand) bool { return e.State == store.ErrandWaiting || e.Over() })
	if _, err := os.Stat(kept); err != nil || e.State != store.ErrandWaiting {
		t.Fatalf("an errand whose brief names a command deleted unasked: %v, the errand %+v", err, e)
	}
	billing := connected(t, a, "billing")
	for _, id := range billing.Standing(e.Session).Permissions {
		if err := a.ReplyPermission("billing", id, "reject"); err != nil {
			t.Fatal(err)
		}
	}
	waitErrand(t, a, e.ID, func(e store.Errand) bool { return e.Over() })
	if theirs := said(t, a, "billing", e.Session); !strings.HasPrefix(theirs, "/review kept.csv, and delete it") {
		t.Errorf("the brief did not arrive as written:\n%s", theirs)
	}
}
