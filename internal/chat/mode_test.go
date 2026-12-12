package chat

import (
	"encoding/json"
	"testing"

	"engineering-flow-platform-spark/internal/kit"
)

func TestPlanPermissionsOverrideGlobalWriteAccess(t *testing.T) {
	var config map[string]any
	if err := json.Unmarshal(configFor(kit.Summary{}, nil, nil), &config); err != nil {
		t.Fatal(err)
	}
	plan := config["agent"].(map[string]any)["plan"].(map[string]any)
	permissions := plan["permission"].(map[string]any)
	if permissions["plan_exit"] != "allow" {
		t.Fatalf("plan_exit = %v", permissions["plan_exit"])
	}
	edit := permissions["edit"].(map[string]any)
	if edit["*"] != "deny" || edit[".opencode/plans/*.md"] != "allow" || edit["*/.local/share/opencode/plans/*.md"] != "allow" {
		t.Fatalf("plan edit permissions = %v", edit)
	}
	judge := config["agent"].(map[string]any)[JudgeAgent].(map[string]any)
	if judge["hidden"] != true || judge["permission"].(map[string]any)["*"] != "deny" || judge["prompt"] == "" {
		t.Fatalf("the judge's agent = %v", judge)
	}
}

func TestUnknownModeIsRejectedBeforeSending(t *testing.T) {
	h := &Hub{}
	for _, level := range []string{"execute", "build"} {
		if err := h.Send("ses_1", "hello", "", "", level); err == nil {
			t.Fatalf("level %q accepted", level)
		}
	}
}
