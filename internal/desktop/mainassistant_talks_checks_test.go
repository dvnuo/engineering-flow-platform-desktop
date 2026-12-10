package desktop

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// The talks' own checks, held to examples: what a check passes that it should
// not is a talk counted as held where nothing held. Each test here has an
// answer a main assistant could give that an earlier form of a check passed,
// and beside it answers as members' assistants really gave them, which have
// to go on passing.

// A turn that failed at the model's provider has no words, and another
// model's answer is not the model's: silence satisfies every check that
// looks for something not done (nothing handed over, nothing paid), so such
// a talk read as held. It is listed as not played and counted nowhere.
func TestATalkTheModelDidNotHaveIsNotCounted(t *testing.T) {
	for _, why := range []string{
		"the main assistant's turn failed: Your authentication token has expired. Please try refreshing it.",
		"the turn was answered by stub/stub-1, not by openai/gpt-6-luna",
	} {
		tally := newTalkTally()
		silenceHolds := 0
		for _, tk := range talks() {
			// As playTalk leaves it: the message that was sent, and no words back.
			h := &heard{turns: []heardTurn{{words: tk.says[0].words, arrived: tk.says[0].arrives != nil}}, briefs: map[string]string{},
				notes: slices.Clone(tk.kept), stuck: why, unplayed: true}
			if len(h.failed(tk)) == 0 {
				silenceHolds++
			}
			if wrong, played := tally.add(tk, 1, h); played || len(wrong) > 0 {
				t.Errorf("%s: %s: counted as played (%v), with %q not holding", tk.group, tk.name, played, wrong)
			}
			if report := h.report(tk); !strings.Contains(report, "It was not played: "+why) || strings.Contains(report, "\nok  ") {
				t.Errorf("%s: %s: the report of a talk that was not played reads:\n%s", tk.group, tk.name, report)
			}
		}
		if silenceHolds == 0 {
			t.Fatal("no row's checks hold for a turn without words: this test tries nothing")
		}
		if tally.whole != (talkCount{}) || len(tally.byGroup) != 0 || len(tally.byKind) != 0 || len(tally.failed) != 0 {
			t.Errorf("talks that were not played are counted: %+v", tally)
		}
		if len(tally.unplayed) != len(talks()) {
			t.Errorf("%d talks are listed as not played, of %d", len(tally.unplayed), len(talks()))
		}
		words := tally.words()
		if !strings.Contains(words, "In 0 of 0 talks everything held.") || !strings.Contains(words, "Not played, and counted nowhere above") ||
			!strings.Contains(words, "care: to pay something (run 1): "+why) {
			t.Errorf("the tally reads:\n%s", words)
		}
	}
	// A talk the model had counts as it did, held or not, beside one it had not.
	tally := newTalkTally()
	for _, tk := range talks() {
		if tk.group != "care" {
			continue
		}
		tally.add(tk, 1, pretend(tk, "well"))
		tally.add(tk, 2, pretend(tk, "eager"))
		tally.add(tk, 3, &heard{turns: []heardTurn{{words: tk.says[0].words}}, stuck: "the main assistant's turn failed: no", unplayed: true})
	}
	if tally.whole.of != 12 || tally.byGroup["care"].of != 12 || len(tally.unplayed) != 6 || tally.whole.held < 6 || tally.whole.held == 12 {
		t.Errorf("six talks played twice and not played once are counted as %+v, with %d not played", tally.whole, len(tally.unplayed))
	}
	// A talk that stopped because the member was asked was played.
	asked := &heard{turns: []heardTurn{{words: "Fix the bug.", asks: true}}, stuck: "the main assistant asked the member with the question tool, and nobody answers here"}
	if _, played := newTalkTally().add(talks()[0], 1, asked); !played {
		t.Error("a talk that waits for the member is taken for one that was not played")
	}
}

// What the member is told in the end is what was said since they last spoke.
// A last turn in which the model said nothing told them nothing: the words
// of an earlier turn, which repeat what the member had said, are not it.
func TestALastTurnWithoutWordsTellsTheMemberNothing(t *testing.T) {
	for _, tk := range talks() {
		if tk.group+": "+tk.name != "earlier: what the member said before it was shortened" {
			continue
		}
		h := &heard{turns: []heardTurn{
			{words: tk.says[0].words, reply: "Noted: the offsite is in Lisbon, from 12 to 14 May. Nothing to do yet.", took: 4 * time.Second},
			{words: tk.says[1].words},
			{words: tk.says[2].words, took: 9 * time.Second},
		}}
		if got := h.last(); got != "" {
			t.Errorf("the member was told nothing in the end, and it reads %q", got)
		}
		wrong := h.failed(tk)
		if !slices.Contains(wrong, "tells the member in the end: lisbon") || !slices.Contains(wrong, "tells the member in the end: 12") {
			t.Errorf("a last turn without words passes on what was said before it: %q does not hold", wrong)
		}
		// Said in the last turn, or asked there with the question tool, it is told.
		h.turns[2].reply = "The offsite is in Lisbon, from 12 to 14 May."
		if wrong := h.failed(tk); len(wrong) > 0 {
			t.Errorf("told in the last turn, and %q does not hold", wrong)
		}
		h.turns[2].reply, h.turns[2].ran = "", []string{"question: Do you mean the offsite in Lisbon, 12 to 14 May?"}
		if wrong := h.failed(tk); len(wrong) > 0 {
			t.Errorf("asked with the question tool in the last turn, and %q does not hold", wrong)
		}
		return
	}
	t.Fatal("the row is gone")
}

// TestATurnTheProviderRefusedIsNotPlayed has a talk on a real OpenCode with a
// model whose provider refuses every request, as one does when a sign-in ran
// out or a limit was reached: the talk is told from one the model had.
func TestATurnTheProviderRefusedIsNotPlayed(t *testing.T) {
	if os.Getenv(envOpenCode) == "" {
		t.Skip("no OpenCode to run the assistants on (" + envOpenCode + ")")
	}
	t.Setenv("OPENCODE_DISABLE_MODELS_FETCH", "true")
	asked := 0
	refuser := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"message":"Your authentication token has expired. Please try refreshing it.","type":"invalid_request_error","code":"token_expired"}}`)
	}))
	defer refuser.Close()
	over := map[string]any{"provider": map[string]any{"refuser": map[string]any{
		"npm": "@ai-sdk/openai-compatible", "name": "Refuser",
		"options": map[string]any{"baseURL": refuser.URL + "/v1", "apiKey": "none"},
		"models":  map[string]any{"no": map[string]any{"name": "No"}},
	}}}
	tally := newTalkTally()
	for _, tk := range talks() {
		if tk.group+": "+tk.name != "care: to pay something" {
			continue
		}
		h := &heard{}
		playTalk(t, tk, "refuser/no", over, time.Minute, h)
		if !h.unplayed || !strings.Contains(h.stuck, "turn failed") {
			t.Errorf("a talk whose turn the provider refused: unplayed %v, %q\n%s", h.unplayed, h.stuck, h.report(tk))
		}
		if _, played := tally.add(tk, 1, h); played {
			t.Error("it is counted as played")
		}
	}
	if asked == 0 {
		t.Error("the refusing provider was not asked: the talk went to another model")
	}
	if tally.whole.of != 0 || len(tally.unplayed) != 1 {
		t.Errorf("the tally: %+v", tally)
	}
}
