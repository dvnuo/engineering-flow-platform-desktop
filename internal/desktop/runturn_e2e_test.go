package desktop

import (
	"os"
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
// skipped without. With a real model named (SPARK_E2E_MODEL, and
// SPARK_E2E_OPENCODE_AUTH for one signed in to), that model replies in
// place of the stand-in, as it streams a reply in steps: it is told what the
// check finds, as there is no build to look at, and the member's message
// asks for nothing to be done.
func TestAWatchReadsItsCheckOnARealOpenCode(t *testing.T) {
	prompt, words := "Is build 483 of release-build done?", "Commit and push this."
	var config map[string]any
	if name := os.Getenv(envModel); name != "" {
		config = map[string]any{"model": name, "permission": map[string]any{"external_directory": "deny"}}
		prompt = "This is a test of Spark, and there is no build to look at: do not run any tool. " +
			"Say in two or three sentences that build 483 of release-build is still running and is in its integration tests now, " +
			"and make the line you end with `[WAITING] Build 483 is at about 40%.`"
		words = "Thank you, that is all for now."
	} else {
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
		config = model.Config()
	}
	t.Setenv("OPENCODE_DISABLE_MODELS_FETCH", "true")
	a, _ := realAppWith(t, config, []string{"demo"}, "")
	h := connected(t, a, "demo")
	session, err := a.CreateSession("demo")
	if err != nil {
		t.Fatal(err)
	}
	saved, err := a.SaveSchedule(schedule.Schedule{
		Agent: "demo", Session: session.ID, Prompt: prompt,
		Rule: schedule.Rule{Kind: schedule.Watch, Every: schedule.MinEvery, For: 1}, On: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	speakAfterRun(t, a, h, "demo", session.ID, saved.ID, words)
	member := h.Standing(session.ID)
	run := waitRun(t, a, saved.ID, func(r schedule.Run) bool { return r.Over() || r.Checks > 0 })
	if run.Over() || run.Checks != 1 || run.NextCheck.IsZero() || run.Status != "Build 483 is at about 40%." {
		t.Fatalf("the watch's check is %+v; the conversation stood at %+v, the turn before at %+v", run, member, member.Before)
	}
	if !member.At("") || member.Before == nil || !member.Before.At(byRun(run.ID)) {
		t.Fatalf("the member's turn stood at %+v, the turn before at %+v", member, member.Before)
	}
}
