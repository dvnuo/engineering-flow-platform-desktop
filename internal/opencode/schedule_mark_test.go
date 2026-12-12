package opencode

import (
	"encoding/json"
	"reflect"
	"testing"
)

// bare is the parts as the model reads them: without their metadata.
func bare(t *testing.T, parts []map[string]any) []map[string]any {
	t.Helper()
	raw, err := json.Marshal(parts)
	if err != nil {
		t.Fatal(err)
	}
	var out []map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	for _, p := range out {
		delete(p, "metadata")
	}
	return out
}

func TestAScheduledRunsMessageIsMarkedAndSendsTheSameText(t *testing.T) {
	mark := &ScheduleMark{ID: "sch_1", Run: "run_1", Name: "release-build #490"}
	text := "Check build #490.\n\n(Sent by the schedule “release-build #490”, 2026-12-10 15:20 Thu, Hong Kong time.)"
	plain := func() []map[string]any { return []map[string]any{{"type": "text", "text": text}} }
	skill := func() []map[string]any { return SkillParts("jenkins", "Look at $ARGUMENTS", "#490", "/jenkins #490") }
	for name, parts := range map[string]func() []map[string]any{"plain": plain, "skill": skill} {
		marked := MarkSchedule(parts(), mark)
		if !reflect.DeepEqual(bare(t, marked), bare(t, parts())) {
			t.Fatalf("%s: what the model reads changed:\n%v\n%v", name, bare(t, marked), bare(t, parts()))
		}
		// The skill's own part keeps its metadata; the shown text carries the mark.
		last := marked[len(marked)-1]
		got, ok := ParsePart(last)
		if !ok || got.Schedule == nil || *got.Schedule != *mark || got.Text != last["text"] {
			t.Fatalf("%s: the shown text reads back as %+v", name, got)
		}
		if name == "skill" && marked[0]["metadata"].(map[string]any)[ScheduleMeta] != nil {
			t.Fatal("the skill's part was marked")
		}
	}
	if got := MarkSchedule(plain(), nil); got[0]["metadata"] != nil {
		t.Fatalf("an unmarked message has metadata: %v", got)
	}
}
