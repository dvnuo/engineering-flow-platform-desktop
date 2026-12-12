package desktop

import (
	"errors"
	"testing"

	"engineering-flow-platform-spark/internal/chat"
	"engineering-flow-platform-spark/internal/opencode"
)

func TestBusyTurnPollStillRefreshesAndNoticesWaits(t *testing.T) {
	s := chat.Standing{Connected: true, Busy: true}
	tr := chat.Transcript{Live: true, Messages: []opencode.Message{{Role: "assistant", Completed: 1}}}
	reads := 0
	read := func() (chat.Transcript, error) { reads++; return tr, nil }
	var p turnPoll
	for tick := 1; tick <= 11; tick++ {
		done, _ := p.check(s, 0, read)
		if done || reads != 1+(tick-1)/5 {
			t.Fatalf("busy tick %d: done=%v reads=%d", tick, done, reads)
		}
	}

	// Neither kind of wait can be skipped, even while busy. The current
	// turn must have appeared in the transcript before returning it.
	s.Permissions = []string{"pending"}
	tr.Permissions = []opencode.Permission{{ID: "pending"}}
	if done, _ := p.check(s, 1, read); done || reads != 4 {
		t.Fatal("returned a wait with no new message, or skipped the read")
	}
	if done, pending := p.check(s, 0, read); !done || len(pending) != 1 || reads != 5 {
		t.Fatal("missed a permission while busy")
	}
	s.Permissions, tr.Permissions = nil, nil
	s.Questions = []string{"question"}
	if done, _ := p.check(s, 0, read); !done || reads != 6 {
		t.Fatal("missed a question while busy")
	}
}

func TestTurnPollNeedsThreeConsecutiveQuietReads(t *testing.T) {
	quiet := chat.Standing{Connected: true}
	reply := chat.Transcript{Live: true, Messages: []opencode.Message{{Role: "assistant", Completed: 1}}}
	for _, interruption := range []string{"busy", "refresh busy", "cached", "error", "old", "user", "incomplete", "permission", "question"} {
		t.Run(interruption, func(t *testing.T) {
			var p turnPoll
			reads := 0
			check := func(s chat.Standing, tr chat.Transcript, err error) bool {
				done, _ := p.check(s, 0, func() (chat.Transcript, error) {
					reads++
					return tr, err
				})
				return done
			}
			if check(quiet, reply, nil) || check(quiet, reply, nil) {
				t.Fatal("settled after fewer than three quiet reads")
			}
			s, tr := quiet, reply
			var err error
			switch interruption {
			case "busy":
				s.Busy = true
			case "refresh busy":
				tr.Busy = true
			case "cached":
				tr.Live = false
			case "error":
				err = errors.New("read failed")
			case "old":
				tr.Messages = nil
			case "user":
				tr.Messages = []opencode.Message{{Role: "user", Completed: 1}}
			case "incomplete":
				tr.Messages = []opencode.Message{{Role: "assistant"}}
			case "permission":
				tr.Permissions = []opencode.Permission{{ID: "new"}}
			case "question":
				tr.Questions = []opencode.QuestionRequest{{ID: "new"}}
			}
			if check(s, tr, err) {
				t.Fatal("settled despite an interruption")
			}
			before := reads
			for i := 1; i <= 3; i++ {
				if done := check(quiet, reply, nil); done != (i == 3) || reads != before+i {
					t.Fatalf("quiet tick %d: done=%v full reads=%d", i, done, reads-before)
				}
			}
		})
	}
}

func TestTurnDiagnosticsKeepOnlyFixedCategories(t *testing.T) {
	const private = "private\ntext"
	s := chat.Standing{Connected: true, Busy: true, Error: private, Reply: private,
		Failed: private, By: private, Retry: private, Permissions: []string{private}, Questions: []string{private}}
	if turnState(s) != "connected=true busy=true ended=false retrying=true failed=true permissions=1 questions=1" {
		t.Fatal("turn state contained something other than flags and counts")
	}
	p := opencode.Permission{ID: private, SessionID: private, CallID: private, Title: private, Detail: private,
		Tool: private, Verdict: private, Patterns: []string{private}, Note: private, Diff: private, ByBase: true, Once: true}
	if permissionState(s.Permissions, []opencode.Permission{p}) != "tool=other byBase=true once=true verdict=unknown call=true" {
		t.Fatal("unrecognized permission text was not redacted")
	}
	p.Tool, p.Verdict = "bash", "ask"
	if permissionState(s.Permissions, []opencode.Permission{p}) != "tool=bash byBase=true once=true verdict=ask call=true" {
		t.Fatal("lost a known category")
	}
	p.ID = "another"
	if permissionState(s.Permissions, []opencode.Permission{p}) != "details unavailable" {
		t.Fatal("matched a different permission")
	}
}
