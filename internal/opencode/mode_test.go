package opencode

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestModeInPromptAndCommandRequests(t *testing.T) {
	for _, mode := range []string{"plan", "build"} {
		for _, command := range []bool{false, true} {
			var body obj
			var route string
			client := Client{HostDir: t.TempDir(), GuestDir: "/workspace/.spark", BaseURL: "http://localhost"}
			client.Run = func(ctx context.Context, args ...string) *exec.Cmd {
				for _, arg := range args {
					if strings.HasPrefix(arg, "@") {
						data, err := os.ReadFile(filepath.Join(client.HostDir, filepath.Base(arg[1:])))
						if err != nil {
							t.Fatal(err)
						}
						if err := json.Unmarshal(data, &body); err != nil {
							t.Fatal(err)
						}
					}
				}
				route = args[len(args)-1]
				cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestModeHTTPHelper$")
				cmd.Env = append(os.Environ(), "SPARK_MODE_HTTP_HELPER=1")
				return cmd
			}
			var err error
			if command {
				err = client.Command(context.Background(), "ses_1", "review", "parser", "", "", mode)
			} else {
				err = client.PromptParts(context.Background(), "ses_1", SkillParts("review", "Review carefully", "parser", "/review parser"), "", "", mode)
			}
			if err != nil {
				t.Fatal(err)
			}
			if body["agent"] != mode {
				t.Fatalf("%s: agent = %v", route, body["agent"])
			}
			if command && body["command"] != "review" {
				t.Fatalf("command body: %v", body)
			}
			if !command && len(body["parts"].([]any)) != 2 {
				t.Fatalf("skill parts: %v", body)
			}
		}
	}
}

func TestModeHTTPHelper(t *testing.T) {
	if os.Getenv("SPARK_MODE_HTTP_HELPER") != "1" {
		return
	}
	fmt.Print("\n204")
	os.Exit(0)
}

func TestPrimaryAgentSurvivesHistoryAndPartialHeaders(t *testing.T) {
	msg := ParseMessage(obj{"info": obj{"id": "msg_1", "role": "assistant", "agent": "plan"}})
	ApplyInfo(&msg, obj{"id": "msg_1"})
	if msg.Agent != "plan" {
		t.Fatalf("partial header lost mode: %+v", msg)
	}
	ApplyInfo(&msg, obj{"agent": "build"})
	if msg.Agent != "build" {
		t.Fatalf("mode transition lost: %+v", msg)
	}
}
