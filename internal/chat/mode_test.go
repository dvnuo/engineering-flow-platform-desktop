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
	if edit["*"] != "deny" || edit[".opencode/plans/*.md"] != "allow" || edit["/workspace/.opencode/plans/*.md"] != "allow" {
		t.Fatalf("plan edit permissions = %v", edit)
	}
}

func TestUnknownModeIsRejectedBeforeSending(t *testing.T) {
	h := &Hub{}
	if err := h.Send("ses_1", "hello", "", "", "execute"); err == nil {
		t.Fatal("invalid mode accepted")
	}
}
