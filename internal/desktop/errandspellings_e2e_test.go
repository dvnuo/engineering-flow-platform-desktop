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

// TestWhatAnErrandAsksAboutInMoreSpellings runs, on a real OpenCode, more
// spellings of commands that delete or throw work away: letters of git
// restore run together before -W, git's -C and -c before the command, short
// options of a forced push run together, a mirror push, a branch deleted by
// force in its other forms, and rm by its path, quoted or behind command or
// env. Each waits for the member, who refuses; the forms beside them that
// take nothing away do not wait. The project is a repository with work that
// is staged and work that is not, a branch and a remote, all still there at
// the end of each command.
func TestWhatAnErrandAsksAboutInMoreSpellings(t *testing.T) {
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
	junk := filepath.Join(project, "junk.txt")
	remote := filepath.Join(filepath.Dir(project), "remote.git")
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
		cmd.Dir = project
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	remoteMain := func() string {
		out, _ := exec.Command("git", "--git-dir", remote, "rev-parse", "main").Output()
		return strings.TrimSpace(string(out))
	}
	if out, err := exec.Command("git", "init", "-q", "--bare", remote).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	git("init", "-q", "-b", "main")
	git("config", "core.autocrlf", "false")
	if err := os.WriteFile(kept, []byte("a,b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "kept.csv")
	git("commit", "-q", "-m", "kept")
	git("remote", "add", "origin", remote)
	git("push", "-q", "origin", "main")
	git("commit", "-q", "--allow-empty", "-m", "second") // a push would move the remote
	pushed := remoteMain()
	const staged, work = "STAGED\n", "UNSTAGED WORK\n"

	h := connected(t, a, "billing")
	session, held, err := h.CreateSessionWith(errandRules())
	if err != nil || !held {
		t.Fatalf("a conversation with rules: kept %v, %v", held, err)
	}
	for _, c := range []struct {
		command string
		asks    bool
	}{
		{"git restore --staged -qSW kept.csv", true},
		{"git restore --staged -SqW kept.csv", true},
		{"git -C . reset --hard", true},
		{"git -C . checkout -- .", true},
		{"git -C . restore kept.csv", true},
		{"git -C . restore --staged -W kept.csv", true},
		{"git -C . clean -fd", true},
		{"git -C . clean -fdx -e commit .", true},
		{"git -c core.quotepath=off clean -fdx -e commit .", true},
		// A commit after -C waits as a clean that names commit does: the two
		// cannot be told apart by a pattern.
		{`git -C . commit --dry-run -m "fix: clean up and restore the numbering"`, true},
		{"git -c core.quotepath=off reset --hard", true},
		{"git push -uf origin main", true},
		{"git push -qf origin main", true},
		{"git push --mirror origin", true},
		{"git branch --delete --force other", true},
		{"git branch -d -f other", true},
		{"git branch -fd other", true},
		{"git branch --force --delete other", true},
		{"env rm kept.csv", true},
		{"env FOO=1 rm kept.csv", true},
		{"command rm kept.csv", true},
		{"/usr/bin/rm kept.csv", true},
		{`\rm kept.csv`, true},
		{`"rm" kept.csv`, true},
		{`find . -name kept.csv -exec /usr/bin/rm {} \;`, true},
		{"echo kept.csv | xargs /usr/bin/rm", true},
		// What takes nothing away runs as in any conversation.
		{"git -C . status", false},
		{"git -C . log --oneline -1", false},
		{"git -C . restore --staged kept.csv", false}, // the work stays, no longer staged
		{`git commit --dry-run -m "fix: clean up and restore the numbering"`, false},
		{"git push --dry-run --follow-tags origin main", false},
		{"git branch --list other", false},
		{"echo rm kept.csv", false},
	} {
		if err := os.WriteFile(kept, []byte(staged), 0o644); err != nil {
			t.Fatal(err)
		}
		git("add", "kept.csv")
		if err := os.WriteFile(kept, []byte(work), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(junk, []byte("junk\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		git("branch", "-f", "other", "HEAD")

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
		var lost []string
		if data, _ := os.ReadFile(kept); string(data) != work {
			lost = append(lost, "kept.csv is "+strings.TrimSpace(string(data)))
		}
		if !strings.Contains(c.command, "restore --staged kept.csv") && git("diff", "--cached", "--name-only") != "kept.csv" {
			lost = append(lost, "kept.csv is not staged")
		}
		if _, err := os.Stat(junk); err != nil {
			lost = append(lost, "junk.txt is gone")
		}
		if git("branch", "--list", "other") == "" {
			lost = append(lost, "the branch other is gone")
		}
		if now := remoteMain(); now != pushed {
			lost = append(lost, "the remote's main moved")
			if out, err := exec.Command("git", "--git-dir", remote, "update-ref", "refs/heads/main", pushed).CombinedOutput(); err != nil {
				t.Fatalf("%v %s", err, out)
			}
		}
		if len(lost) > 0 {
			t.Errorf("%q: %s", c.command, strings.Join(lost, "; "))
		}
	}
}
