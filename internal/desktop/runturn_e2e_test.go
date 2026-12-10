package desktop

import (
	"strings"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/demo/fakemodel"
	"engineering-flow-platform-spark/internal/schedule"
)

// TestAWatchReadsItsCheckOnARealOpenCode is TestAWatchReadsItsCheckThoughTheMembersTurnFollowsIt
// on a real OpenCode, with a stand-in only for the model: the check's reply,
// read from the turn before the member's (chat.Standing.Before), is whole
// when the member's message begins the next turn the moment the check's
// turn ends. It needs an opencode program (SPARK_E2E_OPENCODE) and is
// skipped without.
func TestAWatchReadsItsCheckOnARealOpenCode(t *testing.T) {
	model, err := fakemodel.Start(func(r fakemodel.Request) fakemodel.Answer {
		if strings.Contains(r.Said(), "[DONE]") && strings.Contains(r.Said(), "[WAITING]") {
			return fakemodel.Say("Build 483 is still running; it is in the integration tests now.\n\n[WAITING] Build 483 is at about 40%.")
		}
		return fakemodel.Say("There is nothing to push here.")
	})
	if err != nil {
		t.Fatal(err)
	}
	defer model.Close()
	model.Slow = 2 * time.Second // a turn long enough to be seen going on
	t.Setenv("OPENCODE_DISABLE_MODELS_FETCH", "true")
	a, _ := realAppWith(t, model.Config(), []string{"demo"}, "")
	h := connected(t, a, "demo")
	session, err := a.CreateSession("demo")
	if err != nil {
		t.Fatal(err)
	}
	saved, err := a.SaveSchedule(schedule.Schedule{
		Agent: "demo", Session: session.ID, Prompt: "Is build 483 of release-build done?",
		Rule: schedule.Rule{Kind: schedule.Watch, Every: schedule.MinEvery, For: 1}, On: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	speakAfterRun(t, a, h, "demo", session.ID, saved.ID, "Commit and push this.")
	member := h.Standing(session.ID)
	run := waitRun(t, a, saved.ID, func(r schedule.Run) bool { return r.Over() || r.Checks > 0 })
	if run.Over() || run.Checks != 1 || run.NextCheck.IsZero() || run.Status != "Build 483 is at about 40%." {
		t.Fatalf("the watch's check is %+v; the conversation stood at %+v, the turn before at %+v", run, member, member.Before)
	}
	if !member.At("") || member.Before == nil || !member.Before.At(byRun(run.ID)) {
		t.Fatalf("the member's turn stood at %+v, the turn before at %+v", member, member.Before)
	}
}
