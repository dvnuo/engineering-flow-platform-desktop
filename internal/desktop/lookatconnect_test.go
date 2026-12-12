package desktop

import (
	"os"
	"strings"
	"testing"
	"time"

	"engineering-flow-platform-spark/internal/schedule"
)

// The first look at the sandbox failed, but it answers again by the time
// the member starts the main conversation. The next periodic look may come
// after the message. The note is asked for in the member's own turn.
func TestANoteInTheFirstTurnAfterTheSandboxAnswersAgain(t *testing.T) {
	for _, failing := range []string{"GET /session/status", "GET /session"} {
		t.Run(failing, func(t *testing.T) {
			a, _, _ := mainApp(t)
			if _, err := a.SetMainAssistant("lead", ""); err != nil {
				t.Fatal(err)
			}
			t.Setenv("MOCKLOR_CURL_FAILS", failing)
			h := connected(t, a, "lead")
			one, err := a.mainConversation(h, "lead")
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv("MOCKLOR_CURL_FAILS", "")
			const note = "我的分支名都以 jx/ 开头。"
			// The stand-in's question keeps the turn open for efp memory.
			if err := a.SendMessage("lead", one.ID, "记住："+note+"然后问我。", "", "", ""); err != nil {
				t.Fatal(err)
			}
			asks(t, h, one.ID)
			if out, errs, code := runMemory(t, a, "lead", "add", note); code != 0 || !strings.Contains(out, "Kept as note ") {
				t.Fatalf("note refused: %d %q %q, standing %+v, working %d", code, out, errs, h.Standing(one.ID), h.Working())
			}
			if notes := a.ListNotes(); len(notes) != 1 || notes[0].Text != note {
				t.Errorf("notes: %+v", notes)
			}
		})
	}
}

// When Spark connects to an assistant it asks the sandbox which conversations
// it has and which are in a turn. If it cannot tell, a turn it begins may join
// one that already runs: such a turn is not taken for the member's, and a
// note and a change are refused in it. Once a later look succeeds, the turn
// found running is known for what it is, and the member's next turn of their
// own is theirs again.
func TestATurnBegunWhileSparkCouldNotSeeWhichTurnsRunIsNotTheMembers(t *testing.T) {
	for _, tc := range []struct {
		failing           string
		answersBeforeSend bool
	}{
		{"GET /session/status", false},
		{"GET /session", false},
		{"GET /session/status", true},
	} {
		name := tc.failing
		if tc.answersBeforeSend {
			name += " restored before the member writes"
		}
		t.Run(name, func(t *testing.T) {
			a, _, _ := mainApp(t)
			withPortal(t, a)
			a.away.tell = func(string, string, string) {}
			if _, err := a.SetMainAssistant("lead", ""); err != nil {
				t.Fatal(err)
			}
			connected(t, a, "lead").Disconnect()
			outliving(t, a, "lead")
			h := connected(t, a, "lead")
			one, err := a.mainConversation(h, "lead")
			if err != nil {
				t.Fatal(err)
			}
			saved, err := a.SaveSchedule(schedule.Schedule{
				Agent: "lead", Name: "Release notes", Prompt: "Write the release notes, and ask me which environment first.",
				Rule: schedule.Rule{Kind: schedule.Daily, At: "09:00"}, On: true,
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := a.RunScheduleNow(saved.ID); err != nil {
				t.Fatal(err)
			}
			asks(t, h, one.ID)

			// The connection is made anew while the sandbox does not answer
			// one of the two looks; the run's turn goes on there.
			t.Setenv("MOCKLOR_CURL_FAILS", tc.failing)
			a.runGen.Add(1)
			h.Disconnect()
			h = connected(t, a, "lead")
			switch stand := h.Standing(one.ID); tc.failing {
			case "GET /session/status":
				if stand.Busy {
					t.Fatalf("the look did not fail, so this shows nothing: %+v", stand)
				}
			case "GET /session":
				// The status answers without the list: the run's turn is
				// shown at once with its question, as nobody's from here.
				if !stand.Busy || !stand.Shared || len(stand.Questions) != 1 {
					t.Errorf("with only the list of conversations failing, the run's turn and its question were not shown at once: %+v", stand)
				}
			}
			if tc.answersBeforeSend {
				// The retry finds the schedule's turn. The message joins it.
				t.Setenv("MOCKLOR_CURL_FAILS", "")
			}
			if err := a.SendMessage("lead", one.ID, "Any news?", "", "", ""); err != nil {
				t.Fatal(err)
			}
			if stand := h.Standing(one.ID); stand.At("") {
				t.Errorf("a message sent while Spark could not see which turns run began a turn taken for the member's: %+v", stand)
			}
			refusedThere(t, a, "lead", "after a connection that could not see which turns run, once the member wrote", "")

			// The sandbox answers again: the run's turn is found, and is not
			// the member's.
			os.Setenv("MOCKLOR_CURL_FAILS", "")
			deadline := time.Now().Add(30 * time.Second)
			for stand := h.Standing(one.ID); !stand.Busy || len(stand.Questions) != 1; stand = h.Standing(one.ID) {
				if time.Now().After(deadline) {
					t.Fatalf("the run's turn was not found once the sandbox answered: %+v", stand)
				}
				time.Sleep(100 * time.Millisecond)
			}
			if stand := h.Standing(one.ID); stand.At("") {
				t.Errorf("the run's turn found once the sandbox answered is taken for the member's: %+v", stand)
			}
			refusedThere(t, a, "lead", "once the run's turn was found", "")

			// That turn ends, and the member's next message begins a turn of
			// their own: what they ask for there is done.
			question := asks(t, h, one.ID)
			if err := a.ReplyQuestion("lead", question, [][]string{{"Staging"}}); err != nil {
				t.Fatal(err)
			}
			still(t, h, one.ID)
			if err := a.SendMessage("lead", one.ID, "Remember that totals are rounded, and ask me first to which hundred.", "", "", ""); err != nil {
				t.Fatal(err)
			}
			question = asks(t, h, one.ID)
			if out, errs, code := runMemory(t, a, "lead", "add", "Totals are rounded to the nearest hundred."); code != 0 || !strings.Contains(out, "Kept as note ") {
				t.Errorf("in the member's own turn after the sandbox answered again a note is not kept: %d %q %q", code, out, errs)
			}
			if err := a.ReplyQuestion("lead", question, [][]string{{"Staging"}}); err != nil {
				t.Fatal(err)
			}
			still(t, h, one.ID)
		})
	}
}
