package desktop

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/demo/fakemodel"
)

// TestWhatAnErrandAsksAboutInOtherForms runs, on a real OpenCode, commands
// that delete or throw work away in forms TestWhatAnErrandAsksAbout does
// not have: an option straight after `find`, a restore of what is staged
// that restores the files as well, `--hard` after the commit, a checkout of
// a commit's files, a push with a `+`. Each waits for the member; the forms
// beside them that take nothing away do not. The project is a repository
// with work that is not committed, which is still there at the end.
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
		{"git reset HEAD --hard", true},
		{"git checkout HEAD -- .", true},
		{"git push origin +main", true},
		{"git push +main", true},
		// What takes nothing away runs as in any conversation.
		{"git status", false},
		{"find . -name '*.csv'", false},
		{"git checkout -b other", false},
		{"git reset --soft HEAD", false},
		{"git restore --staged kept.csv", false}, // the work stays, no longer staged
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
