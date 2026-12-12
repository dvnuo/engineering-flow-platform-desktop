package desktop

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/hosttools"
	"engineering-flow-platform-spark/internal/schedule"
	"engineering-flow-platform-spark/internal/store"
)

// runSchedule runs efp schedule as the demo assistant would, from its project.
func runScheduleCommand(t *testing.T, a *App, stdin string, args ...string) (string, string, int) {
	t.Helper()
	agent, _ := a.data().Agent("demo")
	var out, errs bytes.Buffer
	code := a.scheduleBuiltin("demo").Run(context.Background(), hosttools.BuiltinCall{
		Args: args, Dir: agent.Workspace, Workspace: agent.Workspace,
		Stdin: strings.NewReader(stdin), Stdout: &out, Stderr: &errs,
	})
	return out.String(), errs.String(), code
}

func onlySchedule(t *testing.T, a *App) schedule.Schedule {
	t.Helper()
	list := a.data().Schedules()
	if len(list) != 1 {
		t.Fatalf("%d schedules: %+v", len(list), list)
	}
	return list[0]
}

func TestTheAssistantProposesAndTheMemberConfirms(t *testing.T) {
	a := scheduleApp(t)
	agent, _ := a.data().Agent("demo")
	if err := os.MkdirAll(filepath.Join(agent.Workspace, "notes"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agent.Workspace, "notes", "teams.md"), []byte("teams"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Nothing ran it from a conversation: replying here cannot be.
	if _, errs, code := runScheduleCommand(t, a, "", "add", "Sum up yesterday", "--when", "first-use from 08:00 weekdays"); code == 0 || !strings.Contains(errs, "--reply new") {
		t.Fatalf("replying here with no conversation: %d %q", code, errs)
	}
	for _, bad := range [][]string{
		{"add", "Sum up", "--when", "sometimes", "--reply", "new"},
		{"add", "Sum up", "--reply", "new"},
		{"add", "--when", "daily 09:00", "--reply", "new"},
		{"add", "Sum up", "--when", "daily 09:00", "--reply", "there"},
		{"add", "Sum up", "--when", "daily 09:00", "--reply", "new", "--file", "/etc/passwd"},
		{"add", "Sum up", "--when", "daily 09:00", "--reply", "new", "--file", "notes/gone.md"},
		{"add", "Sum up", "--when", "once 2020-01-01 09:00", "--reply", "new"},
		{"add", "Sum up", "--when", "daily 09:00", "--reply", "new", "--every", "day"},
	} {
		if out, errs, code := runScheduleCommand(t, a, "", bad...); code == 0 {
			t.Errorf("%q was taken: %s", bad, out)
		} else if errs == "" {
			t.Errorf("%q failed without a word", bad)
		}
	}
	if n := len(a.data().Schedules()); n != 0 {
		t.Fatalf("refused commands left %d schedules", n)
	}

	out, errs, code := runScheduleCommand(t, a, "Sum up yesterday's Jira and Confluence\n", "add", "-",
		"--when", "first-use from 08:00 weekdays", "--name", "Morning sum-up", "--reply", "new", "--file", "notes/teams.md")
	if code != 0 {
		t.Fatalf("add: %d %s", code, errs)
	}
	s := onlySchedule(t, a)
	if !s.Proposed || s.On || s.Session != "" || s.Rule.Kind != schedule.FirstUse || s.Rule.At != "08:00" ||
		s.Name != "Morning sum-up" || len(s.Files) != 1 || s.Files[0].Path != "/workspace/notes/teams.md" || !s.Notify {
		t.Fatalf("proposed as %+v", s)
	}
	if !strings.Contains(out, s.ID) || !strings.Contains(out, "confirms") || !strings.Contains(out, "sign in") {
		t.Fatalf("the assistant was told %q", out)
	}
	if err := a.RunScheduleNow(s.ID); err == nil {
		t.Fatal("a proposal ran before the member confirmed it")
	}
	if _, errs, code := runScheduleCommand(t, a, "", "resume", s.ID); code == 0 || !strings.Contains(errs, "confirmed") {
		t.Fatalf("the assistant switched its own proposal on: %q", errs)
	}
	if out, _, _ := runScheduleCommand(t, a, "", "list"); !strings.Contains(out, "waiting for the member to confirm it") {
		t.Fatalf("list: %q", out)
	}

	// The member confirms: it is on, and its next run is shown.
	confirmed, err := a.ConfirmSchedule(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if confirmed.Proposed || !confirmed.On || confirmed.Next.IsZero() {
		t.Fatalf("confirmed as %+v", confirmed)
	}
	if out, _, _ := runScheduleCommand(t, a, "", "show", s.ID); !strings.Contains(out, "on;") || !strings.Contains(out, "next:") ||
		!strings.Contains(out, "Sum up yesterday's Jira") || !strings.Contains(out, "file: /workspace/notes/teams.md") {
		t.Fatalf("show: %q", out)
	}

	// A change is a new proposal that takes the old one's place once confirmed.
	out, errs, code = runScheduleCommand(t, a, "", "add", "Sum up yesterday's Jira", "--when", "daily 08:30",
		"--reply", "new", "--replaces", s.ID, "--quiet")
	if code != 0 {
		t.Fatalf("add a change: %d %s", code, errs)
	}
	var change schedule.Schedule
	for _, x := range a.data().Schedules() {
		if x.ID != s.ID {
			change = x
		}
	}
	if change.Replaces != s.ID || change.Notify || !change.Proposed {
		t.Fatalf("the change is %+v", change)
	}
	if _, err := a.ConfirmSchedule(change.ID); err != nil {
		t.Fatal(err)
	}
	if got := onlySchedule(t, a); got.ID != change.ID || got.Replaces != "" || !got.On {
		t.Fatalf("after confirming the change: %+v", got)
	}

	if out, _, code := runScheduleCommand(t, a, "", "pause", change.ID); code != 0 || !strings.Contains(out, "off") {
		t.Fatalf("pause: %q", out)
	}
	if s, _ := a.data().Schedule(change.ID); s.On {
		t.Fatal("pause left it on")
	}
	// Switching it on again is the member's: it is a proposal again.
	if out, _, code := runScheduleCommand(t, a, "", "resume", change.ID); code != 0 || !strings.Contains(out, "confirm") {
		t.Fatalf("resume: %q", out)
	}
	if s, _ := a.data().Schedule(change.ID); s.On || !s.Proposed {
		t.Fatalf("resumed by the assistant: %+v", s)
	}
	if again, err := a.ConfirmSchedule(change.ID); err != nil || !again.On || again.Proposed {
		t.Fatalf("confirmed again: %+v %v", again, err)
	}
	if _, _, code := runScheduleCommand(t, a, "", "remove", change.ID); code != 0 || len(a.data().Schedules()) != 0 {
		t.Fatal("remove left it")
	}
}

func TestTheAssistantSeesOnlyItsOwnSchedules(t *testing.T) {
	a := scheduleApp(t)
	if err := a.data().PutAgent(store.Agent{Name: "someone-else", Workspace: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	other, err := a.SaveSchedule(schedule.Schedule{Agent: "someone-else", Prompt: "p", Rule: schedule.Rule{Kind: schedule.Daily, At: "09:00"}})
	if err != nil {
		t.Fatal(err)
	}
	if out, _, _ := runScheduleCommand(t, a, "", "list"); strings.Contains(out, other.ID) {
		t.Fatalf("list shows another assistant's: %q", out)
	}
	for _, sub := range []string{"show", "pause", "resume", "remove"} {
		if _, errs, code := runScheduleCommand(t, a, "", sub, other.ID); code == 0 || !strings.Contains(errs, "no schedule") {
			t.Fatalf("%s another assistant's: %q", sub, errs)
		}
	}
	if _, errs, code := runScheduleCommand(t, a, "", "add", "p", "--when", "daily 09:00", "--reply", "new", "--replaces", other.ID); code == 0 {
		t.Fatal("a proposal replaces another assistant's schedule")
	} else if !strings.Contains(errs, "no schedule") {
		t.Fatalf("replacing another's: %q", errs)
	}
	if _, ok := a.data().Schedule(other.ID); !ok {
		t.Fatal("another assistant's schedule went")
	}
	// What the member made in Scheduled is theirs to change.
	theirs, err := a.SaveSchedule(schedule.Schedule{Agent: "demo", Name: "Theirs", Prompt: "p", Rule: schedule.Rule{Kind: schedule.Daily, At: "09:00"}, On: true})
	if err != nil {
		t.Fatal(err)
	}
	if out, _, code := runScheduleCommand(t, a, "", "show", theirs.ID); code != 0 || !strings.Contains(out, "Theirs") {
		t.Fatalf("show the member's: %q", out)
	}
	for _, args := range [][]string{{"pause", theirs.ID}, {"remove", theirs.ID}, {"add", "p", "--when", "daily 10:00", "--reply", "new", "--replaces", theirs.ID}} {
		if _, errs, code := runScheduleCommand(t, a, "", args...); code == 0 || !strings.Contains(errs, "only they change it") {
			t.Fatalf("%q on the member's: %q", args, errs)
		}
	}
	if s, _ := a.data().Schedule(theirs.ID); !s.On {
		t.Fatal("the member's schedule was switched off")
	}
	if out, _, code := runScheduleCommand(t, a, "", "--help"); code != 0 || !strings.Contains(out, "never use crontab") {
		t.Fatalf("help: %q", out)
	}
}

func TestARunRepliesInTheConversation(t *testing.T) {
	a := scheduleApp(t)
	h, err := a.hub("demo")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Connect(); err != nil {
		t.Fatal(err)
	}
	session, err := a.CreateSession("demo")
	if err != nil {
		t.Fatal(err)
	}
	saved, err := a.SaveSchedule(schedule.Schedule{
		Agent: "demo", Name: "Builds", Prompt: "Sum up yesterday's builds", Session: session.ID, Origin: session.ID,
		Rule: schedule.Rule{Kind: schedule.Daily, At: "09:00"}, On: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.RunScheduleNow(saved.ID); err != nil {
		t.Fatal(err)
	}
	run := waitRun(t, a, saved.ID, func(r schedule.Run) bool { return r.Over() })
	if run.Outcome != schedule.Done || run.Session != session.ID {
		t.Fatalf("the run ended as %+v, not in %s", run, session.ID)
	}
	transcript, err := a.GetTranscript("demo", session.ID)
	if err != nil {
		t.Fatal(err)
	}
	said := ""
	for _, m := range transcript.Messages {
		if m.Role == "user" {
			for _, p := range m.Parts {
				said += p.Text
			}
		}
	}
	if !strings.Contains(said, "Sum up yesterday's builds") || !strings.Contains(said, "(Sent by the schedule “Builds”") {
		t.Fatalf("the conversation was sent %q", said)
	}
	if list, _ := a.ListSessions("demo"); len(list.Sessions) != 1 {
		t.Fatalf("a run that replies here opened another conversation: %+v", list.Sessions)
	}

	// The conversation is gone: the next run opens one of its own and the
	// schedule forgets it.
	if err := a.DeleteSession("demo", session.ID); err != nil {
		t.Fatal(err)
	}
	if err := a.RunScheduleNow(saved.ID); err != nil {
		t.Fatal(err)
	}
	run = waitRun(t, a, saved.ID, func(r schedule.Run) bool { return r.Over() && r.Session != session.ID })
	if run.Outcome != schedule.Done || run.Session == "" {
		t.Fatalf("with the conversation gone, the run ended as %+v", run)
	}
	if s, _ := a.data().Schedule(saved.ID); s.Session != "" {
		t.Fatalf("the schedule still replies in %q", s.Session)
	}
}

func TestAProposalKnowsTheConversationItCameFrom(t *testing.T) {
	a := scheduleApp(t)
	h, err := a.hub("demo")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Connect(); err != nil {
		t.Fatal(err)
	}
	session, err := a.CreateSession("demo")
	if err != nil {
		t.Fatal(err)
	}
	// The demo's assistant runs efp schedule add from its shell.
	if err := a.SendMessage("demo", session.ID, "每天开机后帮我汇总昨天 Confluence 和 Jira 的更新", "", "", "build"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(60 * time.Second)
	for len(a.data().Schedules()) == 0 && time.Now().Before(deadline) {
		time.Sleep(200 * time.Millisecond)
	}
	if len(a.data().Schedules()) == 0 {
		tr, _ := a.GetTranscript("demo", session.ID)
		for _, m := range tr.Messages {
			for _, p := range m.Parts {
				t.Logf("%s %s %s %s %s", m.Role, p.Type, p.Status, p.Summary, p.Text)
			}
		}
	}
	s := onlySchedule(t, a)
	if !s.Proposed || s.On || s.Origin != session.ID || s.Session != session.ID || s.Rule.Kind != schedule.FirstUse {
		t.Fatalf("proposed as %+v, from %s", s, session.ID)
	}
}
