package chat

import (
	"errors"
	"strings"
	"testing"

	"engineering-flow-platform-desktop/internal/opencode"
)

func isQuestion(name string, _ any) bool { return name == EvQuestion }

func resolved(id string) func(string, any) bool {
	return func(name string, p any) bool {
		r, ok := p.(QuestionResolved)
		return name == EvQuestionResolved && ok && r.ID == id
	}
}

func questionPart(m opencode.Message) opencode.Part {
	for _, p := range m.Parts {
		if p.Type == "tool" && p.Tool == "question" {
			return p
		}
	}
	return opencode.Part{}
}

// The agent asks, the user picks an answer, and the agent goes on with it.
func TestQuestionIsAnswered(t *testing.T) {
	f := setup(t)
	s, _ := f.hub.CreateSession()
	from := f.rec.count()
	if err := f.hub.Send(s.ID, "ask me before you start", "", ""); err != nil {
		t.Fatal(err)
	}
	payload, _ := f.rec.wait(t, from, "a question", isQuestion)
	asked := payload.(QuestionAsked)
	if asked.SessionID != s.ID || len(asked.Question.Questions) != 1 {
		t.Fatalf("question: %+v", asked)
	}
	q := asked.Question.Questions[0]
	if !strings.Contains(q.Text, "environment") || q.Header != "Environment" || len(q.Options) != 2 ||
		q.Options[0].Label != "Staging" || q.Options[0].Description == "" || q.Multiple || !q.Custom {
		t.Fatalf("what was asked: %+v", q)
	}
	// It is part of the conversation for as long as it waits, so a window
	// opened meanwhile shows it too.
	tr, _ := f.hub.Transcript(s.ID)
	if len(tr.Questions) != 1 || tr.Questions[0].ID != asked.Question.ID || !tr.Busy {
		t.Fatalf("while waiting: %+v busy=%v", tr.Questions, tr.Busy)
	}
	if part := questionPart(tr.Messages[len(tr.Messages)-1]); part.Status != "running" || part.Summary != q.Text {
		t.Errorf("the tool call while waiting: %+v", part)
	}

	// What the user typed counts as an answer, and blanks are dropped.
	if err := f.hub.ReplyQuestion(asked.Question.ID, [][]string{{"Staging", "  ", " and the hotfix "}}); err != nil {
		t.Fatal(err)
	}
	f.rec.wait(t, from, "the question to resolve", resolved(asked.Question.ID))
	f.rec.wait(t, from, "the turn to end", idle(s.ID))
	tr, _ = f.hub.Transcript(s.ID)
	last := tr.Messages[len(tr.Messages)-1]
	if part := questionPart(last); part.Status != "completed" || !strings.Contains(part.Output, `"Staging, and the hotfix"`) {
		t.Errorf("the tool call afterwards: %+v", part)
	}
	if !strings.Contains(text(last), "Staging, and the hotfix") || len(tr.Questions) != 0 {
		t.Errorf("reply %q, still waiting %d", text(last), len(tr.Questions))
	}
	if err := f.hub.ReplyQuestion(asked.Question.ID, [][]string{{"Production"}}); !errors.Is(err, ErrNotWaiting) {
		t.Errorf("answering twice: %v", err)
	}
}

// Dismissing a question ends the turn, and stopping a turn takes its question along.
func TestQuestionIsDismissedOrStopped(t *testing.T) {
	f := setup(t)
	s, _ := f.hub.CreateSession()

	from := f.rec.count()
	if err := f.hub.Send(s.ID, "ask me first", "", ""); err != nil {
		t.Fatal(err)
	}
	payload, _ := f.rec.wait(t, from, "a question", isQuestion)
	id := payload.(QuestionAsked).Question.ID
	if err := f.hub.RejectQuestion(id); err != nil {
		t.Fatal(err)
	}
	f.rec.wait(t, from, "the question to resolve", resolved(id))
	f.rec.wait(t, from, "the turn to end", idle(s.ID))
	tr, _ := f.hub.Transcript(s.ID)
	last := tr.Messages[len(tr.Messages)-1]
	if part := questionPart(last); part.Status != "error" || text(last) != "" || len(tr.Questions) != 0 {
		t.Errorf("after dismissing: tool %+v, text %q, waiting %d", part, text(last), len(tr.Questions))
	}
	if err := f.hub.RejectQuestion(id); !errors.Is(err, ErrNotWaiting) {
		t.Errorf("dismissing twice: %v", err)
	}

	from = f.rec.count()
	if err := f.hub.Send(s.ID, "ask me again", "", ""); err != nil {
		t.Fatal(err)
	}
	// The server says nothing of the question of a turn that is stopped: the
	// app takes it away itself.
	payload, _ = f.rec.wait(t, from, "a second question", isQuestion)
	second := payload.(QuestionAsked).Question
	if err := f.hub.Abort(s.ID); err != nil {
		t.Fatal(err)
	}
	f.rec.wait(t, from, "the stopped turn's question to go", resolved(second.ID))
	f.rec.wait(t, from, "the turn to end", idle(s.ID))
	if tr, _ := f.hub.Transcript(s.ID); len(tr.Questions) != 0 {
		t.Errorf("a stopped turn left %d questions", len(tr.Questions))
	}
	if err := f.hub.ReplyQuestion(second.ID, [][]string{{"Staging"}}); !errors.Is(err, ErrNotWaiting) {
		t.Errorf("answering the question of a stopped turn: %v", err)
	}
	// A list the server gave before the turn was stopped does not bring it back.
	f.hub.addQuestion(f.hub.ctx, second)
	if tr, _ := f.hub.Transcript(s.ID); len(tr.Questions) != 0 {
		t.Errorf("a question that was settled is shown again: %+v", tr.Questions)
	}
	// Nor does such a list bring in a question the app had not heard of: the
	// conversation was in a turn when the server was asked, and is in none now.
	late := second
	late.ID = second.ID + "-late"
	f.hub.putQuestion(f.hub.ctx, late, map[string]bool{s.ID: true})
	if tr, _ := f.hub.Transcript(s.ID); len(tr.Questions) != 0 {
		t.Errorf("the question of a turn that has ended is shown: %+v", tr.Questions)
	}

	// The same when the turn is stopped where this app does not hear of it:
	// the turn ending is word enough.
	from = f.rec.count()
	if err := f.hub.Send(s.ID, "ask me a third time", "", ""); err != nil {
		t.Fatal(err)
	}
	payload, _ = f.rec.wait(t, from, "a third question", isQuestion)
	id = payload.(QuestionAsked).Question.ID
	if err := f.hub.oc.Abort(f.hub.ctx, s.ID); err != nil { // behind the hub's back
		t.Fatal(err)
	}
	f.rec.wait(t, from, "the question of a turn that ended to go", resolved(id))
	if tr, _ := f.hub.Transcript(s.ID); len(tr.Questions) != 0 {
		t.Errorf("a turn that ended left %d questions", len(tr.Questions))
	}
}

// If lor holds the event stream back, asking the server directly still gets
// the question to the UI, and notices when it is gone.
func TestQuestionWithoutLiveEvents(t *testing.T) {
	f := setup(t, "MOCKLOR_HOLD_STREAM=1")
	s, _ := f.hub.CreateSession()
	if err := f.hub.Send(s.ID, "ask me before you start", "", ""); err != nil {
		t.Fatal(err)
	}
	payload, _ := f.rec.wait(t, 0, "a question", isQuestion)
	asked := payload.(QuestionAsked)
	if err := f.hub.ReplyQuestion(asked.Question.ID, [][]string{{"Production"}}); err != nil {
		t.Fatal(err)
	}
	f.rec.wait(t, 0, "the turn to end", idle(s.ID))
	tr, _ := f.hub.Transcript(s.ID)
	if !strings.Contains(text(tr.Messages[len(tr.Messages)-1]), "Production") || len(tr.Questions) != 0 || tr.Busy {
		t.Fatalf("transcript: busy=%v questions=%d %+v", tr.Busy, len(tr.Questions), tr.Messages)
	}

	// A question that ends where this app does not hear of it (answered in the
	// agent's own terminal, say) stops being shown.
	if err := f.hub.Send(s.ID, "ask me once more", "", ""); err != nil {
		t.Fatal(err)
	}
	from := f.rec.count()
	payload, _ = f.rec.wait(t, from-1, "another question", func(name string, p any) bool {
		q, ok := p.(QuestionAsked)
		return name == EvQuestion && ok && q.Question.ID != asked.Question.ID
	})
	id := payload.(QuestionAsked).Question.ID
	if err := f.hub.oc.RejectQuestion(f.hub.ctx, id); err != nil { // behind the hub's back
		t.Fatal(err)
	}
	f.rec.wait(t, 0, "the question to be noticed gone", resolved(id))
}
